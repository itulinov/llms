package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (s pgTestStore) create(ctx context.Context, in testInput, key string) (*testCard, error) {
	actor := ctx.Value(userKey{}).(user)
	createID := creationID("tests", actor.ID, key)
	var card *testCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('lms.actor_login', $1, true)", actor.Login); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO tests (id, code, name, status, access_mode, passing_percent,
			time_limit_seconds, completion_period_days, result_validity_days, data)
			VALUES (coalesce($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6::text::numeric, $7, $8, $9, $10)
			ON CONFLICT (id) DO NOTHING RETURNING id::text`,
			createID, in.Code, in.Name, in.Status, in.AccessMode, in.PassingPercent,
			in.TimeLimitSeconds, in.CompletionPeriodDays, in.ResultValidityDays, in.Data).Scan(&id)
		retry := errors.Is(err, pgx.ErrNoRows)
		if retry {
			id = createID.String()
		} else if err != nil {
			return err
		}
		if len(in.Sections) == 0 {
			in.Sections = []testSection{{
				ID:   creationID("test_sections", id, "main").String(),
				Name: "Основной", SortOrder: 1, SelectionMode: "all", OrderMode: "sequential",
				Data: testSectionData{SchemaVersion: 1}, Items: []testItem{},
			}}
		}
		var questionIDs []string
		for _, section := range in.Sections {
			for _, item := range section.Items {
				questionIDs = append(questionIDs, item.QuestionID)
			}
		}
		if retry {
			if err := lockCreatedTest(ctx, tx, id, 1+len(in.Sections)+len(questionIDs)); err != nil {
				return err
			}
		}
		// На повторе тоже фиксируем сведения банка до чтения всей карточки.
		// Уже размещённый вопрос мог стать неактивным после первого POST.
		statuses, err := lockTestQuestions(ctx, tx, questionIDs)
		if err != nil {
			return err
		}
		if !retry {
			if err := insertTestStructure(ctx, tx, id, in.Sections, statuses); err != nil {
				return err
			}
		}
		card, err = readTestCard(ctx, tx, id)
		if err != nil {
			return err
		}
		if retry {
			return compareTestCreation(ctx, tx, card, in)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return card, nil
}

func testCreationConflict(id string) *testConflict {
	return &testConflict{
		testError: testError{Code: "test_creation_conflict", Field: "id", Message: "Тест уже создан, данные карточки изменились"},
		ID:        id,
	}
}

// Отдельный SELECT видит результат параллельного POST после ON CONFLICT.
// Вставка каждой дочерней строки увеличивает revision. Если позднее только
// добавляли строки, формула всё ещё верна, но updated_at уже другой транзакции.
func lockCreatedTest(ctx context.Context, tx pgx.Tx, id string, revision int) error {
	var initial bool
	err := tx.QueryRow(ctx, `SELECT revision = $2 AND created_at = updated_at
		FROM tests WHERE id = $1 FOR SHARE`, id, revision).Scan(&initial)
	if err != nil {
		return err
	}
	if !initial {
		return testCreationConflict(id)
	}
	return nil
}

// Порядок задаётся sort_order. Удаляем вычисляемые поля только в копии,
// чтобы вернуть клиенту актуальные данные вопросов, включая баллы.
func testCreationFields(in testInput) testInput {
	in.Sections = slices.Clone(in.Sections)
	slices.SortFunc(in.Sections, func(a, b testSection) int { return a.SortOrder - b.SortOrder })
	for i, section := range in.Sections {
		items := slices.Clone(section.Items)
		slices.SortFunc(items, func(a, b testItem) int { return a.SortOrder - b.SortOrder })
		for j := range items {
			items[j].TestQuestionInfo = nil
		}
		in.Sections[i].Items = items
	}
	return in
}

func compareTestCreation(ctx context.Context, tx pgx.Tx, card *testCard, in testInput) error {
	// JSONB сравнивает десятичные числа точно, независимо от формата записи,
	// и учитывает вложенные дополнительные параметры каждого размещения.
	var same bool
	err := tx.QueryRow(ctx, "SELECT $1::jsonb = $2::jsonb",
		testCreationFields(card.testInput), testCreationFields(in)).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return testCreationConflict(card.ID)
	}
	return nil
}

func lockTestQuestions(ctx context.Context, tx pgx.Tx, ids []string) (map[string]questionStatus, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT id::text, status FROM questions
		WHERE id = ANY($1::text[]::uuid[]) ORDER BY questions.id FOR SHARE`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	statuses := make(map[string]questionStatus, len(ids))
	for rows.Next() {
		var id string
		var status questionStatus
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		statuses[id] = status
	}
	return statuses, rows.Err()
}

func insertTestStructure(ctx context.Context, tx pgx.Tx, id string, sections []testSection, statuses map[string]questionStatus) error {
	elementIDs := make([]string, 0, len(sections)+len(statuses))
	for i, section := range sections {
		elementIDs = append(elementIDs, section.ID)
		for j, item := range section.Items {
			if statuses[item.QuestionID] != questionActive {
				return &testConflict{
					testError: testError{Code: "test_question_unavailable", Message: "Вопрос не найден или неактивен",
						Field: fmt.Sprintf("sections[%d].items[%d].question_id", i, j)},
					QuestionID: item.QuestionID,
				}
			}
			elementIDs = append(elementIDs, item.ID)
		}
	}
	// У разделов и размещений разные первичные ключи. Для общего пространства
	// UUID синхронизируем конкурирующие вставки до проверки второй таблицы.
	// Следующий запрос увидит результат транзакции, которую пришлось ждать.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('test_elements'), k)
		FROM (SELECT DISTINCT hashtext(element_id) AS k FROM unnest($1::text[]) ids(element_id)) keys
		ORDER BY k`, elementIDs); err != nil {
		return err
	}
	// Вставляем каждый вид строк в порядке UUID. Первичные ключи защищают
	// от чужих UUID, в том числе при одновременном создании разных тестов.
	tag, err := tx.Exec(ctx, `INSERT INTO test_sections (id, test_id, code, name, sort_order,
		selection_mode, selection_count, order_mode, passing_percent, time_limit_seconds, data)
		SELECT s.id, $1, s.code, s.name, s.sort_order, s.selection_mode, s.selection_count,
			s.order_mode, s.passing_percent, s.time_limit_seconds, s.data
		FROM jsonb_to_recordset($2::jsonb) AS s(id uuid, code text, name text, sort_order int,
			selection_mode text, selection_count int, order_mode text, passing_percent numeric,
			time_limit_seconds int, data jsonb)
		WHERE NOT EXISTS (SELECT FROM test_questions i WHERE i.id = s.id)
		ORDER BY s.id ON CONFLICT (id) DO NOTHING`, id, sections)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(sections)) {
		return &testConflict{testError: testError{Code: "test_element_conflict", Field: "sections",
			Message: "UUID раздела уже используется в другом тесте"}}
	}
	if len(statuses) == 0 {
		return nil
	}
	tag, err = tx.Exec(ctx, `INSERT INTO test_questions (id, test_id, section_id, question_id,
		sort_order, points, is_required, data)
		SELECT i.id, $1, s.id, i.question_id, i.sort_order, i.points, i.is_required, i.data
		FROM jsonb_to_recordset($2::jsonb) AS s(id uuid, items jsonb)
		CROSS JOIN LATERAL jsonb_to_recordset(s.items) AS i(id uuid, question_id uuid, sort_order int,
			points numeric, is_required boolean, data jsonb)
		WHERE NOT EXISTS (SELECT FROM test_sections other WHERE other.id = i.id)
		ORDER BY i.id ON CONFLICT (id) DO NOTHING`, id, sections)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(statuses)) {
		return &testConflict{testError: testError{Code: "test_element_conflict", Field: "sections",
			Message: "UUID размещения уже используется в другом тесте"}}
	}
	return nil
}
