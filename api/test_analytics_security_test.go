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

// Сверяем полные строки вместе с документами, таймерами, редакциями,
// журналами команд и операций. Включаем и публикации без назначений.
func analyticsHistory(t *testing.T, ctx context.Context, pool *pgxpool.Pool) string {
	t.Helper()
	var state string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(v ORDER BY id) FROM test_versions v),
		(SELECT jsonb_agg(o ORDER BY id) FROM test_assignment_operations o),
		`+assignmentHistorySQL+`)::text`).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func testAnalyticsSecurity(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	p, _ := completedResult(t, db)
	again := assignmentReassignInput{Revision: p.out.Revision, assignmentVersion: p.version}
	next := assignmentAccepted(t, assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, again)(ctx))
	active := *p
	active.open(t, next.AssignmentID)
	active.send(t, attemptCommand{action: startAttempt})
	admin := analyticsClient{c.questionAdmin, ctx}
	admin.handler = analyticsHandler(pool, pgAuthStore{pool})
	before := analyticsHistory(t, ctx, pool)

	summary := analyticsReportRequest(analyticsSummary)
	summary.Interval = "year"
	details := analyticsReportRequest(analyticsEvents)
	details.Metric, details.DetailPart = "submitted", "records"
	export := analyticsReportRequest(analyticsResults)
	export.Format = "csv"
	export.Filters.CollaboratorIDs = []string{p.owner}
	body := builderJSON(t, analyticsReportRequest(analyticsResults))
	routes := []struct {
		path string
		body []byte
	}{
		{analyticsReportPath, body},
		{analyticsSummaryPath, builderJSON(t, summary)},
		{analyticsOptionsPath, builderJSON(t, analyticsRequest{Report: analyticsEmployees})},
		{analyticsDetailsPath, builderJSON(t, details)},
		{analyticsExportPath, builderJSON(t, export)},
	}
	for _, route := range routes {
		t.Run(strings.TrimPrefix(route.path, testAnalyticsPath+"/"), func(t *testing.T) {
			checkAnalyticsAccess(t, ctx, pool, admin.questionAdmin, p.client.cookie, route.path, route.body)
		})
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
	t.Run("Personal", func(t *testing.T) {
		w := admin.request(ctx, "POST", analyticsExportPath, builderJSON(t, export))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "filters.collaborator_count") {
			t.Fatalf("нет обезличенного описания фильтра: HTTP %d %s", w.Code, w.Body)
		}
		for _, secret := range []string{p.owner, p.id, p.client.login, admin.login, admin.cookie.Value, "Сотрудник", "invalidation_reason", "actor_login"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("в агрегированный CSV попали персональные или служебные данные")
			}
		}
		for _, in := range []analyticsRequest{analyticsReportRequest(analyticsEmployees), details} {
			in.Format = "csv"
			w := admin.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
			checkQuestionHTTPError(t, w, 400, analyticsValidationFailed, "include_personal_data")
		}
	})
	t.Run("History", func(t *testing.T) {
		for _, report := range []analyticsReport{analyticsAssignments, analyticsTests, analyticsPublications,
			analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions} {
			admin.page(t, analyticsReportRequest(report), 2)
		}
		admin.page(t, analyticsReportRequest(analyticsAttempts), 3)
		admin.page(t, analyticsReportRequest(analyticsSections), 1)
		questions := admin.page(t, analyticsReportRequest(analyticsQuestions), 1)
		if len(questions.Items) != 1 {
			t.Fatal("в засчитанной попытке ожидался один вопрос")
		}
		dist := analyticsReportRequest(analyticsDistribution)
		dist.Filters.QuestionIDs = []string{questions.Items[0].Selection.QuestionID}
		dist.Filters.QuestionRevision = questions.Items[0].Selection.QuestionRevision
		admin.page(t, dist, 1)
		admin.page(t, analyticsReportRequest(analyticsEvents), 1)
		dynamics := analyticsReportRequest(analyticsDynamics)
		dynamics.Interval, dynamics.Metric = "year", "completed"
		admin.calendar(t, dynamics)
	})
	// При деактивации токен остаётся в БД. После восстановления той же
	// учётной записи отдельно проверяем отзыв действующей сессии.
	checkSession := func(t *testing.T, allowed bool) {
		t.Helper()
		for _, route := range routes {
			w := admin.request(ctx, "POST", route.path, route.body)
			if !allowed {
				checkPlayError(t, w, 401, map[string]string{"error": "Unauthorized"})
			} else if w.Code != 200 {
				t.Fatalf("%s: HTTP %d %s", route.path, w.Code, w.Body)
			}
		}
	}
	t.Run("Deactivated", func(t *testing.T) {
		p.exec(t, "UPDATE accounts SET is_active=false WHERE login=$1", admin.login)
		checkSession(t, false)
		p.exec(t, "UPDATE accounts SET is_active=true WHERE login=$1", admin.login)
		checkSession(t, true)
	})
	t.Run("Revoked", func(t *testing.T) {
		p.exec(t, "DELETE FROM auth_sessions WHERE account_id=(SELECT id FROM accounts WHERE login=$1)", admin.login)
		checkSession(t, false)
	})
	if before != analyticsHistory(t, ctx, pool) {
		t.Fatal("чтение аналитики изменило публикации, назначения, историю прохождения или журнал операций")
	}
}

func checkAnalyticsAccess(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin, portal *http.Cookie, path string, body []byte) {
	t.Helper()
	if w := admin.request(ctx, "POST", path, body); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("запрос администратора: HTTP %d %s", w.Code, w.Body)
	}
	for _, tc := range []struct {
		name, origin, contentType string
		cookie                    *http.Cookie
		status                    int
	}{
		{"Anonymous", questionOrigin, "application/json", nil, 401},
		{"Portal", questionOrigin, "application/json", portal, 401},
		{"PortalToken", questionOrigin, "application/json", &http.Cookie{Name: admin.cookie.Name, Value: portal.Value}, 401},
		{"Origin", "https://other.invalid", "application/json", admin.cookie, 403},
		{"ContentType", questionOrigin, "text/plain", admin.cookie, 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(string(body)))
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
	// Ограничение accounts.role допускает только admin, поэтому другую
	// роль подставляем на границе authStore перед настоящим RequireRole.
	denied := analyticsHandler(pool, &fakeStore{u: user{Role: "employee"}})
	checkPlayError(t, questionRequest(denied, "POST", path, string(body)), 403, map[string]string{"error": "Forbidden"})
	if w := admin.request(ctx, "GET", path, nil); w.Code != 405 {
		t.Fatalf("чтение разрешено методом GET: HTTP %d", w.Code)
	}
	if w := admin.request(ctx, "POST", strings.Replace(path, "/admin/", "/portal/", 1), body); w.Code != 404 {
		t.Fatalf("маршрут аналитики доступен в Portal: HTTP %d", w.Code)
	}
}
