package main

import (
	"context"
	"errors"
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
		changes, err := diffTestStructure(nil, in.Sections)
		if err != nil {
			return err
		}
		if retry {
			if err := lockCreatedTest(ctx, tx, id, 1+len(in.Sections)+len(changes.insertItems)); err != nil {
				return err
			}
			// Уже размещённый вопрос мог стать неактивным после первого POST.
			if _, err := lockTestQuestions(ctx, tx, changes.questionIDs); err != nil {
				return err
			}
		} else {
			if err := changes.lock(ctx, tx); err != nil {
				return err
			}
			if err := changes.apply(ctx, tx, id); err != nil {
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
