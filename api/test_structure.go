package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/jackc/pgx/v5"
)

// В карточке раздел задаётся вложенностью, при записи — явным section_id.
type testPlacement struct {
	SectionID string `json:"section_id"`
	testItem
	questionField string
}

type testStructureChanges struct {
	insertSections []testSection
	updateSections []testSection
	deleteSections []string
	insertItems    []testPlacement
	updateItems    []testPlacement
	deleteItems    []string
	newIDs         []string
	questionIDs    []string
}

// PostgreSQL возвращает фиксированное число знаков после запятой.
// Сравниваем уже проверенные проценты и баллы с точностью самого широкого порога.
func sameTestNumber(a, b *testNumber) bool {
	if a == nil || b == nil {
		return a == b
	}
	if *a == *b {
		return true
	}
	x, okX := testPassingPoints(*a)
	y, okY := testPassingPoints(*b)
	return okX && okY && x == y
}

// Сравниваем разобранные данные, чтобы минимальный документ и явно
// переданные значения по умолчанию не приводили к перезаписи раздела.
func sameTestSection(a, b testSection) bool {
	if !sameTestNumber(a.PassingPercent, b.PassingPercent) || !sameTestNumber(a.PassingPoints, b.PassingPoints) {
		return false
	}
	a.Items, b.Items = nil, nil
	a.PassingPercent, b.PassingPercent = nil, nil
	a.PassingPoints, b.PassingPoints = nil, nil
	return reflect.DeepEqual(a, b)
}

// UUID размещения и вопроса уже совпали. Сведения банка в сравнении не участвуют.
func sameTestPlacement(a, b testPlacement) bool {
	return a.SectionID == b.SectionID && a.SortOrder == b.SortOrder && a.IsRequired == b.IsRequired &&
		sameTestNumber(a.Points, b.Points) && reflect.DeepEqual(a.MaxAnswerAttempts, b.MaxAnswerAttempts) &&
		maps.EqualFunc(a.Data, b.Data, samePlacementValue)
}

// PostgreSQL добавляет пробелы внутри JSONB, а HTTP-ответ их убирает.
// Приводим RawMessage к виду ответа без преобразования чисел в float64.
func samePlacementValue(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// saved читаем после блокировки теста, next уже проверен validateTestInput.
// Порядок задаётся sort_order, а не индексом элемента в массиве.
func diffTestStructure(saved, next []testSection) (*testStructureChanges, error) {
	sections := make(map[string]testSection, len(saved))
	items := make(map[string]testPlacement)
	for _, section := range saved {
		sections[section.ID] = section
		for _, item := range section.Items {
			items[item.ID] = testPlacement{SectionID: section.ID, testItem: item}
		}
	}

	var changes testStructureChanges
	questions := make(testIDs)
	for i, section := range next {
		current := section.Items
		section.Items = nil
		old, exists := sections[section.ID]
		if !exists {
			changes.newIDs = append(changes.newIDs, section.ID)
			changes.insertSections = append(changes.insertSections, section)
		} else if section.Data.SchemaVersion < old.Data.SchemaVersion {
			return nil, invalidTestField(fmt.Sprintf("sections[%d].data.schema_version", i),
				"Нельзя понизить версию сохранённого документа раздела")
		} else if !sameTestSection(old, section) {
			changes.updateSections = append(changes.updateSections, section)
		}
		delete(sections, section.ID)

		for j, item := range current {
			field := fmt.Sprintf("sections[%d].items[%d].question_id", i, j)
			if questions[item.QuestionID] {
				return nil, invalidTestField(field, "Вопрос уже используется в тесте")
			}
			questions[item.QuestionID] = true
			item.TestQuestionInfo = nil
			row := testPlacement{SectionID: section.ID, testItem: item}
			prev, exists := items[item.ID]
			if !exists || prev.QuestionID != item.QuestionID {
				row.questionField = field
				changes.insertItems = append(changes.insertItems, row)
				if !exists {
					changes.newIDs = append(changes.newIDs, item.ID)
				}
				// При замене оставляем прежнюю строку среди удаляемых.
				continue
			}
			delete(items, item.ID)
			if !sameTestPlacement(prev, row) {
				changes.updateItems = append(changes.updateItems, row)
			}
		}
	}
	changes.deleteSections = slices.Collect(maps.Keys(sections))
	for id, item := range items {
		changes.deleteItems = append(changes.deleteItems, id)
		questions[item.QuestionID] = true
	}
	changes.questionIDs = slices.Collect(maps.Keys(questions))
	return &changes, nil
}

// Сначала блокируем все вопросы исходного и итогового состава в порядке
// UUID. Активность нужна только при добавлении и замене, включая обмен.
func (c *testStructureChanges) lock(ctx context.Context, tx pgx.Tx) error {
	questions, err := lockTestQuestions(ctx, tx, c.questionIDs)
	if err != nil {
		return err
	}
	for _, item := range c.insertItems {
		if questions[item.QuestionID].Status != questionActive {
			return &testConflict{
				testError: testError{Code: "test_question_unavailable", Message: "Вопрос не найден или неактивен",
					Field: item.questionField, QuestionID: item.QuestionID},
			}
		}
	}
	if len(c.newIDs) == 0 {
		return nil
	}
	// Первичные ключи разделов и размещений независимы. Сериализуем
	// конкурирующие вставки, затем в новом снимке проверяем обе таблицы
	// до удаления старых строк, в том числе при попытке смены вида элемента.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('test_elements'), k)
		FROM (SELECT DISTINCT hashtext(element_id) AS k FROM unnest($1::text[]) ids(element_id)) keys
		ORDER BY k`, c.newIDs); err != nil {
		return err
	}
	var used bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM test_sections WHERE id = ANY($1::text[]::uuid[]))
		OR EXISTS (SELECT FROM test_questions WHERE id = ANY($1::text[]::uuid[]))`, c.newIDs).Scan(&used)
	if err != nil {
		return err
	}
	if used {
		return &testConflict{testError: testError{Code: "test_element_conflict", Field: "sections",
			Message: "UUID раздела или размещения уже используется"}}
	}
	return nil
}

const testOrderConstraints = "SET CONSTRAINTS test_sections_test_id_sort_order_key, test_questions_section_id_sort_order_key "

// Все команды выполняются последовательно в транзакции вызывающего кода
// после lock. Любая ошибка, включая проверку IMMEDIATE, требует отката.
func (c *testStructureChanges) apply(ctx context.Context, tx pgx.Tx, id string) error {
	var batch pgx.Batch
	batch.Queue(testOrderConstraints + "DEFERRED")
	if len(c.insertSections) > 0 {
		batch.Queue(`INSERT INTO test_sections (id, test_id, code, name, sort_order,
			selection_mode, selection_count, order_mode, passing_percent, passing_points, time_limit_seconds, data)
			SELECT s.id, $1, s.code, s.name, s.sort_order, s.selection_mode, s.selection_count,
				s.order_mode, s.passing_percent, s.passing_points, s.time_limit_seconds, s.data
			FROM jsonb_populate_recordset(NULL::test_sections, $2) s ORDER BY s.id`, id, c.insertSections)
	}
	if len(c.updateSections) > 0 {
		batch.Queue(`UPDATE test_sections t SET code=s.code, name=s.name, sort_order=s.sort_order,
			selection_mode=s.selection_mode, selection_count=s.selection_count, order_mode=s.order_mode,
			passing_percent=s.passing_percent, passing_points=s.passing_points,
			time_limit_seconds=s.time_limit_seconds, data=s.data
			FROM jsonb_populate_recordset(NULL::test_sections, $2) s
			WHERE t.test_id=$1 AND t.id=s.id`, id, c.updateSections)
	}
	// UNIQUE(test_id, question_id) действует сразу. До любой вставки
	// освобождаем вопросы всех удалённых и заменённых размещений.
	if len(c.deleteItems) > 0 {
		batch.Queue(`DELETE FROM test_questions WHERE test_id=$1 AND id=ANY($2::text[]::uuid[])`, id, c.deleteItems)
	}
	if len(c.updateItems) > 0 {
		// В дополнительных данных возможны эквивалентные записи чисел
		// и объектов. Окончательное сравнение выполняем в numeric и jsonb.
		batch.Queue(`UPDATE test_questions t SET section_id=i.section_id, sort_order=i.sort_order,
			points=i.points, max_answer_attempts=i.max_answer_attempts, is_required=i.is_required, data=i.data
			FROM jsonb_populate_recordset(NULL::test_questions, $2) i
			WHERE t.test_id=$1 AND t.id=i.id AND
				(t.section_id, t.sort_order, t.points, t.max_answer_attempts, t.is_required, t.data) IS DISTINCT FROM
				(i.section_id, i.sort_order, i.points, i.max_answer_attempts, i.is_required, i.data)`, id, c.updateItems)
	}
	if len(c.insertItems) > 0 {
		batch.Queue(`INSERT INTO test_questions (id, test_id, section_id, question_id, sort_order,
			points, max_answer_attempts, is_required, data)
			SELECT i.id, $1, i.section_id, i.question_id, i.sort_order, i.points, i.max_answer_attempts, i.is_required, i.data
			FROM jsonb_populate_recordset(NULL::test_questions, $2) i ORDER BY i.id`, id, c.insertItems)
	}
	if len(c.deleteSections) > 0 {
		batch.Queue(`DELETE FROM test_sections WHERE test_id=$1 AND id=ANY($2::text[]::uuid[])`, id, c.deleteSections)
	}
	if batch.Len() == 1 {
		return nil
	}
	batch.Queue(testOrderConstraints + "IMMEDIATE")
	return tx.SendBatch(ctx, &batch).Close()
}
