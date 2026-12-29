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
	updateRequest = `{"revision":7,"code":"003","title":"Столица","type":"gap_fill","status":"active",
		"content":"Столица России?","default_points":2.5,"data":{"schema_version":1,
		"answers":[{"id":"` + answerID2 + `","text":"Москва"}]}}`
)

type fakeQuestionStore struct {
	page          questionPage
	usagePage     questionUsagePage
	q, id         string
	limit, offset int
	card          *questionCard
	locks         int
	lockErr       error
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

func (s *fakeQuestionStore) usage(_ context.Context, id, q string, limit, offset int) (questionUsagePage, error) {
	s.id, s.q, s.limit, s.offset = id, q, limit, offset
	return s.usagePage, s.err
}

func (s *fakeQuestionStore) update(ctx context.Context, id string, in questionUpdateInput) (*questionCard, error) {
	s.id = id
	if s.err != nil {
		return nil, s.err
	}
	card := s.card
	if card == nil || card.ID != id {
		return nil, pgx.ErrNoRows
	}
	raw, err := json.Marshal(card.Data)
	if err != nil {
		return nil, err
	}
	current := lockedQuestion{Revision: card.Revision, Type: card.Type, Status: card.Status, Data: raw}
	data, err := current.prepareUpdate(in, func() (int64, error) {
		s.locks++
		return card.TestsCount, s.lockErr
	})
	if err != nil {
		return nil, err
	}
	login := ctx.Value(userKey{}).(user).Login
	card.questionFields, card.Data = in.questionFields, data
	card.Revision++
	card.UpdatedBy = &login
	card.UpdatedAt = card.UpdatedAt.Add(time.Minute)
	card.AnswersCount = len(data.Answers)
	return card, nil
}

func (s *fakeQuestionStore) create(ctx context.Context, fields questionFields, data *questionData, _ string) (*questionCard, error) {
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
	v2 := questionWithData(questionGapFill, gapDocumentV2)
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/admin/questions", ""},
		{"GET", questionURL, ""},
		{"POST", "/admin/questions", draftRequest},
		{"PUT", questionURL, updateRequest},
		{"POST", questionsPath, string(questionBody(t, v2))},
		{"PUT", questionURL, string(questionBody(t, questionUpdateInput{questionInput: v2, Revision: 7}))},
		{"GET", questionURL + "/tests", ""},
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
			if tc.field == "id" {
				w = questionRequest(handler, "PUT", "/admin/questions"+tc.suffix, updateRequest)
				checkQuestionHTTPError(t, w, 400, "question_validation_failed", "id")
				w = questionRequest(handler, "GET", "/admin/questions"+tc.suffix+"/tests", "")
			} else {
				w = questionRequest(handler, "GET", questionURL+"/tests"+tc.suffix, "")
			}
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
		{replace(`"schema_version":1`, `"schema_version":3`), "question_unsupported_schema_version", "data.schema_version"},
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

func TestQuestionHTTPValidationV2(t *testing.T) {
	for _, tc := range []struct {
		kind        questionType
		status      questionStatus
		data, field string
	}{
		{questionMultipleChoice, questionDraft, `{"schema_version":2,"settings":{"max_attempts":0}}`, "settings.max_attempts"},
		{questionMatchItem, questionArchive, `{"schema_version":2,"settings":{"time_limit_seconds":2147483648}}`, "settings.time_limit_seconds"},
		{questionGapFill, questionActive, `{"schema_version":2,"answers":[
			{"id":"` + answerID1 + `","operator":"contains","text":" Книг "},
			{"id":"` + answerID2 + `","operator":"contains","text":"КНИГ"}]}`, "answers[1].text"},
		{questionNumerical, questionActive, `{"schema_version":2,"answers":[
			{"id":"` + answerID1 + `","operator":"tolerance","value":0,"tolerance":null}]}`, "answers[0].tolerance"},
		{questionNumerical, questionDraft, `{"schema_version":2,"answers":[
			{"id":"` + answerID1 + `","operator":"range","value":2,"upper_bound":1}]}`, "answers[0].upper_bound"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			in := questionWithData(tc.kind, tc.data)
			in.Status = tc.status
			store := questionForUpdate(t, questionDraft, 0)
			handler := questionTestHandler(store, nil)
			w := questionRequest(handler, "POST", questionsPath, string(questionBody(t, in)))
			checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data."+tc.field)
			update := questionUpdateInput{questionInput: in, Revision: 7}
			w = questionRequest(handler, "PUT", questionURL, string(questionBody(t, update)))
			checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data."+tc.field)
			if store.card.Revision != 7 || store.card.Title != "Исходный" || store.card.Status != questionDraft {
				t.Fatal("Отклонённый запрос изменил исходную карточку")
			}
		})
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

func TestQuestionHTTPVersionChange(t *testing.T) {
	store := &fakeQuestionStore{}
	handler := questionTestHandler(store, nil)
	post := questionWithData(questionGapFill, gapDocumentV2)
	w := questionRequest(handler, "POST", questionsPath, string(questionBody(t, post)))
	created := questionResult[savedQuestion](t, w, 201)
	checkQuestionJSON(t, created.Data, gapDocumentV2)
	checkQuestionResponse(t, questionRequest(handler, "GET", questionURL, ""), 200, w.Body.String())

	put := func(in questionUpdateInput) *httptest.ResponseRecorder {
		t.Helper()
		return questionRequest(handler, "PUT", questionURL, string(questionBody(t, in)))
	}
	change := questionUpdateInput{questionInput: questionWithData(questionNumerical, numericDocumentV2), Revision: created.Revision}
	w = put(change)
	updated := questionResult[savedQuestion](t, w, 200)
	checkQuestionJSON(t, updated.Data, numericDocumentV2)
	if updated.Revision != 2 || updated.Type != questionNumerical || updated.AnswersCount != 2 {
		t.Fatal("При смене типа потеряны данные вопроса")
	}

	// Старый клиент пытается перезаписать документ, одновременно меняя тип и статус.
	old := questionUpdateInput{questionInput: validationInput(questionMultipleChoice, "", ""), Revision: created.Revision}
	old.Status = questionArchive
	checkQuestionResponse(t, put(old), 409, `{"error":"question_revision_conflict"}`)
	old.Revision = updated.Revision
	checkQuestionHTTPError(t, put(old), 400, "question_validation_failed", "data.schema_version")
	if store.locks != 0 {
		t.Fatal("Отклонённая смена версии заблокировала размещения")
	}
	checkQuestionResponse(t, questionRequest(handler, "GET", questionURL, ""), 200, w.Body.String())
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
	w = questionRequest(handler, "GET", questionURL+"/tests", "")
	checkQuestionHTTPError(t, w, 404, "question_not_found", "id")
	w = questionRequest(handler, "PUT", questionURL, updateRequest)
	checkQuestionHTTPError(t, w, 404, "question_not_found", "id")

	_, problem := parseQuestionData(questionGapFill, []byte(`{"schema_version":3}`))
	store.err = problem
	w = questionRequest(handler, "GET", questionURL, "")
	checkQuestionHTTPError(t, w, 400, "question_unsupported_schema_version", "data.schema_version")

	store.err = errors.New("internal database details")
	for _, tc := range []struct{ method, path, body string }{
		{"GET", questionURL, ""}, {"GET", "/admin/questions", ""}, {"POST", "/admin/questions", draftRequest},
		{"GET", questionURL + "/tests", ""}, {"PUT", questionURL, updateRequest},
	} {
		w = questionRequest(handler, tc.method, tc.path, tc.body)
		checkQuestionResponse(t, w, 500, `{"error":"Internal Server Error"}`)
	}
}

func TestQuestionHTTPUpdateFields(t *testing.T) {
	handler := questionTestHandler(nil, nil)
	reject := func(body, field string) {
		t.Helper()
		w := questionRequest(handler, "PUT", questionURL, body)
		checkQuestionHTTPError(t, w, 400, "question_validation_failed", field)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(updateRequest), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range strings.Fields("code title type status content default_points data revision") {
		value := fields[key]
		delete(fields, key)
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		reject(string(raw), key)
		fields[key] = value
	}
	for _, key := range strings.Fields("id created_at updated_at created_by updated_by tests_count answers_count Revision") {
		reject(strings.Replace(updateRequest, "{", `{"`+key+`":null,`, 1), key)
	}
	for _, revision := range []string{"0", "-1", "1.5", `"7"`, "null", "9223372036854775808", `7,"revision":7`} {
		reject(strings.Replace(updateRequest, `"revision":7`, `"revision":`+revision, 1), "revision")
	}
	for _, tc := range []struct{ value, field string }{
		{"null", "confirmation"}, {"[]", "confirmation"}, {"true", "confirmation"},
		{"{}", "confirmation.tests_count"}, {`{"tests_count":null}`, "confirmation.tests_count"},
		{`{"tests_count":-1}`, "confirmation.tests_count"}, {`{"tests_count":1.5}`, "confirmation.tests_count"},
		{`{"tests_count":"1"}`, "confirmation.tests_count"}, {`{"tests_count":1,"id":2}`, "confirmation.id"},
		{`{"tests_count":1,"tests_count":2}`, "confirmation.tests_count"},
	} {
		reject(strings.Replace(updateRequest, "{", `{"confirmation":`+tc.value+`,`, 1), tc.field)
	}
}

func questionForUpdate(t *testing.T, status questionStatus, count int64) *fakeQuestionStore {
	t.Helper()
	data, problem := parseQuestionData(questionMultipleChoice, []byte(`{"schema_version":1,
		"settings":{"shuffle_answers":true},"answers":[
		{"id":"`+answerID2+`","text":"А","is_correct":true},{"id":"`+answerID3+`","text":"Б"}]}`))
	if problem != nil {
		t.Fatal(problem)
	}
	content, login := "Вопрос", "creator"
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	return &fakeQuestionStore{card: &questionCard{
		questionFields: questionFields{Title: "Исходный", Type: questionMultipleChoice, Status: status,
			Content: &content, DefaultPoints: "1"},
		ID: answerID1, Data: data, Revision: 7, TestsCount: count, AnswersCount: 2, CreatedBy: &login,
		CreatedAt: now, UpdatedAt: now,
	}}
}

func TestQuestionHTTPUpdate(t *testing.T) {
	store := questionForUpdate(t, questionDraft, 3)
	handler := questionTestHandler(store, nil)
	body := updateRequest + strings.Repeat(" ", (1<<20)-len(updateRequest))
	w := questionRequest(handler, "PUT", questionURL, body+" ")
	if w.Code != 413 || store.id != "" {
		t.Fatalf("Слишком большой PUT дошёл до хранилища или вернул HTTP %d", w.Code)
	}
	w = questionRequest(handler, "PUT", questionURL, body)
	checkQuestionResponse(t, w, 200, `{"id":"`+answerID1+`","revision":8,"code":"003","title":"Столица",
		"type":"gap_fill","status":"active","content":"Столица России?","default_points":2.5,
		"tests_count":3,"answers_count":1,"created_by":"creator","updated_by":"author",
		"created_at":"2026-12-22T10:00:00Z","updated_at":"2026-12-22T10:01:00Z",
		"data":{"schema_version":1,"answers":[{"id":"`+answerID2+`","text":"Москва"}],
		"settings":{},"grading":{"case_sensitive":false,"trim_spaces":true},
		"feedback":{"correct":"","incorrect":""},"comment":""}}`)
	w = questionRequest(handler, "PUT", questionURL, updateRequest)
	checkQuestionResponse(t, w, 409, `{"error":"question_revision_conflict"}`)
	if store.card.Revision != 8 || store.locks != 0 {
		t.Fatal("Устаревший запрос изменил вопрос или заблокировал размещения")
	}
}

func TestQuestionHTTPUpdateValidationOrder(t *testing.T) {
	store := questionForUpdate(t, questionActive, 2)
	handler := questionTestHandler(store, nil)
	body := strings.Replace(updateRequest, "active", "archive", 1)
	body = strings.Replace(body, "Столица", " ", 1)
	store.card.Data.SchemaVersion = 3
	w := questionRequest(handler, "PUT", questionURL, strings.Replace(body, `"revision":7`, `"revision":6`, 1))
	checkQuestionResponse(t, w, 409, `{"error":"question_revision_conflict"}`)
	w = questionRequest(handler, "PUT", questionURL, body)
	checkQuestionHTTPError(t, w, 400, "question_unsupported_schema_version", "data.schema_version")
	store.card.Data.SchemaVersion = 1
	store.card.Data.Grading.TrimSpaces = new(bool)
	w = questionRequest(handler, "PUT", questionURL, updateRequest)
	checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data.grading.trim_spaces")
	store.card.Data.Grading.TrimSpaces = nil
	w = questionRequest(handler, "PUT", questionURL, body)
	checkQuestionHTTPError(t, w, 400, "question_validation_failed", "title")
	w = questionRequest(handler, "PUT", questionURL, strings.Replace(updateRequest, "Москва", " ", 1))
	checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data.answers[0].text")
	if store.locks != 0 || store.card.Revision != 7 || store.card.Title != "Исходный" {
		t.Fatal("Отклонённый запрос изменил вопрос или заблокировал размещения")
	}
}

func TestQuestionHTTPStatusTransitions(t *testing.T) {
	statuses := []questionStatus{questionActive, questionDraft, questionArchive}
	for _, from := range statuses {
		for _, to := range statuses {
			t.Run(string(from)+"-"+string(to), func(t *testing.T) {
				store := questionForUpdate(t, from, 3)
				handler := questionTestHandler(store, nil)
				body := strings.Replace(updateRequest, "active", string(to), 1)
				w := questionRequest(handler, "PUT", questionURL, body)
				if from == questionActive && to != questionActive {
					checkQuestionResponse(t, w, 409, `{"error":"question_status_confirmation_required","tests_count":3}`)
					if store.card.Status != from || store.card.Revision != 7 || store.locks != 1 {
						t.Fatal("При запросе подтверждения нужно проверить размещения и сохранить исходное состояние")
					}
					body = strings.Replace(body, "{", `{"confirmation":{"tests_count":3},`, 1)
					w = questionRequest(handler, "PUT", questionURL, body)
					if store.locks != 2 {
						t.Fatal("При подтверждении размещения не проверены повторно")
					}
				} else if store.locks != 0 {
					t.Fatal("Для этого перехода не нужно блокировать размещения")
				}
				if w.Code != 200 || store.card.Status != to || store.card.Revision != 8 {
					t.Fatalf("Переход не выполнен, HTTP %d %s", w.Code, w.Body)
				}
			})
		}
	}
}

func TestQuestionHTTPConfirmationCount(t *testing.T) {
	for _, status := range []string{"draft", "archive"} {
		t.Run(status, func(t *testing.T) {
			store := questionForUpdate(t, questionActive, 5)
			handler := questionTestHandler(store, nil)
			body := strings.Replace(updateRequest, "active", status, 1)
			confirm := func(count string) *httptest.ResponseRecorder {
				return questionRequest(handler, "PUT", questionURL,
					strings.Replace(body, "{", `{"confirmation":{"tests_count":`+count+`},`, 1))
			}
			checkQuestionResponse(t, confirm("0"), 409, `{"error":"question_status_confirmation_required","tests_count":5}`)
			store.card.TestsCount = 8
			checkQuestionResponse(t, confirm("5"), 409, `{"error":"question_status_confirmation_required","tests_count":8}`)
			store.card.TestsCount = 1
			checkQuestionResponse(t, confirm("8"), 409, `{"error":"question_status_confirmation_required","tests_count":1}`)
			store.lockErr = errors.New("db down")
			checkQuestionResponse(t, confirm("1"), 500, `{"error":"Internal Server Error"}`)
			store.lockErr = nil
			store.card.TestsCount = 0
			if w := confirm("1"); w.Code != 200 || store.card.Revision != 8 {
				t.Fatalf("После удаления последнего размещения получен HTTP %d %s", w.Code, w.Body)
			}
			store = questionForUpdate(t, questionActive, 0)
			w := questionRequest(questionTestHandler(store, nil), "PUT", questionURL, body)
			if w.Code != 200 || store.locks != 1 {
				t.Fatalf("Без размещений получен HTTP %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestQuestionHTTPUsage(t *testing.T) {
	store := &fakeQuestionStore{usagePage: questionUsagePage{Items: []questionUsageItem{}}}
	handler := questionTestHandler(store, nil)
	w := questionRequest(handler, "GET", questionURL+"/tests", "")
	checkQuestionResponse(t, w, 200, `{"items":[],"total":0}`)
	if store.id != answerID1 || store.limit != 25 || store.offset != 0 || store.q != "" {
		t.Fatalf("Параметры запроса %+v", store)
	}
	code := "001"
	store.usagePage = questionUsagePage{Items: []questionUsageItem{
		{ID: answerID2, Name: "Адаптация", Code: &code, SectionID: answerID3, SectionName: "Раздел",
			Points: "1.2345", PointsSource: "question", Status: "closed"},
		{ID: answerID3, Name: "Аттестация", SectionID: answerID2, SectionName: "Блок",
			Points: "5", PointsSource: "test", Status: "archive"},
	}, Total: 52}
	w = questionRequest(handler, "GET", questionURL+"/tests?limit=50&offset=50&q=+C%25_%5C+", "")
	checkQuestionResponse(t, w, 200, `{"items":[
		{"id":"`+answerID2+`","name":"Адаптация","code":"001","section_id":"`+answerID3+`","section_name":"Раздел",
			"points":1.2345,"points_source":"question","status":"closed"},
		{"id":"`+answerID3+`","name":"Аттестация","code":null,"section_id":"`+answerID2+`","section_name":"Блок",
			"points":5,"points_source":"test","status":"archive"}],"total":52}`)
	if store.limit != 50 || store.offset != 50 || store.q != `C%_\` ||
		questionSearchPattern(store.q) != `%C\%\_\\%` || questionSearchPattern("") != "" {
		t.Fatalf("Параметры поиска %q, %d, %d", store.q, store.limit, store.offset)
	}
}
