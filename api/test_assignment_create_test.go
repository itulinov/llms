package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const assignmentOptionsPath = testAssignmentsPath + "/test-options"

func assignmentHandler(pool *pgxpool.Pool, auth authStore) http.Handler {
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestAssignments(mux, a, newAssignmentStore(pool))
	return a.csrf(mux)
}

func TestAssignmentRoutes(t *testing.T) {
	const repeat = testAssignmentsPath + "/" + answerID1 + "/reassign"
	for _, route := range []struct{ method, path string }{
		{"GET", testAssignmentsPath}, {"GET", testAssignmentsPath + "/" + answerID1},
		{"GET", assignmentOptionsPath}, {"POST", testAssignmentsPath}, {"POST", repeat},
		{"PUT", testAssignmentsPath + "/" + answerID1}, {"POST", testAssignmentsPath + "/" + answerID1 + "/extend"},
		{"POST", testAssignmentsPath + "/" + answerID1 + "/cancel"}, {"GET", testAssignmentsPath + "/" + answerID1 + "/history"},
		{"POST", testAssignmentsPath + "/bulk-preview"}, {"POST", testAssignmentsPath + "/bulk"},
	} {
		for _, tc := range []struct {
			cookie, role string
			status       int
		}{
			{"", "admin", 401},
			{"lms_portal_session", "admin", 401},
			{"lms_session", "employee", 403},
		} {
			r := publishRequest(route.path, "{}", answerID1)
			r.Method = route.method
			if tc.cookie != "" {
				r.AddCookie(&http.Cookie{Name: tc.cookie, Value: strings.Repeat("A", 43)})
			}
			w := httptest.NewRecorder()
			assignmentHandler(nil, &fakeStore{u: user{Role: tc.role}}).ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Errorf("%s %s: ожидался отказ HTTP %d, получен %d", route.method, route.path, tc.status, w.Code)
			}
		}
	}

	handler := assignmentHandler(nil, &fakeStore{u: user{Role: "admin"}})
	for _, tc := range []struct{ method, path, field string }{
		{"GET", testAssignmentsPath + "/bad", "id"},
		{"GET", testAssignmentsPath + "?limit=101", "pagination"},
		{"GET", testAssignmentsPath + "?offset=-1", "pagination"},
		{"GET", testAssignmentsPath + "?q=%00", "q"},
		{"GET", testAssignmentsPath + "?status=unknown", "status"},
		{"GET", testAssignmentsPath + "?source_type=bulk", "source_type"},
		{"GET", testAssignmentsPath + "?test_id=1", "test_id"},
		{"GET", testAssignmentsPath + "?test_version_id=1", "test_version_id"},
		{"GET", testAssignmentsPath + "?operation_id=1", "operation_id"},
		{"GET", testAssignmentsPath + "?collaborator_id=1", "collaborator_id"},
		{"GET", assignmentOptionsPath + "?limit=101", "pagination"},
		{"GET", assignmentOptionsPath + "?q=%00", "q"},
		{"POST", testAssignmentsPath, "Idempotency-Key"},
		{"POST", repeat, "Idempotency-Key"},
		{"PUT", testAssignmentsPath + "/" + answerID1, "Idempotency-Key"},
		{"POST", testAssignmentsPath + "/" + answerID1 + "/extend", "Idempotency-Key"},
		{"POST", testAssignmentsPath + "/" + answerID1 + "/cancel", "Idempotency-Key"},
		{"POST", testAssignmentsPath + "/bad/cancel", "id"},
		{"GET", testAssignmentsPath + "/bad/history", "id"},
		{"GET", testAssignmentsPath + "/" + answerID1 + "/history?offset=-1", "pagination"},
		{"GET", testAssignmentsPath + "/" + answerID1 + "/history?limit=101", "pagination"},
		{"PUT", testAssignmentsPath + "/bad", "id"},
		{"POST", testAssignmentsPath + "/bad/extend", "id"},
		{"POST", testAssignmentsPath + "/bulk", "Idempotency-Key"},
		{"POST", testAssignmentsPath + "/bad/reassign", "id"},
	} {
		w := questionRequest(handler, tc.method, tc.path, "{}")
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
}

func assignmentPost(t *testing.T, admin questionAdmin, path, key string, input any) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	body := builderJSON(t, input)
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return admin.requestWithKey(ctx, "POST", testAssignmentsPath+path, body, key)
	}
}

func assignmentAccepted(t *testing.T, w *httptest.ResponseRecorder) assignmentConfirmation {
	t.Helper()
	c := questionResult[assignmentConfirmation](t, w, 201)
	checkBuilderJSON(t, c, w.Body.String())
	if !questionUUID.MatchString(c.AssignmentID) || !questionUUID.MatchString(c.OperationID) || c.Revision != 1 {
		t.Fatalf("неверное подтверждение: %s", w.Body)
	}
	return c
}

func assignmentConflict(t *testing.T, w *httptest.ResponseRecorder, code, id string) {
	t.Helper()
	p := questionResult[assignmentError](t, w, 409)
	if p.Code != "test_assignment_"+code || p.ID != id || p.Message == "" || p.Field == "" {
		t.Fatalf("ожидался конфликт %s с UUID %q, получен %s", code, id, w.Body)
	}
}

func testPostgresAssignmentCreate(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, admin := versionAdmins(t, ctx, store)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	newTest := func(t *testing.T, name string) (assignmentCreateInput, testCard) {
		t.Helper()
		card, _ := singleSnapshotTest(t, ctx, store, author)
		days := 30
		card.Status, card.Name, card.Code, card.ResultValidityDays = "active", name, ptr(name+"%_"), &days
		saved := putBuilderCard(t, ctx, author, *card)
		v := publishForRestore(t, ctx, author, &saved, saved.ID)
		in := assignmentCreateInput{TestID: v.TestID, assignmentVersion: assignmentVersion{v.ID, v.Version}}
		err := pool.QueryRow(ctx, "INSERT INTO collaborators(lastname) VALUES ('Получатель') RETURNING id::text").Scan(&in.CollaboratorID)
		if err != nil {
			t.Fatal(err)
		}
		return in, getBuilderCard(t, ctx, author, saved.ID)
	}

	t.Run("Options", func(t *testing.T) {
		first, card := newTest(t, "Alpha")
		second, _ := newTest(t, "Beta")
		card.Name, card.Code = "Новая редакция", nil
		putBuilderCard(t, ctx, author, card)
		if _, err := pool.Exec(ctx, `UPDATE questions SET status='archive' WHERE id=$1`, card.Sections[0].Items[0].QuestionID); err != nil {
			t.Fatal(err)
		}
		checkAttemptRows(t, ctx, pool, "SELECT NOT can_publish FROM v_tests WHERE id=$1", card.ID)
		if _, err := pool.Exec(ctx, `INSERT INTO tests(name,status) VALUES ('Без публикации','active')`); err != nil {
			t.Fatal(err)
		}
		page := func(query string, total int64, ids ...string) {
			t.Helper()
			w := admin.request(ctx, "GET", assignmentOptionsPath+query, nil)
			p := questionResult[testPage[assignmentTestOption]](t, w, 200)
			checkBuilderJSON(t, p, w.Body.String())
			if p.Items == nil || p.Total != total || len(p.Items) != len(ids) {
				t.Fatalf("неверная страница %s: %s", query, w.Body)
			}
			for i, item := range p.Items {
				if item.TestID != ids[i] || item.PublishedByLogin != author.login || item.PublishedAt.IsZero() ||
					item.TestID == first.TestID && (item.TestVersionID != first.TestVersionID ||
						item.PublishedVersion != 1 || item.Name != "Alpha" || item.Code == nil || *item.Code != "Alpha%_") {
					t.Fatalf("данные публикации: %s", w.Body)
				}
			}
		}
		page("", 2, first.TestID, second.TestID)
		page("?limit=1&offset=1", 2, second.TestID)
		page("?offset=3", 2)
		page("?q="+url.QueryEscape("ALPHA%_"), 1, first.TestID)
		page("?q="+url.QueryEscape(card.Name), 1, first.TestID)
		page("?q="+url.QueryEscape("Эталон"), 0)
		assignmentAccepted(t, assignmentPost(t, admin, "", first.TestID, first)(ctx))
	})

	t.Run("Unavailable", func(t *testing.T) {
		in, _ := newTest(t, "Недоступный")
		other, _ := newTest(t, "Чужой")
		send := func(input assignmentCreateInput) *httptest.ResponseRecorder {
			return assignmentPost(t, admin, "", in.TestID, input)(ctx)
		}
		for _, status := range []string{"draft", "closed", "archive", "active"} {
			if _, err := pool.Exec(ctx, "UPDATE tests SET status=$2 WHERE id=$1", in.TestID, status); err != nil {
				t.Fatal(err)
			}
			if status != "active" {
				assignmentConflict(t, send(in), "test_unavailable", "")
			}
		}
		missing := in
		missing.TestID = answerID1
		checkQuestionHTTPError(t, send(missing), 404, "test_assignment_not_found", "test_id")
		missing = in
		missing.CollaboratorID = answerID1
		checkQuestionHTTPError(t, send(missing), 404, "test_assignment_not_found", "collaborator_id")
		w := assignmentPost(t, admin, "/"+answerID1+"/reassign", in.TestID,
			assignmentReassignInput{Revision: 1, assignmentVersion: in.assignmentVersion})(ctx)
		checkQuestionHTTPError(t, w, 404, "test_assignment_not_found", "id")
		wrong := in
		wrong.TestVersionID = other.TestVersionID
		assignmentConflict(t, send(wrong), "test_unavailable", "")
		past := time.Now().Add(-time.Hour)
		wrong = in
		wrong.DueAt = &past
		checkQuestionHTTPError(t, send(wrong), 400, "test_assignment_invalid_period", "due_at")
		err := pool.QueryRow(ctx, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
			SELECT test_id,2,source_revision+1,published_by,published_by_login,data FROM test_versions WHERE id=$1
			RETURNING id::text, version`, in.TestVersionID).Scan(&in.TestVersionID, &in.ExpectedPublishedVersion)
		if err != nil {
			t.Fatal(err)
		}
		assignmentConflict(t, send(in), "test_unavailable", "")
		w = admin.request(ctx, "GET", assignmentOptionsPath+"?q="+url.QueryEscape("Недоступный"), nil)
		checkBuilderJSON(t, questionResult[testPage[assignmentTestOption]](t, w, 200), `{"items":[],"total":0}`)
		checkAttemptRows(t, ctx, pool, `SELECT NOT EXISTS (SELECT FROM test_assignments WHERE test_id=$1)
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE idempotency_key=$1)`, in.TestID)
	})

	t.Run("Reassign", func(t *testing.T) {
		in, card := newTest(t, "История")
		card.Name = "Вторая публикация"
		card = putBuilderCard(t, ctx, author, card)
		second := publishForRestore(t, ctx, author, &card, answerID2)
		w := admin.request(ctx, "GET", assignmentOptionsPath+"?q="+url.QueryEscape(card.Name), nil)
		p := questionResult[testPage[assignmentTestOption]](t, w, 200)
		if p.Total != 1 || len(p.Items) != 1 || p.Items[0].TestVersionID != second.ID ||
			p.Items[0].PublishedVersion != second.Version || p.Items[0].Name != card.Name {
			t.Fatalf("не выбрана последняя публикация: %s", w.Body)
		}
		testReassign(t, ctx, pool, admin, in, second)
	})

	t.Run("Legacy", func(t *testing.T) {
		in, _ := newTest(t, "Прежние назначения")
		testLegacyAssignments(t, ctx, pool, admin, in)
	})

	t.Run("Locks", func(t *testing.T) {
		in, _ := newTest(t, "Блокировки")
		testCreateLocks(t, ctx, pool, admin, in)
	})
}

func testReassign(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin, in assignmentCreateInput, second testPublication) {
	// За тем же ключом можно уточнить выбор после отказа и явно
	// назначить первую публикацию, зная актуальный номер второй.
	assignmentConflict(t, assignmentPost(t, admin, "", in.TestID, in)(ctx), "version_conflict", "")
	in.ExpectedPublishedVersion = second.Version
	limit := 600
	in.TimeLimitSeconds = &limit
	create := assignmentPost(t, admin, "", in.TestID, in)
	locked := blockedRequests(t, ctx, pool, "SELECT id FROM test_versions WHERE id=$1 FOR UPDATE", []any{in.TestVersionID}, create)
	first := assignmentAccepted(t, locked[0])
	checkAttemptRows(t, ctx, pool, `SELECT a.status='assigned' AND a.revision=1 AND a.attempts_started=0
		AND a.test_id=$2 AND a.test_version_id=$3 AND a.collaborator_id=$4 AND a.previous_assignment_id IS NULL
		AND a.assigned_by=u.id AND a.source_type='manual' AND a.creation_method='manual'
		AND a.source_id IS NULL AND a.source_item_id IS NULL AND a.time_limit_seconds=$5
		AND a.assigned_at=a.created_at AND a.assigned_at<=o.created_at AND a.effective_due_at IS NULL
		AND o.id=$6 AND o.assignment_id=a.id AND o.action='create' AND o.actor_login=$7
		AND o.data#>>'{after,time_limit_seconds}'='600' AND u.login=o.actor_login
		FROM test_assignments a JOIN test_assignment_operations o ON a.creation_operation_id=o.id
		JOIN accounts u ON u.id=o.actor_account_id WHERE a.id=$1`,
		first.AssignmentID, in.TestID, in.TestVersionID, in.CollaboratorID, limit, first.OperationID, admin.login)

	in.TestVersionID = second.ID
	assignmentConflict(t, assignmentPost(t, admin, "", in.TestID, in)(ctx), "request_conflict", "")
	duplicate := assignmentPost(t, admin, "", in.CollaboratorID, in)
	assignmentConflict(t, duplicate(ctx), "already_exists", first.AssignmentID)
	path := "/" + strings.ToUpper(first.AssignmentID) + "/reassign"
	repeat := assignmentReassignInput{Revision: first.Revision, assignmentVersion: in.assignmentVersion}
	assignmentConflict(t, assignmentPost(t, admin, path, first.AssignmentID, repeat)(ctx), "already_exists", first.AssignmentID)

	store := pgAttemptStore{pool: pool}
	started, err := store.start(ctx, in.CollaboratorID, first.AssignmentID, answerID1, first.Revision)
	if err != nil || started.state == nil {
		t.Fatalf("запуск назначенной публикации: %v", err)
	}
	assignmentConflict(t, duplicate(ctx), "already_exists", first.AssignmentID)
	finish := finishStep(`{"text":"  Эталон  с пробелами "}`)
	finish.itemID = started.state.Question.ItemID
	done, err := store.transact(ctx, in.CollaboratorID, assignmentCommand{
		assignmentID: first.AssignmentID, attemptID: started.attemptID, expectedRevision: started.revision,
		requestID: answerID2, attemptCommand: finish,
	})
	if err != nil || done.status != "completed" {
		t.Fatalf("завершение назначения: %v", err)
	}
	history := func() string {
		t.Helper()
		var saved string
		err := pool.QueryRow(ctx, `SELECT jsonb_build_array(a,p,b,e,r,
			(SELECT jsonb_agg(c ORDER BY request_id) FROM test_assignment_commands c WHERE c.assignment_id=a.id))::text
			FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
			JOIN test_assignment_answers b ON b.attempt_id=p.id
			JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
			JOIN v_test_results r ON r.id=a.id
			WHERE a.id=$1 AND r.version=1 AND r.valid_until IS NOT NULL AND r.is_current`, first.AssignmentID).Scan(&saved)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	before := history()
	assignmentConflict(t, duplicate(ctx), "reassignment_required", first.AssignmentID)
	assignmentConflict(t, assignmentPost(t, admin, path, first.AssignmentID, repeat)(ctx), "revision_conflict", "")
	repeat.Revision = done.revision
	from := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	due := from.Add(24 * time.Hour)
	repeat.AvailableFrom, repeat.DueAt = &from, &due
	reassign := assignmentPost(t, admin, path, first.AssignmentID, repeat)
	next := assignmentAccepted(t, reassign(ctx))
	checkAttemptRows(t, ctx, pool, `SELECT n.status='assigned' AND n.revision=1 AND n.attempts_started=0
		AND n.test_id=a.test_id AND n.collaborator_id=a.collaborator_id AND n.test_version_id=$3
		AND n.assignment_key<>a.assignment_key AND n.available_from=$4 AND n.due_at=$5
		AND n.time_limit_seconds IS NULL AND n.effective_due_at IS NULL AND n.credited_attempt_id IS NULL
		AND n.assigned_by=a.assigned_by AND o.action='reassign' AND o.id=$6 AND o.assignment_id=n.id
		FROM test_assignments n JOIN test_assignments a ON a.id=n.previous_assignment_id
		JOIN test_assignment_operations o ON o.id=n.creation_operation_id WHERE n.id=$1 AND a.id=$2`,
		next.AssignmentID, first.AssignmentID, second.ID, from, due, next.OperationID)
	assignmentConflict(t, assignmentPost(t, admin, path, next.AssignmentID, repeat)(ctx), "already_exists", next.AssignmentID)

	// Новая версия и закрытие теста не меняют подтверждения ни одной операции.
	if _, err := pool.Exec(ctx, `WITH closed AS (UPDATE tests SET status='closed' WHERE id=$1 RETURNING id)
		INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,3,source_revision,published_by,published_by_login,data FROM test_versions
		WHERE test_id IN (SELECT id FROM closed) AND version=2`, in.TestID); err != nil {
		t.Fatal(err)
	}
	if assignmentAccepted(t, create(ctx)) != first || assignmentAccepted(t, reassign(ctx)) != next || history() != before {
		t.Fatal("повтор запроса изменил подтверждение или сохранённый результат")
	}
	// Отмена повторной выдачи закрытого теста сохраняет действующий результат
	// по первой публикации вместе с его сроком, ответами и командами.
	cancel := assignmentPost(t, admin, "/"+next.AssignmentID+"/cancel", next.AssignmentID,
		assignmentCancelInput{next.Revision, "Достаточно первого результата"})
	checkAssignmentChange(t, cancel(ctx), next.AssignmentID, next.Revision+1)
	if history() != before {
		t.Fatal("отмена повторной выдачи изменила предыдущее назначение")
	}
	checkAttemptRows(t, ctx, pool, "SELECT count(*)=2 FROM test_assignments WHERE test_id=$1", in.TestID)
}

func testLegacyAssignments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin, in assignmentCreateInput) {
	// Два старых назначения не охвачены частичным уникальным индексом.
	const insert = `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
		source_type,creation_method,assignment_key,assigned_at)
		VALUES ($1,$2,$3,'api','api',gen_random_uuid()::text,now()-$4::int*interval '1 day') RETURNING id::text`
	var open, closed string
	for i, id := range []*string{&closed, &open} {
		if err := pool.QueryRow(ctx, insert, in.TestID, in.TestVersionID, in.CollaboratorID, i+1).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE test_assignments SET status='cancelled', finished_at=now(),
		finish_reason='cancelled' WHERE id=$1`, closed); err != nil {
		t.Fatal(err)
	}
	create := assignmentPost(t, admin, "", in.TestID, in)
	repeat := assignmentPost(t, admin, "/"+closed+"/reassign", closed,
		assignmentReassignInput{Revision: 2, assignmentVersion: in.assignmentVersion})
	assignmentConflict(t, create(ctx), "already_exists", open)
	assignmentConflict(t, repeat(ctx), "already_exists", open)
	stale := assignmentPost(t, admin, "/"+open+"/reassign", open,
		assignmentReassignInput{Revision: 1, assignmentVersion: in.assignmentVersion})
	expired := blockedRequests(t, ctx, pool, `UPDATE test_assignments SET status='expired', finished_at=now(),
		finish_reason='deadline' WHERE id=$1`, []any{open}, stale)
	assignmentConflict(t, expired[0], "revision_conflict", "")
	assignmentConflict(t, create(ctx), "reassignment_required", closed)
	next := assignmentAccepted(t, repeat(ctx))
	checkAttemptRows(t, ctx, pool, `SELECT a.previous_assignment_id=$2 AND a.source_type='manual'
		AND (SELECT count(*)=2 FROM test_assignments WHERE test_id=a.test_id AND assigned_by IS NULL
			AND creation_operation_id IS NULL AND source_type='api' AND revision=2)
		FROM test_assignments a WHERE id=$1`, next.AssignmentID, closed)
}

func testCreateLocks(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin, in assignmentCreateInput) {
	post := assignmentPost(t, admin, "", in.TestID, in)
	// Публикация ещё не видна в снимке SELECT ... FOR SHARE, который её ждёт.
	published := blockedRequests(t, ctx, pool, `WITH locked AS (SELECT id FROM tests WHERE id=$1 FOR UPDATE)
		INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,2,source_revision,published_by,published_by_login,data FROM test_versions
		WHERE test_id IN (SELECT id FROM locked)`, []any{in.TestID}, post)
	assignmentConflict(t, published[0], "version_conflict", "")
	in.ExpectedPublishedVersion = 2
	post = assignmentPost(t, admin, "", in.TestID, in)
	args := []any{in.CollaboratorID}
	dismissed := blockedRequests(t, ctx, pool, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", args, post)
	assignmentConflict(t, dismissed[0], "employee_dismissed", "")
	// Оба запроса с разными ключами ждут восстановления сотрудника.
	other := assignmentPost(t, admin, "", in.CollaboratorID, in)
	both := blockedRequests(t, ctx, pool, "UPDATE collaborators SET is_dismiss=false WHERE id=$1", args, post, other)
	if both[0].Code != 201 {
		both[0], both[1] = both[1], both[0]
	}
	winner := assignmentAccepted(t, both[0])
	assignmentConflict(t, both[1], "already_exists", winner.AssignmentID)
	checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND bool_and(id=$2) FROM test_assignments WHERE test_id=$1`,
		in.TestID, winner.AssignmentID)
}
