package main

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type recipientFixture struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	testID string
}

func (f recipientFixture) insert(t *testing.T, query string, args ...any) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(f.ctx, query+" RETURNING id::text", args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f recipientFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f recipientFixture) read(criteria assignmentCriteria, visit func(assignmentRecipient)) error {
	in := assignmentPreviewInput{TestID: f.testID, assignmentCriteria: criteria}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(f.ctx, f.pool, opts, func(tx pgx.Tx) error {
		return in.eachRecipient(f.ctx, tx, visit)
	})
}

func (f recipientFixture) expect(t *testing.T, criteria assignmentCriteria, ids ...string) map[string]assignmentRecipient {
	t.Helper()
	got := make(map[string]assignmentRecipient)
	var order []string
	err := f.read(criteria, func(r assignmentRecipient) {
		order = append(order, r.CollaboratorID)
		got[r.CollaboratorID] = r
	})
	want := slices.Clone(ids)
	slices.Sort(want)
	if err != nil || !slices.Equal(order, want) {
		t.Fatalf("ожидались UUID %v, получены %v, ошибка %v", want, order, err)
	}
	return got
}

func checkRecipient(t *testing.T, r assignmentRecipient, decision, reason string) {
	t.Helper()
	var want *string
	if reason != "" {
		want = &reason
	}
	if r.Decision != decision || !reflect.DeepEqual(r.ExclusionReason, want) {
		t.Fatalf("ожидалось решение %s (%s), получено %s", decision, reason, builderJSON(t, r.assignmentCandidate))
	}
}

func testPostgresAssignmentRecipients(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := recipientFixture{ctx, pool, answerID1}
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Завод')")
	other := f.insert(t, "INSERT INTO orgs(name) VALUES ('Институт')")
	root := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Цех',$1)", org)
	child := f.insert(t, "INSERT INTO subdivisions(name,org_id,parent_id) VALUES ('Линия',$1,$2)", org, root)
	leaf := f.insert(t, "INSERT INTO subdivisions(name,org_id,parent_id) VALUES ('Участок',$1,$2)", org, child)
	lab := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Лаборатория',$1)", other)
	common := f.insert(t, "INSERT INTO position_commons(name) VALUES ('Техник')")
	person := f.insert(t, "INSERT INTO collaborators(lastname,firstname,login) VALUES ('Иванова','Анна','anna')")
	peer := f.insert(t, "INSERT INTO collaborators(lastname) VALUES ('Петров')")
	free := f.insert(t, "INSERT INTO collaborators(lastname,login) VALUES ('Сидорова','sidorova')")
	f.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash) VALUES ($1,'test')", person)
	const job = "INSERT INTO positions(name,subdivision_id,collaborator_id,position_common_id) VALUES ($1,$2,$3,$4)"
	main := f.insert(t, job, "Научный сотрудник", lab, person, nil)
	extra := f.insert(t, job, "Наладчик", leaf, person, common)
	second := f.insert(t, job, "Механик", leaf, person, common)
	foreman := f.insert(t, job, "Мастер", root, peer, nil)
	vacancy := f.insert(t, job, "Вакансия", root, nil, common)

	t.Run("Overlap", func(t *testing.T) {
		criteria := assignmentCriteria{
			CollaboratorIDs: []string{free, person, person}, OrgIDs: []string{org},
			SubdivisionIDs: []string{child, root}, PositionIDs: []string{extra, second, vacancy},
			PositionCommonIDs: []string{common}, IncludeDescendants: true,
		}
		rows := f.expect(t, criteria, person, peer, free)
		r := rows[person]
		checkRecipient(t, r, "first", "")
		// Два корня и две выбранные должности, но только одна организация
		// и одна типовая должность, несмотря на два закрепления.
		if r.matches != 7 || !slices.Equal(r.MatchedBy, []string{"collaborator", "org", "position", "position_common", "subdivision"}) ||
			r.CollaboratorFullname != "Иванова Анна" || !r.CanLogin || r.PositionName == nil ||
			*r.PositionName != map[string]string{extra: "Наладчик", second: "Механик"}[min(extra, second)] ||
			!reflect.DeepEqual(r.SubdivisionName, ptr("Участок")) || !reflect.DeepEqual(r.OrgName, ptr("Завод")) {
			t.Fatalf("неверная строка совместителя: %+v", r)
		}
		if rows[peer].matches != 2 || !slices.Equal(rows[peer].MatchedBy, []string{"org", "subdivision"}) {
			t.Fatalf("сотрудник корневого подразделения: %+v", rows[peer])
		}
		r = rows[free]
		checkRecipient(t, r, "first", "")
		if r.matches != 1 || r.CanLogin || r.PositionName != nil || r.SubdivisionName != nil || r.OrgName != nil {
			t.Fatalf("прямой выбор без должности и портального пароля: %+v", r)
		}
		criteria.ExcludedCollaboratorIDs = []string{person, free}
		rows = f.expect(t, criteria, person, peer, free)
		for _, id := range criteria.ExcludedCollaboratorIDs {
			checkRecipient(t, rows[id], "excluded", "excluded_by_admin")
		}
		checkRecipient(t, rows[peer], "first", "")
	})

	t.Run("Positions", func(t *testing.T) {
		f.expect(t, assignmentCriteria{PositionIDs: []string{vacancy}})
		f.expect(t, assignmentCriteria{PositionCommonIDs: []string{common}}, person)
		f.expect(t, assignmentCriteria{OrgIDs: []string{org}}, person, peer)
		f.expect(t, assignmentCriteria{PositionIDs: []string{foreman, second}}, person, peer)
		f.expect(t, assignmentCriteria{SubdivisionIDs: []string{root}}, peer)
		f.expect(t, assignmentCriteria{SubdivisionIDs: []string{root}, IncludeDescendants: true}, person, peer)
		r := f.expect(t, assignmentCriteria{PositionIDs: []string{extra}}, person)[person]
		if !reflect.DeepEqual(r.PositionName, ptr("Наладчик")) {
			t.Fatal("не показана дополнительная должность, по которой найден сотрудник")
		}
		for _, criteria := range []assignmentCriteria{
			{CollaboratorIDs: []string{person}, ExcludedCollaboratorIDs: []string{free}},
			{PositionIDs: []string{main, extra}},
		} {
			rows := f.expect(t, criteria, person)
			if !reflect.DeepEqual(rows[person].PositionName, ptr("Научный сотрудник")) {
				t.Fatal("при нескольких совпадениях не выбрана основная должность")
			}
		}
	})

	t.Run("Missing", func(t *testing.T) {
		for field, criteria := range map[string]assignmentCriteria{
			"collaborator_ids":          {CollaboratorIDs: []string{person, answerID2}},
			"org_ids":                   {OrgIDs: []string{org, answerID2}},
			"subdivision_ids":           {SubdivisionIDs: []string{child, answerID2}},
			"position_ids":              {PositionIDs: []string{extra, answerID2}},
			"position_common_ids":       {PositionCommonIDs: []string{common, answerID2}},
			"excluded_collaborator_ids": {CollaboratorIDs: []string{person}, ExcludedCollaboratorIDs: []string{answerID2}},
		} {
			err := f.read(criteria, func(assignmentRecipient) { t.Error("получена частичная выборка") })
			var problem *assignmentError
			if !errors.As(err, &problem) || problem.Code != "test_assignment_not_found" || problem.Field != field || problem.ID != answerID2 {
				t.Errorf("не обнаружен отсутствующий объект %s: %v", field, err)
			}
		}
	})

	t.Run("Inactive", f.testInactive)
	t.Run("Transfer", f.testTransfer)
	t.Run("History", f.testHistory)
	t.Run("Large", f.testLarge)
}

func (f recipientFixture) testInactive(t *testing.T) {
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Филиал')")
	unit := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Склад',$1)", org)
	common := f.insert(t, "INSERT INTO position_commons(name,status) VALUES ('Кладовщик','archive')")
	person := f.insert(t, "INSERT INTO collaborators(lastname,login) VALUES ('Смирнов','smirnov')")
	pos := f.insert(t, `INSERT INTO positions(name,subdivision_id,collaborator_id,position_common_id)
		VALUES ('Кладовщик',$1,$2,$3)`, unit, person, common)
	jobs := assignmentCriteria{OrgIDs: []string{org}, SubdivisionIDs: []string{unit},
		PositionIDs: []string{pos}, PositionCommonIDs: []string{common}}
	for _, status := range []string{"plan", "project", "close", "cancel"} {
		f.exec(t, "UPDATE positions SET status=$2 WHERE id=$1", pos, status)
		f.expect(t, jobs)
		f.exec(t, "UPDATE positions SET status='active' WHERE id=$1", pos)
		f.exec(t, "UPDATE subdivisions SET status=$2 WHERE id=$1", unit, status)
		f.expect(t, jobs)
		f.exec(t, "UPDATE subdivisions SET status='active' WHERE id=$1", unit)
	}
	f.exec(t, "UPDATE subdivisions SET is_disbanded=true WHERE id=$1", unit)
	f.expect(t, jobs)
	f.exec(t, "UPDATE subdivisions SET is_disbanded=false WHERE id=$1", unit)
	f.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash,is_active) VALUES ($1,'test',false)", person)
	r := f.expect(t, jobs, person)[person]
	checkRecipient(t, r, "first", "")
	if r.CanLogin || r.matches != 4 {
		t.Fatalf("ошибка проверки доступа или типовой должности: %+v", r)
	}
	f.exec(t, "UPDATE portal_credentials SET is_active=true WHERE collaborator_id=$1", person)
	f.exec(t, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", person)
	for _, criteria := range []assignmentCriteria{jobs, {CollaboratorIDs: []string{person}, IncludeReassignments: true}} {
		r := f.expect(t, criteria, person)[person]
		checkRecipient(t, r, "excluded", "test_assignment_employee_dismissed")
		if r.CanLogin {
			t.Fatal("уволенному доступен вход")
		}
	}
}

func (f recipientFixture) testTransfer(t *testing.T) {
	from := f.insert(t, "INSERT INTO orgs(name) VALUES ('Источник')")
	to := f.insert(t, "INSERT INTO orgs(name) VALUES ('Получатель')")
	root := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Ветка',$1)", from)
	child := f.insert(t, "INSERT INTO subdivisions(name,org_id,parent_id) VALUES ('Группа',$1,$2)", from, root)
	person := f.insert(t, "INSERT INTO collaborators(lastname) VALUES ('Волков')")
	f.exec(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Пилот',$1,$2)", child, person)
	oldOrg, newOrg := assignmentCriteria{OrgIDs: []string{from}}, assignmentCriteria{OrgIDs: []string{to}}
	f.expect(t, oldOrg, person)
	f.expect(t, newOrg)

	mux := http.NewServeMux()
	registerStructure(mux, &authService{store: &fakeStore{u: user{Login: "admin", Role: "admin"}}}, f.pool)
	path := "/admin/subdivisions/" + root
	card := questionResult[map[string]any](t, questionRequest(mux, "GET", path, ""), 200)
	in := transferRequest{Org: to, UpdatedAt: card["updated_at"].(string)}
	preview := questionResult[transferPreview](t, questionRequest(mux, "POST", path+"/transfer-preview", string(builderJSON(t, in))), 200)
	in.Revision = preview.Revision
	questionResult[map[string]any](t, questionRequest(mux, "POST", path+"/transfer", string(builderJSON(t, in))), 200)

	f.expect(t, oldOrg)
	f.expect(t, newOrg, person)
	branch := assignmentCriteria{SubdivisionIDs: []string{root}, IncludeDescendants: true}
	if got := f.expect(t, branch, person)[person]; !reflect.DeepEqual(got.OrgName, ptr("Получатель")) {
		t.Fatal("после переноса ветки показана прежняя организация")
	}
	// Повреждённая старая иерархия не должна зациклить запрос.
	f.exec(t, "UPDATE subdivisions SET parent_id=$2 WHERE id=$1", root, child)
	if got := f.expect(t, branch, person)[person]; got.matches != 1 {
		t.Fatal("цикл в иерархии умножил число совпадений")
	}
}

func (f recipientFixture) testHistory(t *testing.T) {
	f.exec(t, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')")
	snapshot := singleQuestionAssignment(t)
	p := startAnswerSession(t, f.ctx, f.pool, snapshot)
	criteria := assignmentCriteria{CollaboratorIDs: []string{p.owner}, IncludeReassignments: true}
	// Незавершённое назначение другого теста не препятствует выдаче.
	checkRecipient(t, f.expect(t, criteria, p.owner)[p.owner], "first", "")
	f.testID = snapshot.Test.ID
	read := func() assignmentRecipient { return f.expect(t, criteria, p.owner)[p.owner] }
	checkRecipient(t, read(), "excluded", "test_assignment_already_exists")
	p.finish(t, time.Second, p.request(finishStep(rightChoice)))
	criteria.IncludeReassignments = false
	checkRecipient(t, read(), "excluded", "test_assignment_reassignment_required")
	criteria.IncludeReassignments = true
	checkRecipient(t, read(), "reassign", "")

	// Прежнее назначение без операции с будущей датой начала остаётся открытым.
	const insert = `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
		creation_method,assignment_key,assigned_at,available_from)
		SELECT test_id,test_version_id,collaborator_id,'api','api',gen_random_uuid()::text,
			assigned_at+$2::int*interval '1 day',now()+interval '1 month' FROM test_assignments WHERE id=$1`
	open := f.insert(t, insert, p.id, 2)
	closed := f.insert(t, insert, p.id, 1)
	f.exec(t, "UPDATE test_assignments SET status='cancelled', finish_reason='cancelled', finished_at=now() WHERE id=$1", closed)
	r := read()
	checkRecipient(t, r, "excluded", "test_assignment_already_exists")
	if r.eligibility.openID != open || r.eligibility.closedID != closed {
		t.Fatalf("потеряна история назначений: %+v", r.eligibility)
	}
	f.exec(t, "UPDATE test_assignments SET status='expired', finish_reason='deadline', finished_at=now() WHERE id=$1", open)
	r = read()
	checkRecipient(t, r, "reassign", "")
	if r.eligibility.closedID != open {
		t.Fatal("не выбрано последнее по assigned_at закрытое назначение")
	}
	criteria.ExcludedCollaboratorIDs = []string{p.owner}
	checkRecipient(t, read(), "excluded", "excluded_by_admin")
}

func (f recipientFixture) testLarge(t *testing.T) {
	const size = 5000
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Предприятие')")
	unit := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Производство',$1)", org)
	f.exec(t, `WITH people AS (
		INSERT INTO collaborators(lastname,is_dismiss)
		SELECT 'Работник '||i, i%10=0 FROM generate_series(1,$2::int) i RETURNING id
	) INSERT INTO positions(name,subdivision_id,collaborator_id) SELECT 'Оператор',$1,id FROM people`, unit, size)
	criteria := assignmentCriteria{OrgIDs: []string{org}, SubdivisionIDs: []string{unit}}
	var direct assignmentCriteria
	var last string
	var first, dismissed int
	err := f.read(criteria, func(r assignmentRecipient) {
		if r.CollaboratorID <= last || r.matches != 2 {
			t.Fatalf("нарушен порядок или потеряны совпадения у %s", r.CollaboratorID)
		}
		last = r.CollaboratorID
		direct.CollaboratorIDs = append(direct.CollaboratorIDs, r.CollaboratorID)
		if r.Decision == "first" {
			first++
			if len(direct.ExcludedCollaboratorIDs) < size/2 {
				direct.ExcludedCollaboratorIDs = append(direct.ExcludedCollaboratorIDs, r.CollaboratorID)
			}
		} else {
			checkRecipient(t, r, "excluded", "test_assignment_employee_dismissed")
			dismissed++
		}
	})
	if err != nil || first != size*9/10 || dismissed != size/10 {
		t.Fatalf("первых %d, уволенных %d: %v", first, dismissed, err)
	}

	// При повторном использовании запроса PostgreSQL может выбрать общий
	// план даже для длинных списков прямого выбора и исключений.
	in := assignmentPreviewInput{TestID: f.testID, assignmentCriteria: direct}
	var total, excluded int
	err = pgx.BeginFunc(f.ctx, f.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, "SET LOCAL plan_cache_mode=force_generic_plan"); err != nil {
			return err
		}
		return in.eachRecipient(f.ctx, tx, func(r assignmentRecipient) {
			if total >= size || r.CollaboratorID != direct.CollaboratorIDs[total] || r.matches != 1 {
				t.Fatalf("нарушен прямой выбор у %s", r.CollaboratorID)
			}
			total++
			if _, found := slices.BinarySearch(direct.ExcludedCollaboratorIDs, r.CollaboratorID); found {
				checkRecipient(t, r, "excluded", "excluded_by_admin")
				excluded++
			} else if r.eligibility.dismissed {
				checkRecipient(t, r, "excluded", "test_assignment_employee_dismissed")
			} else {
				checkRecipient(t, r, "first", "")
			}
		})
	})
	if err != nil || total != size || excluded != size/2 {
		t.Fatalf("всего %d, исключено вручную %d: %v", total, excluded, err)
	}
}
