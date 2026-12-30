package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFirstAttemptWindow(t *testing.T) {
	start := attemptStartTime
	limit, days := 60, 2
	due := start.Add(time.Minute)
	short := due.Add(-time.Microsecond)
	late := start.Add(3 * 24 * time.Hour)
	period := start.Add(2 * 24 * time.Hour)
	for _, tc := range []struct {
		name, policy string
		version      int
		limit        *int
		due, want    *time.Time
		field        string
	}{
		{"NoLimit", "soft", 1, nil, nil, nil, ""},
		{"V1IgnoresPeriod", "hard", 1, nil, &late, &late, ""},
		{"HardWithoutTimer", "hard", 2, nil, &due, &due, ""},
		{"PeriodOnly", "hard", 2, nil, nil, &period, ""},
		{"PeriodEarlier", "soft", 2, &limit, &late, &period, ""},
		{"SoftWithoutTimer", "soft", 2, nil, nil, nil, "time_limit_seconds"},
		{"FullWithoutTimer", "require_full_time", 1, nil, &due, nil, "time_limit_seconds"},
		{"Exact", "require_full_time", 2, &limit, &due, &due, ""},
		{"Short", "require_full_time", 2, &limit, &short, nil, "due_at"},
		{"AtDue", "hard", 2, &limit, &start, nil, "due_at"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := lockedAssignment{now: start, snapshot: &testSnapshot{}, dueAt: tc.due, timeLimitSeconds: tc.limit}
			test := &a.snapshot.Test
			test.Data.SchemaVersion, test.Data.DeadlinePolicy = tc.version, tc.policy
			test.CompletionPeriodDays = &days
			got, err := a.firstDueAt()
			var problem *testError
			if tc.field == "" && err != nil || tc.field != "" && (!errors.As(err, &problem) || problem.Field != tc.field) ||
				!sameAttemptTime(got, tc.want) {
				t.Fatalf("срок %v вместо %v, ошибка %v", got, tc.want, err)
			}
		})
	}
	a := lockedAssignment{snapshot: storedSnapshot(t, 3), now: time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)}
	if _, err := a.firstDueAt(); err == nil {
		t.Fatal("допущено переполнение срока назначения")
	}
}

func (f *storedAssignmentFixture) setWindow(t *testing.T, ctx context.Context, pool *pgxpool.Pool, from, due time.Time, limit *int) {
	t.Helper()
	err := pool.QueryRow(ctx, `UPDATE test_assignments SET available_from=$2, due_at=$3, time_limit_seconds=$4
		WHERE id=$1 RETURNING revision`, f.id, from, due, limit).Scan(&f.revision)
	if err != nil {
		t.Fatal(err)
	}
}

func (f storedAssignmentFixture) checkUnstarted(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var intact bool
	err := pool.QueryRow(ctx, `SELECT status='assigned' AND revision=$2 AND attempts_started=0
		AND started_at IS NULL AND collaborator_fullname IS NULL AND effective_due_at IS NULL
		AND last_activity_at IS NULL AND expires_at IS NULL AND next_timeout_at IS NULL
		AND NOT EXISTS (SELECT FROM test_assignment_attempts WHERE assignment_id=$1)
		AND NOT EXISTS (SELECT FROM test_assignment_answers WHERE assignment_id=$1)
		AND NOT EXISTS (SELECT FROM test_assignment_commands WHERE assignment_id=$1)
		FROM test_assignments WHERE id=$1`, f.id, f.revision).Scan(&intact)
	if err != nil || !intact {
		t.Fatalf("после отказа осталась часть запуска: %v", err)
	}
}

func testFirstStart(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 3)
	s.Test.Data.DeadlinePolicy = "require_full_time"
	f := seedAssignment(t, ctx, pool, s, false)
	start, limit := attemptStartTime, 60
	due := start.Add(time.Minute)
	f.setWindow(t, ctx, pool, start, due, &limit)
	store := fixtureStore(pool, 0)
	if got, err := store.start(ctx, answerID2, f.id, answerID1, f.revision); got != nil || !errors.Is(err, errAssignmentNotFound) {
		t.Fatalf("запуск чужого назначения: %v", err)
	}
	if _, err := store.start(ctx, f.owner, f.id, answerID1, f.revision-1); !errors.Is(err, errAssignmentRevision) {
		t.Fatalf("запуск с устаревшей редакцией: %v", err)
	}
	for _, offset := range []time.Duration{-time.Microsecond, time.Microsecond, time.Minute} {
		earlyOrLate := fixtureStore(pool, offset)
		var problem *testError
		want := "due_at"
		if offset < 0 {
			want = "available_from"
		}
		if out, err := earlyOrLate.start(ctx, f.owner, f.id, answerID1, f.revision); out != nil ||
			!errors.As(err, &problem) || problem.Field != want {
			t.Fatalf("смещение %v: неверный отказ при запуске: %v", offset, err)
		}
	}
	f.checkUnstarted(t, ctx, pool)
	// Ровно available_from и последняя разрешённая микросекунда require_full_time.
	out, err := store.start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.state == nil || out.status != "in_progress" || out.replayed ||
		out.attemptID == "" || out.acceptedAttemptID != out.attemptID || out.acceptedRevision != f.revision+1 ||
		out.revision != out.acceptedRevision || !sameAttemptTime(out.testDeadline, &due) ||
		out.state.QuestionNumber != 1 || out.state.QuestionsCount != 6 || out.state.Answer != nil ||
		out.assignment.AttemptNumber != 1 || out.assignment.AttemptsRemaining != 2 {
		t.Fatalf("первый запуск на границе: %+v, %v", out, err)
	}
	var ok bool
	err = pool.QueryRow(ctx, `SELECT a.attempts_started=1 AND a.effective_due_at=$3 AND a.expires_at=$3
		AND p.expires_at=$3 AND a.started_at=$4 AND p.started_at=$4 AND p.section_started_at=$4
		AND a.next_timeout_at=p.section_deadline AND a.next_timeout_at=$4::timestamptz + interval '30 seconds'
		AND p.current_position=1 AND p.current_section_id=$5 AND p.issued_count=6 AND p.revision=1
		AND (SELECT bool_and((b.position=1)=(b.started_at IS NOT NULL) AND b.revision=1
		    AND b.answer IS NULL AND b.attempts_used=0 AND b.question_deadline IS NULL
		    AND b.max_answer_attempts>0 AND (b.position<>1 OR b.max_score=99999999.9999 AND b.started_at=$4))
		    FROM test_assignment_answers b WHERE b.attempt_id=p.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		WHERE a.id=$1 AND p.id=$2`, f.id, out.attemptID, due, start, s.Sections[0].ID).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("неверный состав или сроки записанной попытки: %v", err)
	}
	if _, err := store.start(ctx, f.owner, f.id, answerID2, out.revision); !errors.Is(err, errAttemptClosed) {
		t.Fatalf("второй запуск по новому ключу: %v", err)
	}
	again, err := fixtureStore(pool, time.Second).start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || !again.replayed || again.acceptedAttemptID != out.attemptID || again.revision != out.revision ||
		again.state.Question.ItemID != out.state.Question.ItemID {
		t.Fatalf("не восстановлено подтверждение запуска: %v", err)
	}
	f.revision = out.revision
	f.checkWrites(t, ctx, pool, 0, 0, 1)
	late := fixtureStore(pool, 30*time.Second)
	replay, err := late.start(ctx, f.owner, f.id, answerID1, out.revision-1)
	if err != nil || !replay.replayed || replay.state == nil || replay.state.SectionNumber != 2 ||
		replay.acceptedRevision != out.revision || replay.revision != out.revision+1 ||
		replay.acceptedAttemptID != out.attemptID || replay.attemptID != out.attemptID {
		t.Fatalf("при повторе запуска не выдан актуальный раздел: %v", err)
	}
	current, err := late.state(ctx, f.owner, f.id)
	if err != nil || current.revision != replay.revision || current.state.Question.ItemID != replay.state.Question.ItemID {
		t.Fatalf("первая выдача при повторе не сохранилась: %v", err)
	}
}

func testStartRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 1)
	f := seedAssignment(t, ctx, pool, s, false)
	start := attemptStartTime
	f.setWindow(t, ctx, pool, start, start.Add(time.Second), nil)
	now := start
	store := pgAttemptStore{pool: pool, now: func() time.Time {
		at := now
		now = now.Add(time.Second)
		return at
	}}
	var problem *testError
	if out, err := store.start(ctx, f.owner, f.id, answerID1, f.revision); out != nil ||
		!errors.As(err, &problem) || problem.Field != "due_at" {
		t.Fatalf("не перепроверен срок после подготовки: %v", err)
	}
	f.checkUnstarted(t, ctx, pool)
	if _, err := pool.Exec(ctx, `CREATE TRIGGER fail_issuance BEFORE INSERT ON test_assignment_answers
		FOR EACH ROW WHEN (NEW.position=4) EXECUTE FUNCTION testing_reject_change()`); err != nil {
		t.Fatal(err)
	}
	store = fixtureStore(pool, 0)
	out, err := store.start(ctx, f.owner, f.id, answerID1, f.revision)
	if _, dropErr := pool.Exec(ctx, "DROP TRIGGER fail_issuance ON test_assignment_answers"); dropErr != nil {
		t.Fatal(dropErr)
	}
	var dbErr *pgconn.PgError
	if out != nil || !errors.As(err, &dbErr) || dbErr.Code != "23514" {
		t.Fatalf("ожидалась ошибка записи четвёртого вопроса: %v", err)
	}
	f.checkUnstarted(t, ctx, pool)
	out, err = store.start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.replayed || !out.testDeadline.Equal(start.Add(90*time.Second)) {
		t.Fatalf("после отката повтор с тем же ключом не принят: %v", err)
	}
	resumed, err := fixtureStore(pool, 2*time.Second).state(ctx, f.owner, f.id)
	if err != nil || resumed.state == nil || resumed.revision != out.revision {
		t.Fatalf("soft прервал уже начатую попытку: %v", err)
	}
}
