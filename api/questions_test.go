package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	questionOrigin = "http://localhost:8082"
	questionURL    = "/admin/questions/" + answerID1
	draftRequest   = `{"code":"","title":"Заголовок","type":"multiple_choice","status":"draft",
		"content":null,"default_points":1.2345,"data":{"schema_version":1}}`
)

type fakeQuestionStore struct {
	page          questionPage
	q, id         string
	limit, offset int
	card          *questionCard
	err           error
}

func (s *fakeQuestionStore) list(_ context.Context, q string, limit, offset int) (questionPage, error) {
	s.q, s.limit, s.offset = q, limit, offset
	return s.page, s.err
}

func (s *fakeQuestionStore) read(_ context.Context, id string) (*questionCard, error) {
	s.id = id
	return s.card, s.err
}

func (s *fakeQuestionStore) create(ctx context.Context, fields questionFields, data *questionData) (*questionCard, error) {
	login := ctx.Value(userKey{}).(user).Login
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	s.card = &questionCard{
		questionFields: fields, ID: answerID1, Revision: 1, Data: data,
		CreatedAt: now, UpdatedAt: now, CreatedBy: &login, UpdatedBy: &login,
		AnswersCount: len(data.Answers),
	}
	return s.card, s.err
}

func questionTestHandler(store questionStore, auth *fakeStore) http.Handler {
	if auth == nil {
		auth = &fakeStore{u: user{Login: "author", Role: "admin"}}
	}
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerQuestions(mux, a, store)
	return a.csrf(mux)
}

func questionRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", questionOrigin)
	r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestQuestionHTTPPermissions(t *testing.T) {
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/admin/questions", ""},
		{"GET", questionURL, ""},
		{"POST", "/admin/questions", draftRequest},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			r := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			r.Header.Set("Origin", questionOrigin)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			questionTestHandler(nil, nil).ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("Без сессии получен HTTP %d", w.Code)
			}
			for _, tc := range []struct {
				auth fakeStore
				want int
			}{
				{fakeStore{err: pgx.ErrNoRows}, 401},
				{fakeStore{u: user{Role: "employee"}}, 403},
				{fakeStore{err: errors.New("db down")}, 503},
			} {
				handler := questionTestHandler(nil, &tc.auth)
				w := questionRequest(handler, route.method, route.path, route.body)
				if w.Code != tc.want {
					t.Errorf("HTTP %d, ожидался %d", w.Code, tc.want)
				}
			}
		})
	}
}

func checkQuestionHTTPError(t *testing.T, w *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	var problem questionError
	if w.Code != status || json.Unmarshal(w.Body.Bytes(), &problem) != nil ||
		problem.Code != code || problem.Field != field || problem.Message == "" {
		t.Fatalf("HTTP %d %s, ожидался %d %s (%s)", w.Code, w.Body, status, code, field)
	}
}

func TestQuestionHTTPParameters(t *testing.T) {
	handler := questionTestHandler(nil, nil)
	for _, tc := range []struct{ suffix, field string }{
		{"?limit=0", "pagination"}, {"?limit=101", "pagination"}, {"?limit=x", "pagination"},
		{"?offset=-1", "pagination"}, {"?offset=1.5", "pagination"},
		{"?q=%00", "q"}, {"?q=%ff", "q"},
		{"/bad", "id"}, {"/" + strings.ReplaceAll(answerID1, "-", ""), "id"},
		{"/z" + answerID1[1:], "id"},
	} {
		t.Run(tc.suffix, func(t *testing.T) {
			w := questionRequest(handler, "GET", "/admin/questions"+tc.suffix, "")
			checkQuestionHTTPError(t, w, 400, "question_validation_failed", tc.field)
		})
	}
}

func TestQuestionHTTPCreateValidation(t *testing.T) {
	handler := questionTestHandler(nil, nil)
	replace := func(from, to string) string { return strings.Replace(draftRequest, from, to, 1) }
	const invalid = "question_validation_failed"
	for _, tc := range []struct{ body, code, field string }{
		{"", invalid, "body"},
		{"null", invalid, "body"},
		{draftRequest + "{}", invalid, "body"},
		{replace(`"code":""`, `"code":1`), invalid, "code"},
		{replace(`"code":""`, `"code":"\u0000"`), invalid, "code"},
		{replace(`"content":null`, `"content":false`), invalid, "content"},
		{replace(`"title"`, `"title":"Первый","title"`), invalid, "title"},
		{replace("Заголовок", " "), invalid, "title"},
		{replace("1.2345", `"1"`), invalid, "default_points"},
		{replace("1.2345", "1.23456"), invalid, "default_points"},
		{replace("multiple_choice", "unknown"), "question_invalid_type", "type"},
		{replace("draft", "closed"), "question_invalid_status", "status"},
		{replace("draft", "active"), invalid, "content"},
		{replace(`"schema_version":1`, `"schema_version":2`), "question_unsupported_schema_version", "data.schema_version"},
		{replace(`"schema_version":1`, `"schema_version":1,"answers":[{}]`), invalid, "data.answers[0].id"},
		{replace(`"schema_version":1`, `"schema_version":1,"comment":"\u0000"`), invalid, "data.comment"},
		{replace(`"schema_version":1`, `"schema_version":1,"extra":false`), invalid, "data.extra"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			w := questionRequest(handler, "POST", "/admin/questions", tc.body)
			checkQuestionHTTPError(t, w, 400, tc.code, tc.field)
		})
	}
	for _, field := range strings.Fields("id revision created_at updated_at created_by updated_by tests_count answers_count confirmation Title") {
		body := replace("{", `{"`+field+`":null,`)
		w := questionRequest(handler, "POST", "/admin/questions", body)
		checkQuestionHTTPError(t, w, 400, invalid, field)
	}
}

func checkQuestionResponse(t *testing.T, w *httptest.ResponseRecorder, status int, expected string) {
	t.Helper()
	var got, want any
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
		json.Unmarshal(w.Body.Bytes(), &got) != nil || json.Unmarshal([]byte(expected), &want) != nil ||
		!reflect.DeepEqual(got, want) {
		t.Fatalf("HTTP %d %s, ожидался %d %s", w.Code, w.Body, status, expected)
	}
}

func TestQuestionHTTPCreateAndRead(t *testing.T) {
	store := &fakeQuestionStore{}
	handler := questionTestHandler(store, nil)
	const expected = `{"id":"` + answerID1 + `","title":"Заголовок","code":null,
		"type":"multiple_choice","status":"draft","content":null,"default_points":1.2345,
		"revision":1,"answers_count":0,"tests_count":0,"created_by":"author","updated_by":"author",
		"created_at":"2026-12-22T10:00:00Z","updated_at":"2026-12-22T10:00:00Z",
		"data":{"schema_version":1,"answers":[],"settings":{"shuffle_answers":false},
			"grading":{},"feedback":{"correct":"","incorrect":""},"comment":""}}`
	w := questionRequest(handler, "POST", "/admin/questions", draftRequest)
	checkQuestionResponse(t, w, 201, expected)
	w = questionRequest(handler, "GET", questionURL, "")
	checkQuestionResponse(t, w, 200, expected)
	if store.id != answerID1 {
		t.Fatal(store.id)
	}

	body := strings.Replace(draftRequest, `"code":""`, `"code":"0001"`, 1)
	body += strings.Repeat(" ", (1<<20)-len(body))
	w = questionRequest(handler, "POST", "/admin/questions", body)
	checkQuestionResponse(t, w, 201, strings.Replace(expected, `"code":null`, `"code":"0001"`, 1))
	w = questionRequest(handler, "POST", "/admin/questions", body+" ")
	if w.Code != 413 {
		t.Fatal(w.Code)
	}
}

func TestQuestionHTTPList(t *testing.T) {
	store := &fakeQuestionStore{page: questionPage{Items: []questionListItem{{
		ID: answerID1, Title: "Название", Type: questionGapFill, Status: questionArchive,
	}}, Total: 51}}
	handler := questionTestHandler(store, nil)
	w := questionRequest(handler, "GET", "/admin/questions?limit=50&offset=50&q=+C%25_%5C+", "")
	checkQuestionResponse(t, w, 200, `{"items":[{"id":"`+answerID1+`","title":"Название","type":"gap_fill","status":"archive"}],"total":51}`)
	if store.q != `C%_\` || store.limit != 50 || store.offset != 50 {
		t.Fatalf("Параметры запроса %q, %d, %d", store.q, store.limit, store.offset)
	}
	store.page.Items = []questionListItem{}
	w = questionRequest(handler, "GET", "/admin/questions?offset=51", "")
	checkQuestionResponse(t, w, 200, `{"items":[],"total":51}`)
	if store.limit != 25 || store.q != "" {
		t.Fatal(store.limit, store.q)
	}
}

func TestQuestionHTTPStoreErrors(t *testing.T) {
	store := &fakeQuestionStore{err: pgx.ErrNoRows}
	handler := questionTestHandler(store, nil)
	w := questionRequest(handler, "GET", questionURL, "")
	checkQuestionHTTPError(t, w, 404, "question_not_found", "id")

	_, problem := parseQuestionData(questionGapFill, []byte(`{"schema_version":2}`))
	store.err = problem
	w = questionRequest(handler, "GET", questionURL, "")
	checkQuestionHTTPError(t, w, 400, "question_unsupported_schema_version", "data.schema_version")

	store.err = errors.New("internal database details")
	for _, tc := range []struct{ method, path, body string }{
		{"GET", questionURL, ""}, {"GET", "/admin/questions", ""}, {"POST", "/admin/questions", draftRequest},
	} {
		w = questionRequest(handler, tc.method, tc.path, tc.body)
		checkQuestionResponse(t, w, 500, `{"error":"Internal Server Error"}`)
	}
}
