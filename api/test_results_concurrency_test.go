package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type resultRequest func(context.Context) *httptest.ResponseRecorder

const raceReason = "Ошибочное назначение"

// Порядок задаём очередью PostgreSQL, а не временем получения ответов.
// Оба запроса уже прошли проверку сессии, когда снимается блокировка.
func (p *portalPlaySession) raceInvalidation(t *testing.T, c resultReader, first bool, other resultRequest) (change, response *httptest.ResponseRecorder) {
	t.Helper()
	post := c.invalidateRequest(t, p.id, p.id, p.out.Revision, raceReason)
	a := func(ctx context.Context) { change = post(ctx) }
	b := func(ctx context.Context) { response = other(ctx) }
	if !first {
		a, b = b, a
	}
	races := assignmentRaces{ctx: p.ctx, pool: p.pool}
	races.queue(t, lockAssignmentRow, p.id, a, b)
	return change, response
}

func (p *portalPlaySession) checkInvalidated(t *testing.T, c resultReader, w *httptest.ResponseRecorder, before string) assignmentConfirmation {
	t.Helper()
	got := checkAssignmentChange(t, w, p.id, p.out.Revision+1)
	if w.Header().Get("Cache-Control") != "no-store" || preservedOnInvalidate(t, p.ctx, p.pool, p.id) != before {
		t.Fatal("разрешено кэширование подтверждения или изменена история прохождения")
	}
	checkAttemptRows(t, p.ctx, p.pool, `SELECT a.is_invalidated AND a.revision=$2 AND a.status='completed'
		AND a.invalidation_reason=$3 AND a.invalidated_at=o.created_at AND a.invalidated_by=o.actor_account_id
		AND o.data->>'reason'=$3 AND o.actor_login=$4 AND o.idempotency_key=a.id AND o.accepted_revision=$2
		AND (SELECT count(*)=1 FROM test_assignment_operations WHERE assignment_id=a.id AND action='invalidate')
		AND NOT EXISTS (SELECT FROM v_test_results WHERE id=a.id)
		FROM v_test_assignments a JOIN test_assignment_operations o ON o.assignment_id=a.id
		WHERE a.id=$1 AND o.id=$5 AND o.action='invalidate'`, p.id, got.Revision, raceReason, c.login, got.OperationID)
	return got
}

func testPostgresResultConcurrency(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	for _, tc := range []struct {
		name                  string
		otherKey, otherAuthor bool
		reason                string
		conflict              *assignmentError
	}{
		{"DifferentKeys", true, false, raceReason, errAssignmentChanged},
		{"SameKey", false, false, raceReason, nil},
		{"DifferentReason", false, false, "Другая причина", errAssignmentKeyConflict},
		{"DifferentAuthors", false, true, raceReason, errAssignmentChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := completedResult(t, db)
			before := preservedOnInvalidate(t, ctx, pool, p.id)
			other, key := c, p.id
			if tc.otherKey {
				key = p.testID
			}
			if tc.otherAuthor {
				other.cookie, other.login = db.admin.cookie, db.admin.login
			}
			post := other.invalidateRequest(t, p.id, key, p.out.Revision, tc.reason)
			change, response := p.raceInvalidation(t, c, true, post)
			saved := p.checkInvalidated(t, c, change, before)
			if tc.conflict != nil {
				checkPlayError(t, response, 409, tc.conflict)
			} else {
				checkPlayError(t, response, 200, saved)
			}
		})
	}
}

func testPostgresResultLocks(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	for _, order := range []struct {
		name  string
		first bool
	}{{"InvalidateFirst", true}, {"InvalidateLast", false}} {
		t.Run(order.name, func(t *testing.T) {
			t.Run("Finalize", func(t *testing.T) {
				p := db.assign(t, singleQuestionAssignment(t), assignmentPeriod{})
				p.send(t, attemptCommand{action: startAttempt})
				p.send(t, finishStep(wrongChoice))
				step := attemptCommand{action: finalizeAssignment}
				key, body := p.command(t, step)
				change, final := p.raceInvalidation(t, c, order.first, func(ctx context.Context) *httptest.ResponseRecorder {
					return p.postContext(ctx, body)
				})
				if order.first {
					checkPlayError(t, change, 409, errResultInvalidation)
				} else {
					checkPlayError(t, change, 409, errAssignmentChanged)
				}
				p.accept(t, step, key, final)
				checkAttemptRows(t, ctx, pool, `SELECT revision=$2 AND NOT is_passed AND score=0
					AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1 AND action='invalidate')
					FROM v_test_results WHERE id=$1`, p.id, p.out.Revision)
				// Отказ не занял ключ. После перечитывания аннулируем уже окончательный результат.
				before := preservedOnInvalidate(t, ctx, pool, p.id)
				p.checkInvalidated(t, c, c.invalidate(t, p.id, p.id, p.out.Revision, raceReason), before)
			})
			t.Run("Reassign", func(t *testing.T) {
				p, _ := completedResult(t, db)
				before := preservedOnInvalidate(t, ctx, pool, p.id)
				reassign := func(rev int64) resultRequest {
					in := assignmentReassignInput{Revision: rev, assignmentVersion: p.version}
					return assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, in)
				}
				change, response := p.raceInvalidation(t, c, order.first, reassign(p.out.Revision))
				saved := p.checkInvalidated(t, c, change, before)
				if order.first {
					checkPlayError(t, response, 409, errAssignmentChanged)
					response = reassign(saved.Revision)(ctx)
				}
				next := assignmentAccepted(t, response)
				checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND bool_and(id=$2 AND creation_operation_id=$3
					AND status='assigned' AND revision=1 AND attempts_started=0 AND invalidated_at IS NULL
					AND collaborator_id=$4 AND test_version_id=$5) FROM test_assignments WHERE previous_assignment_id=$1`,
					p.id, next.AssignmentID, next.OperationID, p.owner, p.version.TestVersionID)
			})
			for _, name := range []string{"Summary", "Attempts", "Review", "State", "Replay"} {
				t.Run(name, func(t *testing.T) {
					p, body := completedResult(t, db)
					testResultReadRace(t, c, p, body, name, order.first)
				})
			}
		})
	}
	t.Run("RevokeSession", func(t *testing.T) {
		p, _ := completedResult(t, db)
		before := preservedOnInvalidate(t, ctx, pool, p.id)
		post := c.invalidateRequest(t, p.id, p.id, p.out.Revision, raceReason)
		var review, change *httptest.ResponseRecorder
		// Незавершённый DELETE ещё не виден RequireAuth. Разбор уже держит
		// назначение и ждёт сессию, аннулирование ждёт разбора. После COMMIT
		// отзыва устаревший снимок не должен дать доступ к решениям.
		races := assignmentRaces{ctx: ctx, pool: pool}
		races.queue(t, "DELETE FROM portal_sessions WHERE collaborator_id=$1", p.owner,
			func(ctx context.Context) {
				review = p.client.request(ctx, "GET", portalPlayerPath+"/"+p.id+"/result/review", nil)
			},
			func(ctx context.Context) { change = post(ctx) })
		checkPlayError(t, review, 401, map[string]string{"error": "Unauthorized"})
		p.checkInvalidated(t, c, change, before)
	})
}

func testResultReadRace(t *testing.T, c resultReader, p *portalPlaySession, body []byte, name string, first bool) {
	t.Helper()
	var read resultRequest
	switch name {
	case "State", "Replay":
		if name == "State" {
			body = []byte(playerStateBody)
		}
		read = func(ctx context.Context) *httptest.ResponseRecorder { return p.postContext(ctx, body) }
	default:
		suffix := map[string]string{"Summary": "", "Attempts": "/attempts", "Review": "/review"}[name]
		path := portalPlayerPath + "/" + p.id + "/result" + suffix
		read = func(ctx context.Context) *httptest.ResponseRecorder { return p.client.request(ctx, "GET", path, nil) }
	}
	before := preservedOnInvalidate(t, p.ctx, p.pool, p.id)
	allowed := read(p.ctx)
	if allowed.Code != 200 {
		t.Fatalf("результат до аннулирования недоступен: HTTP %d", allowed.Code)
	}
	change, response := p.raceInvalidation(t, c, first, read)
	p.checkInvalidated(t, c, change, before)
	if !first {
		checkPlayError(t, response, 200, json.RawMessage(allowed.Body.Bytes()))
		response = read(p.ctx)
	}
	switch name {
	case "Summary":
		checkPlayError(t, response, 200, portalResult{CompletionMessage: "Результат аннулирован"})
	case "Attempts", "Review":
		checkPlayError(t, response, 404, errResultMissing)
	case "State", "Replay":
		want := p.out
		want.Revision++
		want.CreditedResult, want.PortalPlayerConfirmation = nil, nil
		want.Result = &portalPlayerResult{CompletionMessage: "Результат аннулирован"}
		if name == "Replay" {
			confirmation := *p.out.PortalPlayerConfirmation
			confirmation.Replayed = true
			want.PortalPlayerConfirmation = &confirmation
		}
		checkPlayError(t, response, 200, want)
	}
}

// При записи тела рвём соединение. Проверку COMMIT выполняем в этот
// момент через другой пул, до возврата управления из HTTP-обработчика.
type lostResultResponse struct {
	*httptest.ResponseRecorder
	onWrite func()
}

func (w lostResultResponse) Write([]byte) (int, error) {
	w.onWrite()
	return 0, io.ErrClosedPipe
}

func testPostgresResultRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	races := assignmentRaces{ctx: ctx, pool: pool}
	for _, tc := range []struct{ name, trigger string }{
		{"Journal", "CREATE TRIGGER reject_result BEFORE INSERT ON test_assignment_operations"},
		{"Commit", "CREATE CONSTRAINT TRIGGER reject_result AFTER INSERT ON test_assignment_operations DEFERRABLE INITIALLY DEFERRED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := completedResult(t, db)
			post := c.invalidateRequest(t, p.id, p.id, p.out.Revision, raceReason)
			before := races.history(t)
			// nextval переживёт откат и подтвердит, что запрос дошёл до журнала.
			p.exec(t, `CREATE SEQUENCE result_writes; `+tc.trigger+` FOR EACH ROW
				WHEN (NEW.action='invalidate' AND nextval('result_writes')=1) EXECUTE FUNCTION testing_reject_change()`)
			t.Cleanup(func() {
				p.exec(t, "DROP TRIGGER reject_result ON test_assignment_operations; DROP SEQUENCE result_writes")
			})
			checkPlayError(t, post(ctx), 500, errResultData)
			checkAttemptRows(t, ctx, pool, "SELECT is_called AND last_value=1 FROM result_writes")
			if races.history(t) != before {
				t.Fatal("после отката изменились журнал, назначение, история или представления")
			}
			original := preservedOnInvalidate(t, ctx, pool, p.id)
			both := blockedRequests(t, ctx, pool, lockAssignmentRow, []any{p.id}, post, post)
			got := p.checkInvalidated(t, c, both[0], original)
			checkPlayError(t, both[1], 200, got)
			checkAttemptRows(t, ctx, pool, "SELECT last_value=2 FROM result_writes")
		})
	}
	t.Run("LostReceipt", func(t *testing.T) {
		p, _ := completedResult(t, db)
		before := preservedOnInvalidate(t, ctx, pool, p.id)
		other, err := pgxpool.NewWithConfig(ctx, pool.Config())
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		var saved assignmentConfirmation
		w := lostResultResponse{httptest.NewRecorder(), func() {
			err := other.QueryRow(ctx, `SELECT id::text, assignment_id::text, accepted_revision
				FROM test_assignment_operations WHERE action='invalidate' AND assignment_id=$1 AND idempotency_key=$1`,
				p.id).Scan(&saved.OperationID, &saved.AssignmentID, &saved.Revision)
			if err != nil {
				t.Fatal("подтверждение отправлено до фиксации операции", err)
			}
		}}
		in := resultInvalidateInput{Revision: p.out.Revision, Reason: raceReason}
		req := publishRequest(testResultsPath+"/"+p.id+"/invalidate", string(builderJSON(t, in)), p.id)
		req.AddCookie(c.cookie)
		c.handler.ServeHTTP(w, req.WithContext(ctx))
		if w.Code != 200 || w.Body.Len() != 0 || saved.OperationID == "" {
			t.Fatal("не удалось смоделировать потерю подтверждения")
		}
		committed := races.history(t)
		reconnected := c
		reconnected.handler = resultHandler(other, pgAuthStore{other})
		retry := reconnected.invalidate(t, p.id, p.id, in.Revision, in.Reason)
		if p.checkInvalidated(t, c, retry, before) != saved || races.history(t) != committed {
			t.Fatal("после переподключения изменились подтверждение или данные")
		}
	})
}
