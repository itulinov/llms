package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const playerStateBody = `{"action":"state"}`

func TestPortalPlayerHTTPRoutes(t *testing.T) {
	const path = portalPlayerPath + "/" + answerID1 + "/play"
	store := &fakeStore{u: user{ID: answerID2}}
	handler := portalPlayerHandler(store, nil)
	cookie := &http.Cookie{Name: "lms_portal_session", Value: strings.Repeat("A", 43)}
	client := questionAdmin{handler: handler, cookie: cookie}
	ctx := context.Background()

	for _, tc := range []struct {
		cookie, origin, contentType, body string
		err                               error
		want                              int
	}{
		{"", questionOrigin, "application/json", playerStateBody, nil, 401},
		{"lms_session", questionOrigin, "application/json", playerStateBody, nil, 401},
		{cookie.Name, questionOrigin, "application/json", playerStateBody, pgx.ErrNoRows, 401},
		{cookie.Name, questionOrigin, "application/json", playerStateBody, errors.New("БД недоступна"), 503},
		{cookie.Name, "", "application/json", playerStateBody, nil, 403},
		{cookie.Name, "https://other.invalid", "application/json", playerStateBody, nil, 403},
		{cookie.Name, questionOrigin, "text/plain", playerStateBody, nil, 415},
		{cookie.Name, questionOrigin, "application/json", "{\"action\":\"\xff\"}", nil, 400},
		{cookie.Name, questionOrigin, "application/json", strings.Repeat(" ", 1<<20+1), nil, 413},
	} {
		store.err = tc.err
		r := httptest.NewRequest("POST", path, strings.NewReader(tc.body))
		if tc.cookie != "" {
			r.AddCookie(&http.Cookie{Name: tc.cookie, Value: cookie.Value})
		}
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		r.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("ожидался HTTP %d без кэширования, получен %d %s", tc.want, w.Code, w.Body)
		}
		checkBuilderJSON(t, map[string]string{"error": http.StatusText(tc.want)}, w.Body.String())
	}
	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "PATCH"} {
		w := client.request(ctx, method, path, nil)
		if w.Code != 405 || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s: ожидался запрет метода, получен HTTP %d", method, w.Code)
		}
	}
	for _, bad := range []string{path + "/", path + "/extra", path + "-extra"} {
		if w := client.request(ctx, "POST", bad, []byte(playerStateBody)); w.Code != 404 {
			t.Errorf("%s: ожидался HTTP 404, получен %d", bad, w.Code)
		}
	}
	for _, suffix := range []string{"/bad/play", "/" + answerID1 + "/%70lay", "/" + answerID1 + "%2Fbad/play"} {
		w := client.request(ctx, "POST", portalPlayerPath+suffix, []byte(playerStateBody))
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", "id")
	}
	for _, tc := range []struct{ body, field string }{
		{"", "body"}, {playerStateBody + "{}", "body"}, {"[1]", "body"},
		{`{"action":"state","action":"start"}`, "action"},
		{`{"action":"advance_wait"}`, "action"},
		{`{"action":"start","expected_revision":1}`, "request_id"},
		{`{"action":"start","request_id":"` + answerID2 + `"}`, "expected_revision"},
		{portalPlayerSubmit + `{"option_id":"bad"}}`, "answer.option_id"},
		{portalPlayerMove + `,"position":1,"next_section":true}`, "position"},
	} {
		w := client.request(ctx, "POST", path, []byte(tc.body))
		checkQuestionHTTPError(t, w, 400, "test_validation_failed", tc.field)
	}
	for _, field := range []string{"collaborator_id", "assignment_id", "test_version_id", "server_time", "score", "is_correct"} {
		body := `{"action":"state","` + field + `":"` + answerID3 + `"}`
		w := client.request(ctx, "POST", path, []byte(body))
		checkQuestionHTTPError(t, w, 400, "test_validation_failed", field)
		if strings.Contains(w.Body.String(), answerID3) {
			t.Error("значение запрещённого поля попало в ответ")
		}
	}
}

func TestPortalPlayerHTTPErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		want   any
	}{
		{errAssignmentRevision, 409, errAssignmentRevision.testError},
		{errAssignmentRequest, 409, errAssignmentRequest.testError},
		{errAttemptClosed, 409, errAttemptClosed},
		{errNextAttemptUnavailable, 409, errNextAttemptUnavailable},
		{errAttemptData, 500, errAttemptData},
		{invalidTestField("sections[0].items", "Эталон").forQuestion(answerID2), 500, errAttemptData},
		{invalidTestField("answer", "Эталон").forQuestion(answerID2), 500, errAttemptData},
		{&testError{Code: "test_snapshot_invalid", Field: "version", Message: "Документ"}, 500, errAttemptData},
		{errors.New("ошибка SQL"), 500, map[string]string{"error": "Internal Server Error"}},
		{context.DeadlineExceeded, 503, map[string]string{"error": "Service Unavailable"}},
	} {
		w := httptest.NewRecorder()
		writePortalPlayerError(w, fmt.Errorf("внутренняя ошибка: %w", tc.err))
		if w.Code != tc.status {
			t.Errorf("%v: ожидался HTTP %d, получен %d", tc.err, tc.status, w.Code)
		}
		checkBuilderJSON(t, tc.want, w.Body.String())
	}
	ctx := context.WithValue(context.Background(), userKey{}, user{ID: answerID1})
	if err := lockPortalSession(ctx, nil, answerID1); !errors.Is(err, errPortalSession) {
		t.Error("отсутствие хеша сессии должно закрывать доступ")
	}
}

// Проверяем границу HTTP и движка на одном вопросе с включённым разбором.
func testPostgresPortalPlayerHTTP(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	_, editor := questionAdmins(t, ctx, pool)
	f := newPortalReader(t, ctx, pool)
	s := singleQuestionAssignment(t)
	v := f.publish(t, s, 1)
	a := f.assign(t, v, f.now)
	path := portalPlayerPath + "/" + strings.ToUpper(a.id) + "/play"
	post := func(body string) *httptest.ResponseRecorder {
		return f.client.request(ctx, "POST", path, []byte(body))
	}
	success := func(body string) portalPlayerReceipt {
		t.Helper()
		w := post(body)
		got := questionResult[portalPlayerReceipt](t, w, 200)
		checkBuilderJSON(t, got, w.Body.String())
		if w.Header().Get("Cache-Control") != "no-store" || got.AssignmentID != a.id || got.ServerTime.Before(f.now) {
			t.Fatal("неверное назначение, серверное время или разрешено кэширование")
		}
		return got
	}

	other, _ := f.portalEmployee(t, "other.player")
	other.handler = f.client.handler
	for _, id := range []string{a.id, answerID1} {
		w := other.request(ctx, "POST", portalPlayerPath+"/"+id+"/play?collaborator_id="+a.owner, []byte(playerStateBody))
		checkQuestionHTTPError(t, w, 404, "test_assignment_not_found", "id")
		checkBuilderJSON(t, errAssignmentMissing, w.Body.String())
	}

	before := success(playerStateBody + strings.Repeat(" ", 1<<20-len(playerStateBody)))
	if before.Status != "assigned" || before.Revision != 1 || before.State != nil || before.PortalPlayerConfirmation != nil {
		t.Fatal("state до запуска изменил назначение или выдал вопрос")
	}
	const start = `{"action":"start","request_id":"` + answerID1 + `","expected_revision":1}`
	active := success(start)
	if active.Status != "in_progress" || active.State == nil || active.State.Answer != nil ||
		active.PortalPlayerConfirmation == nil || active.RequestID != answerID1 || active.Replayed ||
		active.AcceptedRevision != active.Revision || active.Revision != 2 ||
		active.AttemptID == "" || active.AcceptedAttemptID != active.AttemptID {
		t.Fatal("нет подтверждения запуска или выдан неверный вопрос")
	}
	checkPlayerSecrets(t, builderJSON(t, active.State), false, false)
	checkQuestionHTTPError(t, post(strings.Replace(start, answerID1, answerID2, 1)),
		409, "test_assignment_revision_conflict", "expected_revision")
	checkQuestionHTTPError(t, post(strings.Replace(start, "start", "next_attempt", 1)),
		409, "test_assignment_request_conflict", "request_id")

	finish := fmt.Sprintf(`{"action":"finish","request_id":"%s","expected_revision":%d,
		"attempt_id":"%s","item_id":"%s","answer":%s}`, answerID2, active.Revision,
		active.AttemptID, active.State.Question.ItemID, rightChoice)
	checkQuestionHTTPError(t, post(strings.Replace(finish, rightChoice, `{"text":"ответ"}`, 1)),
		400, "test_validation_failed", "answer.option_id")
	done := success(finish)
	if done.Status != "completed" || done.State != nil || done.AttemptID != "" || done.Assignment == nil ||
		!done.Assignment.IsFinal || done.Result == nil || done.CreditedResult == nil || done.CreditedResult.AttemptNumber != 1 ||
		done.Result.CompletionMessage != s.Test.Data.CompletionMessage || done.Result.ScorePercent != "100.00" {
		t.Fatal("нет разрешённой итоговой сводки")
	}
	replay := success(start)
	if replay.PortalPlayerConfirmation == nil || !replay.Replayed || replay.AcceptedRevision != active.Revision ||
		replay.Revision != done.Revision || replay.State != nil || replay.Result == nil {
		t.Fatal("повтор запуска не разделяет подтверждение и актуальное состояние")
	}

	// Внутренний контракт по-прежнему восстанавливает разбор закрытой попытки.
	internal, err := (pgAttemptStore{pool: pool}).state(ctx, f.owner, a.id)
	if err != nil || internal.creditedResult == nil || len(internal.creditedResult.Sections) != 1 ||
		len(internal.creditedResult.Sections[0].Review) != 1 {
		t.Fatalf("потерян внутренний разбор: %v", err)
	}
	t.Run("Invalidated", func(t *testing.T) {
		editor.handler = resultHandler(pool, pgAuthStore{pool})
		admin := resultReader{editor, ctx}
		checkAssignmentChange(t, admin.invalidate(t, a.id, answerID3, done.Revision, "Причина для Admin"), a.id, done.Revision+1)
		for _, body := range []string{playerStateBody, finish} {
			got := success(body)
			if got.Status != "completed" || got.Revision != done.Revision+1 || got.CreditedResult != nil ||
				got.Result == nil || *got.Result != (portalPlayerResult{CompletionMessage: "Результат аннулирован"}) {
				t.Fatal("проигрыватель раскрыл аннулированный результат")
			}
			if body == finish && (got.PortalPlayerConfirmation == nil || !got.Replayed ||
				got.AcceptedRevision != done.Revision || got.AcceptedAttemptID != active.AttemptID) {
				t.Fatal("после аннулирования потеряно исходное подтверждение завершения")
			}
		}
		checkQuestionHTTPError(t, post(strings.Replace(finish, rightChoice, wrongChoice, 1)),
			409, "test_assignment_request_conflict", "request_id")
	})
	s.GradingEngineVersion++
	broken := f.assign(t, f.publish(t, s, 2), f.now)
	w := f.client.request(ctx, "POST", portalPlayerPath+"/"+broken.id+"/play", []byte(start))
	checkQuestionHTTPError(t, w, 500, "test_attempt_invalid_data", "attempt")
	checkBuilderJSON(t, errAttemptData, w.Body.String())

	t.Run("Revoked", func(t *testing.T) {
		// Воспроизводим контекст уже прошедшего RequireAuth. К моменту
		// чтения состояния или журнала сессия в PostgreSQL отозвана.
		stale := f.client
		stale.handler = portalPlayerHandler(&fakeStore{u: user{ID: f.owner, Login: stale.login}}, pool)
		f.exec(t, "DELETE FROM portal_sessions WHERE collaborator_id=$1", f.owner)
		for _, body := range []string{playerStateBody, start, strings.Replace(start, "start", "next_attempt", 1)} {
			w := stale.request(ctx, "POST", path, []byte(body))
			if w.Code != 401 {
				t.Fatalf("после отзыва сессии получен HTTP %d", w.Code)
			}
			checkBuilderJSON(t, map[string]string{"error": "Unauthorized"}, w.Body.String())
		}
	})

	t.Run("Session", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, singleQuestionAssignment(t), 1)
		a := f.assign(t, v, f.now)
		path := portalPlayerPath + "/" + a.id + "/play"
		history := publishedHistory(t, ctx, pool, v)
		// RequireAuth видит ещё действующую сессию. Её отзыв фиксируется,
		// пока запрос ждёт FOR UPDATE назначения в другой транзакции.
		result := blockedRequests(t, ctx, pool, `WITH locked AS (
			SELECT collaborator_id FROM test_assignments WHERE id=$1 FOR UPDATE
		) DELETE FROM portal_sessions WHERE collaborator_id IN (SELECT collaborator_id FROM locked)`,
			[]any{a.id}, func(ctx context.Context) *httptest.ResponseRecorder {
				return f.client.request(ctx, "POST", path, []byte(start))
			})
		if result[0].Code != 401 || publishedHistory(t, ctx, pool, v) != history {
			t.Fatal("отзыв сессии во время ожидания не остановил запуск")
		}
		checkBuilderJSON(t, map[string]string{"error": "Unauthorized"}, result[0].Body.String())
	})
}
