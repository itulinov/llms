package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func analyticsHandler(pool *pgxpool.Pool, store authStore) http.Handler {
	auth := &authService{store: store, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestAnalytics(mux, auth, newAssignmentStore(pool))
	return auth.csrf(mux)
}

func TestAnalyticsReadErrors(t *testing.T) {
	const secret = "SELECT answer FROM test_assignment_answers"
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{errors.New(secret), 500, analyticsInvalidData},
		{&pgconn.PgError{Code: "22023", Message: secret}, 500, analyticsInvalidData},
		{&pgconn.PgError{Code: "57014", Message: secret}, 503, analyticsTimeout},
		{context.DeadlineExceeded, 503, analyticsTimeout},
		{context.Canceled, 503, analyticsTimeout},
	} {
		w := httptest.NewRecorder()
		writeAnalyticsError(w, tc.err)
		checkQuestionHTTPError(t, w, tc.status, tc.code, "")
		if strings.Contains(w.Body.String(), secret) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("небезопасный ответ: %s", w.Body)
		}
	}
	w := httptest.NewRecorder()
	writeAnalyticsError(w, &pgconn.PgError{Code: "08006", Message: secret})
	checkPlayError(t, w, 503, map[string]string{"error": "Service Unavailable"})
}

func TestAnalyticsCancelledWait(t *testing.T) {
	r := analyticsReader{slots: make(chan struct{}, 1)}
	r.slots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := r.read(ctx, func(context.Context, analyticsSnapshot) error {
		t.Fatal("отменённый запрос занял соединение")
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(r.slots) != 1 {
		t.Fatalf("не удалось отменить ожидание: %v", err)
	}
}

func testAnalyticsSecurity(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	p, _ := completedResult(t, db)
	admin := c.questionAdmin
	admin.handler = analyticsHandler(pool, pgAuthStore{pool})
	body := builderJSON(t, analyticsReportRequest(analyticsResults))
	history := assignmentRaces{ctx: ctx, pool: pool}
	before := history.history(t)

	for _, tc := range []struct {
		name, origin, contentType string
		cookie                    *http.Cookie
		status                    int
	}{
		{"Anonymous", questionOrigin, "application/json", nil, 401},
		{"Portal", questionOrigin, "application/json", p.client.cookie, 401},
		{"PortalToken", questionOrigin, "application/json", &http.Cookie{Name: "lms_session", Value: p.client.cookie.Value}, 401},
		{"Origin", "https://other.invalid", "application/json", admin.cookie, 403},
		{"ContentType", questionOrigin, "text/plain", admin.cookie, 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(ctx, "POST", analyticsReportPath, strings.NewReader(string(body)))
			r.Header.Set("Content-Type", tc.contentType)
			r.Header.Set("Origin", tc.origin)
			if tc.cookie != nil {
				r.AddCookie(tc.cookie)
			}
			w := httptest.NewRecorder()
			admin.handler.ServeHTTP(w, r)
			checkPlayError(t, w, tc.status, map[string]string{"error": http.StatusText(tc.status)})
		})
	}
	denied := analyticsHandler(pool, &fakeStore{u: user{Role: "employee"}})
	checkPlayError(t, questionRequest(denied, "POST", analyticsReportPath, string(body)), 403, map[string]string{"error": "Forbidden"})
	if w := admin.request(ctx, "GET", analyticsReportPath, nil); w.Code != 405 {
		t.Fatalf("чтение разрешено методом GET: HTTP %d", w.Code)
	}
	if w := admin.request(ctx, "POST", "/portal/test-analytics/report", body); w.Code != 404 {
		t.Fatalf("маршрут аналитики доступен в Portal: HTTP %d", w.Code)
	}
	for _, tc := range []struct{ fields, field string }{
		{`"report":"results","filters":{"statuses":["completed"]}`, "filters.statuses"},
		{`"report":"results","sort":{"field":"grade DESC, 1","direction":"asc"}`, "sort.field"},
		{`"report":"assignments","filters":{"has_due":false,"due_at":{"from":"2026-01-01T00:00:00Z"}}`, "filters.due_at"},
		{`"report":"results","filters":{"credited":false}`, "filters.credited"},
		{`"report":"results","report":"results"`, "report"},
	} {
		w := admin.request(ctx, "POST", analyticsReportPath, []byte(analyticsBody(tc.fields)))
		checkQuestionHTTPError(t, w, 400, analyticsValidationFailed, tc.field)
	}
	out := admin.request(ctx, "POST", analyticsReportPath, body)
	page := questionResult[analyticsResponse[analyticsGroup]](t, out, 200)
	checkBuilderJSON(t, page, out.Body.String())
	if page.Total != 1 || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("отчёт: %s", out.Body)
	}
	for _, secret := range []string{p.owner, p.id, p.testID, p.client.login, admin.login, admin.cookie.Value, "invalidation_reason", "answer", "actor_login"} {
		if strings.Contains(out.Body.String(), secret) {
			t.Fatalf("посторонние данные в отчёте: %s", out.Body)
		}
	}
	p.exec(t, "DELETE FROM auth_sessions WHERE account_id=(SELECT id FROM accounts WHERE login=$1)", admin.login)
	checkPlayError(t, admin.request(ctx, "POST", analyticsReportPath, body), 401, map[string]string{"error": "Unauthorized"})
	if before != history.history(t) {
		t.Fatal("чтение аналитики изменило назначения, попытки, ответы или журнал операций")
	}
}
