package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Прогоняем через движок именно те строки, которые создаёт переход с 012.
func testAttemptUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	files, err := filepath.Glob("../postgres/migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	const upgrade = "../postgres/migrations/013_create_test_attempts.sql"
	if len(files) < 13 || files[12] != upgrade {
		t.Fatal("не найдена последовательность миграций 001–013")
	}
	files = append(files[:12], "../postgres/tests/testing_upgrade_013.sql")
	for _, path := range files {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, string(sql))
			return err
		}); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}

	sql, err := os.ReadFile(upgrade)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE TABLE public.schema_migrations(version text PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	// Оба варианта выданы, но полному баллу соответствует только второй.
	var active string
	err = pool.QueryRow(ctx, `UPDATE test_assignment_answers b SET
		answer=jsonb_set(answer,'{option_id}',b.data#>'{option_ids,0}')
		FROM test_assignments a WHERE a.id=b.assignment_id AND a.status='in_progress'
		AND b.position=1 RETURNING a.id::text`).Scan(&active)
	if err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("противоречие ответа и оценки осталось без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations)
		AND is_correct AND score=max_score AND answer->>'option_id'=data#>>'{option_ids,0}'
		FROM test_assignment_answers WHERE assignment_id=$1 AND position=1`, active)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET
		answer=jsonb_set(answer,'{option_id}',to_jsonb(upper(data#>>'{option_ids,1}')))
		WHERE assignment_id=$1 AND position=1`, active); err != nil {
		t.Fatal(err)
	}
	for _, first := range []bool{true, false} {
		if applied, err := migrateAttempts(ctx, pool, string(sql)); err != nil || applied != first {
			t.Fatalf("применение 013 (первое = %t): %v", first, err)
		}
	}

	var f storedAssignmentFixture
	var now, deadline time.Time
	var option string
	err = pool.QueryRow(ctx, `SELECT a.id::text, a.collaborator_id::text, a.revision, p.id::text,
		a.last_activity_at, a.next_timeout_at, b.data #>> '{option_ids,0}'
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.position=2
		WHERE a.assignment_key='active'`).Scan(&f.id, &f.owner, &f.revision, &f.attemptID, &now, &deadline, &option)
	if err != nil {
		t.Fatal(err)
	}
	store := pgAttemptStore{pool: pool, now: func() time.Time { return now }}
	out, err := store.state(ctx, f.owner, f.id)
	if err != nil || out.state == nil || out.attemptID != f.attemptID || out.revision != f.revision ||
		out.state.Position != 2 || out.state.AnsweredCount != 1 || len(out.state.Question.Options) != 2 ||
		out.state.Question.Options[0].ID != option || !sameAttemptTime(out.sectionDeadline, &deadline) {
		t.Fatalf("не удалось продолжить перенесённую попытку: %+v, %v", out, err)
	}
	p := answerSession{ctx, pool, f, out}
	now = now.Add(time.Second)
	done, err := store.transact(ctx, f.owner, p.request(finishStep("null")))
	if err != nil || done.status != "completed" || done.acceptedAttemptID != f.attemptID ||
		done.result == nil || !done.assignment.IsFinal {
		t.Fatalf("не удалось завершить перенесённую попытку: %+v, %v", done, err)
	}
	again, err := store.state(ctx, f.owner, f.id)
	if err != nil || !reflect.DeepEqual(again.result, done.result) {
		t.Fatalf("потерян результат после завершения: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT attempts_started=1 AND credited_attempt_id=$2 AND score=1.25
		AND (SELECT count(*) FROM test_answer_attempts e JOIN test_assignment_answers b
		ON b.id=e.assignment_answer_id WHERE b.attempt_id=$2 AND e.event_type='legacy')=1
		FROM test_assignments WHERE id=$1`, f.id, f.attemptID)
}
