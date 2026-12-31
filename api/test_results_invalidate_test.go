package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestResultInvalidateRoute(t *testing.T) {
	for _, tc := range []struct {
		cookie, role string
		status       int
	}{
		{"", "admin", 401},
		{"lms_portal_session", "admin", 401},
		{"lms_session", "employee", 403},
	} {
		r := publishRequest(invalidatePath, "{}", answerID2)
		if tc.cookie != "" {
			r.AddCookie(&http.Cookie{Name: tc.cookie, Value: strings.Repeat("A", 43)})
		}
		w := httptest.NewRecorder()
		resultHandler(nil, &fakeStore{u: user{Role: tc.role}}).ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("ожидался отказ HTTP %d без кэширования, получен %d", tc.status, w.Code)
		}
	}
	handler := resultHandler(nil, &fakeStore{u: user{Role: "admin"}})
	for _, tc := range []struct{ path, field string }{
		{testResultsPath + "/bad/invalidate", "id"},
		{invalidatePath + "?reason=x", "reason"},
		{invalidatePath, "Idempotency-Key"},
	} {
		checkQuestionHTTPError(t, questionRequest(handler, "POST", tc.path, "{}"), 400, "test_assignment_validation_failed", tc.field)
	}
	if w := questionRequest(handler, "POST", invalidatePath, strings.Repeat(" ", 8193)); w.Code != 413 {
		t.Fatalf("превышение лимита 8192 байта: HTTP %d", w.Code)
	}
}

func (c resultReader) invalidate(t *testing.T, id, key string, revision int64, reason string) *httptest.ResponseRecorder {
	t.Helper()
	return c.invalidateRequest(t, id, key, revision, reason)(c.ctx)
}

func (c resultReader) invalidateRequest(t *testing.T, id, key string, revision int64, reason string) resultRequest {
	t.Helper()
	body := builderJSON(t, resultInvalidateInput{Revision: revision, Reason: reason})
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return c.requestWithKey(ctx, "POST", testResultsPath+"/"+id+"/invalidate", body, key)
	}
}

// Из сравнения исключены только поля, которые меняются при аннулировании.
// Включаем обе попытки, выдачу, историю отправок и подтверждения проигрывателя.
func preservedOnInvalidate(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var state string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
		to_jsonb(a) - ARRAY['invalidated_at','invalidated_by','invalidation_reason','revision','updated_at'],
		(SELECT jsonb_agg(o ORDER BY id) FROM test_assignment_operations o WHERE o.assignment_id=a.id AND o.action<>'invalidate'),
		(SELECT jsonb_agg(v ORDER BY id) FROM v_test_assignment_attempts v WHERE v.assignment_id=a.id),
		(SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p WHERE p.assignment_id=a.id),
		(SELECT jsonb_agg(b ORDER BY id) FROM test_assignment_answers b WHERE b.assignment_id=a.id),
		(SELECT jsonb_agg(e ORDER BY e.id) FROM test_answer_attempts e
			JOIN test_assignment_answers b ON b.id=e.assignment_answer_id WHERE b.assignment_id=a.id),
		(SELECT jsonb_agg(c ORDER BY request_id) FROM test_assignment_commands c WHERE c.assignment_id=a.id)
	)::text FROM test_assignments a WHERE a.id=$1`, id).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func testPostgresResultInvalidate(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	const reason = "Ошибка при выборе сотрудника"
	checkPlayError(t, c.invalidate(t, answerID1, answerID2, 1, reason), 404, errResultMissing)
	t.Run("Unavailable", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, singleQuestionAssignment(t), 1)
		reject := func(id string, rev int64) {
			t.Helper()
			before := publishedHistory(t, ctx, pool, v)
			checkPlayError(t, c.invalidate(t, id, id, rev, reason), 409, errResultInvalidation)
			if publishedHistory(t, ctx, pool, v) != before {
				t.Fatal("отказ в аннулировании изменил состояние прохождения")
			}
			checkAttemptRows(t, ctx, pool, "SELECT NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)", id)
		}
		for _, status := range []string{"assigned", "expired", "cancelled"} {
			a := f.assign(t, v, f.now)
			if status != "assigned" {
				f.exec(t, "UPDATE test_assignments SET status=$2, finished_at=now() WHERE id=$1", a.id, status)
				a.revision++
			}
			reject(a.id, a.revision)
		}
		p := startResultPlayer(t, f, v, f.now)
		reject(p.id, p.out.Revision)
		p.send(t, finishStep(wrongChoice))
		// Уже есть оценка и зачтённая попытка, но остаётся право повтора.
		reject(p.id, p.out.Revision)
	})

	for _, validity := range []string{"current", "expired"} {
		t.Run(validity, func(t *testing.T) {
			f := newPortalReader(t, ctx, pool)
			s := singleQuestionAssignment(t)
			days := 1
			s.Test.ResultValidityDays = &days
			s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
			v := f.publish(t, s, 1)
			start := f.now.Add(-time.Hour)
			if validity == "expired" {
				start = start.Add(-48 * time.Hour)
			}
			p := startResultPlayer(t, f, v, start)
			first := p.out.AttemptID
			p.send(t, finishStep(rightChoice))
			p.now = p.now.Add(time.Second)
			p.send(t, attemptCommand{action: nextAttempt})
			p.send(t, finishStep(wrongChoice))
			id, rev := p.id, p.out.Revision
			key := creationID("invalidate", id, c.login).String()
			card := c.card(t, id)
			if card.Validity != validity || card.CreditedAttemptID != first || card.Revision != rev {
				t.Fatal("неверный исходный результат")
			}
			checkAttemptRows(t, ctx, pool, `SELECT issued_count=1 AND correct_count=1
				FROM v_test_results r JOIN test_assignment_answers b ON b.attempt_id=r.credited_attempt_id
				JOIN v_test_question_statistics USING (question_id, question_revision) WHERE r.id=$1`, id)
			before := preservedOnInvalidate(t, ctx, pool, id)
			checkQuestionHTTPError(t, c.invalidate(t, id, key, rev, " \n\t\u00a0"), 400, "test_assignment_validation_failed", "reason")
			checkPlayError(t, c.invalidate(t, id, key, rev-1, reason), 409, errAssignmentChanged)
			w := c.invalidate(t, strings.ToUpper(id), strings.ToUpper(key), rev, "  "+reason+"\n")
			saved := checkAssignmentChange(t, w, id, rev+1)
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("подтверждение аннулирования допускает кэширование")
			}
			if retry := checkAssignmentChange(t, c.invalidate(t, id, key, rev, reason), id, rev+1); retry != saved {
				t.Fatal("повтор с прежней редакцией изменил подтверждение")
			}
			checkPlayError(t, c.invalidate(t, id, key, rev, "Другая причина"), 409, errAssignmentKeyConflict)
			checkPlayError(t, c.invalidate(t, id, key, rev+1, reason), 409, errAssignmentKeyConflict)
			checkPlayError(t, c.invalidate(t, answerID1, key, rev, reason), 409, errAssignmentKeyConflict)
			editor := c.questionAdmin
			editor.handler = db.admin.handler
			cancel := assignmentPost(t, editor, "/"+id+"/cancel", key, assignmentCancelInput{rev, reason})
			checkPlayError(t, cancel(ctx), 409, errAssignmentKeyConflict)
			checkPlayError(t, c.invalidate(t, id, answerID2, saved.Revision, reason), 409, errResultAlreadyInvalidated)
			other := resultReader{db.admin, ctx}
			other.handler = c.handler
			checkPlayError(t, other.invalidate(t, id, key, saved.Revision, reason), 409, errResultAlreadyInvalidated)

			after := c.card(t, id)
			if after.Validity != "invalidated" || after.Revision != saved.Revision || after.InvalidatedAt == nil ||
				after.InvalidatedAt.Before(card.ServerTime) || after.InvalidatedAt.After(after.ServerTime) ||
				after.InvalidatedByLogin == nil || *after.InvalidatedByLogin != c.login ||
				after.InvalidationReason == nil || *after.InvalidationReason != reason {
				t.Fatal("карточка не отражает аннулирование")
			}
			checkAttemptRows(t, ctx, pool, `SELECT a.status='completed' AND a.revision=$2
				AND a.invalidated_by=u.id AND a.invalidated_at=o.created_at AND a.invalidation_reason=o.data->>'reason'
				AND o.accepted_revision=a.revision AND o.id=$3 AND o.idempotency_key=$5
				AND o.action='invalidate' AND o.actor_login=u.login AND u.login=$4
				AND (SELECT count(*)=1 FROM test_assignment_operations WHERE assignment_id=a.id)
				AND NOT EXISTS (SELECT FROM v_test_results WHERE id=a.id)
				AND NOT EXISTS (SELECT FROM test_assignment_answers b JOIN v_test_question_statistics
					USING (question_id, question_revision) WHERE b.attempt_id=a.credited_attempt_id)
				FROM test_assignments a JOIN test_assignment_operations o ON o.assignment_id=a.id
				JOIN accounts u ON u.id=o.actor_account_id WHERE a.id=$1`, id, saved.Revision, saved.OperationID, c.login, key)
			if preservedOnInvalidate(t, ctx, pool, id) != before {
				t.Fatal("аннулирование изменило исходный результат или историю прохождения")
			}
		})
	}
}
