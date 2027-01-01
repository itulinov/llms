package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type fakeStore struct {
	err    error
	u      user
	hash   string
	active bool
}

func (f *fakeStore) credentials(context.Context, string) (user, string, bool, error) {
	return f.u, f.hash, f.active, f.err
}
func (f *fakeStore) session(context.Context, []byte) (user, error)               { return f.u, f.err }
func (f *fakeStore) create(context.Context, string, []byte, time.Duration) error { return f.err }
func (f *fakeStore) revoke(context.Context, []byte) error                        { return f.err }
func TestHTTP(t *testing.T) {
	h, _ := hashPassword("valid-password-123")
	f := &fakeStore{u: user{ID: "test", Login: "admin", Role: "admin"}, hash: h, active: true}
	origin, _ := canonicalOrigin("http://localhost:8082")
	a := &authService{store: f, config: authConfig{ttl: time.Hour, origins: map[string]bool{origin: true}}, limiter: newLimiter(), dummy: h}
	mux := http.NewServeMux()
	a.register(mux)
	handler := a.csrf(mux)
	call := func(method, path, body string, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "/auth/login", `{"login":"admin","password":"valid-password-123"}`, nil, ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := call("POST", "/auth/login", `{"login":"ADMIN","password":"valid-password-123"}`, nil, "http://localhost:8082")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.Path != "/" {
		t.Fatal(cookie)
	}
	if w := call("GET", "/auth/me", "", cookie, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	f.u.Role = "employee"
	if w := call("GET", "/admin/health", "", cookie, ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
	f.err = pgx.ErrNoRows
	if w := call("GET", "/auth/me", "", cookie, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	f.err = errors.New("db down")
	if w := call("GET", "/auth/me", "", cookie, ""); w.Code != 503 {
		t.Fatal(w.Code)
	}
	w = call("POST", "/auth/logout", "", cookie, "http://localhost:8082")
	if w.Code != 503 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal(w.Code)
	}
	f.err = nil
	w = call("POST", "/auth/logout", "", nil, "http://localhost:8082")
	if w.Code != 204 || w.Body.Len() != 0 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal(w.Code)
	}
}
func TestConcurrentLimiter(t *testing.T) {
	l := newLimiter()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := []uint64{}
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if id, ok := l.reserve("ip", "unknown"); ok {
				mu.Lock()
				ids = append(ids, id)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(ids) != 5 {
		t.Fatal(len(ids))
	}
	l.release("unknown", ids[0])
	if _, ok := l.reserve("ip", "unknown"); !ok {
		t.Fatal("own reservation not released")
	}
	if _, ok := l.reserve("ip", "unknown"); ok {
		t.Fatal("other reservations reset")
	}
}
func TestOrigins(t *testing.T) {
	a, _ := canonicalOrigin("HTTP://LOCALHOST:80")
	b, _ := canonicalOrigin("http://localhost")
	if a != b {
		t.Fatal(a, b)
	}
	for _, s := range []string{"null", "http://host/path", "http://user@host", "https://host?x"} {
		if _, e := canonicalOrigin(s); e == nil {
			t.Fatal(s)
		}
	}
}
func TestConfig(t *testing.T) {
	t.Setenv("AUTH_ALLOWED_ORIGINS", "")
	if _, e := loadAuthConfig(); e == nil {
		t.Fatal("empty origins")
	}
	t.Setenv("AUTH_ALLOWED_ORIGINS", "http://localhost:8082")
	t.Setenv("AUTH_SESSION_TTL", "12h")
	t.Setenv("AUTH_COOKIE_SECURE", "false")
	t.Setenv("AUTH_TRUSTED_PROXIES", "127.0.0.0/8")
	c, e := loadAuthConfig()
	if e != nil {
		t.Fatal(e)
	}
	a := authService{config: c}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:123"
	r.Header.Set("X-Forwarded-For", "198.51.100.5, 127.0.0.2")
	if a.clientIP(r) != "198.51.100.5" {
		t.Fatal(a.clientIP(r))
	}
	r.RemoteAddr = "192.0.2.1:123"
	if a.clientIP(r) != "192.0.2.1" {
		t.Fatal("untrusted forwarded header")
	}
}

func TestLimiterExpiryAndCapacity(t *testing.T) {
	l := newLimiter()
	for i := 0; i < 10000; i++ {
		l.ips[string(rune(i))] = []attempt{{1, time.Now()}}
	}
	if _, ok := l.reserve("new-ip", "login"); ok {
		t.Fatal("capacity bypass")
	}
	l.ips = map[string][]attempt{"old": {{1, time.Now().Add(-6 * time.Minute)}}}
	l.logins["login"] = []attempt{{1, time.Now().Add(-6 * time.Minute)}}
	if _, ok := l.reserve("new-ip", "login"); !ok {
		t.Fatal("expiry failed")
	}
}

type failingCreateStore struct{ fakeStore }

func (f *failingCreateStore) create(context.Context, string, []byte, time.Duration) error {
	return errors.New("database unavailable")
}
func TestCreateSessionFailure(t *testing.T) {
	h, _ := hashPassword("valid-password-123")
	f := &failingCreateStore{fakeStore{u: user{ID: "test"}, hash: h, active: true}}
	a := authService{store: f, limiter: newLimiter(), dummy: h}
	r := httptest.NewRequest("POST", "/auth/login", strings.NewReader(`{"login":"admin","password":"valid-password-123"}`))
	w := httptest.NewRecorder()
	a.login(w, r)
	if w.Code != 503 || len(w.Result().Cookies()) != 0 {
		t.Fatal(w.Code, w.Header())
	}
}

func TestCSRFCardBodyLimits(t *testing.T) {
	const origin = "http://localhost:8082"
	const card = "/admin/questions/" + answerID1
	const assignment = portalPlayerPath + "/" + answerID1
	a := authService{config: authConfig{origins: map[string]bool{origin: true}}}
	handler := a.csrf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || int64(len(body)) != r.ContentLength {
			t.Fatalf("Тело запроса изменилось, прочитано %d из %d байт, ошибка %v", len(body), r.ContentLength, err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, tc := range []struct {
		method, path string
		limit        int
	}{
		{"POST", "/admin/questions", 1 << 20},
		{"PUT", card, 1 << 20},
		{"POST", "/admin/tests", 1 << 20},
		{"PUT", builderCardPath, 1 << 20},
		{"POST", builderCardPath + "/publish", 1 << 20},
		{"POST", builderCardPath + "/preview", 1 << 20},
		{"POST", "/admin/test-assignments/bulk-preview?limit=50", 1 << 20},
		{"POST", "/admin/test-assignments/bulk", 1 << 20},
		{"POST", "/admin/test-analytics/summary", 64 << 10},
		{"POST", "/admin/test-analytics/report", 64 << 10},
		{"POST", "/admin/test-analytics/details", 64 << 10},
		{"POST", "/admin/test-analytics/options", 64 << 10},
		{"POST", "/admin/test-analytics/export", 64 << 10},
		{"POST", "/admin/test-analytics", 8192},
		{"PUT", "/admin/test-analytics/report", 8192},
		{"DELETE", "/admin/test-analytics/export", 8192},
		{"POST", "/admin/test-analytics/report/", 8192},
		{"POST", "/admin/test-analytics/report/extra", 8192},
		{"POST", "/admin/test-analytics/export-extra", 8192},
		{"POST", "/admin/test-analytics%2Fsummary", 8192},
		{"POST", "/admin/test-analytics/%64etails", 8192},
		{"POST", "/portal/test-analytics/options", 8192},
		{"PUT", "/admin/test-assignments/bulk", 8192},
		{"DELETE", "/admin/test-assignments/bulk-preview", 8192},
		{"POST", "/admin/test-assignments/bulk/", 8192},
		{"POST", "/admin/test-assignments/bulk-preview/extra", 8192},
		{"POST", "/admin/test-assignments/bulk-extra", 8192},
		{"POST", "/admin/test-assignments%2Fbulk", 8192},
		{"POST", "/admin/test-assignments/%62ulk-preview", 8192},
		{"POST", "/admin/test-assignments", 8192},
		{"PUT", "/admin/test-assignments/" + answerID1, 8192},
		{"POST", "/admin/test-assignments/" + answerID1 + "/extend", 8192},
		{"POST", "/admin/test-assignments/" + answerID1 + "/cancel", 8192},
		{"POST", "/admin/test-assignments/" + answerID1 + "/reassign", 8192},
		{"POST", "/portal/tests/" + answerID1 + "/self-assign", 8192},
		{"POST", assignment + "/play", 1 << 20},
		{"POST", assignment + "/play?q=1", 1 << 20},
		{"PUT", assignment + "/play", 8192},
		{"DELETE", assignment + "/play", 8192},
		{"POST", portalPlayerPath + "/bad/play", 8192},
		{"POST", assignment, 8192},
		{"POST", assignment + "/play/", 8192},
		{"POST", assignment + "/play/extra", 8192},
		{"POST", assignment + "/play-extra", 8192},
		{"POST", assignment + "%2Fplay", 8192},
		{"POST", assignment + "/%70lay", 8192},
		{"POST", portalPlayerPath + "/%34" + answerID1[1:] + "/play", 8192},
		{"POST", "/admin/tests/bad/publish", 8192},
		{"POST", "/admin/tests/question-options/preview", 8192},
		{"POST", builderCardPath + "/publish/", 8192},
		{"POST", builderCardPath + "/preview/start", 8192},
		{"POST", builderCardPath + "/publish-extra", 8192},
		{"POST", builderCardPath + "%2Fpublish", 8192},
		{"POST", builderCardPath + "/versions/1/restore", 8192},
		{"PUT", builderCardPath + "/publish", 8192},
		{"DELETE", builderCardPath + "/preview", 8192},
		{"POST", "/admin/tests-extra", 8192},
		{"POST", builderCardPath, 8192},
		{"PUT", "/admin/tests", 8192},
		{"PUT", optionsPath, 8192},
		{"PUT", builderCardPath + "/items", 8192},
		{"POST", "/auth/login", 8192},
		{"POST", "/admin/collaborators", 8192},
		{"PUT", "/admin/orgs/" + answerID1, 8192},
		{"POST", "/admin/questions-extra", 8192},
		{"POST", card, 8192},
		{"PUT", "/admin/questions", 8192},
		{"PUT", card + "/tests", 8192},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			for size, want := range map[int]int{tc.limit: 204, tc.limit + 1: 413} {
				body := `"` + strings.Repeat("x", size-2) + `"`
				r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(body))
				r.Header.Set("Origin", origin)
				r.Header.Set("Content-Type", "application/json; charset=utf-8")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != want {
					t.Errorf("%d байт, HTTP %d, ожидался %d", size, w.Code, want)
				}
			}
		})
	}

	for _, tc := range []struct {
		origin, contentType, body string
		want                      int
	}{
		{"", "application/json", "{}", 403},
		{"http://localhost:8081", "application/json", "{}", 403},
		{origin, "text/plain", "{}", 415},
		{origin, "application/json", "\xff", 400},
	} {
		for _, path := range []string{"/admin/questions", "/admin/test-analytics/report"} {
			r := httptest.NewRequest("POST", path, strings.NewReader(tc.body))
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			r.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("%s, Origin %q, Content-Type %q, HTTP %d, ожидался %d", path, tc.origin, tc.contentType, w.Code, tc.want)
			}
		}
	}
}
