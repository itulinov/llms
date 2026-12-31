package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
	if _, err = pool.Exec(ctx, `INSERT INTO accounts(login,password_hash,role) VALUES('same',$1,'admin')`, hash); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM accounts WHERE login IN ('same','other','first.link','second.link')")
	mux := http.NewServeMux()
	admin := &authService{store: pgAuthStore{pool}, config: authConfig{ttl: time.Hour}, limiter: newLimiter(), dummy: hash}
	portal := &authService{portal: true, store: portalStore{pool}, config: admin.config, limiter: newLimiter(), dummy: hash}
	admin.register(mux)
	portal.register(mux)
	registerSelfAssignments(mux, portal, newAssignmentStore(pool))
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
	const accounts = "/admin/accounts"
	newAdmin := obj{"login": " Other ", "password": "admin-password-1"}
	expect(401, request("POST", accounts, newAdmin))
	expect(400, request("POST", accounts, obj{"login": "bad name", "password": "admin-password-1"}, a))
	expect(400, request("POST", accounts, obj{"login": "other", "password": "short"}, a))
	expect(400, request("POST", accounts, obj{"login": "other", "password": "admin-password-1", "role": "admin"}, a))
	created := expect(201, request("POST", accounts, newAdmin, a))
	if created["login"] != "other" || created["is_active"] != true || created["role"] != "admin" || created["collaborator_id"] != nil || len(created) != 8 {
		t.Fatal("new admin", created)
	}
	if conflict := expect(409, request("POST", accounts, obj{"login": "OTHER", "password": "another-password"}, a)); conflict["error"] != "account_login_taken" {
		t.Fatal(conflict)
	}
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
	const selfPath = "/portal/tests/" + answerID1 + "/self-assign"
	expect(401, request("GET", selfOptionsPath, nil, a))
	expect(401, request("POST", selfPath, nil, a))
	expect(200, request("GET", selfOptionsPath, nil, a, p))
	expect(204, request("POST", "/portal/auth/logout", nil, p, a))
	expect(200, request("GET", "/auth/me", nil, p, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	expect(401, request("POST", selfPath, nil, p, a))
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
	setActive := func(user obj, active bool) *httptest.ResponseRecorder {
		return request("PUT", accounts+"/"+user["id"].(string), obj{
			"is_active": active, "collaborator_id": user["collaborator_id"], "updated_at": user["updated_at"],
		}, b)
	}
	before := account("same")
	blocked := expect(200, setActive(before, false))
	if blocked["is_active"] != false || blocked["collaborator_id"] != id {
		t.Fatal(blocked)
	}
	expect(401, request("GET", "/auth/me", nil, a))
	expect(200, request("GET", "/portal/auth/me", nil, p))
	expect(200, request("GET", selfOptionsPath, nil, p))
	if expect(409, setActive(account("other"), false))["error"] != "last_active_admin" {
		t.Fatal("last admin")
	}
	expect(409, setActive(before, true))
	expect(200, setActive(blocked, true))
	expect(401, request("GET", "/auth/me", nil, a))
	a = login("/auth", "same", "admin-password-1")
	expect(401, request("POST", accounts, newAdmin, p))
	freeID := expect(201, request("POST", "/admin/collaborators", obj{"lastname": "Кандидат", "login": "candidate.initial"}, b))["id"].(string)
	available := expect(200, request("GET", "/admin/collaborators?available_for=new&q=Кандидат", nil, b))
	if available["total"] != float64(1) {
		t.Fatal(available)
	}
	responses := make(chan *httptest.ResponseRecorder, 2)
	for _, name := range []string{"first.link", "second.link"} {
		go func() {
			responses <- request("POST", accounts, obj{"login": name, "password": "first-password", "collaborator_id": freeID, "is_active": false}, b)
		}()
	}
	success, conflict := <-responses, <-responses
	if success.Code != 201 {
		success, conflict = conflict, success
	}
	linked := expect(201, success)
	if linked["is_active"] != false || linked["collaborator_id"] != freeID || linked["fullname"] != "Кандидат" {
		t.Fatal(linked)
	}
	if expect(409, conflict)["error"] != "employee_linked" {
		t.Fatal("missing employee conflict")
	}
	available = expect(200, request("GET", "/admin/collaborators?available_for=new&q=Кандидат", nil, b))
	if available["total"] != float64(0) {
		t.Fatal(available)
	}
	expect(409, link(account("other"), id))
	candidates := expect(200, request("GET", "/admin/collaborators?available_for="+two["id"].(string)+"&q=Связь", nil, b))
	if candidates["total"] != float64(0) {
		t.Fatal("occupied candidate", candidates)
	}
	update := func(dismiss bool) {
		saved := expect(200, request("GET", path, nil, b))
		expect(200, request("PUT", path, obj{"lastname": "Связь", "updated_at": saved["updated_at"], "is_dismiss": dismiss}, b))
	}
	changePassword := func(target obj, password string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		return request("PUT", accounts+"/"+target["id"].(string)+"/password", obj{
			"password": password, "updated_at": target["updated_at"],
		}, cookies...)
	}
	target := account("same")
	const replacement = "replacement-password"
	expect(401, changePassword(target, replacement))
	expect(401, changePassword(target, replacement, p))
	expect(403, changePassword(target, replacement, a))
	self := account("other")
	self["id"] = strings.ToUpper(self["id"].(string))
	expect(403, changePassword(self, replacement, b))
	expect(400, changePassword(target, "short", b))
	expect(400, changePassword(target, strings.Repeat("я", 129), b))
	expect(200, request("GET", "/auth/me", nil, a))
	second := login("/auth", "same", "admin-password-1")
	result := expect(200, changePassword(target, replacement, b))
	after := account("same")
	if len(result) != 1 || result["updated_at"] == nil || after["updated_at"] == target["updated_at"] ||
		after["collaborator_id"] != id || after["is_active"] != true {
		t.Fatal("password change", result, after)
	}
	expect(409, changePassword(target, "stale-password", b))
	expect(401, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/auth/me", nil, second))
	expect(200, request("GET", "/portal/auth/me", nil, p))
	expect(401, request("POST", "/auth/login", obj{"login": "same", "password": "admin-password-1"}))
	a = login("/auth", "same", replacement)
	update(true)
	if expect(409, setActive(account("same"), true))["error"] != "employee_dismissed" {
		t.Fatal("dismissed account reactivation")
	}
	if expect(409, request("POST", accounts, obj{"login": "dismissed", "password": "admin-password-1", "collaborator_id": id}, b))["error"] != "employee_dismissed" {
		t.Fatal("dismissed")
	}
	expect(401, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	expect(401, request("GET", selfOptionsPath, nil, p, b))
	expect(401, request("POST", selfPath, nil, p, b))
	expect(200, request("GET", "/auth/me", nil, b))
	expect(200, changePassword(account("same"), "after-dismissal", b))
	if account("same")["is_active"] != false {
		t.Fatal("password change activated dismissed account")
	}
	update(false)
	expect(401, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	a = login("/auth", "same", "after-dismissal")
	p = login("/portal/auth", "same", "portal-password-1")
	saved := expect(200, request("GET", path, nil, b))
	passwordPath := path + "/password"
	change := obj{"password": "portal-password-2", "updated_at": saved["updated_at"]}
	expect(401, request("PUT", passwordPath, change))
	expect(401, request("PUT", passwordPath, change, p))
	expect(403, request("PUT", passwordPath, change, a))
	expect(403, request("PUT", path, obj{"lastname": "Связь", "updated_at": saved["updated_at"], "portal_password": "portal-password-2"}, a))
	expect(400, request("PUT", passwordPath, obj{"password": "short", "updated_at": saved["updated_at"]}, b))
	expect(200, request("GET", "/portal/auth/me", nil, p))
	changed := expect(200, request("PUT", passwordPath, change, b))
	if len(changed) != 2 || changed["updated_by"] != "other" || changed["updated_at"] == nil {
		t.Fatal("employee password metadata", changed)
	}
	expect(409, request("PUT", passwordPath, change, b))
	expect(200, request("GET", "/auth/me", nil, a))
	expect(401, request("GET", "/portal/auth/me", nil, p))
	expect(401, request("POST", "/portal/auth/login", obj{"login": "same", "password": "portal-password-1"}))
	login("/portal/auth", "same", "portal-password-2")
	update(true)
	dismissed := expect(200, request("GET", path, nil, b))
	expect(200, request("PUT", passwordPath, obj{"password": "portal-password-3", "updated_at": dismissed["updated_at"]}, b))
	expect(401, request("POST", "/portal/auth/login", obj{"login": "same", "password": "portal-password-3"}))
	candidatePath := "/admin/collaborators/" + freeID
	candidate := expect(200, request("GET", candidatePath, nil, b))
	expect(200, request("PUT", candidatePath, obj{"lastname": "Кандидат", "login": nil, "updated_at": candidate["updated_at"]}, b))
	candidate = expect(200, request("GET", candidatePath, nil, b))
	if expect(409, request("PUT", candidatePath+"/password", obj{"password": "candidate-password", "updated_at": candidate["updated_at"]}, b))["error"] != "portal_login_required" {
		t.Fatal("missing portal login")
	}
	expect(200, request("PUT", candidatePath, obj{"lastname": "Кандидат", "login": "candidate", "updated_at": candidate["updated_at"]}, b))
	candidate = expect(200, request("GET", candidatePath, nil, b))
	expect(200, request("PUT", candidatePath+"/password", obj{"password": "candidate-password", "updated_at": candidate["updated_at"]}, b))
	login("/portal/auth", "candidate", "candidate-password")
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
