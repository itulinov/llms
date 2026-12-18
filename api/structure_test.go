package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func testStructureLifecycle(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	store := &fakeStore{u: user{Role: "admin", Login: "Creator"}}
	a := &authService{store: store}
	mux := http.NewServeMux()
	registerStructure(mux, a, pool)
	registerEmployees(mux, a, pool)
	call := func(method, path string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/admin/"+path, bytes.NewReader(b))
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	expect := func(status int, method, path string, body any) map[string]any {
		t.Helper()
		code, out := call(method, path, body)
		if code != status {
			t.Fatalf("%s %s: %d %#v", method, path, code, out)
		}
		return out
	}
	org := expect(201, "POST", "orgs", map[string]any{"name": "Историческая организация"})
	orgID := org["id"].(string)
	first := expect(201, "POST", "subdivisions", map[string]any{"name": "Отдел А", "org_id": orgID})
	second := expect(201, "POST", "subdivisions", map[string]any{"name": "Отдел Б", "org_id": orgID})
	sid := first["id"].(string)
	// Два конкурентных перемещения не создают цикл.
	result := make(chan int, 2)
	for _, pair := range [][2]map[string]any{{first, second}, {second, first}} {
		go func(pair [2]map[string]any) {
			s, p := pair[0], pair[1]
			code, _ := call("PUT", "subdivisions/"+s["id"].(string), map[string]any{"name": s["name"], "org_id": orgID, "parent_id": p["id"], "updated_at": s["updated_at"]})
			result <- code
		}(pair)
	}
	x, y := <-result, <-result
	if !(x == 200 && y == 409 || y == 200 && x == 409) {
		t.Fatal("cycle", x, y)
	}
	p := expect(201, "POST", "positions", map[string]any{"name": "Разработчик", "subdivision_id": sid})
	pid := p["id"].(string)
	ids := []string{}
	for _, name := range []string{"Первый", "Второй"} {
		var id string
		if e := pool.QueryRow(ctx, "INSERT INTO collaborators(lastname,hire_date) VALUES($1,'2025-01-01') RETURNING id::text", name).Scan(&id); e != nil {
			t.Fatal(e)
		}
		if expect(200, "GET", "collaborators/"+id, nil)["has_multiple_positions"] != false {
			t.Fatal("unexpected positions for new employee")
		}
		ids = append(ids, id)
	}
	for _, record := range []map[string]any{org, first, p} {
		if record["created_by"] != "Creator" || record["updated_by"] != "Creator" {
			t.Fatal("creation metadata", record)
		}
	}
	store.u.Login = "Editor"
	// Два сотрудника конкурируют за одну вакансию.
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			code, _ := call("POST", "positions/"+pid+"/assign", map[string]any{"collaborator_id": id, "updated_at": p["updated_at"]})
			result <- code
		}(id)
	}
	wg.Wait()
	x, y = <-result, <-result
	if !(x == 200 && y == 409 || y == 200 && x == 409) {
		t.Fatal("vacancy", x, y)
	}
	p = expect(200, "GET", "positions/"+pid, nil)
	owner := p["collaborator_id"].(string)
	state := expect(200, "GET", "collaborators/"+owner+"/positions", nil)
	employee := state["collaborator"].(map[string]any)
	if employee["created_by"] != nil || employee["updated_by"] != "Editor" || p["created_by"] != "Creator" || p["updated_by"] != "Editor" {
		t.Fatal("assignment metadata", state)
	}
	if employee["main_position_id"] != pid {
		t.Fatal("auto main", state)
	}
	detail := expect(200, "GET", "collaborators/"+owner, nil)
	for _, card := range []map[string]any{employee, detail} {
		if card["has_multiple_positions"] != false || card["position_id"] != pid || card["subdivision_id"] != sid || card["org_id"] != orgID {
			t.Fatal("wrong employee relations", card)
		}
	}
	// Перенос занятой должности не меняет закрепление и снимки истории.
	targetOrg := expect(201, "POST", "orgs", map[string]any{"name": "Целевая компания"})
	targetSub := expect(201, "POST", "subdivisions", map[string]any{"name": "Целевой отдел", "org_id": targetOrg["id"]})
	move := map[string]any{"name": p["name"], "subdivision_id": targetSub["id"], "org_id": orgID, "updated_at": p["updated_at"]}
	expect(400, "PUT", "positions/"+pid, move)
	move["org_id"] = targetOrg["id"]
	expect(409, "PUT", "positions/"+pid, move)
	delete(move, "org_id")
	expect(409, "PUT", "positions/"+pid, move)
	move["subdivision_id"] = second["id"]
	moved := expect(200, "PUT", "positions/"+pid, move)
	if moved["org_name"] != org["name"] || moved["subdivision_name"] != second["name"] || moved["collaborator_id"] != owner {
		t.Fatal("position transfer", moved)
	}
	expect(409, "PUT", "positions/"+pid, move)
	transferred := expect(200, "GET", "collaborators/"+owner, nil)
	if transferred["position_id"] != pid || transferred["org_id"] != orgID || transferred["subdivision_id"] != second["id"] {
		t.Fatal("employee transfer", transferred)
	}
	p = expect(200, "PUT", "positions/"+pid, map[string]any{"name": p["name"], "subdivision_id": sid, "updated_at": moved["updated_at"]})
	var anonymous bool
	if err := pool.QueryRow(ctx, "UPDATE orgs SET name=name WHERE id=$1 RETURNING created_by='Creator' AND updated_by IS NULL", orgID).Scan(&anonymous); err != nil || !anonymous {
		t.Fatal("anonymous edit", anonymous, err)
	}
	org = expect(200, "GET", "orgs/"+orgID, nil)
	// Переименование не меняет исторические снимки.
	expect(200, "PUT", "orgs/"+orgID, map[string]any{"name": "Новое имя", "updated_at": org["updated_at"]})
	first = expect(200, "GET", "subdivisions/"+sid, nil)
	expect(200, "PUT", "subdivisions/"+sid, map[string]any{"name": "Новый отдел", "org_id": orgID, "parent_id": first["parent_id"], "updated_at": first["updated_at"]})
	p = expect(200, "PUT", "positions/"+pid, map[string]any{"name": "Новая должность", "subdivision_id": sid, "updated_at": p["updated_at"]})
	var oldOrg, oldSub, oldPosition string
	if e := pool.QueryRow(ctx, "SELECT org_name,subdivision_name,position_name FROM collaborator_position_history WHERE collaborator_id=$1 AND event_type='assigned'", owner).Scan(&oldOrg, &oldSub, &oldPosition); e != nil || oldOrg != "Историческая организация" || oldSub != "Отдел А" || oldPosition != "Разработчик" {
		t.Fatal(oldOrg, oldSub, oldPosition, e)
	}
	p2 := expect(201, "POST", "positions", map[string]any{"name": p["name"], "subdivision_id": second["id"]})
	id2 := p2["id"].(string)
	expect(200, "POST", "positions/"+id2+"/assign", map[string]any{"collaborator_id": owner, "updated_at": p2["updated_at"]})
	if expect(200, "GET", "collaborators/"+owner, nil)["has_multiple_positions"] != true {
		t.Fatal("missing second position in employee card")
	}
	state = expect(200, "GET", "collaborators/"+owner+"/positions", nil)
	employee = state["collaborator"].(map[string]any)
	state = expect(200, "PUT", "collaborators/"+owner+"/main-position", map[string]any{"position_id": id2, "updated_at": employee["updated_at"]})
	if state["collaborator"].(map[string]any)["subdivision_id"] != second["id"] {
		t.Fatal("stale main position", state)
	}
	employee = state["collaborator"].(map[string]any)
	chain := employee["subdivision_path"].([]any)
	if len(chain) == 0 || chain[len(chain)-1].(map[string]any)["id"] != second["id"] {
		t.Fatal("wrong subdivision after main position change", chain)
	}
	if employee["has_multiple_positions"] != true || employee["main_position_id"] != id2 || employee["position_id"] != id2 {
		t.Fatal(state)
	}
	p2 = expect(200, "GET", "positions/"+id2, nil)
	state = expect(200, "POST", "positions/"+id2+"/unassign", map[string]any{"updated_at": p2["updated_at"]})
	employee = state["collaborator"].(map[string]any)
	if len(employee["subdivision_path"].([]any)) != 0 || employee["has_multiple_positions"] != false || employee["main_position_id"] != nil || employee["position_id"] != nil || employee["subdivision_id"] != nil || employee["org_id"] != nil {
		t.Fatal("stale main response", state)
	}
	history := expect(200, "GET", "collaborators/"+owner+"/position-history", nil)
	events := history["items"].([]any)
	for i := 1; i < len(events); i++ {
		if events[i-1].(map[string]any)["event_seq"].(float64) <= events[i].(map[string]any)["event_seq"].(float64) {
			t.Fatal("event order")
		}
	}
	if len(events) != 7 {
		t.Fatal("unexpected history event count", len(events))
	}
	var datesOK bool
	if e := pool.QueryRow(ctx, "SELECT bool_and(date=current_date) FROM collaborator_position_history WHERE collaborator_id=$1", owner).Scan(&datesOK); e != nil || !datesOK {
		t.Fatal("expected current HR dates", e)
	}
	p = expect(200, "GET", "positions/"+pid, nil)
	closed := expect(200, "PUT", "positions/"+pid, map[string]any{"name": p["name"], "subdivision_id": sid, "status": "close", "updated_at": p["updated_at"]})
	if closed["collaborator_id"] != owner {
		t.Fatal("closing detached employee", closed)
	}
	expect(409, "PUT", "positions/"+pid, map[string]any{"name": "Stale", "subdivision_id": sid, "updated_at": p["updated_at"]})
	listed := expect(200, "GET", "positions?org_id="+orgID+"&subdivision_id="+sid+"&q=%D0%9D%D0%BE%D0%B2%D0%B0%D1%8F&limit=25", nil)
	if listed["total"].(float64) != 1 {
		t.Fatal("filtered list", listed)
	}
	row := listed["items"].([]any)[0].(map[string]any)
	if row["org_name"] != "Новое имя" || row["collaborator_fullname"] == nil {
		t.Fatal("display names", row)
	}
	otherOrg := expect(201, "POST", "orgs", map[string]any{"name": "Other_%"})
	expect(400, "GET", "positions?org_id="+otherOrg["id"].(string)+"&subdivision_id="+sid, nil)
	literal := expect(200, "GET", "orgs?q=%25", nil)
	if literal["total"].(float64) != 1 {
		t.Fatal("literal percent", literal)
	}
	literal = expect(200, "GET", "orgs?q=%5F", nil)
	if literal["total"].(float64) != 1 {
		t.Fatal("literal underscore", literal)
	}
	// Сотрудник занимает две должности в ветке и учитывается один раз.
	p2 = expect(200, "GET", "positions/"+id2, nil)
	expect(200, "POST", "positions/"+id2+"/assign", map[string]any{"collaborator_id": owner, "updated_at": p2["updated_at"]})
	detail = expect(200, "GET", "collaborators/"+owner, nil)
	expect(200, "PUT", "collaborators/"+owner+"/main-position", map[string]any{"position_id": id2, "updated_at": detail["updated_at"]})
	before := expect(200, "GET", "collaborators/"+owner+"/position-history", nil)
	// После конкурентной смены родителей одно подразделение находится внутри другого.
	root, child := sid, second["id"].(string)
	if first["parent_id"] != nil {
		root, child = child, root
	}
	path := "subdivisions/" + root
	unit := expect(200, "GET", path, nil)
	filtered := expect(200, "GET", "subdivisions?org_id="+orgID+"&exclude_id="+root, nil)
	if filtered["total"] != float64(0) {
		t.Fatal(filtered)
	}
	expect(409, "PUT", path, map[string]any{"name": unit["name"], "org_id": targetOrg["id"], "updated_at": unit["updated_at"]})
	in := map[string]any{"org_id": targetOrg["id"], "updated_at": unit["updated_at"], "parent_id": child}
	expect(404, "POST", path+"/transfer-preview", in)
	expect(404, "POST", path+"/transfer-preview", map[string]any{"org_id": orgID, "updated_at": unit["updated_at"]})
	in["parent_id"] = targetSub["id"]
	preview := expect(200, "POST", path+"/transfer-preview", in)
	if preview["employees"] != float64(1) || preview["positions"] != float64(2) || preview["subdivisions"] != float64(2) {
		t.Fatal(preview)
	}
	in["revision"] = preview["revision"]
	expect(201, "POST", "subdivisions", map[string]any{"name": "Новая группа", "org_id": orgID, "parent_id": child})
	expect(409, "POST", path+"/transfer", in)
	if expect(200, "GET", path+"/transfer-history", nil)["total"] != float64(0) {
		t.Fatal("unexpected transfer")
	}
	in["revision"] = expect(200, "POST", path+"/transfer-preview", in)["revision"]
	movedUnit := expect(200, "POST", path+"/transfer", in)
	if movedUnit["org_id"] != targetOrg["id"] || movedUnit["parent_id"] != targetSub["id"] {
		t.Fatal(movedUnit)
	}
	detail = expect(200, "GET", "collaborators/"+owner, nil)
	if detail["position_id"] != id2 || detail["org_id"] != targetOrg["id"] || expect(200, "GET", "collaborators/"+owner+"/position-history", nil)["total"] != before["total"] {
		t.Fatal("transfer changed main position or assignment history", detail)
	}
	chain = detail["subdivision_path"].([]any)
	wantPath := []any{targetSub["id"], root}
	if second["id"] == child {
		wantPath = append(wantPath, child)
	}
	if len(chain) != len(wantPath) {
		t.Fatal("wrong path length after transfer", chain)
	}
	for i, id := range wantPath {
		unit := chain[i].(map[string]any)
		if unit["id"] != id || unit["name"] != expect(200, "GET", "subdivisions/"+id.(string), nil)["name"] {
			t.Fatal("wrong path after transfer", chain)
		}
	}
	desc := expect(200, "GET", "subdivisions/"+child, nil)
	if desc["org_id"] != targetOrg["id"] || desc["parent_id"] != root {
		t.Fatal(desc)
	}
	for _, id := range []string{root, child} {
		h := expect(200, "GET", "subdivisions/"+id+"/transfer-history", nil)["items"].([]any)[0].(map[string]any)
		if h["actor_login"] != "Editor" || h["old_org_name"] != "Новое имя" || h["new_org_id"] != targetOrg["id"] {
			t.Fatal(h)
		}
	}
	if expect(200, "GET", "positions/"+pid, nil)["collaborator_id"] != owner {
		t.Fatal("lost assignment")
	}
	in = map[string]any{"org_id": orgID, "updated_at": movedUnit["updated_at"]}
	in["revision"] = expect(200, "POST", path+"/transfer-preview", in)["revision"]
	if expect(200, "POST", path+"/transfer", in)["parent_id"] != nil {
		t.Fatal("expected root")
	}
	testPositionCommons(t, expect, store, sid)
	testPositionEmployee(t, pool, expect, sid)
	// Физическое удаление должностей запрещено: тестовая БД целиком удаляется fixture.
}

func testPositionCommons(t *testing.T, expect func(int, string, string, any) map[string]any, store *fakeStore, sid string) {
	t.Helper()
	const catalog = "position_commons"
	store.u.Login = "Creator"
	expect(400, "POST", catalog, map[string]any{"name": " "})
	expect(400, "POST", catalog, map[string]any{"name": "Неверный статус", "status": "close"})
	common := expect(201, "POST", catalog, map[string]any{"name": "Эксперт", "code": "EXP001"})
	other := expect(201, "POST", catalog, map[string]any{"name": "Эксперт", "status": "plan"})
	if common["status"] != "active" || common["created_by"] != "Creator" || common["updated_by"] != "Creator" {
		t.Fatal(common)
	}
	path := catalog + "/" + common["id"].(string)
	store.u.Login = "Editor"
	update := map[string]any{"name": "Главный эксперт", "status": "archive", "updated_at": common["updated_at"]}
	expect(200, "PUT", path, update)
	expect(409, "PUT", path, update)
	saved := expect(200, "GET", path, nil)
	if saved["created_by"] != "Creator" || saved["updated_by"] != "Editor" || saved["status"] != "archive" {
		t.Fatal(saved)
	}
	for _, q := range []string{"EXP001", "Главный", "Архив"} {
		list := expect(200, "GET", catalog+"?q="+q, nil)
		if list["total"] != float64(1) || list["items"].([]any)[0].(map[string]any)["id"] != common["id"] {
			t.Fatal(q, list)
		}
	}
	input := map[string]any{"name": "Специалист", "subdivision_id": sid, "position_common_id": "bad"}
	expect(400, "POST", "positions", input)
	input["position_common_id"] = sid
	expect(409, "POST", "positions", input)
	input["position_common_id"] = common["id"]
	pos := expect(201, "POST", "positions", input)
	expect(201, "POST", "positions", input)
	list := expect(200, "GET", "positions?q=Главный", nil)
	if list["total"] != float64(2) || list["items"].([]any)[0].(map[string]any)["position_common_name"] != saved["name"] {
		t.Fatal(list)
	}
	posPath := "positions/" + pos["id"].(string)
	delete(input, "position_common_id")
	input["updated_at"] = pos["updated_at"]
	pos = expect(200, "PUT", posPath, input)
	if pos["position_common_id"] != common["id"] || pos["position_common_name"] != saved["name"] {
		t.Fatal(pos)
	}
	for _, id := range []any{other["id"], nil} {
		input["position_common_id"] = id
		input["updated_at"] = pos["updated_at"]
		pos = expect(200, "PUT", posPath, input)
		if pos["position_common_id"] != id || (id == nil && pos["position_common_name"] != nil) {
			t.Fatal(pos)
		}
	}
}

func TestStructurePermissions(t *testing.T) {
	a := &authService{store: &fakeStore{u: user{Role: "employee"}}}
	mux := http.NewServeMux()
	registerStructure(mux, a, nil)
	for _, route := range []struct{ method, path string }{{"GET", "position_commons"}, {"GET", "position_commons/x"}, {"POST", "position_commons"}, {"PUT", "position_commons/x"}, {"GET", "orgs"}, {"POST", "orgs"}, {"PUT", "orgs/x"}, {"GET", "orgs/x"}, {"GET", "subdivisions"}, {"POST", "subdivisions"}, {"PUT", "subdivisions/x"}, {"GET", "positions"}, {"POST", "positions"}, {"PUT", "positions/x"}, {"POST", "positions/x/assign"}, {"POST", "positions/x/unassign"}, {"GET", "collaborators/x/positions"}, {"GET", "collaborators/x/position-history"}, {"PUT", "collaborators/x/main-position"}} {
		r := httptest.NewRequest(route.method, "/admin/"+route.path, nil)
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(route, w.Code)
		}
	}
}

func testPositionEmployee(t *testing.T, pool *pgxpool.Pool, expect func(int, string, string, any) map[string]any, sid string) {
	t.Helper()
	ctx := context.Background()
	var active, dismissed string
	for id, fired := range map[*string]bool{&active: false, &dismissed: true} {
		if err := pool.QueryRow(ctx, "INSERT INTO collaborators(lastname,is_dismiss) VALUES ('Тест', $1) RETURNING id::text", fired).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"name": "Новая роль", "subdivision_id": sid, "collaborator_id": active, "status": "plan"}
	expect(409, "POST", "positions", body)
	body["status"] = "active"
	card := expect(201, "POST", "positions", body)
	id := card["id"].(string)
	path := "positions/" + id
	if card["collaborator_fullname"] != "Тест" || expect(200, "GET", "collaborators/"+active, nil)["position_id"] != id {
		t.Fatal(card)
	}
	body["updated_at"] = card["updated_at"]
	body["collaborator_id"] = dismissed
	body["status"] = "close"
	expect(409, "PUT", path, body)
	body["status"] = "active"
	saved := expect(200, "PUT", path, body)
	if saved["collaborator_id"] != dismissed || expect(200, "GET", "collaborators/"+active, nil)["position_id"] != nil {
		t.Fatal(saved)
	}
	employee := expect(200, "GET", "collaborators/"+dismissed, nil)
	if employee["is_dismiss"] != true || employee["position_id"] != id {
		t.Fatal(employee)
	}
	body["collaborator_id"] = nil
	expect(409, "PUT", path, body)
	body["updated_at"] = saved["updated_at"]
	delete(body, "collaborator_id")
	saved = expect(200, "PUT", path, body)
	if saved["collaborator_id"] != dismissed {
		t.Fatal(saved)
	}
	body["updated_at"] = saved["updated_at"]
	body["collaborator_id"] = dismissed
	saved = expect(200, "PUT", path, body)
	body["updated_at"] = saved["updated_at"]
	body["collaborator_id"] = nil
	saved = expect(200, "PUT", path, body)
	if saved["collaborator_id"] != nil || saved["collaborator_fullname"] != nil {
		t.Fatal(saved)
	}
	var historyOK bool
	if err := pool.QueryRow(ctx, `SELECT bool_and(date=current_date)
		AND array_agg(event_type ORDER BY event_seq)=ARRAY['assigned','unassigned','assigned','unassigned']
		FROM collaborator_position_history WHERE position_id=$1 AND event_type IN ('assigned','unassigned')`, id).Scan(&historyOK); err != nil || !historyOK {
		t.Fatal("assignment history", err)
	}
}
