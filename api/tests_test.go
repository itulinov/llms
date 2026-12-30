package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	builderCardPath = "/admin/tests/" + answerID1
	optionsPath     = "/admin/tests/question-options"
	simpleTestBody  = `{"name":"Новый тест"}`
)

type fakeTestStore struct {
	q, id         string
	key           string
	created       *testInput
	revision      int64
	limit, offset int
	err           error
}

func (s *fakeTestStore) list(_ context.Context, q string, limit, offset int) (testPage[testListItem], error) {
	s.q, s.limit, s.offset = q, limit, offset
	zero := testNumber("0")
	return testPage[testListItem]{Items: []testListItem{{
		ID: answerID1, Name: "Основы", Status: "active", SectionsCount: 1,
		QuestionsCount: 4, SelectedQuestionsCount: 2, PassingMode: "percent", PassingPercent: &zero,
	}}, Total: 3}, s.err
}

func (s *fakeTestStore) questionOptions(_ context.Context, q string, limit, offset int) (testPage[testQuestionOption], error) {
	s.q, s.limit, s.offset = q, limit, offset
	attempts := 3
	return testPage[testQuestionOption]{Items: []testQuestionOption{{
		questionListItem: questionListItem{ID: answerID2, Title: "Столица", Type: questionGapFill, Status: questionActive},
		Code:             ptr("Q1"), Revision: 7, DefaultPoints: "1.2345", DefaultMaxAnswerAttempts: &attempts,
	}}, Total: 1}, s.err
}

func (s *fakeTestStore) read(_ context.Context, id string) (*testCard, error) {
	s.id = id
	return &testCard{ID: id, Revision: 9}, s.err
}

func (s *fakeTestStore) create(ctx context.Context, in testInput, key string) (*testCard, error) {
	s.key, s.created = key, &in
	actor := ctx.Value(userKey{}).(user)
	return &testCard{testInput: in, ID: answerID1, Revision: 4, CreatedBy: &actor.Login}, s.err
}

func (s *fakeTestStore) update(ctx context.Context, id string, request testUpdateInput) (*testCard, error) {
	s.id, s.revision = id, request.revision
	if s.err != nil {
		return nil, s.err
	}
	in, problem := validateTestInput(request.fields, false)
	if problem != nil {
		return nil, problem
	}
	actor := ctx.Value(userKey{}).(user)
	return &testCard{testInput: *in, ID: id, Revision: request.revision + 1, UpdatedBy: &actor.Login}, nil
}

func builderHandler(store testStore, auth authStore) http.Handler {
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTests(mux, a, store)
	return a.csrf(mux)
}

func TestBuilderHTTPPermissions(t *testing.T) {
	for _, route := range []struct{ method, path, body string }{
		{"GET", testsPath, ""}, {"GET", optionsPath, ""}, {"GET", builderCardPath, ""},
		{"POST", testsPath, simpleTestBody}, {"PUT", builderCardPath, `{"revision":1}`},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			store := &fakeTestStore{}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", questionOrigin)
			builderHandler(store, nil).ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("без сессии получен HTTP %d", w.Code)
			}
			for _, tc := range []struct {
				auth fakeStore
				want int
			}{
				{fakeStore{err: pgx.ErrNoRows}, 401},
				{fakeStore{u: user{Role: "employee"}}, 403},
				{fakeStore{err: errors.New("db down")}, 503},
			} {
				w := questionRequest(builderHandler(store, &tc.auth), route.method, route.path, route.body)
				if w.Code != tc.want || store.id != "" || store.limit != 0 || store.created != nil {
					t.Fatalf("получен HTTP %d, ожидался %d без обращения к конструктору", w.Code, tc.want)
				}
			}
		})
	}
}

func TestBuilderHTTPRead(t *testing.T) {
	store := &fakeTestStore{}
	handler := builderHandler(store, &fakeStore{u: user{Role: "admin"}})
	get := func(path string) *httptest.ResponseRecorder {
		return questionRequest(handler, "GET", path, "")
	}
	checkQuestionResponse(t, get("/admin/tests?q=+abc+&limit=1&offset=2"), 200, `{"items":[{
		"id":"`+answerID1+`","name":"Основы","code":null,"status":"active","sections_count":1,
		"questions_count":4,"selected_questions_count":2,"passing_mode":"percent","passing_percent":0,"passing_points":null,
		"published_version":null,"published_at":null}],"total":3}`)
	if store.q != "abc" || store.limit != 1 || store.offset != 2 {
		t.Fatalf("параметры списка: %+v", store)
	}
	checkQuestionResponse(t, get(optionsPath+"?q=+%25+"), 200, `{"items":[{
		"id":"`+answerID2+`","code":"Q1","title":"Столица","type":"gap_fill",
		"status":"active","revision":7,"default_points":1.2345,"default_max_answer_attempts":3}],"total":1}`)
	if store.q != "%" || store.limit != 25 || store.offset != 0 {
		t.Fatalf("параметры поиска вопросов: %+v", store)
	}
	card := questionResult[testCard](t, get(builderCardPath), 200)
	if store.id != answerID1 || card.ID != answerID1 || card.Revision != 9 {
		t.Fatalf("чтение карточки: %+v", card)
	}
}

func TestBuilderHTTPErrors(t *testing.T) {
	store := &fakeTestStore{}
	handler := builderHandler(store, &fakeStore{u: user{Role: "admin"}})
	get := func(path string) *httptest.ResponseRecorder {
		return questionRequest(handler, "GET", path, "")
	}
	for _, path := range []string{"/admin/tests", optionsPath} {
		for _, tc := range []struct{ query, field string }{
			{"limit=0", "pagination"}, {"limit=101", "pagination"}, {"offset=-1", "pagination"},
			{"offset=x", "pagination"}, {"q=%00", "q"}, {"q=%FF", "q"},
		} {
			checkQuestionHTTPError(t, get(path+"?"+tc.query), 400, "test_validation_failed", tc.field)
		}
	}
	for _, id := range []string{"bad", strings.ReplaceAll(answerID1, "-", "")} {
		checkQuestionHTTPError(t, get("/admin/tests/"+id), 400, "test_validation_failed", "id")
	}
	if store.id != "" || store.limit != 0 {
		t.Fatal("некорректный запрос передан в хранилище")
	}
	store.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, get(builderCardPath), 404, "test_not_found", "id")
	store.err = errors.New("внутреннее сообщение базы")
	for _, path := range []string{"/admin/tests", optionsPath, builderCardPath} {
		checkQuestionResponse(t, get(path), 500, `{"error":"Internal Server Error"}`)
	}
}

func TestBuilderHTTPCreate(t *testing.T) {
	store := &fakeTestStore{}
	handler := builderHandler(store, &fakeStore{u: user{Login: "author", Role: "admin"}})
	post := func(body string, keys ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", testsPath, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", questionOrigin)
		for _, key := range keys {
			r.Header.Add("Idempotency-Key", key)
		}
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for _, keys := range [][]string{{""}, {"ошибка"}, {answerID1, answerID1}} {
		checkQuestionHTTPError(t, post(simpleTestBody, keys...), 400, "test_validation_failed", "Idempotency-Key")
	}
	for _, tc := range []struct{ body, field string }{
		{"", "body"}, {"null", "body"}, {simpleTestBody + "{}", "body"},
		{`{"name":" "}`, "name"}, {`{"name":"Т","status":""}`, "status"},
		{`{"name":"Т","access_mode":null}`, "access_mode"}, {`{"name":"Т","data":null}`, "data"},
		{`{"name":"Т","sections":null}`, "sections"}, {`{"name":"Т","revision":1}`, "revision"},
		{`{"name":"Т","data":{"schema_version":2}}`, "data.passing_mode"},
		{`{"name":"Т","data":{"schema_version":2,"passing_mode":"none","attempts":{"limit":0}}}`, "data.attempts.limit"},
		{`{"name":"Т","data":{"schema_version":2,"passing_mode":"percent"},"passing_points":0}`, "passing_points"},
		{strings.Replace(builderInputJSON, `"points":1.25`, `"points":0`, 1), builderFirstItem + "points"},
	} {
		checkQuestionHTTPError(t, post(tc.body), 400, "test_validation_failed", tc.field)
	}
	checkQuestionHTTPError(t, post(`{"name":"Т","data":{"schema_version":3}}`), 400,
		"test_unsupported_schema_version", "data.schema_version")
	if store.created != nil {
		t.Fatal("некорректный запрос передан в хранилище")
	}

	const extended = `{"name":"Т","passing_points":99999999999999.9999,
		"data":{"schema_version":2,"passing_mode":"points","attempts":{"limit":3},"navigation":{"show_question_map":false}}}`
	v2 := questionResult[testCard](t, post(extended), 201)
	if store.created == nil || !reflect.DeepEqual(v2.testInput, *store.created) || v2.passingMode() != "points" ||
		v2.Data.attemptSettings().Limit != 3 || v2.Data.Navigation.ShowQuestionMap == nil || *v2.Data.Navigation.ShowQuestionMap {
		t.Fatalf("изменились настройки версии 2: %s", builderJSON(t, v2))
	}
	checkBuilderJSON(t, v2.PassingPoints, "99999999999999.9999")

	w := post(builderInputJSON, strings.ToUpper(answerID1))
	card := questionResult[testCard](t, w, 201)
	want := checkBuilderInput(t, []byte(builderInputJSON), "")
	if store.key != answerID1 || !reflect.DeepEqual(store.created, want) ||
		card.ID != answerID1 || card.Revision != 4 || card.CreatedBy == nil || *card.CreatedBy != "author" ||
		!reflect.DeepEqual(card.testInput, *want) {
		t.Fatalf("неверная карточка или ключ создания %q: %s", store.key, w.Body)
	}
	simple := questionResult[testCard](t, post(simpleTestBody), 201)
	if store.key != "" || simple.Status != "draft" || simple.AccessMode != "assigned" ||
		!reflect.DeepEqual(simple.Data, defaultTestData()) {
		t.Fatalf("начальные значения простого теста: %+v", simple)
	}
	store.err = testCreationConflict(answerID1)
	conflict := questionResult[testConflict](t, post(simpleTestBody, answerID1), 409)
	if conflict.Code != "test_creation_conflict" || conflict.ID != answerID1 || conflict.Message == "" {
		t.Fatalf("неверный ответ при конфликте создания: %+v", conflict)
	}
	store.err = errors.New("внутреннее сообщение базы")
	checkQuestionResponse(t, post(simpleTestBody), 500, `{"error":"Internal Server Error"}`)
}

func TestBuilderHTTPUpdate(t *testing.T) {
	store := &fakeTestStore{}
	handler := builderHandler(store, &fakeStore{u: user{Login: "editor", Role: "admin"}})
	put := func(body string) *httptest.ResponseRecorder {
		return questionRequest(handler, "PUT", builderCardPath, body)
	}
	checkQuestionHTTPError(t, questionRequest(handler, "PUT", testsPath+"/bad", "{}"), 400, "test_validation_failed", "id")
	// Некорректный UTF-8 отсекается общей проверкой CSRF до обработчика.
	checkQuestionResponse(t, put("{\"revision\":1,\"name\":\"\xff\"}"), 400, `{"error":"Bad Request"}`)
	for _, body := range []string{"", "null", "[]", "{", "{} {}"} {
		checkQuestionHTTPError(t, put(body), 400, "test_validation_failed", "body")
	}
	for _, body := range []string{builderInputJSON, `{"revision":1,"revision":1}`, `{"revision":null}`,
		`{"revision":"1"}`, `{"revision":0}`, `{"revision":-1}`, `{"revision":1.5}`, `{"revision":9223372036854775808}`} {
		checkQuestionHTTPError(t, put(body), 400, "test_validation_failed", "revision")
	}
	if store.id != "" {
		t.Fatal("некорректный UUID, JSON или номер редакции передан в хранилище")
	}
	body := `{"revision":9007199254740993,` + builderInputJSON[1:]
	for _, tc := range []struct{ from, to, field string }{
		{`"points":1.25`, `"points":0`, builderFirstItem + "points"},
		{`"points":1.25`, `"max_answer_attempts":2`, builderFirstItem + "max_answer_attempts"},
		{`"points":1.25`, `"question_revision":9`, builderFirstItem + "question_revision"},
		{`"points":1.25`, `"default_max_answer_attempts":2`, builderFirstItem + "default_max_answer_attempts"},
		{`"code":"Т-01"`, `"can_publish":true`, "can_publish"},
		{`"status":"active"`, `"status":"old"`, "status"},
	} {
		checkQuestionHTTPError(t, put(strings.Replace(body, tc.from, tc.to, 1)), 400, "test_validation_failed", tc.field)
	}
	card := questionResult[testCard](t, put(body), 200)
	if store.id != answerID1 || store.revision != 9007199254740993 || card.ID != store.id ||
		card.Revision != store.revision+1 || card.UpdatedBy == nil || *card.UpdatedBy != "editor" ||
		!reflect.DeepEqual(card.testInput, *checkBuilderInput(t, []byte(builderInputJSON), "")) {
		t.Fatalf("потеряны поля PUT или редакция: %+v", card)
	}
	extended := strings.NewReplacer(
		`"passing_percent":0`, `"passing_points":99999999999999.9999`,
		`"passing_percent":65.25`, `"passing_points":0`,
		`"points":1.25`, `"points":1.25,"max_answer_attempts":1`,
	).Replace(builderV2Input("points", "points"))
	updated := questionResult[testCard](t, put(`{"revision":4,`+extended[1:]), 200)
	if updated.Revision != 5 || !reflect.DeepEqual(updated.testInput, *checkBuilderInput(t, []byte(extended), "")) {
		t.Fatalf("PUT потерял поля версии 2: %s", builderJSON(t, updated))
	}
	store.err = errTestRevisionConflict
	checkQuestionHTTPError(t, put(body), 409, "test_revision_conflict", "revision")
	store.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, put(body), 404, "test_not_found", "id")
	store.err = errors.New("внутреннее сообщение базы")
	checkQuestionResponse(t, put(body), 500, `{"error":"Internal Server Error"}`)
}
