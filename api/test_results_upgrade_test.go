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

// Данные legacy создаёт сама миграция 013 с подтверждением активной
// попытки движком. Третью попытку современной серии закрываем уже на 014.
func prepareResultsUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	series := prepareAssignmentUpgrade(t, ctx, pool)
	checkAssignmentMigration(t, ctx, pool)
	series.checkState(t)
	series.out = series.finish(t, 9*time.Second, series.request(finishStep("null")))
	series.checkState(t)
	checkAttemptRows(t, ctx, pool, `SELECT status='completed' AND attempts_started=3
		AND credited_attempt_number=1 AND is_passed AND score=max_score
		AND (SELECT count(*)=10 AND max(accepted_revision)=a.revision
			FROM test_assignment_commands WHERE assignment_id=a.id)
		FROM v_test_assignments a WHERE id=$1`, series.id)

	// Через Admin и Portal получаем реальные команды, операции и разные
	// выборки из одной публикации. Порядок задаём независимо от генератора.
	_, admin := questionAdmins(t, ctx, pool)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	db := portalPlayDB{ctx, pool, admin}
	s := variantSnapshotV3(t, true)
	s.Sections = s.Sections[:1]
	s.Sections[0].OrderMode = "sequential"
	s.Test.Data.PassingMode, s.Test.Data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
	s.Test.Data.Attempts.Limit = 2
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	p.now = p.now.Add(time.Second)
	p.send(t, answerStep(rightChoice))
	p.send(t, finishStep("null"))
	p.now = p.now.Add(time.Second)
	p.connect(pool, rotateVariant)
	p.send(t, attemptCommand{action: nextAttempt})
	p.now = p.now.Add(time.Second)
	p.send(t, answerStep(wrongChoice))
	done := p.send(t, finishStep("null"))

	repeat := assignmentReassignInput{Revision: done.Revision, assignmentVersion: p.version}
	next := assignmentAccepted(t, assignmentPost(t, admin, "/"+p.id+"/reassign", p.id, repeat)(ctx))
	items := s.Sections[0].Items
	checkAttemptRows(t, ctx, pool, `SELECT r.is_diagnostic AND r.is_passed IS NULL
		AND r.attempts_started=2 AND r.credited_attempt_id=$2 AND r.score>0
		AND (SELECT count(*) FILTER (WHERE p.status='completed' AND p.is_diagnostic
			AND p.is_passed IS NULL AND jsonb_array_length(p.data->'results')=1)=2
			FROM test_assignment_attempts p WHERE p.assignment_id=r.id)
		AND (SELECT array_agg(b.item_id::text ORDER BY p.attempt_number,b.position)=$3::text[]
			AND count(DISTINCT b.data->'option_ids') FILTER (WHERE b.position=1)=2
			FROM test_assignment_answers b JOIN test_assignment_attempts p ON p.id=b.attempt_id
			WHERE b.assignment_id=r.id)
		AND (SELECT count(*)=6 AND max(accepted_revision)=r.revision
			FROM test_assignment_commands WHERE assignment_id=r.id)
		AND EXISTS (SELECT FROM test_assignments a JOIN test_assignment_operations o ON a.creation_operation_id=o.id
			WHERE a.id=$4 AND a.previous_assignment_id=r.id AND o.action='reassign' AND o.id=$5)
		FROM v_test_results r WHERE r.id=$1`, p.id, first.AttemptID,
		[]string{items[0].ID, items[1].ID, items[0].ID, items[2].ID}, next.AssignmentID, next.OperationID)
}

func testResultsUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareResultsUpgrade(t, ctx, pool)
	fixture, err := os.ReadFile("../postgres/tests/testing_upgrade_015.sql")
	if err != nil {
		t.Fatal(err)
	}
	// Контрольные копии должны остаться на этом соединении после ROLLBACK.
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

	// До появления SQL миграции проверяем откат DDL на пробном индексе.
	checkResultsRollback(t, ctx, conn, "CREATE INDEX rollback_015 ON test_assignment_operations(action)")
}

// Сверяем определения объектов независимо от снимка строк. В том числе
// проверяем состояние триггеров, их функции и весь журнал миграций.
func resultsUpgradeSchema(t *testing.T, ctx context.Context, conn *pgxpool.Conn) string {
	t.Helper()
	var schema string
	err := conn.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(m ORDER BY version) FROM schema_migrations m),
		(SELECT jsonb_agg(c ORDER BY table_name, ordinal_position)
			FROM information_schema.columns c WHERE table_schema='public'),
		(SELECT jsonb_agg(v ORDER BY viewname) FROM pg_views v WHERE schemaname='public'),
		(SELECT jsonb_agg(jsonb_build_array(conrelid, conname, pg_get_constraintdef(oid)) ORDER BY oid)
			FROM pg_constraint WHERE connamespace='public'::regnamespace),
		(SELECT jsonb_agg(indexdef ORDER BY indexname) FROM pg_indexes WHERE schemaname='public'),
		(SELECT jsonb_agg(jsonb_build_array(tgenabled, pg_get_triggerdef(t.oid)) ORDER BY t.oid)
			FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid WHERE c.relnamespace='public'::regnamespace),
		(SELECT jsonb_agg(pg_get_functiondef(oid) ORDER BY oid)
			FROM pg_proc WHERE pronamespace='public'::regnamespace)
	)::text`).Scan(&schema)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func checkResultsRollback(t *testing.T, ctx context.Context, conn *pgxpool.Conn, migration string) {
	t.Helper()
	before := resultsUpgradeSchema(t, ctx, conn)
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES ('015_test_result_invalidation');\n"+migration); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT pg_temp.check_upgrade_015()"); err != nil {
			t.Fatalf("данные изменились до искусственной ошибки: %v", err)
		}
		// Изменяем назначение и записываем подтверждение в конце транзакции.
		// Сверка обязана обнаружить лишнюю операцию, даже если DDL прошёл.
		_, err := tx.Exec(ctx, `
			WITH changed AS (
				UPDATE test_assignments SET time_limit_seconds=90 WHERE assignment_key='manual_unknown'
				RETURNING id, revision
			)
			INSERT INTO test_assignment_operations(action, actor_account_id, actor_login, idempotency_key,
				request_hash, assignment_id, accepted_revision, created_count, data)
			SELECT 'update', u.id, u.login, gen_random_uuid(), sha256('rollback_015'), a.id, a.revision, 0,
				'{"schema_version":1,"before":{},"after":{"time_limit_seconds":90}}'
			FROM changed a CROSS JOIN accounts u WHERE u.login='examiner';
			SELECT pg_temp.check_upgrade_015()`)
		return err
	})
	var cause *pgconn.PgError
	if !errors.As(err, &cause) || cause.Code != "P0004" || cause.Message != "Изменились данные test_assignment_operations" {
		t.Fatalf("ожидалась ошибка сверки журнала операций: %v", err)
	}
	if resultsUpgradeSchema(t, ctx, conn) != before {
		t.Fatal("после отката изменились схема 014 или журнал миграций")
	}
	if _, err := conn.Exec(ctx, "SELECT pg_temp.check_upgrade_015()"); err != nil {
		t.Fatal(err)
	}
}
