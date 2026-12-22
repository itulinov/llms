package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	builderCardPath = "/admin/tests/" + answerID1
	optionsPath     = "/admin/tests/question-options"
)

type fakeTestStore struct {
	q, id         string
	limit, offset int
	err           error
}

func (s *fakeTestStore) list(_ context.Context, q string, limit, offset int) (testPage[testListItem], error) {
	s.q, s.limit, s.offset = q, limit, offset
	zero := testNumber("0")
	return testPage[testListItem]{Items: []testListItem{{
		ID: answerID1, Name: "Основы", Status: "active", SectionsCount: 1,
		QuestionsCount: 4, SelectedQuestionsCount: 2, PassingPercent: &zero,
	}}, Total: 3}, s.err
}

func (s *fakeTestStore) questionOptions(_ context.Context, q string, limit, offset int) (testPage[testQuestionOption], error) {
	s.q, s.limit, s.offset = q, limit, offset
	return testPage[testQuestionOption]{Items: []testQuestionOption{{
		questionListItem: questionListItem{ID: answerID2, Title: "Столица", Type: questionGapFill, Status: questionActive},
		Code:             ptr("Q1"), Revision: 7, DefaultPoints: "1.2345",
	}}, Total: 1}, s.err
}

func (s *fakeTestStore) read(_ context.Context, id string) (*testCard, error) {
	s.id = id
	return &testCard{ID: id, Revision: 9}, s.err
}

func builderHandler(store testStore, auth authStore) http.Handler {
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTests(mux, a, store)
	return a.csrf(mux)
}

func TestBuilderHTTPPermissions(t *testing.T) {
	for _, path := range []string{"/admin/tests", optionsPath, builderCardPath} {
		t.Run(path, func(t *testing.T) {
			store := &fakeTestStore{}
			w := httptest.NewRecorder()
			builderHandler(store, nil).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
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
				w := questionRequest(builderHandler(store, &tc.auth), "GET", path, "")
				if w.Code != tc.want || store.id != "" || store.limit != 0 {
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
		"questions_count":4,"selected_questions_count":2,"passing_percent":0,
		"published_version":null,"published_at":null}],"total":3}`)
	if store.q != "abc" || store.limit != 1 || store.offset != 2 {
		t.Fatalf("параметры списка: %+v", store)
	}
	checkQuestionResponse(t, get(optionsPath+"?q=+%25+"), 200, `{"items":[{
		"id":"`+answerID2+`","code":"Q1","title":"Столица","type":"gap_fill",
		"status":"active","revision":7,"default_points":1.2345}],"total":1}`)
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
