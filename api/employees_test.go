package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEmployeeValidation(t *testing.T) {
	for _, e := range []employeeInput{{Lastname: ""}, {Lastname: "Иванов", Email: ptr("invalid")}, {Lastname: "Иванов", HireDate: ptr("2026-02-30")}, {Lastname: "Иванов", HireDate: ptr("2026-11-10"), DismissDate: ptr("2026-10-01")}} {
		if e.validate() {
			t.Fatal(e)
		}
	}
	e := employeeInput{Lastname: " Иванов ", Firstname: ptr(" ")}
	if !e.validate() || e.Lastname != "Иванов" || e.Firstname != nil {
		t.Fatal(e)
	}
}
func TestEmployeePersonalFields(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"lastname":"Иванов"}`, true},
		{`{"lastname":"Иванов","sex":"female","birth_date":"2000-02-29"}`, true},
		{`{"lastname":"Иванов","sex":"","birth_date":null}`, true},
		{`{"lastname":"Иванов","sex":"legacy"}`, false},
		{`{"lastname":"Иванов","birth_date":"2001-02-29"}`, false},
		{`{"lastname":"Иванов","sex":12}`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			var input employeeInput
			if err := json.Unmarshal([]byte(tc.body), &input); err != nil {
				t.Fatal(err)
			}
			if input.validate() != tc.valid {
				t.Fatal("неожиданный результат проверки")
			}
		})
	}
}

func TestAccountLookupAccess(t *testing.T) {
	store := &fakeStore{u: user{Role: "employee"}}
	mux := http.NewServeMux()
	registerEmployees(mux, &authService{store: store}, nil)
	for _, tc := range []struct {
		role, path string
		want       int
	}{
		{"", "/by-login?login=admin", 401},
		{"employee", "/by-login?login=admin", 403},
		{"admin", "/by-login", 400},
		{"", "", 401},
		{"employee", "", 403},
		{"admin", "?limit=101", 400},
		{"admin", "?offset=-1", 400},
		{"admin", "/by-login?login=bad%20login", 400},
	} {
		store.u.Role = tc.role
		r := httptest.NewRequest("GET", "/admin/accounts"+tc.path, nil)
		if tc.role != "" {
			r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("role %q query %q: got %d, want %d", tc.role, tc.path, w.Code, tc.want)
		}
	}
}

func ptr(s string) *string { return &s }
func testEmployeeLifecycle(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	sessionStore := &fakeStore{u: user{Role: "admin", Login: "Creator"}}
	a := &authService{store: sessionStore}
	mux := http.NewServeMux()
	registerEmployees(mux, a, pool)
	call := func(method, path string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	for _, invalid := range []map[string]any{
		{"lastname": "Иванов"}, {"lastname": "Иванов", "login": nil},
		{"lastname": "Иванов", "login": ""}, {"lastname": "Иванов", "login": "   "},
		{"lastname": "  ", "login": "staff"},
	} {
		if code, _ := call("POST", "/admin/collaborators", invalid); code != http.StatusBadRequest {
			t.Fatal("missing employee fields", invalid, code)
		}
	}
	input := map[string]any{"lastname": "Ёлкин_%", "email": "test@example.org", "is_dismiss": false, "sex": "male", "birth_date": "1986-07-16", "login": " lifecycle.staff "}
	code, out := call("POST", "/admin/collaborators", input)
	if code != 201 {
		t.Fatal(code, out)
	}
	id := out["id"].(string)
	path := "/admin/collaborators/" + id
	defer pool.Exec(ctx, "DELETE FROM collaborators WHERE id=$1", id)
	defer pool.Exec(ctx, "DELETE FROM accounts WHERE collaborator_id=$1", id)
	code, out = call("GET", path, nil)
	if code != 200 || out["sex"] != "male" || out["birth_date"] != "1986-07-16" || out["login"] != "lifecycle.staff" {
		t.Fatal(code, out)
	}
	if code, out := call("POST", "/admin/collaborators", map[string]any{
		"lastname": "Другой", "login": " Lifecycle.Staff",
	}); code != http.StatusConflict || out["error"] != "employee_login_taken" {
		t.Fatal("duplicate login on create", code, out)
	}
	code, other := call("POST", "/admin/collaborators", map[string]any{
		"lastname": "Другой", "login": "another.staff",
	})
	if code != http.StatusCreated {
		t.Fatal(code, other)
	}
	otherID := other["id"].(string)
	defer pool.Exec(ctx, "DELETE FROM collaborators WHERE id=$1", otherID)
	otherPath := "/admin/collaborators/" + otherID
	_, other = call("GET", otherPath, nil)
	created := other["created_at"]
	if created == nil || other["created_by"] != "Creator" || other["updated_by"] != "Creator" {
		t.Fatal("creation metadata", other)
	}
	sessionStore.u.Login = "Editor"
	otherInput := map[string]any{
		"lastname": "Другой", "login": "LIFECYCLE.STAFF", "updated_at": other["updated_at"],
	}
	if code, out := call("PUT", otherPath, otherInput); code != http.StatusConflict || out["error"] != "employee_login_taken" {
		t.Fatal("duplicate login on update", code, out)
	}
	otherInput["login"] = "Another.Staff"
	if code, out := call("PUT", otherPath, otherInput); code != http.StatusOK {
		t.Fatal("existing login of the same employee", code, out)
	}
	_, other = call("GET", otherPath, nil)
	if other["created_at"] != created || other["created_by"] != "Creator" || other["updated_by"] != "Editor" {
		t.Fatal("edit metadata", other)
	}
	if other["login"] != "Another.Staff" {
		t.Fatal(other)
	}
	otherInput["updated_at"] = other["updated_at"]
	otherInput["login"] = "Кадры"
	if code, out := call("PUT", otherPath, otherInput); code != http.StatusOK {
		t.Fatal("renaming login", code, out)
	}
	_, other = call("GET", otherPath, nil)
	if other["login"] != "Кадры" {
		t.Fatal(other)
	}
	if code, out := call("POST", "/admin/collaborators", map[string]any{
		"lastname": "Дубликат", "login": "КАДРЫ",
	}); code != http.StatusConflict || out["error"] != "employee_login_taken" {
		t.Fatal("duplicate Cyrillic login", code, out)
	}
	otherInput["updated_at"] = other["updated_at"]
	otherInput["login"] = " "
	if code, out := call("PUT", otherPath, otherInput); code != http.StatusOK {
		t.Fatal("clearing login", code, out)
	}
	_, other = call("GET", otherPath, nil)
	if other["login"] != nil {
		t.Fatal(other)
	}
	delete(input, "login")
	if _, err := pool.Exec(ctx, "UPDATE collaborators SET sex='legacy' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	delete(input, "sex")
	delete(input, "birth_date")
	_, out = call("GET", path, nil)
	version := out["updated_at"]
	if code, _ := call("POST", path+"/account", nil); code != 404 {
		t.Fatal("obsolete employee account route", code)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role,collaborator_id) VALUES('lifecycle','test','admin',$1)", id); err != nil {
		t.Fatal(err)
	}
	const lookup = "/admin/accounts/by-login?login="
	if status, _ := call("GET", lookup+"missing", nil); status != 404 {
		t.Fatal("missing account", status)
	}
	status, linked := call("GET", lookup+"LifeCycle", nil)
	if status != 200 || linked["login"] != "lifecycle" || linked["collaborator_id"] != id ||
		linked["fullname"] == nil || linked["role"] != "admin" || linked["is_active"] != true ||
		linked["created_at"] == nil || linked["updated_at"] == nil || len(linked) != 8 {
		t.Fatal("linked account", status, linked)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role,is_active) VALUES('author+test','test','admin',false)"); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, "DELETE FROM accounts WHERE login='author+test'")
	status, author := call("GET", lookup+"author%2Btest", nil)
	if status != 200 || author["role"] != "admin" || author["is_active"] != false ||
		author["collaborator_id"] != nil || author["fullname"] != nil || len(author) != 8 {
		t.Fatal("unlinked account", status, author)
	}
	for _, tc := range []struct {
		q             string
		offset, total int
		login         string
	}{
		{"", 0, 2, "author+test"},
		{"", 1, 2, "lifecycle"},
		{"", 2, 2, ""},
		{"AUTHOR+", 0, 1, "author+test"},
		{"ёлкин_%", 0, 1, "lifecycle"},
		{"Администратор", 0, 2, "author+test"},
		{"сотрудник", 0, 0, ""},
		{"ЗАБЛОКИРОВАН", 0, 1, "author+test"},
		{"активен", 0, 1, "lifecycle"},
		{"password_hash", 0, 0, ""},
	} {
		query := url.Values{"limit": {"1"}, "offset": {strconv.Itoa(tc.offset)}, "q": {tc.q}}
		status, result := call("GET", "/admin/accounts?"+query.Encode(), nil)
		items, ok := result["items"].([]any)
		if status != 200 || !ok || result["total"] != float64(tc.total) || len(items) > 1 || (len(items) == 0) != (tc.login == "") {
			t.Fatal("account list", tc, status, result)
		}
		if len(items) > 0 {
			row := items[0].(map[string]any)
			if len(row) != 5 || row["id"] == nil || row["login"] != tc.login || row["role"] == nil ||
				row["is_active"] != (tc.login == "lifecycle") || row["fullname"] != map[string]any{"lifecycle": linked["fullname"]}[tc.login] {
				t.Fatal("account row", tc, row)
			}
		}
	}
	var account string
	pool.QueryRow(ctx, "SELECT id::text FROM accounts WHERE collaborator_id=$1", id).Scan(&account)
	store := pgAuthStore{pool}
	token := make([]byte, 32)
	if err := store.create(ctx, account, token, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET is_active=false WHERE id=$1", account); err != nil {
		t.Fatal(err)
	}
	input["updated_at"] = version
	input["is_dismiss"] = true
	code, _ = call("PUT", path, input)
	if code != 200 {
		t.Fatal("dismiss", code)
	}
	var n int
	pool.QueryRow(ctx, "SELECT count(*) FROM auth_sessions WHERE account_id=$1", account).Scan(&n)
	if n != 0 {
		t.Fatal("sessions survived", n)
	}
	code, _ = call("PUT", path, input)
	if code != 409 {
		t.Fatal("stale version", code)
	}
	_, out = call("GET", path, nil)
	if out["sex"] != "legacy" || out["birth_date"] != "1986-07-16" || out["login"] != "lifecycle.staff" {
		t.Fatal(out)
	}
	input["updated_at"] = out["updated_at"]
	input["sex"] = ""
	input["birth_date"] = nil
	input["is_dismiss"] = false
	code, _ = call("PUT", path, input)
	if code != 200 {
		t.Fatal("restore", code)
	}
	delete(input, "sex")
	delete(input, "birth_date")
	_, out = call("GET", path, nil)
	if out["sex"] != nil || out["birth_date"] != nil {
		t.Fatal(out)
	}
	var active bool
	pool.QueryRow(ctx, "SELECT is_active FROM accounts WHERE id=$1", account).Scan(&active)
	if active {
		t.Fatal("manual block removed")
	}
	code, out = call("GET", "/admin/collaborators?q=%25&status=all&limit=25", nil)
	if code != 200 || out["total"].(float64) != 1 {
		t.Fatal("literal search", code, out)
	}
	// Ровно один из двух редакторов с одной версией может сохранить карточку.
	_, out = call("GET", path, nil)
	input["updated_at"] = out["updated_at"]
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c, _ := call("PUT", path, input); codes <- c }()
	}
	wg.Wait()
	close(codes)
	ok, conflict := 0, 0
	for c := range codes {
		if c == 200 {
			ok++
		}
		if c == 409 {
			conflict++
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatal("concurrent edits", ok, conflict)
	}
	// Два увольнения разных admin сериализованы общим advisory lock.
	adminIDs := []string{}
	for _, name := range []string{"AdminOne", "AdminTwo"} {
		var cid string
		if err := pool.QueryRow(ctx, "INSERT INTO collaborators(lastname) VALUES($1) RETURNING id::text", name).Scan(&cid); err != nil {
			t.Fatal(err)
		}
		adminIDs = append(adminIDs, cid)
		if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role,collaborator_id) VALUES($1,'test','admin',$2)", name, cid); err != nil {
			t.Fatal(err)
		}
		defer pool.Exec(ctx, "DELETE FROM collaborators WHERE id=$1", cid)
		defer pool.Exec(ctx, "DELETE FROM accounts WHERE collaborator_id=$1", cid)
	}
	adminCodes := make(chan int, 2)
	for _, cid := range adminIDs {
		_, details := call("GET", "/admin/collaborators/"+cid, nil)
		go func(cid string, version any) {
			c, _ := call("PUT", "/admin/collaborators/"+cid, map[string]any{"lastname": "Admin", "is_dismiss": true, "updated_at": version})
			adminCodes <- c
		}(cid, details["updated_at"])
	}
	first, second := <-adminCodes, <-adminCodes
	if !(first == 200 && second == 409 || first == 409 && second == 200) {
		t.Fatal("last admin protection", first, second)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET is_active=true WHERE id=$1", account); err != nil {
		t.Fatal(err)
	}
	// Вход ожидает блокировки accounts и затем видит неактивность.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "SELECT id FROM accounts WHERE id=$1 FOR UPDATE", account); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- store.create(ctx, account, make([]byte, 32), time.Hour) }()
	if _, err = tx.Exec(ctx, "UPDATE accounts SET is_active=false WHERE id=$1", account); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-result; err == nil {
		t.Fatal("session created after block")
	}

}
