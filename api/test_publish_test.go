package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const publishPath = builderCardPath + "/publish"
const publishBody = `{"revision":7,"question_revisions":[{"question_id":"` + answerID2 +
	`","revision":9007199254740993}],"expected_published_version":null}`

type fakePublisher struct {
	id, key string
	in      testPublishInput
	err     error
}

func (s *fakePublisher) publish(ctx context.Context, id string, in testPublishInput, key string) (*testPublication, error) {
	s.id, s.key, s.in = id, key, in
	actor := ctx.Value(userKey{}).(user)
	return &testPublication{
		ID: answerID3, TestID: id, Version: 1, SourceRevision: in.Revision,
		PublishedAt: time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), PublishedBy: actor.ID, PublishedByLogin: actor.Login,
	}, s.err
}

func publishHandler(store testPublisher, auth authStore) http.Handler {
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestPublish(mux, a, store)
	return a.csrf(mux)
}

func publishRequest(path, body string, keys ...string) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", questionOrigin)
	for _, key := range keys {
		r.Header.Add("Idempotency-Key", key)
	}
	return r
}

func TestPublishREADME(t *testing.T) {
	examples := publicationExamples(t)
	var published testPublication
	if err := json.Unmarshal(examples["published"], &published); err != nil {
		t.Fatal(err)
	}
	checkBuilderJSON(t, published, string(examples["published"]))
	auth := &fakeStore{u: user{ID: published.PublishedBy, Login: published.PublishedByLogin, Role: "admin"}}
	path := testsPath + "/" + published.TestID
	post := func(handler http.Handler, suffix, name, key string) {
		t.Helper()
		r := publishRequest(path+suffix, string(examples[name]), key)
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		questionResult[testPublication](t, w, http.StatusCreated)
	}
	store := &fakePublisher{}
	post(publishHandler(store, auth), "/publish", "publish", "50000000-0000-4000-8000-000000000001")
	checkBuilderJSON(t, store.in, string(examples["publish"]))
	if published.ID != creationID("test_versions", auth.u.ID, store.key).String() ||
		!published.matchesPublish(store.id, auth.u.ID, store.in, examples["snapshot"]) {
		t.Fatal("пример запроса не соответствует первой публикации и её снимку")
	}

	var current []snapshotSourceQuestion
	snapshot, problem := parseTestSnapshot(examples["snapshot"])
	if problem != nil {
		t.Fatal(problem)
	}
	for _, section := range snapshot.Sections {
		for _, item := range section.Items {
			q := item.Question
			current = append(current, snapshotSourceQuestion{ID: q.ID, Revision: q.Revision,
				questionInput: questionInput{questionFields: q.questionFields}})
		}
	}
	current[0].Revision++
	conflict := checkSnapshotRevisions(store.in.QuestionRevisions, current)
	checkBuilderJSON(t, conflict, string(examples["questions-conflict"]))

	versions := &fakeVersionStore{}
	post(versionHandler(versions, auth), "/versions/1/restore", "restore", answerID2)
	if versions.id != published.TestID || versions.number != published.Version || versions.expected != 3 {
		t.Fatal("ожидалось восстановление первой версии после третьей")
	}
}

func TestExtendedPublishREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-publication", "extended-publish", "extended-published")
	var version testPublication
	if err := json.Unmarshal(examples["extended-published"], &version); err != nil {
		t.Fatal(err)
	}
	checkBuilderJSON(t, version, string(examples["extended-published"]))
	auth := &fakeStore{u: user{ID: version.PublishedBy, Login: version.PublishedByLogin, Role: "admin"}}
	store := &fakePublisher{}
	r := publishRequest(testsPath+"/"+version.TestID+"/publish", string(examples["extended-publish"]),
		"50000000-0000-4000-8000-000000000015")
	r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
	w := httptest.NewRecorder()
	publishHandler(store, auth).ServeHTTP(w, r)
	questionResult[testPublication](t, w, http.StatusCreated)
	checkBuilderJSON(t, store.in, string(examples["extended-publish"]))
	snapshot := readmeExtendedPublication(t).snapshot
	if version.ID != creationID("test_versions", auth.u.ID, store.key).String() ||
		!version.matchesPublish(store.id, auth.u.ID, store.in, builderJSON(t, snapshot)) {
		t.Fatal("запрос первой публикации «Меры длины» не соответствует снимку 3/3")
	}
}

func TestPublishPermissions(t *testing.T) {
	store := &fakePublisher{}
	for _, tc := range []struct {
		cookie string
		auth   fakeStore
		want   int
	}{
		{"", fakeStore{}, 401},
		{"lms_portal_session", fakeStore{u: user{Role: "admin"}}, 401},
		{"lms_session", fakeStore{err: pgx.ErrNoRows}, 401},
		{"lms_session", fakeStore{u: user{Role: "employee"}}, 403},
		{"lms_session", fakeStore{err: errors.New("db down")}, 503},
	} {
		r := publishRequest(publishPath, publishBody, answerID1)
		if tc.cookie != "" {
			r.AddCookie(&http.Cookie{Name: tc.cookie, Value: strings.Repeat("A", 43)})
		}
		w := httptest.NewRecorder()
		publishHandler(store, &tc.auth).ServeHTTP(w, r)
		if w.Code != tc.want || store.id != "" {
			t.Fatalf("ожидался отказ HTTP %d до обращения к хранилищу, получен %d", tc.want, w.Code)
		}
	}
}

func TestPublishHTTP(t *testing.T) {
	store := &fakePublisher{}
	handler := publishHandler(store, &fakeStore{u: user{ID: snapshotTestID, Login: "author", Role: "admin"}})
	post := func(path, body string, keys ...string) *httptest.ResponseRecorder {
		r := publishRequest(path, body, keys...)
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	checkQuestionHTTPError(t, post(testsPath+"/bad/publish", publishBody, answerID1), 400, "test_validation_failed", "id")
	for _, keys := range [][]string{nil, {""}, {"ошибка"}, {answerID1, answerID1}} {
		checkQuestionHTTPError(t, post(publishPath, publishBody, keys...), 400, "test_validation_failed", "Idempotency-Key")
	}
	for _, tc := range []struct{ from, to, field string }{
		{publishBody, "", "body"}, {publishBody, "[]", "body"}, {publishBody, publishBody + "{}", "body"},
		{`"revision":7`, `"revision":0`, "revision"},
		{answerID2, "нет", "question_revisions[0].question_id"},
		{`,"expected_published_version":null`, "", "expected_published_version"},
		{"null", "0", "expected_published_version"}, {"null", "-1", "expected_published_version"},
		{"null", "1.5", "expected_published_version"}, {"null", "2147483648", "expected_published_version"},
		{"null", `"1"`, "expected_published_version"},
		{"null", `null,"expected_published_version":1`, "expected_published_version"},
		{"null", `null,"published_by":"admin"`, "published_by"},
	} {
		body := strings.Replace(publishBody, tc.from, tc.to, 1)
		checkQuestionHTTPError(t, post(publishPath, body, answerID1), 400, "test_validation_failed", tc.field)
	}
	if store.id != "" {
		t.Fatal("некорректный запрос передан в хранилище")
	}

	w := post(strings.Replace(publishPath, answerID1, strings.ToUpper(answerID1), 1), publishBody, strings.ToUpper(answerID2))
	checkQuestionResponse(t, w, 201, `{"id":"`+answerID3+`","test_id":"`+answerID1+`","version":1,"source_revision":7,
		"published_at":"2026-12-29T08:00:00Z","published_by":"`+snapshotTestID+`","published_by_login":"author",
		"restored_from_version_id":null}`)
	if store.key != answerID2 || store.id != answerID1 || store.in.ExpectedPublishedVersion != nil ||
		!slices.Equal(store.in.QuestionRevisions, []testQuestionRevision{{answerID2, 9007199254740993}}) {
		t.Fatalf("потеряны параметры публикации: %+v", store)
	}
	store.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, post(publishPath, strings.Replace(publishBody, "null", "42", 1), answerID1),
		404, "test_not_found", "id")
	if store.in.ExpectedPublishedVersion == nil || *store.in.ExpectedPublishedVersion != 42 {
		t.Fatal("не передан номер последней публикации")
	}
	store.err = errors.New("внутреннее сообщение базы")
	checkQuestionResponse(t, post(publishPath, publishBody, answerID1), 500, `{"error":"Internal Server Error"}`)
}

func TestPublishRetryIdentity(t *testing.T) {
	raw := snapshotJSON(t)
	snapshot, problem := parseTestSnapshot(raw)
	if problem != nil {
		t.Fatal(problem)
	}
	in := testPublishInput{}
	in.Revision = snapshot.Test.Revision
	for _, section := range snapshot.Sections {
		for _, item := range section.Items {
			in.QuestionRevisions = append(in.QuestionRevisions, testQuestionRevision{item.QuestionID, item.QuestionRevision})
		}
	}
	slices.Reverse(in.QuestionRevisions)
	p := testPublication{TestID: snapshot.Test.ID, PublishedBy: answerID1, Version: 1, SourceRevision: in.Revision}
	if !p.matchesPublish(p.TestID, answerID1, in, raw) {
		t.Fatal("порядок редакций не должен влиять на повтор запроса")
	}
	if p.matchesPublish(p.TestID, answerID2, in, raw) || p.matchesPublish(p.TestID, answerID1, in, []byte(minimalTestDocument)) {
		t.Fatal("принята публикация другого администратора или повреждённый снимок")
	}
	p.RestoredFromVersionID = ptr(answerID3)
	if p.matchesPublish(p.TestID, answerID1, in, raw) {
		t.Fatal("восстановление принято за публикацию конструктора")
	}
}
