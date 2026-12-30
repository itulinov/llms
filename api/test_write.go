package main

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (s pgTestStore) write(ctx context.Context, save func(pgx.Tx) (*testCard, error)) (*testCard, error) {
	actor := ctx.Value(userKey{}).(user)
	var card *testCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('lms.actor_login', $1, true)", actor.Login); err != nil {
			return err
		}
		var err error
		card, err = save(tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return card, nil
}

func (s pgTestStore) create(ctx context.Context, in testInput, key string) (*testCard, error) {
	actor := ctx.Value(userKey{}).(user)
	createID := creationID("tests", actor.ID, key)
	return s.write(ctx, func(tx pgx.Tx) (*testCard, error) {
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO tests (id, code, name, status, access_mode, passing_percent, passing_points,
			time_limit_seconds, completion_period_days, result_validity_days, data)
			VALUES (coalesce($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6::text::numeric, $7::text::numeric, $8, $9, $10, $11)
			ON CONFLICT (id) DO NOTHING RETURNING id::text`,
			createID, in.Code, in.Name, in.Status, in.AccessMode, in.PassingPercent, in.PassingPoints,
			in.TimeLimitSeconds, in.CompletionPeriodDays, in.ResultValidityDays, in.Data).Scan(&id)
		retry := errors.Is(err, pgx.ErrNoRows)
		if retry {
			id = createID.String()
		} else if err != nil {
			return nil, err
		}
		if len(in.Sections) == 0 {
			data := testSectionData{SchemaVersion: in.Data.SchemaVersion}
			if data.SchemaVersion == 2 {
				data.PassingMode = "none"
			}
			in.Sections = []testSection{{
				ID:   creationID("test_sections", id, "main").String(),
				Name: "Основной", SortOrder: 1, SelectionMode: "all", OrderMode: "sequential",
				Data: data, Items: []testItem{},
			}}
		}
		changes, err := diffTestStructure(nil, in.Sections)
		if err != nil {
			return nil, err
		}
		if retry {
			if err := lockCreatedTest(ctx, tx, id, 1+len(in.Sections)+len(changes.insertItems)); err != nil {
				return nil, err
			}
			// Уже размещённый вопрос мог стать неактивным после первого POST.
			if _, err := lockTestQuestions(ctx, tx, changes.questionIDs); err != nil {
				return nil, err
			}
		} else {
			if err := changes.lock(ctx, tx); err != nil {
				return nil, err
			}
			if err := changes.apply(ctx, tx, id); err != nil {
				return nil, err
			}
		}
		card, err := readTestCard(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if retry {
			return card, compareTestCreation(ctx, tx, card, in)
		}
		return card, nil
	})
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
	if !sameTestFields(card.testInput, in) {
		return testCreationConflict(card.ID)
	}
	// JSONB точно сравнивает пороги разделов, баллы, лимиты размещений
	// и вложенные дополнительные параметры, независимо от записи чисел.
	var same bool
	err := tx.QueryRow(ctx, "SELECT $1::jsonb = $2::jsonb",
		testCreationFields(card.testInput).Sections, testCreationFields(in).Sections).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return testCreationConflict(card.ID)
	}
	return nil
}

// До блокировки вопросов нельзя менять размещения. При смене статуса
// банк сначала блокирует вопрос, затем читает его размещения FOR SHARE.
func lockTestQuestions(ctx context.Context, tx pgx.Tx, ids []string) (map[string]testQuestionOption, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT id::text, code, title, type, status, revision, default_points::text FROM questions
		WHERE id = ANY($1::text[]::uuid[]) ORDER BY questions.id FOR SHARE`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	questions := make(map[string]testQuestionOption, len(ids))
	for rows.Next() {
		var q testQuestionOption
		if err := rows.Scan(&q.ID, &q.Code, &q.Title, &q.Type, &q.Status, &q.Revision, &q.DefaultPoints); err != nil {
			return nil, err
		}
		questions[q.ID] = q
	}
	return questions, rows.Err()
}

var errTestRevisionConflict = &testConflict{testError: testError{
	Code: "test_revision_conflict", Field: "revision", Message: "Тест уже изменён. Загрузите актуальную редакцию",
}}

func (s pgTestStore) update(ctx context.Context, id string, request testUpdateInput) (*testCard, error) {
	return s.write(ctx, func(tx pgx.Tx) (*testCard, error) {
		// Проверяем и те документы, которые запрос собирается удалить.
		saved, err := lockTestForUpdate(ctx, tx, id, request.revision)
		if err != nil {
			return nil, err
		}
		in, problem := validateTestInput(request.fields, false)
		if problem != nil {
			return nil, problem
		}
		if in.Data.SchemaVersion < saved.Data.SchemaVersion {
			return nil, invalidTestField("data.schema_version", "Нельзя понизить версию сохранённого документа теста")
		}
		changes, err := diffTestStructure(saved.Sections, in.Sections)
		if err != nil {
			return nil, err
		}
		if err := changes.lock(ctx, tx); err != nil {
			return nil, err
		}
		// Каждая запись дочерней строки увеличивает revision родителя.
		// Поэтому основные поля записываем первыми и только при изменениях.
		if !sameTestFields(*saved, *in) {
			tag, err := tx.Exec(ctx, `UPDATE tests SET code=$3, name=$4, status=$5, access_mode=$6,
				passing_percent=$7::text::numeric, passing_points=$8::text::numeric, time_limit_seconds=$9,
				completion_period_days=$10, result_validity_days=$11, data=$12 WHERE id=$1 AND revision=$2`,
				id, request.revision, in.Code, in.Name, in.Status, in.AccessMode, in.PassingPercent, in.PassingPoints,
				in.TimeLimitSeconds, in.CompletionPeriodDays, in.ResultValidityDays, in.Data)
			if err != nil {
				return nil, err
			}
			if tag.RowsAffected() != 1 {
				return nil, errTestRevisionConflict
			}
		}
		if err := changes.apply(ctx, tx, id); err != nil {
			return nil, err
		}
		// Даже без правок теста у вопросов могли измениться редакции и баллы.
		return readTestCard(ctx, tx, id)
	})
}

func sameTestFields(a, b testInput) bool {
	if !sameTestNumber(a.PassingPercent, b.PassingPercent) || !sameTestNumber(a.PassingPoints, b.PassingPoints) {
		return false
	}
	if !slices.EqualFunc(a.Data.GradingScale.Boundaries, b.Data.GradingScale.Boundaries, func(x, y testGradeBoundary) bool {
		return x.Grade == y.Grade && sameTestNumber(&x.Percent, &y.Percent)
	}) {
		return false
	}
	a.Sections, b.Sections = nil, nil
	a.PassingPercent, b.PassingPercent = nil, nil
	a.PassingPoints, b.PassingPoints = nil, nil
	a.Data.GradingScale.Boundaries, b.Data.GradingScale.Boundaries = nil, nil
	return reflect.DeepEqual(a, b)
}
