package main

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// Публикация может проверить повтор операции под блокировкой теста до
// сравнения редакций. Запись версии выполняется в той же транзакции.
func (s pgTestStore) withLockedTest(ctx context.Context, id string, mode testLockMode, run func(*lockedTest) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if mode == testForUpdate {
			actor := ctx.Value(userKey{}).(user)
			if _, err := tx.Exec(ctx, "SELECT set_config('lms.actor_login', $1, true)", actor.Login); err != nil {
				return err
			}
		}
		current, err := lockTest(ctx, tx, id, mode)
		if err != nil {
			return err
		}
		return run(current)
	})
}

// К моменту выдачи варианта транзакция уже завершена.
func (s pgTestStore) previewSnapshot(ctx context.Context, id string, expected snapshotRevisions) (*testSnapshot, error) {
	var snapshot *testSnapshot
	err := s.withLockedTest(ctx, id, testForShare, func(current *lockedTest) error {
		var err error
		snapshot, err = current.snapshot(ctx, expected, maxPreviewSnapshotBytes)
		return err
	})
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

func (current *lockedTest) snapshot(ctx context.Context, expected snapshotRevisions, maxQuestionBytes int) (*testSnapshot, error) {
	card := &current.card
	if card.Revision != expected.Revision {
		return nil, errTestRevisionConflict
	}
	// Банк при смене статуса уже держит вопрос FOR UPDATE и читает
	// размещения FOR SHARE. Ему не должны мешать блокировки размещений.
	for _, query := range []string{
		"SELECT FROM test_sections WHERE test_id=$1 ORDER BY id FOR SHARE",
		"SELECT FROM test_questions WHERE test_id=$1 ORDER BY id FOR SHARE",
	} {
		if _, err := current.tx.Exec(ctx, query, card.ID); err != nil {
			return nil, err
		}
	}
	questions, err := lockSnapshotQuestions(ctx, current.tx, card.ID, maxQuestionBytes)
	if err != nil {
		return nil, err
	}
	if conflict := checkSnapshotRevisions(expected.QuestionRevisions, questions); conflict != nil {
		return nil, conflict
	}
	// После блокировок конструктор читаем в порядке sort_order, чтобы
	// индексы полей ошибок и порядок элементов снимка совпадали с карточкой.
	if err := readTestDocuments(ctx, current.tx, card, current.raw); err != nil {
		return nil, err
	}
	snapshot, problem := validateSnapshotSource(card, questions)
	if problem != nil {
		return nil, problem
	}
	return snapshot, nil
}

type snapshotSourceQuestion struct {
	ID       string
	Revision int64
	questionInput
}

// Состав берём из заблокированных размещений. UUID из запроса не дают
// доступа к вопросам, которых нет в тесте.
func lockSnapshotQuestions(ctx context.Context, tx pgx.Tx, id string, maxBytes int) ([]snapshotSourceQuestion, error) {
	rows, err := tx.Query(ctx, `SELECT q.id::text, q.revision, q.code, q.title, q.type, q.status,
		q.content, q.default_points::text, q.data
		FROM questions q JOIN test_questions i ON i.question_id = q.id
		WHERE i.test_id=$1 ORDER BY q.id FOR SHARE OF q`, id)
	if err != nil {
		return nil, err
	}
	size := 0
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (snapshotSourceQuestion, error) {
		var q snapshotSourceQuestion
		err := row.Scan(&q.ID, &q.Revision, &q.Code, &q.Title, &q.Type, &q.Status,
			&q.Content, &q.DefaultPoints, &q.Data)
		if err != nil || maxBytes == 0 {
			return q, err
		}
		// Считаем по одной строке без добавленных PostgreSQL пробелов JSONB.
		// Весь снимок с размещениями проверяем отдельно после транзакции.
		raw, err := json.Marshal(q.questionInput)
		if err != nil {
			return q, err
		}
		size += len(raw)
		if size > maxBytes {
			return q, errPreviewSize
		}
		return q, nil
	})
}
