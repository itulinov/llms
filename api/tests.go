package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const testsPath = "/admin/tests"

func isTestWrite(r *http.Request) bool {
	if r.Method == http.MethodPost {
		return r.URL.Path == testsPath
	}
	id, ok := strings.CutPrefix(r.URL.Path, testsPath+"/")
	return r.Method == http.MethodPut && ok && questionUUID.MatchString(id)
}

// До ServeMux проверяем границы сегментов, включая экранированные слеши.
func isTestAction(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), testsPath+"/")
	id, action, found := strings.Cut(path, "/")
	return ok && found && questionUUID.MatchString(id) && (action == "publish" || action == "preview")
}

func testPathID(w http.ResponseWriter, r *http.Request) string {
	id := r.PathValue("id")
	if !questionUUID.MatchString(id) {
		writeTestError(w, invalidTestField("id", "Требуется полный UUID теста"))
		return ""
	}
	return strings.ToLower(id)
}

type testListItem struct {
	ID                     string      `json:"id"`
	Code                   *string     `json:"code"`
	Name                   string      `json:"name"`
	Status                 string      `json:"status"`
	SectionsCount          int64       `json:"sections_count"`
	QuestionsCount         int64       `json:"questions_count"`
	SelectedQuestionsCount int64       `json:"selected_questions_count"`
	PassingMode            string      `json:"passing_mode"`
	PassingPercent         *testNumber `json:"passing_percent"`
	PassingPoints          *testNumber `json:"passing_points"`
	PublishedVersion       *int        `json:"published_version"`
	PublishedAt            *time.Time  `json:"published_at"`
}

type testQuestionOption struct {
	questionListItem
	Code                     *string        `json:"code"`
	Revision                 int64          `json:"revision"`
	DefaultPoints            questionPoints `json:"default_points"`
	DefaultMaxAnswerAttempts *int           `json:"default_max_answer_attempts,omitempty"`
}

type testPage[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

type testUpdateInput struct {
	revision int64
	fields   *questionObject
}

type testStore interface {
	list(context.Context, string, int, int) (testPage[testListItem], error)
	questionOptions(context.Context, string, int, int) (testPage[testQuestionOption], error)
	read(context.Context, string) (*testCard, error)
	create(context.Context, testInput, string) (*testCard, error)
	update(context.Context, string, testUpdateInput) (*testCard, error)
}

func registerTests(mux *http.ServeMux, a *authService, store testStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+testsPath, testListHandler(store.list))
	handle("GET "+testsPath+"/question-options", testListHandler(store.questionOptions))
	handle("POST "+testsPath, func(w http.ResponseWriter, r *http.Request) {
		key, ok := creationKey(r)
		if !ok {
			writeTestError(w, invalidTestField("Idempotency-Key", "Укажите один UUID операции создания"))
			return
		}
		var raw json.RawMessage
		if decode(r, &raw) != nil {
			writeTestError(w, invalidTestField("body", "Ожидается один объект JSON"))
			return
		}
		in, problem := validateTestInput(readTestRoot(raw), true)
		if problem != nil {
			writeTestError(w, problem)
			return
		}
		card, err := store.create(r.Context(), *in, key)
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusCreated, card)
	})
	handleCard := func(method string, action func(*http.Request, string) (*testCard, error)) {
		handle(method+" "+testsPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
			id := testPathID(w, r)
			if id == "" {
				return
			}
			card, err := action(r, id)
			if err != nil {
				writeTestError(w, err)
				return
			}
			reply(w, http.StatusOK, card)
		})
	}
	handleCard("GET", func(r *http.Request, id string) (*testCard, error) {
		return store.read(r.Context(), id)
	})
	handleCard("PUT", func(r *http.Request, id string) (*testCard, error) {
		var raw json.RawMessage
		if decode(r, &raw) != nil {
			return nil, invalidTestField("body", "Ожидается один объект JSON")
		}
		in := testUpdateInput{fields: readTestRoot(raw)}
		in.fields.readRequired("revision", &in.revision)
		if problem := in.fields.problem; problem != nil {
			return nil, invalidTestField(problem.Field, problem.Message)
		}
		if in.revision <= 0 {
			return nil, invalidTestField("revision", "Укажите положительный целый номер редакции")
		}
		return store.update(r.Context(), id, in)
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

type testConflict struct {
	testError
	ID               string                `json:"id,omitempty"`
	ChangedQuestions []changedTestQuestion `json:"changed_questions,omitempty"`
}

func writeTestError(w http.ResponseWriter, err error) {
	var problem *testError
	var conflict *testConflict
	switch {
	case errors.As(err, &conflict):
		reply(w, http.StatusConflict, conflict)
	case errors.As(err, &problem):
		reply(w, http.StatusBadRequest, problem)
	case errors.Is(err, pgx.ErrNoRows):
		reply(w, http.StatusNotFound, testError{Code: "test_not_found", Message: "Тест не найден", Field: "id"})
	default:
		fail(w, http.StatusInternalServerError)
	}
}
