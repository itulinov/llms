package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// На схеме 013 сохраняем и старые прохождения, и серию из движка этапа 16.
// У первой попытки лучший результат, третья остаётся открытой после ответа.
func prepareAssignmentUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) *answerSession {
	t.Helper()
	sql := prepareAttemptUpgrade(t, ctx, pool)
	if applied, err := migrateAttempts(ctx, pool, string(sql)); err != nil || !applied {
		t.Fatalf("переход на 013 с активной попыткой: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')"); err != nil {
		t.Fatal(err)
	}
	s := singleQuestionAssignment(t)
	s.Test.Data.Attempts.AllowAfterPass = true
	item := &s.Sections[0].Items[0]
	two := 2
	item.MaxAnswerAttempts, item.EffectiveMaxAnswerAttempts = &two, two
	p := startAnswerSession(t, ctx, pool, s)
	p.send(t, 1, answerStep(wrongChoice))
	p.send(t, 2, answerStep(rightChoice))
	p.out = p.finish(t, 3*time.Second, p.request(finishStep("null")))
	p.next(t, fixtureStore(pool, 4*time.Second), answerID2)
	p.send(t, 5, answerStep(wrongChoice))
	p.out = p.finish(t, 6*time.Second, p.request(finishStep("null")))
	p.next(t, fixtureStore(pool, 7*time.Second), answerID3)
	p.send(t, 8, answerStep(wrongChoice))

	var ok bool
	err := pool.QueryRow(ctx, `SELECT a.attempts_started = 3 AND a.active_attempt_id = $2
		AND a.credited_attempt_number = 1 AND a.score IS NULL AND a.revision = $3
		AND a.due_at IS NULL AND a.effective_due_at = a.started_at + interval '168 hours'
		AND (SELECT count(*) = 3 AND count(*) FILTER (WHERE status = 'completed') = 2
			AND count(*) FILTER (WHERE is_credited AND score = max_score) = 1
			FROM v_test_assignment_attempts WHERE assignment_id = a.id)
		AND (SELECT count(*) = 4 AND count(*) FILTER (WHERE e.sequence_number = 2 AND e.is_correct) = 1
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id = b.id
			WHERE b.assignment_id = a.id AND e.event_type = 'submitted')
		AND (SELECT count(*) = 9 AND max(accepted_revision) = a.revision
			FROM test_assignment_commands WHERE assignment_id = a.id)
		FROM v_test_assignments a WHERE a.id = $1`, p.id, p.attemptID, p.out.revision).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("неполная серия попыток, история ответов или журнал команд 013: %v", err)
	}
	return p
}

func testAssignmentUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := prepareAssignmentUpgrade(t, ctx, pool)
	checkAssignmentMigration(t, ctx, pool)
	p.checkState(t)
	t.Run("LegacyRead", func(t *testing.T) {
		cards, total, err := (pgAssignmentStore{pool}).readAssignments(ctx, assignmentListQuery{sourceType: "course", limit: 50})
		if err != nil || total != 8 || len(cards) != 8 {
			t.Fatalf("не найдены назначения из схемы 012: %d, %v", total, err)
		}
		for _, card := range cards {
			if card.AttemptsLimit != 1 || card.AttemptsRemaining != 0 && card.Status != "assigned" ||
				card.CanContinue != (card.Status == "in_progress") || card.CanStart != (card.Status == "assigned") ||
				card.CanStartNextAttempt || card.CreationOperationID != nil || card.AssignedByLogin == nil ||
				*card.AssignedByLogin != "examiner" || card.TestName != "Аттестация" {
				t.Fatalf("изменились данные перенесённого назначения: %+v", card)
			}
		}
	})
	t.Run("LegacySchedule", func(t *testing.T) { testLegacySchedule(t, ctx, pool) })
}

func checkAssignmentMigration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	fixture, err := os.ReadFile("../postgres/tests/testing_upgrade_014.sql")
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../postgres/migrations/014_manage_test_assignments.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Контрольные копии в pg_temp должны пережить откат проверяемой транзакции.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, string(fixture))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	apply := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES ('014_manage_test_assignments');\n"+string(migration))
		return err
	}
	// Имитируем ошибку после записи версии и переноса всех сроков.
	// Ожидаем именно обнаружения расхождения, а не произвольного отказа SQL.
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := apply(tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE test_assignments SET due_at = now() WHERE assignment_key = 'manual_unknown';
			SELECT pg_temp.check_upgrade_014()`)
		return err
	})
	var cause *pgconn.PgError
	if !errors.As(err, &cause) || cause.Code != "P0004" || cause.Message != "Изменились данные test_assignments" {
		t.Fatalf("ожидалась ошибка сверки изменённого назначения: %v", err)
	}

	var restored bool
	err = conn.QueryRow(ctx, `SELECT to_regclass('test_assignment_operations') IS NULL
		AND NOT EXISTS (SELECT FROM pg_attribute
			WHERE attrelid = 'test_assignment_attempts'::regclass AND attname = 'effective_due_at')
		AND (SELECT count(*) = 1 AND min(version) = $1 FROM schema_migrations)`, migration013).Scan(&restored)
	if err != nil || !restored {
		t.Fatalf("после отката изменились схема 013 или журнал миграций: %v", err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_temp.check_upgrade_014()"); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, conn, apply); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_temp.check_migrated_014()"); err != nil {
		t.Fatal(err)
	}
}
