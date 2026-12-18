package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testSplitAccess(t *testing.T, pool *pgxpool.Pool) {
	ctx := context.Background()
	hash, err := hashPassword("admin-password-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO accounts(login,password_hash,role) VALUES('same',$1,'admin'),('other',$1,'admin')`, hash); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM accounts WHERE login IN ('same','other')")
	mux := http.NewServeMux()
	admin := &authService{store: pgAuthStore{pool}, config: authConfig{ttl: time.Hour}, limiter: newLimiter(), dummy: hash}
	portal := &authService{portal: true, store: portalStore{pool}, config: admin.config, limiter: newLimiter(), dummy: hash}
	admin.register(mux)
	portal.register(mux)
	registerEmployees(mux, admin, pool)
	type obj = map[string]any
	request := func(method, path string, body obj, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	expect := func(want int, w *httptest.ResponseRecorder) obj {
		t.Helper()
		if w.Code != want {
			t.Fatalf("expected %d, got %d: %s", want, w.Code, w.Body.String())
		}
		var out obj
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	login := func(prefix, name, password string) *http.Cookie {
		t.Helper()
		w := request("POST", prefix+"/login", obj{"login": name, "password": password})
		expect(200, w)
		return w.Result().Cookies()[0]
	}
	a := login("/auth", "same", "admin-password-1")
	b := login("/auth", "other", "admin-password-1")
	create := obj{"login": "same", "lastname": "Связь", "portal_password": "portal-password-1"}
	id := expect(201, request("POST", "/admin/collaborators", create, a))["id"].(string)
	path := "/admin/collaborators/" + id
	p := login("/portal/auth", "SAME", "portal-password-1")
	expect(401, request("POST", "/auth/login", obj{"login": "same", "password": "portal-password-1"}))
	expect(401, request("POST", "/portal/auth/login", obj{"login": "same", "password": "admin-password-1"}))
	expect(401, request("GET", "/admin/health", nil, p))
	expect(401, request("GET", "/portal/auth/me", nil, a))
	expect(200, request("GET", "/portal/auth/me", nil, p, a))
	expect(204, request("POST", "/portal/auth/logout", nil, p, a))
	expect(200, request("GET", "/auth/me", nil, p, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	p = login("/portal/auth", "same", "portal-password-1")
	account := func(name string) obj {
		return expect(200, request("GET", "/admin/accounts/by-login?login="+name, nil, b))
	}
	link := func(user obj, target any) *httptest.ResponseRecorder {
		return request("PUT", "/admin/accounts/"+user["id"].(string)+"/collaborator", obj{"collaborator_id": target, "updated_at": user["updated_at"]}, b)
	}
	one, two := account("same"), account("other")
	results := make(chan int, 2)
	for _, u := range []obj{one, two} {
		go func(user obj) { results <- link(user, id).Code }(u)
	}
	x, y := <-results, <-results
	if !(x == 200 && y == 409 || x == 409 && y == 200) {
		t.Fatal("concurrent links", x, y)
	}
	if u := account("other"); u["collaborator_id"] != nil {
		expect(200, link(u, nil))
		expect(200, link(one, id))
	}
	if got := expect(200, request("GET", path, nil, b)); got["account"].(obj)["login"] != "same" || got["portal_password"] != nil {
		t.Fatal("employee relation", got)
	}
	expect(409, link(one, nil))
	expect(409, link(account("other"), id))
	candidates := expect(200, request("GET", "/admin/collaborators?available_for="+two["id"].(string)+"&q=Связь", nil, b))
	if candidates["total"] != float64(0) {
		t.Fatal("occupied candidate", candidates)
	}
	update := func(dismiss bool) {
		saved := expect(200, request("GET", path, nil, b))
		expect(200, request("PUT", path, obj{"lastname": "Связь", "updated_at": saved["updated_at"], "is_dismiss": dismiss}, b))
	}
	update(true)
	expect(401, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	expect(200, request("GET", "/auth/me", nil, b))
	update(false)
	expect(401, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	login("/auth", "same", "admin-password-1")
	p = login("/portal/auth", "same", "portal-password-1")
	saved := expect(200, request("GET", path, nil, b))
	expect(200, request("PUT", path, obj{"lastname": "Связь", "updated_at": saved["updated_at"], "portal_password": "portal-password-2"}, b))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	expect(401, request("POST", "/portal/auth/login", obj{"login": "same", "password": "portal-password-1"}))
	login("/portal/auth", "same", "portal-password-2")
	update(true)
	expect(200, link(account("same"), nil))
	expect(409, link(account("other"), id))
	update(false)
	update(true)
	expect(200, request("GET", "/auth/me", nil, b))
	update(false)
	if account("same")["is_active"] != false {
		t.Fatal("detaching must not re-enable account")
	}
}
