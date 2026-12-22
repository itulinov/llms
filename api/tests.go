package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const testsPath = "/admin/tests"

type testListItem struct {
	ID                     string      `json:"id"`
	Code                   *string     `json:"code"`
	Name                   string      `json:"name"`
	Status                 string      `json:"status"`
	SectionsCount          int64       `json:"sections_count"`
	QuestionsCount         int64       `json:"questions_count"`
	SelectedQuestionsCount int64       `json:"selected_questions_count"`
	PassingPercent         *testNumber `json:"passing_percent"`
	PublishedVersion       *int        `json:"published_version"`
	PublishedAt            *time.Time  `json:"published_at"`
}

type testQuestionOption struct {
	questionListItem
	Code          *string        `json:"code"`
	Revision      int64          `json:"revision"`
	DefaultPoints questionPoints `json:"default_points"`
}

type testPage[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

type testStore interface {
	list(context.Context, string, int, int) (testPage[testListItem], error)
	questionOptions(context.Context, string, int, int) (testPage[testQuestionOption], error)
	read(context.Context, string) (*testCard, error)
}

func registerTests(mux *http.ServeMux, a *authService, store testStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+testsPath, testListHandler(store.list))
	handle("GET "+testsPath+"/question-options", testListHandler(store.questionOptions))
	handle("GET "+testsPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !questionUUID.MatchString(id) {
			writeTestError(w, invalidTestField("id", "Требуется полный UUID теста"))
			return
		}
		card, err := store.read(r.Context(), id)
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusOK, card)
	})
}

func testListHandler[T any](list func(context.Context, string, int, int) (testPage[T], error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, limit, offset, problem := questionListParams(r)
		if problem != nil {
			writeTestError(w, invalidTestField(problem.Field, problem.Message))
			return
		}
		page, err := list(r.Context(), q, limit, offset)
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	}
}

func writeTestError(w http.ResponseWriter, err error) {
	var problem *testError
	switch {
	case errors.As(err, &problem):
		reply(w, http.StatusBadRequest, problem)
	case errors.Is(err, pgx.ErrNoRows):
		reply(w, http.StatusNotFound, testError{Code: "test_not_found", Message: "Тест не найден", Field: "id"})
	default:
		fail(w, http.StatusInternalServerError)
	}
}
