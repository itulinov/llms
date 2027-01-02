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

// Общая исходная БД для проверок переходов с 012 и с 013. Активную
// попытку можно перенести только через migrateAttempts с проверкой движком.
func prepareAttemptUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []byte {
	t.Helper()
	return prepareAttemptUpgradeFixture(t, ctx, pool, "no_skip")
}

func prepareAttemptUpgradeFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool, mode string) []byte {
	t.Helper()
	files, err := filepath.Glob("../postgres/migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	const upgrade = "../postgres/migrations/013_create_test_attempts.sql"
	if len(files) < 13 || files[12] != upgrade {
		t.Fatal("не найдена последовательность миграций 001–013")
	}
	const fixture = "../postgres/tests/testing_upgrade_013.sql"
	files = append(files[:12], fixture)
	for _, path := range files {
		sql, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if path == fixture {
				if _, err := tx.Exec(ctx, "SELECT set_config('lms.fixture_013', $1, true)", mode); err != nil {
					return err
				}
			}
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
	return sql
}

// Прогоняем через движок именно те строки, которые создаёт переход с 012.
func testAttemptUpgrade(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	sql := prepareAttemptUpgrade(t, ctx, pool)
	// Оба варианта выданы, но полному баллу соответствует только второй.
	var active string
	err := pool.QueryRow(ctx, `UPDATE test_assignment_answers b SET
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
	// Текущая позиция 2, а раздел запрещает пропуск и возврат к вопросу 1.
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET
		answer=NULL, answered_at=NULL, is_correct=NULL, score=0
		WHERE assignment_id=$1 AND position=1`, active); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("запрещённый пропуск остался без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations)
		AND answer IS NULL AND answered_at IS NULL AND is_correct IS NULL AND score=0
		FROM test_assignment_answers WHERE assignment_id=$1 AND position=1`, active)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET
		answer=jsonb_build_object('schema_version',1,'option_id',upper(data#>>'{option_ids,1}')),
		answered_at=started_at+interval '15 seconds', is_correct=true, score=max_score
		WHERE assignment_id=$1 AND position=1`, active); err != nil {
		t.Fatal(err)
	}
	// Второй вопрос открыт через 10 секунд. После этого ответ на первый невозможен.
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("ответ после запрещённого возврата остался без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations)
		AND answered_at=started_at+interval '15 seconds'
		FROM test_assignment_answers WHERE assignment_id=$1 AND position=1`, active)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET answered_at=started_at+interval '10 seconds'
		WHERE assignment_id=$1 AND position=1`, active); err != nil {
		t.Fatal(err)
	}
	// Время внутри границ раздела, но PostgreSQL ещё не достиг этого момента.
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET
		last_activity_at=next_timeout_at-interval '1 microsecond' WHERE id=$1`, active); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("будущая активность осталась без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations)
		AND last_activity_at=next_timeout_at-interval '1 microsecond'
		FROM test_assignments WHERE id=$1`, active)
	// Второй вопрос уже открыт, а возврат к первому в этом разделе запрещён.
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET last_activity_at=started_at+interval '20 seconds',
		data=jsonb_set(data,'{current_position}','1') WHERE id=$1`, active); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("запрещённый возврат остался без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations) AND data->>'current_position'='1'
		AND EXISTS (SELECT FROM test_assignment_answers WHERE assignment_id=$1 AND position=2 AND started_at IS NOT NULL)
		FROM test_assignments WHERE id=$1`, active)
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET data=jsonb_set(data,'{current_position}','2')
		WHERE id=$1`, active); err != nil {
		t.Fatal(err)
	}
	// При лимите 1 записать ответ на текущий вопрос можно только покинув его.
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET
		answer=jsonb_build_object('schema_version',1,'option_id',data#>>'{option_ids,0}'),
		answered_at=started_at+interval '5 seconds', is_correct=false, score=0
		WHERE assignment_id=$1 AND position=2`, active); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("повторный показ вопроса с однократным ответом остался без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations)
		AND answer->>'option_id'=data#>>'{option_ids,0}' AND NOT is_correct AND score=0
		FROM test_assignment_answers WHERE assignment_id=$1 AND position=2`, active)
	if _, err := pool.Exec(ctx, `UPDATE test_assignment_answers SET
		answer=NULL, answered_at=NULL, is_correct=NULL, score=NULL
		WHERE assignment_id=$1 AND position=2`, active); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET available_from=started_at+interval '30 minutes'
		WHERE id=$1`, active); err != nil {
		t.Fatal(err)
	}
	if applied, err := migrateAttempts(ctx, pool, string(sql)); applied || err == nil || err.Error() != invalidActive013+active {
		t.Fatalf("запуск до открытия назначения остался без диагностики UUID: %v", err)
	}
	checkTimeoutRows(t, ctx, pool, `SELECT to_regclass('test_assignment_attempts') IS NULL
		AND NOT EXISTS (SELECT FROM public.schema_migrations) AND available_from=started_at+interval '30 minutes'
		FROM test_assignments WHERE id=$1`, active)
	// В момент открытия назначения запуск уже разрешён.
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET available_from=started_at WHERE id=$1`, active); err != nil {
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
	// Проверка migrate-013 и чтение активного прохождения выше выполнены
	// без колонки срока. Продолжаем ту же попытку после её переноса в 014.
	migration, err := os.ReadFile("../postgres/migrations/014_manage_test_assignments.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, string(migration))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	upgraded, err := store.state(ctx, f.owner, f.id)
	if err != nil || !reflect.DeepEqual(upgraded, out) {
		t.Fatalf("после 014 изменилось активное прохождение 012: %v", err)
	}
	p := answerSession{ctx, pool, f, out}
	now = now.Add(time.Second)
	p.out, err = store.transact(ctx, f.owner, p.request(moveStep(3, `{"option_id":"`+option+`"}`)))
	if err != nil || p.out.state == nil || p.out.state.Position != 3 {
		t.Fatalf("не удалось перейти к последнему вопросу: %v", err)
	}
	now = now.Add(time.Second)
	wrong := p.out.state.Question.Options[1].ID
	done, err := store.transact(ctx, f.owner, p.request(finishStep(`{"option_id":"`+wrong+`"}`)))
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
