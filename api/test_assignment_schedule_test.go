package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type scheduleClient struct {
	questionAdmin
	ctx context.Context
}

func (c scheduleClient) send(t *testing.T, id, key string, in assignmentInput) *httptest.ResponseRecorder {
	t.Helper()
	method, path := "PUT", testAssignmentsPath+"/"+id
	if _, extend := in.(*assignmentExtendInput); extend {
		method, path = "POST", path+"/extend"
	}
	return c.requestWithKey(c.ctx, method, path, builderJSON(t, in), creationID("schedule", id, key).String())
}

func checkAssignmentChange(t *testing.T, w *httptest.ResponseRecorder, id string, revision int64) assignmentConfirmation {
	t.Helper()
	got := questionResult[assignmentConfirmation](t, w, 200)
	checkBuilderJSON(t, got, w.Body.String())
	if got.AssignmentID != id || got.Revision != revision || !questionUUID.MatchString(got.OperationID) {
		t.Fatalf("неверное подтверждение изменения назначения: %s", w.Body)
	}
	return got
}

func testPostgresAssignmentSchedule(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')"); err != nil {
		t.Fatal(err)
	}
	admin, _ := questionAdmins(t, ctx, pool)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	client := scheduleClient{admin, ctx}
	var now time.Time
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	now = now.UTC()
	t.Run("Update", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.DeadlinePolicy = "require_full_time"
		f := seedAssignment(t, ctx, pool, s, false)
		from, limit := now.Add(time.Hour), 60
		due := from.Add(time.Minute)
		in := &assignmentUpdateInput{Revision: f.revision, assignmentPeriod: assignmentPeriod{
			AvailableFrom: &from, DueAt: &due, TimeLimitSeconds: &limit,
		}}
		checkQuestionHTTPError(t, client.send(t, answerID1, "put", in), 404, "test_assignment_not_found", "id")
		put := func() *httptest.ResponseRecorder { return client.send(t, f.id, "put", in) }
		due = due.Add(-time.Microsecond)
		checkQuestionHTTPError(t, put(), 400, "test_assignment_invalid_period", "due_at")
		f.checkUnstarted(t, ctx, pool)
		due = from.Add(time.Minute)
		saved := checkAssignmentChange(t, put(), f.id, f.revision+1)
		f.revision = saved.Revision
		f.checkUnstarted(t, ctx, pool)
		checkAttemptRows(t, ctx, pool, `SELECT a.available_from=$2 AND a.due_at=$3 AND a.time_limit_seconds=60
			AND o.action='update' AND o.actor_login=$4 AND o.accepted_revision=a.revision
			AND o.data->'before'=$5::jsonb AND o.data->'after'=$6::jsonb
			FROM test_assignments a JOIN test_assignment_operations o ON o.assignment_id=a.id
			WHERE a.id=$1 AND o.id=$7`, f.id, from, due, admin.login, assignmentPeriod{}, in.assignmentPeriod, saved.OperationID)

		clear := &assignmentUpdateInput{Revision: in.Revision}
		assignmentConflict(t, client.send(t, f.id, "clear", clear), "revision_conflict", "")
		assignmentConflict(t, client.send(t, f.id, "put", clear), "request_conflict", "")
		assignmentConflict(t, client.send(t, f.id, "extend", &assignmentExtendInput{saved.Revision, due.Add(time.Hour)}),
			"extension_unavailable", "")
		clear.Revision = saved.Revision
		cleared := checkAssignmentChange(t, client.send(t, f.id, "clear", clear), f.id, saved.Revision+1)
		if got := checkAssignmentChange(t, put(), f.id, saved.Revision); got != saved {
			t.Fatal("повтор PUT после смены редакции изменил подтверждение")
		}
		checkAttemptRows(t, ctx, pool, `SELECT available_from IS NULL AND due_at IS NULL AND time_limit_seconds IS NULL
			AND revision=$2 AND (SELECT count(*)=2 FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignments WHERE id=$1`, f.id, cleared.Revision)
	})
	start := now.Add(-10 * time.Minute)
	t.Run("Repeat", func(t *testing.T) { client.repeat(t, pool, start) })
	t.Run("SecondAttempt", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		days := 1
		s.Test.CompletionPeriodDays, s.Test.Data.DeadlinePolicy = &days, "hard"
		s.Sections[0].TimeLimitSeconds = nil
		oldDue := start.Add(15 * time.Minute)
		p := client.start(t, pool, s, start, oldDue, 1200)
		p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
		second := start.Add(3 * time.Minute)
		p.next(t, fixtureStore(pool, second.Sub(attemptStartTime)), answerID2)
		in := &assignmentExtendInput{p.out.revision, start.Add(48 * time.Hour)}
		checkAssignmentChange(t, client.send(t, p.id, "second", in), p.id, in.Revision+1)
		// Период публикации идёт от первого запуска, таймер попытки — от второго.
		checkAttemptRows(t, ctx, pool, `SELECT a.effective_due_at=$2 AND q.effective_due_at=$2
			AND a.expires_at=$3 AND q.expires_at=$3 AND a.next_timeout_at=$3
			AND p.effective_due_at=$4 AND p.expires_at=$4 AND p.revision=2
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.attempt_number=1
			JOIN test_assignment_attempts q ON q.assignment_id=a.id AND q.attempt_number=2 WHERE a.id=$1`,
			p.id, start.Add(24*time.Hour), second.Add(20*time.Minute), oldDue)
	})
	t.Run("Timers", func(t *testing.T) { client.timers(t, pool, start) })
	t.Run("Advance", func(t *testing.T) { client.advance(t, pool, start) })
	t.Run("Rollback", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "hard", nil
		oldDue := start.Add(15 * time.Minute)
		p := client.start(t, pool, s, start, oldDue, 1200)
		in := &assignmentExtendInput{p.out.revision, start.Add(time.Hour)}
		// Триггер пропускает запись попытки после обновления назначения.
		if _, err := pool.Exec(ctx, `CREATE FUNCTION skip_deadline() RETURNS trigger LANGUAGE plpgsql
			AS $$ BEGIN RETURN NULL; END $$;
			CREATE TRIGGER skip_deadline BEFORE UPDATE OF effective_due_at ON test_assignment_attempts
			FOR EACH ROW EXECUTE FUNCTION skip_deadline()`); err != nil {
			t.Fatal(err)
		}
		w := client.send(t, p.id, "retry", in)
		if _, err := pool.Exec(ctx, "DROP TRIGGER skip_deadline ON test_assignment_attempts; DROP FUNCTION skip_deadline()"); err != nil {
			t.Fatal(err)
		}
		if w.Code != 500 {
			t.Fatalf("подтверждено неполное продление: %d %s", w.Code, w.Body)
		}
		checkAttemptRows(t, ctx, pool, `SELECT a.revision=$2 AND p.revision=1 AND a.due_at=$3
			AND a.effective_due_at=$3 AND a.expires_at=$3 AND a.next_timeout_at=$3 AND p.effective_due_at=$3
			AND p.expires_at=$3 AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
			p.id, in.Revision, oldDue)
		checkAssignmentChange(t, client.send(t, p.id, "retry", in), p.id, in.Revision+1)
	})
	for _, policy := range []string{"hard", "soft", "require_full_time"} {
		t.Run(policy, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.DeadlinePolicy = policy
			days := 1
			s.Test.CompletionPeriodDays = &days
			s.Sections[0].TimeLimitSeconds = nil
			due := start.Add(15 * time.Minute)
			if policy == "require_full_time" {
				due = start.Add(20 * time.Minute)
			}
			p := client.start(t, pool, s, start, due, 1200)
			revision := p.out.revision
			assignmentConflict(t, client.send(t, p.id, "put", &assignmentUpdateInput{Revision: revision}), "update_unavailable", "")
			in := &assignmentExtendInput{Revision: revision - 1, DueAt: due.Add(time.Minute)}
			extend := func() *httptest.ResponseRecorder { return client.send(t, p.id, "extend", in) }
			assignmentConflict(t, extend(), "revision_conflict", "")
			in.Revision, in.DueAt = revision, due
			assignmentConflict(t, extend(), "extension_unavailable", "")
			in.DueAt = start.Add(48 * time.Hour)
			saved := checkAssignmentChange(t, extend(), p.id, revision+1)
			capAt, expires := start.Add(24*time.Hour), start.Add(20*time.Minute)
			checkAttemptRows(t, ctx, pool, `SELECT a.due_at=$2 AND a.effective_due_at=$3 AND p.effective_due_at=$3
				AND a.expires_at=$4 AND p.expires_at=$4 AND a.next_timeout_at=$4 AND a.time_limit_seconds=1200
				AND a.started_at=$5 AND p.started_at=$5 AND a.last_activity_at=$5 AND p.last_activity_at=$5
				AND p.revision=2 AND a.attempts_started=1 AND p.current_position=1
				AND o.action='extend' AND (o.data#>>'{before,due_at}')::timestamptz=$6
				AND (o.data#>>'{after,due_at}')::timestamptz=$2 AND o.data#>>'{after,time_limit_seconds}'='1200'
				AND ((o.data->'before')-'due_at')=((o.data->'after')-'due_at')
				FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
				JOIN test_assignment_operations o ON o.assignment_id=a.id WHERE a.id=$1 AND o.id=$7`,
				p.id, in.DueAt, capAt, expires, start, due, saved.OperationID)
			again := &assignmentExtendInput{saved.Revision, in.DueAt.Add(time.Hour)}
			assignmentConflict(t, client.send(t, p.id, "later", again), "extension_unavailable", "")
			if got := checkAssignmentChange(t, extend(), p.id, saved.Revision); got != saved {
				t.Fatal("повтор продления изменил подтверждение")
			}
			state, err := (pgAttemptStore{pool: pool}).state(ctx, p.owner, p.id)
			if err != nil || state.revision != saved.Revision || !sameAttemptTime(state.testDeadline, &expires) {
				t.Fatalf("после продления попытка не восстановлена: %+v, %v", state, err)
			}
		})
	}
}

func (c scheduleClient) start(t *testing.T, pool *pgxpool.Pool, s *testSnapshot, start, due time.Time, limit int) *answerSession {
	t.Helper()
	f := seedAssignment(t, c.ctx, pool, s, false)
	f.setWindow(t, c.ctx, pool, start, due, &limit)
	store := pgAttemptStore{pool: pool, now: func() time.Time { return start }, shuffle: keepVariantOrder}
	out, err := store.start(c.ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.state == nil {
		t.Fatalf("ошибка запуска: %v", err)
	}
	f.attemptID = out.attemptID
	return &answerSession{c.ctx, pool, f, out}
}

// При require_full_time запуск ровно за один лимит до срока ещё разрешён.
// Продление во время ожидания не сдвигает начало окна и зачёт первой попытки.
func (c scheduleClient) repeat(t *testing.T, pool *pgxpool.Pool, start time.Time) {
	s := singleQuestionAssignment(t)
	s.Test.Data.DeadlinePolicy = "require_full_time"
	s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.IntervalSeconds = 2, 900
	s.Test.Data.Attempts.AllowAfterPass = true
	s.Sections[0].TimeLimitSeconds = nil
	oldDue := start.Add(36 * time.Minute)
	p := c.start(t, pool, s, start, oldDue, 1200)
	first := p.attemptID
	finished := start.Add(time.Second)
	p.out = p.finish(t, finished.Sub(attemptStartTime), p.request(finishStep(rightChoice)))
	next, due := finished.Add(15*time.Minute), start.Add(time.Hour)
	lastStart := due.Add(-20 * time.Minute)
	before := lastStart.Add(time.Microsecond)
	in := &assignmentExtendInput{p.out.revision, due}
	w := c.send(t, p.id, "wait", in)
	saved := checkAssignmentChange(t, w, p.id, in.Revision+1)
	checkAttemptRows(t, c.ctx, pool, `SELECT a.next_attempt_at=$2 AND a.next_timeout_at=$3
		AND a.expires_at IS NULL AND a.effective_due_at=$4 AND a.credited_attempt_id=p.id
		AND p.effective_due_at=$5 AND p.expires_at=$6 AND p.revision=2 AND p.score=p.max_score
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, next, before, due, oldDue, start.Add(20*time.Minute))
	var err error
	p.out, err = (pgAttemptStore{pool: pool}).state(c.ctx, p.owner, p.id)
	if err != nil || p.out.revision != saved.Revision || !sameAttemptTime(p.out.assignment.NextAttemptAt, &next) || p.out.assignment.CanStartNext {
		t.Fatalf("изменился интервал повтора: %+v, %v", p.out, err)
	}
	p.out, err = fixtureStore(pool, next.Sub(attemptStartTime)).state(c.ctx, p.owner, p.id)
	if err != nil || p.out.revision != saved.Revision || !p.out.assignment.CanStartNext || !sameAttemptTime(p.out.assignment.StartBefore, &before) {
		t.Fatalf("не продлено окно запуска: %+v, %v", p.out, err)
	}
	p.next(t, fixtureStore(pool, lastStart.Sub(attemptStartTime)), answerID2)
	p.out = p.finish(t, lastStart.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
	p.checkState(t)
	if p.out.status != "completed" || p.out.creditedResult.AttemptNumber != 1 || p.out.creditedResult.ScorePercent != "100.00" {
		t.Fatal("не восстановлен зачёт первой попытки")
	}
	checkAttemptRows(t, c.ctx, pool, `SELECT a.credited_attempt_id=$2 AND p.effective_due_at=$3
		AND q.effective_due_at=$4 AND q.expires_at=$4 AND p.revision=2
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.id=$2
		JOIN test_assignment_attempts q ON q.assignment_id=a.id AND q.attempt_number=2 WHERE a.id=$1`,
		p.id, first, oldDue, due)
	if got := checkAssignmentChange(t, c.send(t, p.id, "wait", in), p.id, saved.Revision); got != saved {
		t.Fatal("потеряно подтверждение продления после завершения")
	}
}

func (c scheduleClient) timers(t *testing.T, pool *pgxpool.Pool, start time.Time) {
	s := storedSnapshot(t, 2)
	s.Test.Data.DeadlinePolicy = "hard"
	question, section := 720, 900
	s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &question
	s.Sections[0].TimeLimitSeconds = &section
	oldDue := start.Add(11 * time.Minute)
	p := c.start(t, pool, s, start, oldDue, 1200)
	in := &assignmentExtendInput{p.out.revision, start.Add(time.Hour)}
	checkAssignmentChange(t, c.send(t, p.id, "timers", in), p.id, in.Revision+1)
	deadline := start.Add(12 * time.Minute)
	sectionEnd := start.Add(15 * time.Minute)
	checkAttemptRows(t, c.ctx, pool, `SELECT a.next_timeout_at=$2 AND p.section_deadline=$3
		AND b.question_deadline=$2 AND b.revision=1 AND p.section_started_at=$4 AND b.started_at=$4
		AND a.expires_at=$5 AND p.expires_at=$5
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.position=1 WHERE a.id=$1`,
		p.id, deadline, sectionEnd, start, start.Add(20*time.Minute))
	runTimeoutBatch(t, c.ctx, pool, oldDue.Sub(attemptStartTime))
	checkTimeoutRows(t, c.ctx, pool, "SELECT revision=$2 AND next_timeout_at=$3 FROM test_assignments WHERE id=$1",
		p.id, in.Revision+1, deadline)
	runTimeoutBatch(t, c.ctx, pool, deadline.Sub(attemptStartTime))
	checkTimeoutRows(t, c.ctx, pool, `SELECT a.revision=$2 AND a.next_timeout_at=$3 AND b.time_expired AND b.answer_locked
		FROM test_assignments a JOIN test_assignment_answers b ON b.assignment_id=a.id AND b.position=1 WHERE a.id=$1`,
		p.id, in.Revision+2, sectionEnd)
}

func (c scheduleClient) advance(t *testing.T, pool *pgxpool.Pool, start time.Time) {
	t.Run("Assigned", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.SchemaVersion = 99
		f := seedAssignment(t, c.ctx, pool, s, false)
		in := &assignmentUpdateInput{Revision: f.revision}
		assignmentConflict(t, c.send(t, f.id, "expired", in), "test_unavailable", "")
		f.setWindow(t, c.ctx, pool, start, start.Add(time.Minute), nil)
		// Даже с устаревшей редакцией и неподдерживаемым снимком срок
		// должен быть обработан раньше проверки правки.
		assignmentConflict(t, c.send(t, f.id, "expired", in), "revision_conflict", "")
		in.Revision = f.revision + 1
		assignmentConflict(t, c.send(t, f.id, "expired", in), "update_unavailable", "")
		checkAttemptRows(t, c.ctx, pool, `SELECT status='expired' AND revision=$2 AND finished_at=due_at
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignments WHERE id=$1`, f.id, in.Revision)
	})
	for _, policy := range []string{"hard", "soft", "require_full_time"} {
		t.Run(policy, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = policy, nil
			end := start.Add(5 * time.Minute)
			due := end
			if policy == "require_full_time" {
				due = end.Add(20 * time.Minute)
				end = end.Add(time.Microsecond)
			}
			p := c.start(t, pool, s, start, due, 1200)
			if policy == "require_full_time" {
				p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
			}
			in := &assignmentExtendInput{p.out.revision, start.Add(time.Hour)}
			if policy == "soft" {
				// Попытка ещё идёт, но срок самого назначения уже истёк.
				assignmentConflict(t, c.send(t, p.id, "late", in), "extension_unavailable", "")
				checkAttemptRows(t, c.ctx, pool, `SELECT status='in_progress' AND revision=$2 AND due_at=$3
					AND expires_at=$4 FROM test_assignments WHERE id=$1`, p.id, in.Revision, due, start.Add(20*time.Minute))
				return
			}
			assignmentConflict(t, c.send(t, p.id, "late", in), "revision_conflict", "")
			in.Revision++
			assignmentConflict(t, c.send(t, p.id, "late", in), "extension_unavailable", "")
			checkAttemptRows(t, c.ctx, pool, `SELECT status='completed' AND revision=$2 AND due_at=$3 AND finished_at=$4
				AND next_timeout_at IS NULL AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
				FROM test_assignments WHERE id=$1`, p.id, in.Revision, due, end)
		})
	}
	t.Run("Section", func(t *testing.T) {
		s := storedSnapshot(t, 2)
		s.Test.Data.DeadlinePolicy = "hard"
		first, second := 60, 1800
		s.Sections[0].TimeLimitSeconds, s.Sections[1].TimeLimitSeconds = &first, &second
		oldDue := start.Add(15 * time.Minute)
		p := c.start(t, pool, s, start, oldDue, 2400)
		in := &assignmentExtendInput{p.out.revision, start.Add(time.Hour)}
		send := func() *httptest.ResponseRecorder { return c.send(t, p.id, "section", in) }
		assignmentConflict(t, send(), "revision_conflict", "")
		in.Revision++
		checkAttemptRows(t, c.ctx, pool, `SELECT a.revision=$2 AND a.due_at=$3 AND a.next_timeout_at=$3
			AND p.current_position=4 AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
			p.id, in.Revision, oldDue)
		checkAssignmentChange(t, send(), p.id, in.Revision+1)
		checkAttemptRows(t, c.ctx, pool, `SELECT a.next_timeout_at=$2 AND p.section_deadline=$2
			AND a.last_activity_at=$3 AND p.last_activity_at=$3 AND b.started_at IS NULL AND b.question_deadline IS NULL
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
			JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.position=p.current_position WHERE a.id=$1`,
			p.id, start.Add(31*time.Minute), start)
	})
}

// Строки созданы миграциями 013 и 014 из фактического состояния схемы 012.
func testLegacySchedule(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, _ := questionAdmins(t, ctx, pool)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	c := scheduleClient{admin, ctx}
	var id, owner string
	var start, due time.Time
	var revision int64
	err := pool.QueryRow(ctx, `SELECT id::text, collaborator_id::text, started_at, due_at, revision
		FROM test_assignments WHERE assignment_key='active'`).Scan(&id, &owner, &start, &due, &revision)
	if err != nil {
		t.Fatal(err)
	}
	in := &assignmentExtendInput{revision, due.Add(time.Hour)}
	checkAssignmentChange(t, c.send(t, id, "legacy", in), id, revision+1)
	checkAttemptRows(t, ctx, pool, `SELECT a.creation_operation_id IS NULL AND a.source_type='course'
		AND a.effective_due_at=$2 AND p.effective_due_at=$2 AND p.data @> '{"legacy":true}'
		AND p.current_position=2 AND p.revision=2 AND a.next_timeout_at=$3 AND p.section_deadline=$3
		AND p.expires_at=$4 AND a.expires_at=$4 AND a.attempts_started=1
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		id, in.DueAt, start.Add(5*time.Minute), start.Add(10*time.Minute))
	state, err := (pgAttemptStore{pool: pool}).state(ctx, owner, id)
	if err != nil || state.state == nil || state.state.Position != 2 || state.state.AnsweredCount != 1 ||
		state.assignment.AttemptLimit != 1 || state.assignment.AttemptsRemaining != 0 {
		t.Fatalf("изменилось перенесённое прохождение: %+v, %v", state, err)
	}
	for _, key := range []string{"current", "expired", "cancelled_before", "cancelled_after"} {
		err := pool.QueryRow(ctx, "SELECT id::text, revision FROM test_assignments WHERE assignment_key=$1", key).Scan(&id, &revision)
		if err != nil {
			t.Fatal(err)
		}
		assignmentConflict(t, c.send(t, id, "put", &assignmentUpdateInput{Revision: revision}), "update_unavailable", "")
		assignmentConflict(t, c.send(t, id, "extend", &assignmentExtendInput{revision, in.DueAt}), "extension_unavailable", "")
		checkAttemptRows(t, ctx, pool, `SELECT revision=$2 AND NOT EXISTS
			(SELECT FROM test_assignment_operations WHERE assignment_id=$1) FROM test_assignments WHERE id=$1`, id, revision)
	}
}
