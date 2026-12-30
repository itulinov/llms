package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func registerTestAssignments(mux *http.ServeMux, auth *authService, store pgAssignmentStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, auth.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+testAssignmentsPath, store.listAssignments)
	handle("GET "+testAssignmentsPath+"/{id}", store.readAssignment)
	handle("GET "+testAssignmentsPath+"/test-options", func(w http.ResponseWriter, r *http.Request) {
		q, limit, offset, problem := questionListParams(r)
		if problem != nil {
			writeAssignmentError(w, invalidAssignmentField(problem.Field, problem.Message))
			return
		}
		page, err := store.testOptions(r.Context(), q, limit, offset)
		if err != nil {
			writeAssignmentError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	})
	handle("POST "+testAssignmentsPath+"/bulk-preview", store.previewBulkAssignments)
	handle("POST "+testAssignmentsPath+"/bulk", store.createBulkAssignments)
	handle("POST "+testAssignmentsPath, store.createAssignment)
	handle("POST "+testAssignmentsPath+"/{id}/reassign", store.createAssignment)
	handle("PUT "+testAssignmentsPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		store.changeAssignment(w, r, &assignmentUpdateInput{})
	})
	handle("POST "+testAssignmentsPath+"/{id}/extend", func(w http.ResponseWriter, r *http.Request) {
		store.changeAssignment(w, r, &assignmentExtendInput{})
	})
	handle("POST "+testAssignmentsPath+"/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		store.changeAssignment(w, r, &assignmentCancelInput{})
	})
	handle("GET "+testAssignmentsPath+"/{id}/history", store.assignmentHistory)
}

func (s pgAssignmentStore) listAssignments(w http.ResponseWriter, r *http.Request) {
	query, problem := assignmentListParams(r)
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	cards, total, err := s.readAssignments(r.Context(), query)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	page := testPage[assignmentListItem]{Items: make([]assignmentListItem, len(cards)), Total: total}
	for i := range cards {
		page.Items[i] = cards[i].assignmentListItem
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) readAssignment(w http.ResponseWriter, r *http.Request) {
	id, problem := assignmentUUID("id", r.PathValue("id"))
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	cards, _, err := s.readAssignments(r.Context(), assignmentListQuery{id: id, limit: 1})
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	if len(cards) == 0 {
		writeAssignmentError(w, errAssignmentMissing)
		return
	}
	reply(w, http.StatusOK, cards[0])
}

func (s pgAssignmentStore) changeAssignment(w http.ResponseWriter, r *http.Request, input assignmentInput) {
	id, problem := assignmentUUID("id", r.PathValue("id"))
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	key, problem := readAssignmentRequest(r, input)
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	result, err := s.applyAdminChange(r.Context(), key, id, input)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusOK, result)
}

func (s pgAssignmentStore) assignmentHistory(w http.ResponseWriter, r *http.Request) {
	id, problem := assignmentUUID("id", r.PathValue("id"))
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	limit, offset, err := pagination(r)
	if err != nil {
		writeAssignmentError(w, invalidAssignmentField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset"))
		return
	}
	page, err := s.history(r.Context(), id, limit, offset)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) createAssignment(w http.ResponseWriter, r *http.Request) {
	var input assignmentInput = &assignmentCreateInput{}
	var previousID string
	if id := r.PathValue("id"); id != "" {
		var problem *assignmentError
		previousID, problem = assignmentUUID("id", id)
		if problem != nil {
			writeAssignmentError(w, problem)
			return
		}
		input = &assignmentReassignInput{}
	}
	key, problem := readAssignmentRequest(r, input)
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	result, err := s.create(r.Context(), key, previousID, input)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusCreated, result)
}

func (s pgAssignmentStore) previewBulkAssignments(w http.ResponseWriter, r *http.Request) {
	var in assignmentPreviewInput
	if _, problem := readAssignmentRequest(r, &in); problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	limit, offset, err := pagination(r)
	if err != nil {
		writeAssignmentError(w, invalidAssignmentField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset"))
		return
	}
	params := r.URL.Query()
	q := assignmentPreviewQuery{limit: limit, offset: offset, decision: params.Get("decision"),
		revision: strings.ToLower(params.Get("preview_revision"))}
	switch q.decision {
	case "", "all", "recipients", "excluded":
	default:
		writeAssignmentError(w, invalidAssignmentField("decision", "Выберите all, recipients или excluded"))
		return
	}
	if (offset > 0 || q.revision != "") && !assignmentPreviewDigest.MatchString(q.revision) {
		writeAssignmentError(w, invalidAssignmentField("preview_revision", "Укажите редакцию предварительного расчёта"))
		return
	}
	page, err := s.bulkPreview(r.Context(), in, q)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) createBulkAssignments(w http.ResponseWriter, r *http.Request) {
	var in assignmentBulkInput
	key, problem := readAssignmentRequest(r, &in)
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	result, err := s.createBulk(r.Context(), key, in)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusCreated, result)
}

// Сначала выбираем последнюю публикацию и только затем применяем поиск.
// Правки конструктора не меняют название и код выпущенной версии.
const assignmentLatestSQL = `SELECT p.*, statement_timestamp() FROM tests t
	CROSS JOIN LATERAL (
		SELECT ` + publicationColumns + `, data FROM test_versions
		WHERE test_id=t.id ORDER BY version DESC LIMIT 1
	) p
	WHERE t.status='active'`

const assignmentOptionsOrder = ` ORDER BY lower(p.data #>> '{test,name}'), t.id`

const assignmentTestOptionsSQL = assignmentLatestSQL + `
	AND ($1='' OR t.name ILIKE $1 OR t.code ILIKE $1
		OR p.data #>> '{test,name}' ILIKE $1 OR p.data #>> '{test,code}' ILIKE $1)` + assignmentOptionsOrder

func (s pgAssignmentStore) testOptions(ctx context.Context, q string, limit, offset int) (testPage[assignmentTestOption], error) {
	rows, err := s.pool.Query(ctx, assignmentTestOptionsSQL, questionSearchPattern(q))
	if err != nil {
		return testPage[assignmentTestOption]{}, err
	}
	return readAssignmentOptions(rows, limit, offset, func(v testPublication, snapshot *testSnapshot, _ time.Time) (assignmentTestOption, bool) {
		return assignmentTestOption{
			assignmentSelfOption: v.selfOption(snapshot),
			Code:                 snapshot.Test.Code,
			TestVersionID:        v.ID,
			PublishedByLogin:     v.PublishedByLogin,
		}, true
	})
}

func readAssignmentOptions[T any](rows pgx.Rows, limit, offset int, option func(testPublication, *testSnapshot, time.Time) (T, bool)) (testPage[T], error) {
	defer rows.Close()
	page := testPage[T]{Items: make([]T, 0, limit)}
	// Проверка снимка выполняется в Go. Считаем total и границы страницы
	// только по пригодным публикациям, не накапливая их документы в памяти.
	for rows.Next() {
		var v testPublication
		var raw json.RawMessage
		var now time.Time
		if err := rows.Scan(append(v.targets(), &raw, &now)...); err != nil {
			return page, err
		}
		snapshot, problem := v.readSnapshot(raw)
		if problem != nil || !supportedAttemptSnapshot(snapshot) {
			continue
		}
		item, available := option(v, snapshot, now)
		if !available {
			continue
		}
		page.Total++
		if page.Total <= int64(offset) || len(page.Items) == limit {
			continue
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}
