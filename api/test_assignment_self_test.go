package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const selfOptionsPath = "/portal/tests/self-options"

func selfHandler(store authStore, pool *pgxpool.Pool) http.Handler {
	portal := &authService{portal: true, store: store, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerSelfAssignments(mux, portal, newAssignmentStore(pool))
	return portal.csrf(mux)
}

func TestAssignmentSelfRoutes(t *testing.T) {
	id := answerID2
	handler := selfHandler(&fakeStore{u: user{ID: id, CollaboratorID: &id}}, nil)
	const path = "/portal/tests/" + answerID1 + "/self-assign"
	const body = `{"expected_published_version":1}`
	for _, method := range []string{"GET", "POST"} {
		r := publishRequest(path, body, answerID1)
		if method == "GET" {
			r = httptest.NewRequest("GET", selfOptionsPath, nil)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatalf("%s без сессии: HTTP %d", method, w.Code)
		}
	}
	client := questionAdmin{handler: handler, cookie: &http.Cookie{Name: "lms_portal_session", Value: strings.Repeat("A", 43)}}
	for _, tc := range []struct{ method, path, key, field string }{
		{"GET", selfOptionsPath + "?q=%00", "", "q"},
		{"GET", selfOptionsPath + "?limit=101", "", "pagination"},
		{"POST", "/portal/tests/bad/self-assign", answerID1, "id"},
		{"POST", path, "", "Idempotency-Key"},
	} {
		w := client.requestWithKey(context.Background(), tc.method, tc.path, []byte(body), tc.key)
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
	for _, field := range []string{"collaborator_id", "test_version_id", "assigned_by", "source_type",
		"available_from", "due_at", "time_limit_seconds", "attempts_limit"} {
		input := map[string]any{"expected_published_version": 1, field: answerID3}
		w := client.requestWithKey(context.Background(), "POST", path, builderJSON(t, input), answerID1)
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", field)
	}
	r := publishRequest(path, body, answerID1)
	r.AddCookie(client.cookie)
	r.Header.Del("Origin")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("запрос без Origin: HTTP %d", w.Code)
	}
}

func selfPost(t *testing.T, client questionAdmin, id, key string, version int) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	body := builderJSON(t, assignmentSelfInput{version})
	return func(ctx context.Context) *httptest.ResponseRecorder {
		return client.requestWithKey(ctx, "POST", "/portal/tests/"+id+"/self-assign", body, key)
	}
}

func selfPage(t *testing.T, ctx context.Context, client questionAdmin, query string, total int64, want ...assignmentSelfOption) {
	t.Helper()
	w := client.request(ctx, "GET", selfOptionsPath+query, nil)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("поиск %q: HTTP %d %s", query, w.Code, w.Body)
	}
	// Сравниваем полный JSON, включая отсутствие служебных полей.
	if want == nil {
		want = []assignmentSelfOption{}
	}
	checkBuilderJSON(t, testPage[assignmentSelfOption]{Items: want, Total: total}, w.Body.String())
}

func (f recipientFixture) portalEmployee(t *testing.T, login string) (questionAdmin, string) {
	t.Helper()
	id := f.insert(t, "INSERT INTO collaborators(lastname,login) VALUES ('Сотрудник',$1)", login)
	f.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash) VALUES ($1,'unused')", id)
	return f.portalSession(t, id, login), id
}

func (f recipientFixture) portalSession(t *testing.T, id, login string) questionAdmin {
	t.Helper()
	portal := portalStore{f.pool}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		t.Fatal(err)
	}
	verified := context.WithValue(f.ctx, verifiedHashKey{}, "unused")
	if err := portal.create(context.WithValue(verified, verifiedLoginKey{}, login), id, token, time.Hour); err != nil {
		t.Fatal(err)
	}
	return questionAdmin{selfHandler(portal, f.pool), login, &http.Cookie{
		Name: "lms_portal_session", Value: base64.RawURLEncoding.EncodeToString(token),
	}}
}

func testPostgresAssignmentSelf(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	f := recipientFixture{ctx: ctx, pool: pool}
	store := pgTestStore{pool}
	author, admin := versionAdmins(t, ctx, store)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	publish := func(t *testing.T, name, mode string) testPublication {
		t.Helper()
		card, _ := singleSnapshotTest(t, ctx, store, author)
		card.Name, card.Status, card.AccessMode = name, "active", mode
		limit := 900
		card.TimeLimitSeconds, card.Code = &limit, ptr("internal-code")
		saved := putBuilderCard(t, ctx, author, *card)
		return publishForRestore(t, ctx, author, &saved, saved.ID)
	}
	client, person := f.portalEmployee(t, "portal.first")

	t.Run("Options", func(t *testing.T) {
		first := publish(t, "Public A%_", "open")
		second := publish(t, "Public Beta", "open")
		a := assignmentSelfOption{first.TestID, "Public A%_", 1, first.PublishedAt}
		b := assignmentSelfOption{second.TestID, "Public Beta", 1, second.PublishedAt}
		f.exec(t, "UPDATE tests SET name='Секретный черновик' WHERE id=$1", first.TestID)
		unpublished := f.insert(t, "INSERT INTO tests(name,status,access_mode) VALUES ('Public Draft','active','open')")
		restricted := publish(t, "Public Restricted", "assigned")
		f.exec(t, "UPDATE tests SET access_mode='open' WHERE id=$1", restricted.TestID)
		closed := publish(t, "Public Closed", "open")
		f.exec(t, "UPDATE tests SET status='closed' WHERE id=$1", closed.TestID)
		damaged := publish(t, "Public Broken", "open")
		f.exec(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
			SELECT test_id,2,source_revision+1,published_by,published_by_login,data
			FROM test_versions WHERE id=$1`, damaged.ID)
		selfPage(t, ctx, client, "?q=public", 2, a, b)
		selfPage(t, ctx, client, "?q=public&limit=1&offset=1", 2, b)
		selfPage(t, ctx, client, "?q=public&offset=2", 2)
		selfPage(t, ctx, client, "?q="+url.QueryEscape("%_"), 1, a)
		for _, q := range []string{"Секретный", "internal-code", "Эталон", author.login} {
			selfPage(t, ctx, client, "?q="+url.QueryEscape(q), 0)
		}
		for id, version := range map[string]int{unpublished: 1, restricted.TestID: 1, closed.TestID: 1, damaged.TestID: 2} {
			w := selfPost(t, client, id, id, version)(ctx)
			assignmentConflict(t, w, "self_unavailable", "")
			checkBuilderJSON(t, errAssignmentSelf, w.Body.String())
		}
		checkQuestionHTTPError(t, selfPost(t, client, answerID1, answerID2, 1)(ctx), 404, "test_assignment_not_found", "test_id")
		blocked := blockedRequests(t, ctx, pool, "UPDATE tests SET access_mode='assigned' WHERE id=$1",
			[]any{first.TestID}, selfPost(t, client, first.TestID, first.ID, 1))
		assignmentConflict(t, blocked[0], "self_unavailable", "")
		selfPage(t, ctx, client, "?q=public", 1, b)
		checkAttemptRows(t, ctx, pool, `SELECT NOT EXISTS (SELECT FROM test_assignments a
			JOIN test_versions v ON v.id=a.test_version_id WHERE a.collaborator_id=$1
			AND v.data #>> '{test,name}' LIKE 'Public %')`, person)
	})

	t.Run("OptionCache", func(t *testing.T) {
		a := publish(t, "Catalog A", "open")
		b := publish(t, "Catalog B", "open")
		s := newAssignmentStore(pool)
		var calls atomic.Int32
		errs := concurrentPreviewCalls(8, func() error {
			var employee *string
			if calls.Add(1)%2 == 0 {
				employee = &person
			}
			page, err := s.testOptions(ctx, "Catalog", 1, 0, employee)
			if err != nil {
				return err
			}
			if page.Total != 2 || len(page.Items) != 1 || page.Items[0].TestVersionID != a.ID {
				return fmt.Errorf("неверная первая страница: %+v", page)
			}
			return nil
		})
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		cached := func(v testPublication) *checkedAssignmentOption {
			t.Helper()
			value, ok := s.options.latest.Load(v.TestID)
			if !ok {
				t.Fatal("публикация не проверена", v.ID)
			}
			return value.(*checkedAssignmentOption)
		}
		first, second := cached(a), cached(b)
		if first.timers.Sections[0].Items != nil || second.timers.Sections[0].Items != nil {
			t.Fatal("в кэше остались вопросы публикации")
		}
		page, err := s.testOptions(ctx, "Catalog", 1, 1, &person)
		if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].TestVersionID != b.ID ||
			cached(a) != first || cached(b) != second {
			t.Fatalf("повторная загрузка при смене страницы: %+v, %v", page, err)
		}

		// Метаданные совпадают, повреждение заметно только при проверке вопроса.
		broken := f.insert(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
			SELECT test_id,2,source_revision,published_by,published_by_login,
				data #- '{sections,0,items,0,question,data}' FROM test_versions WHERE id=$1`, a.ID)
		page, err = s.testOptions(ctx, "Catalog", 1, 0, nil)
		if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].TestVersionID != b.ID ||
			cached(a).item.TestVersionID != broken || cached(a).timers != nil || cached(b) != second {
			t.Fatalf("повреждённая версия изменила пагинацию: %+v, %v", page, err)
		}
		latest := f.insert(t, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
			SELECT test_id,3,source_revision,published_by,published_by_login,data FROM test_versions WHERE id=$1`, a.ID)
		f.exec(t, "UPDATE tests SET access_mode='assigned' WHERE id=$1", b.TestID)
		page, err = s.testOptions(ctx, "Catalog", 1, 0, &person)
		if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].TestVersionID != latest {
			t.Fatalf("не учтено изменение доступа или публикации: %+v, %v", page, err)
		}
	})

	t.Run("InheritedPeriod", func(t *testing.T) {
		card, _ := singleSnapshotTest(t, ctx, store, author)
		// Публикация корректна, но срок действия результата выходит за
		// границы поддерживаемых дат даже при немедленном запуске.
		days := 2147483647
		card.Name, card.Status, card.AccessMode, card.ResultValidityDays = "Overflow", "active", "open", &days
		saved := putBuilderCard(t, ctx, author, *card)
		v := publishForRestore(t, ctx, author, &saved, saved.ID)
		selfPage(t, ctx, client, "?q=Overflow", 0)
		assignmentConflict(t, selfPost(t, client, v.TestID, v.ID, 1)(ctx), "self_unavailable", "")
	})

	t.Run("Replay", func(t *testing.T) {
		v := publish(t, "Personal", "open")
		other, otherID := f.portalEmployee(t, "portal.second")
		path := "/portal/tests/" + v.TestID + "/self-assign"
		forged := map[string]any{"expected_published_version": 1, "collaborator_id": otherID}
		w := client.requestWithKey(ctx, "POST", path, builderJSON(t, forged), v.ID)
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", "collaborator_id")
		post := selfPost(t, client, v.TestID, v.ID, 1)
		both := blockedRequests(t, ctx, pool, "SELECT id FROM collaborators WHERE id=$1 FOR UPDATE", []any{person}, post, post)
		first := assignmentAccepted(t, both[0])
		if assignmentAccepted(t, both[1]) != first {
			t.Fatal("повтор с тем же ключом изменил подтверждение")
		}
		checkAttemptRows(t, ctx, pool, `SELECT a.test_version_id=$2 AND a.collaborator_id=$3
			AND a.source_type='self' AND a.creation_method='self' AND a.assigned_by IS NULL
			AND a.previous_assignment_id IS NULL AND a.status='assigned' AND a.attempts_started=0
			AND a.available_from IS NULL AND a.due_at IS NULL AND a.time_limit_seconds IS NULL
			AND o.id=$4 AND o.action='self_assign' AND o.actor_account_id IS NULL
			AND o.actor_collaborator_id=$3 AND o.actor_login=$5 AND o.assignment_id=a.id
			AND o.idempotency_key=$2 AND o.created_count=1 AND o.accepted_revision=a.revision
			FROM test_assignments a JOIN test_assignment_operations o ON a.creation_operation_id=o.id
			WHERE a.id=$1`, first.AssignmentID, v.ID, person, first.OperationID, client.login)
		selfPage(t, ctx, client, "?q=Personal&collaborator_id="+otherID, 0)
		selfPage(t, ctx, other, "?q=Personal", 1, assignmentSelfOption{v.TestID, "Personal", 1, v.PublishedAt})
		second := assignmentAccepted(t, selfPost(t, other, v.TestID, v.ID, 1)(ctx))
		if second.AssignmentID == first.AssignmentID || second.OperationID == first.OperationID {
			t.Fatal("сотрудник получил чужое подтверждение")
		}
		assignmentConflict(t, selfPost(t, client, v.TestID, v.ID, 2)(ctx), "request_conflict", "")
		assignmentConflict(t, selfPost(t, client, answerID1, v.ID, 1)(ctx), "request_conflict", "")
		duplicate := selfPost(t, client, v.TestID, v.TestID, 1)
		assignmentConflict(t, duplicate(ctx), "self_unavailable", "")
		cancel := assignmentPost(t, admin, "/"+first.AssignmentID+"/cancel", first.AssignmentID,
			assignmentCancelInput{first.Revision, "Решение администратора"})
		checkAssignmentChange(t, cancel(ctx), first.AssignmentID, 2)
		assignmentConflict(t, duplicate(ctx), "self_unavailable", "")
		selfPage(t, ctx, client, "?q=Personal", 0)
		f.exec(t, "UPDATE tests SET access_mode='assigned' WHERE id=$1", v.TestID)
		if assignmentAccepted(t, post(ctx)) != first {
			t.Fatal("потеря ответа и изменение доступа повлияли на подтверждение")
		}
		checkAttemptRows(t, ctx, pool, "SELECT count(*)=2 FROM test_assignments WHERE test_id=$1", v.TestID)
	})

	t.Run("CompletedManual", func(t *testing.T) {
		v := publish(t, "Completed", "open")
		manual := assignmentPost(t, admin, "", v.ID, assignmentCreateInput{TestID: v.TestID, CollaboratorID: person,
			assignmentVersion: assignmentVersion{v.ID, 1}})
		c := assignmentAccepted(t, manual(ctx))
		attempts := pgAttemptStore{pool: pool}
		start, err := attempts.start(ctx, person, c.AssignmentID, answerID1, c.Revision)
		if err != nil {
			t.Fatal(err)
		}
		finish := finishStep(`{"text":"Эталон с пробелами"}`)
		finish.itemID = start.state.Question.ItemID
		done, err := attempts.transact(ctx, person, assignmentCommand{
			assignmentID: c.AssignmentID, attemptID: start.attemptID, expectedRevision: start.revision,
			requestID: answerID2, attemptCommand: finish,
		})
		if err != nil || done.status != "completed" {
			t.Fatalf("завершение назначения: %v", err)
		}
		selfPage(t, ctx, client, "?q=Completed", 0)
		w := selfPost(t, client, v.TestID, v.ID, 1)(ctx)
		assignmentConflict(t, w, "self_unavailable", "")
		checkBuilderJSON(t, errAssignmentSelf, w.Body.String())
		checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND bool_and(id=$2 AND status='completed'
			AND revision=$3 AND credited_attempt_id=$4) FROM test_assignments WHERE test_id=$1`,
			v.TestID, c.AssignmentID, done.revision, start.attemptID)
	})

	t.Run("Versions", func(t *testing.T) {
		v := publish(t, "Versions", "open")
		legacy := f.insert(t, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
			source_type,creation_method,assignment_key) VALUES ($1,$2,$3,'api','api','legacy')`,
			v.TestID, v.ID, person)
		old := selfPost(t, client, v.TestID, v.ID, 1)
		assignmentConflict(t, old(ctx), "self_unavailable", "")
		// Публикация фиксируется, пока запрос ожидает блокировки теста.
		blocked := blockedRequests(t, ctx, pool, `WITH locked AS (SELECT id FROM tests WHERE id=$1 FOR UPDATE)
			INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
			SELECT test_id,2,source_revision,published_by,published_by_login,data
			FROM test_versions WHERE test_id IN (SELECT id FROM locked)`, []any{v.TestID}, old)
		assignmentConflict(t, blocked[0], "version_conflict", "")
		post := selfPost(t, client, v.TestID, v.ID, 2)
		assignmentConflict(t, post(ctx), "self_unavailable", "")
		selfPage(t, ctx, client, "?q=Versions", 0)
		f.exec(t, "UPDATE test_assignments SET status='expired',finished_at=now(),finish_reason='deadline' WHERE id=$1", legacy)
		var at time.Time
		if err := pool.QueryRow(ctx, "SELECT published_at FROM test_versions WHERE test_id=$1 AND version=2", v.TestID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		selfPage(t, ctx, client, "?q=Versions", 1, assignmentSelfOption{v.TestID, "Versions", 2, at})
		next := assignmentAccepted(t, post(ctx))
		checkAttemptRows(t, ctx, pool, `SELECT a.previous_assignment_id=$2 AND v.version=2
			FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id WHERE a.id=$1`, next.AssignmentID, legacy)
		_, err := (pgAttemptStore{pool: pool}).start(ctx, person, next.AssignmentID, v.ID, next.Revision)
		if err != nil {
			t.Fatal(err)
		}
		checkAttemptRows(t, ctx, pool, `SELECT status='in_progress' AND expires_at=started_at+interval '900 seconds'
			FROM test_assignments WHERE id=$1`, next.AssignmentID)
		assignmentConflict(t, selfPost(t, client, v.TestID, v.TestID, 2)(ctx), "self_unavailable", "")
	})

	t.Run("Session", func(t *testing.T) {
		v := publish(t, "Session", "open")
		user, id := f.portalEmployee(t, "portal.blocked")
		post := selfPost(t, user, v.TestID, v.ID, 1)
		for _, stmt := range []string{
			"UPDATE portal_credentials SET is_active=false WHERE collaborator_id=$1",
			"DELETE FROM portal_sessions WHERE collaborator_id=$1",
		} {
			blocked := blockedRequests(t, ctx, pool, stmt, []any{id}, post)
			for _, w := range []*httptest.ResponseRecorder{blocked[0], post(ctx), user.request(ctx, "GET", selfOptionsPath, nil)} {
				if w.Code != 401 {
					t.Fatalf("после потери доступа получен HTTP %d %s", w.Code, w.Body)
				}
			}
			f.exec(t, "UPDATE portal_credentials SET is_active=true WHERE collaborator_id=$1", id)
		}
		checkAttemptRows(t, ctx, pool, `SELECT NOT EXISTS (SELECT FROM test_assignments WHERE collaborator_id=$1)
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE actor_collaborator_id=$1)`, id)
	})

	t.Run("AdminRace", func(t *testing.T) {
		v := publish(t, "Race", "open")
		manual := assignmentPost(t, admin, "", v.ID, assignmentCreateInput{TestID: v.TestID, CollaboratorID: person,
			assignmentVersion: assignmentVersion{v.ID, 1}})
		self := selfPost(t, client, v.TestID, v.ID, 1)
		responses := blockedRequests(t, ctx, pool, "SELECT id FROM collaborators WHERE id=$1 FOR UPDATE",
			[]any{person}, manual, self)
		if responses[0].Code != 201 {
			responses[0], responses[1] = responses[1], responses[0]
		}
		winner := assignmentAccepted(t, responses[0])
		var source string
		if err := pool.QueryRow(ctx, "SELECT source_type FROM test_assignments WHERE id=$1", winner.AssignmentID).Scan(&source); err != nil {
			t.Fatal(err)
		}
		if source == "self" {
			assignmentConflict(t, responses[1], "already_exists", winner.AssignmentID)
		} else {
			assignmentConflict(t, responses[1], "self_unavailable", "")
		}
		checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND bool_and(id=$2)
			AND (SELECT count(*)=1 FROM test_assignment_operations WHERE idempotency_key=$3)
			FROM test_assignments WHERE test_id=$1`, v.TestID, winner.AssignmentID, v.ID)
	})
}
