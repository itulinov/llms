package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Сравниваем в том числе неоткрытые вопросы, историю отправок, предыдущие
// результаты и статистику. Отмена не должна изменить ни одну из этих строк.
func preservedOnCancel(t *testing.T, ctx context.Context, pool *pgxpool.Pool) string {
	t.Helper()
	var data string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p WHERE status='completed'),
		(SELECT jsonb_agg(b ORDER BY id) FROM test_assignment_answers b),
		(SELECT jsonb_agg(e ORDER BY id) FROM test_answer_attempts e),
		(SELECT jsonb_agg(c ORDER BY assignment_id, request_id) FROM test_assignment_commands c),
		(SELECT jsonb_agg(r ORDER BY id) FROM v_test_results r),
		(SELECT jsonb_agg(q ORDER BY question_id, question_revision) FROM v_test_question_statistics q)
	)::text`).Scan(&data)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func testPostgresAssignmentCancel(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')"); err != nil {
		t.Fatal(err)
	}
	admin, _ := questionAdmins(t, ctx, pool)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	client := scheduleClient{admin, ctx}
	store := pgAttemptStore{pool: pool}
	var now time.Time
	if err := pool.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	start, due := now.Add(-5*time.Minute), now.Add(time.Hour)
	const reason = "Ошибка выбора сотрудника"
	send := func(t *testing.T, id, key string, revision int64, text string) *httptest.ResponseRecorder {
		t.Helper()
		return assignmentPost(t, admin, "/"+id+"/cancel", key, assignmentCancelInput{revision, text})(ctx)
	}
	cancel := func(t *testing.T, id string, revision int64) assignmentConfirmation {
		t.Helper()
		before := preservedOnCancel(t, ctx, pool)
		got := checkAssignmentChange(t, send(t, id, id, revision, " "+reason+"\n"), id, revision+1)
		if retry := checkAssignmentChange(t, send(t, id, id, revision, reason), id, revision+1); retry != got {
			t.Fatal("повтор отмены изменил подтверждение")
		}
		assignmentConflict(t, send(t, id, id, revision, "Новая причина"), "request_conflict", "")
		assignmentConflict(t, send(t, id, answerID2, got.Revision, reason), "cancellation_unavailable", "")
		checkAttemptRows(t, ctx, pool, `SELECT a.status='cancelled' AND a.revision=$2 AND a.finish_reason='cancelled'
			AND a.finished_at BETWEEN $3 AND o.created_at AND a.active_attempt_id IS NULL
			AND a.next_timeout_at IS NULL AND a.expires_at IS NULL AND a.next_attempt_at IS NULL
			AND a.score IS NULL AND a.is_passed IS NULL AND a.grade IS NULL AND a.valid_until IS NULL
			AND o.id=$4 AND o.accepted_revision=a.revision AND o.actor_login=$5 AND o.data->>'reason'=$6
			AND u.login=o.actor_login AND (SELECT count(*)=1 FROM test_assignment_operations WHERE assignment_id=$1)
			FROM v_test_assignments a JOIN test_assignment_operations o ON o.assignment_id=a.id AND o.action='cancel'
			JOIN accounts u ON u.id=o.actor_account_id WHERE a.id=$1`, id, got.Revision, now, got.OperationID, admin.login, reason)
		if preservedOnCancel(t, ctx, pool) != before {
			t.Fatal("отмена изменила историю прохождений или результаты")
		}
		return got
	}
	t.Run("Assigned", func(t *testing.T) {
		f := seedAssignment(t, ctx, pool, singleQuestionAssignment(t), false)
		f.setWindow(t, ctx, pool, now.Add(time.Minute), due, nil)
		checkQuestionHTTPError(t, send(t, answerID1, f.id, f.revision, reason), 404, "test_assignment_not_found", "id")
		checkQuestionHTTPError(t, send(t, f.id, f.id, f.revision, " \t"), 400, "test_assignment_validation_failed", "reason")
		assignmentConflict(t, send(t, f.id, f.id, f.revision-1, reason), "revision_conflict", "")
		f.checkUnstarted(t, ctx, pool)
		got := cancel(t, f.id, f.revision)
		if _, err := store.start(ctx, f.owner, f.id, answerID1, got.Revision); !errors.Is(err, errAttemptClosed) {
			t.Fatalf("запуск после отмены: %v", err)
		}
		checkAttemptRows(t, ctx, pool, `SELECT started_at IS NULL AND attempts_started=0 AND due_at=$2
			AND NOT EXISTS (SELECT FROM test_assignment_attempts WHERE assignment_id=$1)
			FROM test_assignments WHERE id=$1`, f.id, due)
	})
	t.Run("Active", func(t *testing.T) {
		s := storedSnapshot(t, 3)
		s.Sections[0].TimeLimitSeconds = nil
		p := client.start(t, pool, s, start, due, 1200)
		cmd := p.request(answerStep(wrongChoice))
		answered, err := fixtureStore(pool, start.Add(time.Second).Sub(attemptStartTime)).transact(ctx, p.owner, cmd)
		if err != nil || answered.state == nil {
			t.Fatalf("ответ перед отменой: %v", err)
		}
		assignmentConflict(t, send(t, p.id, p.id, p.out.revision, reason), "revision_conflict", "")
		got := cancel(t, p.id, answered.revision)
		checkAttemptRows(t, ctx, pool, `SELECT p.status='cancelled' AND p.finish_reason='cancelled'
			AND p.finished_at=a.finished_at AND p.last_activity_at=a.last_activity_at AND p.last_activity_at=$2
			AND p.expires_at=$3 AND p.score IS NULL AND NOT p.is_credited AND a.credited_attempt_id IS NULL
			AND (SELECT count(*)=1 FROM test_answer_attempts e JOIN test_assignment_answers b
				ON b.id=e.assignment_answer_id WHERE b.attempt_id=p.id AND b.answer=e.answer)
			FROM v_test_assignment_attempts p JOIN v_test_assignments a ON p.assignment_id=a.id
			WHERE p.id=$1`, p.attemptID, answered.serverTime, answered.testDeadline)
		retry, err := store.transact(ctx, p.owner, cmd)
		if err != nil || !retry.replayed || retry.acceptedRevision != answered.revision || retry.revision != got.Revision ||
			retry.status != "cancelled" || retry.state != nil || retry.result != nil || retry.attemptID != "" {
			t.Fatalf("повтор ответа после отмены: %+v, %v", retry, err)
		}
		cmd.expectedRevision, cmd.requestID = got.Revision, answerID3
		if _, err := store.transact(ctx, p.owner, cmd); !errors.Is(err, errAttemptClosed) {
			t.Fatalf("отправка после отмены: %v", err)
		}
	})
	t.Run("BetweenAttempts", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts.IntervalSeconds, s.Test.Data.Attempts.AllowAfterPass = 900, true
		p := client.start(t, pool, s, start, due, 1200)
		p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(rightChoice)))
		checkAttemptRows(t, ctx, pool, `SELECT next_attempt_at>$2 AND next_timeout_at IS NOT NULL
			AND credited_attempt_id=$3 FROM test_assignments WHERE id=$1`, p.id, now, p.attemptID)
		got := cancel(t, p.id, p.out.revision)
		checkAttemptRows(t, ctx, pool, `SELECT status='completed' AND score=max_score AND is_credited
			FROM v_test_assignment_attempts WHERE id=$1`, p.attemptID)
		var err error
		p.out, err = store.state(ctx, p.owner, p.id)
		if err != nil || p.out.status != "cancelled" || p.out.revision != got.Revision ||
			p.out.state != nil || p.out.result != nil || p.out.creditedResult != nil {
			t.Fatalf("состояние после отмены между попытками: %+v, %v", p.out, err)
		}
		for _, action := range []attemptAction{nextAttempt, finalizeAssignment} {
			if _, err := store.transact(ctx, p.owner, p.between(action, answerID2)); !errors.Is(err, errAttemptClosed) {
				t.Fatalf("команда %s после отмены: %v", action, err)
			}
		}
	})
	t.Run("SecondAttempt", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Sections[0].TimeLimitSeconds = nil
		p := client.start(t, pool, s, start, due, 1200)
		first := p.attemptID
		p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
		p.next(t, fixtureStore(pool, start.Add(time.Minute).Sub(attemptStartTime)), answerID2)
		cancel(t, p.id, p.out.revision)
		checkAttemptRows(t, ctx, pool, `SELECT a.attempts_started=2 AND a.credited_attempt_id=$2
			AND p.status='cancelled' AND p.finished_at=a.finished_at AND p.score IS NULL AND NOT p.is_credited
			FROM v_test_assignments a JOIN v_test_assignment_attempts p ON p.assignment_id=a.id
			WHERE a.id=$1 AND p.id=$3`, p.id, first, p.attemptID)
	})
	t.Run("Expired", func(t *testing.T) {
		f := seedAssignment(t, ctx, pool, singleQuestionAssignment(t), false)
		f.setWindow(t, ctx, pool, start, start.Add(time.Minute), nil)
		assignmentConflict(t, send(t, f.id, f.id, f.revision, reason), "revision_conflict", "")
		assignmentConflict(t, send(t, f.id, f.id, f.revision+1, reason), "cancellation_unavailable", "")
		checkAttemptRows(t, ctx, pool, `SELECT status='expired' AND finished_at=due_at AND finish_reason='deadline'
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignments WHERE id=$1`, f.id)
	})
	t.Run("Completed", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Sections[0].TimeLimitSeconds, s.Test.Data.DeadlinePolicy = nil, "hard"
		p := client.start(t, pool, s, start, start.Add(time.Minute), 1200)
		// Срок уже прошёл. Сначала должен зафиксироваться переход по таймеру.
		assignmentConflict(t, send(t, p.id, p.id, p.out.revision, reason), "revision_conflict", "")
		checkAttemptRows(t, ctx, pool, `SELECT finished_at=due_at AND finish_reason='deadline'
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM v_test_results WHERE id=$1`, p.id)
		before := preservedOnCancel(t, ctx, pool)
		assignmentConflict(t, send(t, p.id, p.id, p.out.revision+1, reason), "cancellation_unavailable", "")
		if preservedOnCancel(t, ctx, pool) != before {
			t.Fatal("отказ в отмене изменил итоговый результат")
		}
	})
	t.Run("SectionTimeout", func(t *testing.T) {
		s := storedSnapshot(t, 2)
		first, second := 60, 1800
		s.Sections[0].TimeLimitSeconds, s.Sections[1].TimeLimitSeconds = &first, &second
		p := client.start(t, pool, s, start, due, 2400)
		assignmentConflict(t, send(t, p.id, p.id, p.out.revision, reason), "revision_conflict", "")
		checkAttemptRows(t, ctx, pool, `SELECT p.current_position=4 AND b.started_at IS NULL
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)
			FROM test_assignment_attempts p JOIN test_assignment_answers b
				ON b.attempt_id=p.id AND b.position=p.current_position WHERE p.assignment_id=$1`, p.id)
		cancel(t, p.id, p.out.revision+1)
	})
	t.Run("Rollback", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Sections[0].TimeLimitSeconds = nil
		p := client.start(t, pool, s, start, due, 1200)
		// Ошибка журнала возникает уже после закрытия обеих строк.
		if _, err := pool.Exec(ctx, `CREATE FUNCTION reject_cancel() RETURNS trigger LANGUAGE plpgsql
			AS $$ BEGIN RAISE EXCEPTION 'отказ журнала'; END $$;
			CREATE TRIGGER reject_cancel BEFORE INSERT ON test_assignment_operations
			FOR EACH ROW EXECUTE FUNCTION reject_cancel()`); err != nil {
			t.Fatal(err)
		}
		w := send(t, p.id, p.id, p.out.revision, reason)
		if _, err := pool.Exec(ctx, "DROP TRIGGER reject_cancel ON test_assignment_operations; DROP FUNCTION reject_cancel()"); err != nil {
			t.Fatal(err)
		}
		if w.Code != 500 {
			t.Fatalf("отмена без журнала: %d %s", w.Code, w.Body)
		}
		checkAttemptRows(t, ctx, pool, `SELECT a.status='in_progress' AND a.revision=$2 AND p.revision=1
			AND a.active_attempt_id=$3 AND a.expires_at=p.expires_at AND a.next_timeout_at IS NOT NULL
			FROM v_test_assignments a JOIN test_assignment_attempts p ON p.id=a.active_attempt_id WHERE a.id=$1`,
			p.id, p.out.revision, p.attemptID)
		cancel(t, p.id, p.out.revision)
	})
}
