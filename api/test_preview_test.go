package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const previewPath = testsPath + "/" + snapshotTestID + "/preview"
const previewStart = `{"action":"start","revision":9007199254740993,"question_revisions":[{"question_id":"` + answerID1 + `","revision":7}]}`

// Клиент читает разбор как плоские поля JSON. В серверном playerReview
// они сгруппированы в необязательный внутренний *playerSolution.
type previewOutput struct {
	PreviewID        string               `json:"preview_id"`
	StateVersion     int64                `json:"state_version"`
	ServerTime       time.Time            `json:"server_time"`
	TestDeadline     *time.Time           `json:"test_deadline"`
	SectionDeadline  *time.Time           `json:"section_deadline"`
	QuestionDeadline *time.Time           `json:"question_deadline"`
	State            *playerState         `json:"state"`
	Assignment       *playerAssignment    `json:"assignment"`
	Result           *previewResultOutput `json:"result"`
	CreditedResult   *previewResultOutput `json:"credited_result"`
}

type previewResultOutput struct {
	AttemptNumber     int    `json:"attempt_number"`
	CompletionMessage string `json:"completion_message"`
	playerTotals
	Sections []struct {
		Review []struct {
			playerSolution
			Feedback string `json:"feedback"`
		} `json:"review"`
	} `json:"sections"`
}

type previewFixture struct {
	now      time.Time
	auth     *fakeStore
	snapshot *testSnapshot
	sessions *previewSessions
	handler  http.Handler
	err      error
}

func (f *previewFixture) previewSnapshot(_ context.Context, id string, in snapshotRevisions) (*testSnapshot, error) {
	if id != snapshotTestID || in.Revision != f.snapshot.Test.Revision ||
		!reflect.DeepEqual(in.QuestionRevisions, []testQuestionRevision{{answerID1, 7}}) {
		return nil, errors.New("потеряны параметры запуска")
	}
	return f.snapshot, f.err
}

func newPreviewFixture(t *testing.T) *previewFixture {
	t.Helper()
	f := &previewFixture{
		now:      time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC),
		auth:     &fakeStore{u: user{ID: answerID1, Role: "admin"}},
		snapshot: playerVariant(t).snapshot,
	}
	f.sessions = newPreviewSessions(func() time.Time { return f.now })
	a := &authService{store: f.auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestPreview(mux, a, f, f.sessions)
	f.handler = a.csrf(mux)
	return f
}

func (f *previewFixture) post(body string) *httptest.ResponseRecorder {
	return questionRequest(f.handler, "POST", previewPath, body)
}

func (f *previewFixture) ok(t *testing.T, body string) previewOutput {
	t.Helper()
	return f.expectAnswer(t, body, "null")
}

func (f *previewFixture) expectAnswer(t *testing.T, body, want string) previewOutput {
	t.Helper()
	w := f.post(body)
	out := questionResult[previewOutput](t, w, 200)
	if w.Header().Get("Cache-Control") != "no-store" || out.ServerTime != f.now ||
		(out.State == nil) == (out.Result == nil) {
		t.Fatalf("неверное состояние проигрывателя: %s", w.Body)
	}
	if out.State != nil {
		// В ответе пользователя допустимы даже совпадения с эталоном.
		// Исключаем его из поиска утечек только после точного сравнения.
		var response map[string]json.RawMessage
		var state map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(response["state"], &state); err != nil {
			t.Fatal(err)
		}
		checkBuilderJSON(t, state["answer"], want)
		delete(state, "answer")
		response["state"] = builderJSON(t, state)
		raw := builderJSON(t, response)
		checkPlayerSecrets(t, raw, false, false)
		for _, secret := range []string{
			`"score":`, `"max_score":`, `"score_percent":`, `"grade":`, `"is_passed":`, `"answers":`, `"review":`,
			"для чтения", "Учебник", "-24.560001", "999999999.999999", "0.000007",
		} {
			if bytes.Contains(raw, []byte(secret)) {
				t.Fatalf("в состоянии обнаружено запрещённое значение %q", secret)
			}
		}
	} else if want != "null" {
		t.Fatal("вместо возврата к вопросу получен результат")
	}
	return out
}

func previewState(id string) string {
	return fmt.Sprintf(`{"action":"state","preview_id":%q}`, id)
}

func previewClose(out previewOutput) string {
	return previewAction(out, "close")
}

func previewAction(out previewOutput, action string) string {
	return fmt.Sprintf(`{"action":%q,"preview_id":%q,"state_version":%d}`, action, out.PreviewID, out.StateVersion)
}

// "attempt" оставляет вопрос открытым, "finish" завершает тест,
// "next" — текущий раздел, число задаёт позицию.
func previewSubmit(out previewOutput, target, answer string) string {
	action, field := "move", `,"position":`+target
	switch target {
	case "attempt", "finish":
		action, field = target, ""
	case "next":
		field = `,"next_section":true`
	}
	return fmt.Sprintf(`{"action":%q,"preview_id":%q,"state_version":%d,"item_id":%q,"answer":%s%s}`,
		action, out.PreviewID, out.StateVersion, out.State.Question.ItemID, answer, field)
}

type readmePreviewSource struct {
	snapshot *testSnapshot
	expected snapshotRevisions
}

func (s readmePreviewSource) previewSnapshot(_ context.Context, id string, in snapshotRevisions) (*testSnapshot, error) {
	if id != s.snapshot.Test.ID || !reflect.DeepEqual(in, s.expected) {
		return nil, errors.New("в примерах публикации и запуска расходятся редакции")
	}
	return s.snapshot, nil
}

func TestPreviewREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-preview", "start", "state", "move", "finish", "result", "hidden")
	request := func(action string) previewRequest {
		t.Helper()
		r := publishRequest(previewPath, string(examples[action]))
		in, problem := readPreviewRequest(r)
		if problem != nil || in.action != action {
			t.Fatalf("запрос %s: %v", action, problem)
		}
		return in
	}
	publication := publicationExamples(t)
	var expected testPublishInput
	if err := json.Unmarshal(publication["publish"], &expected); err != nil {
		t.Fatal(err)
	}
	var initial previewOutput
	if err := json.Unmarshal(examples["state"], &initial); err != nil {
		t.Fatal(err)
	}
	if token, err := base64.RawURLEncoding.DecodeString(initial.PreviewID); err != nil || len(token) != 32 {
		t.Fatal("некорректный preview_id")
	}
	start, move, finish := request("start"), request("move"), request("finish")
	for _, name := range []string{"result", "hidden"} {
		t.Run(name, func(t *testing.T) {
			snapshot, problem := parseTestSnapshot(publication["snapshot"])
			if problem != nil {
				t.Fatal(problem)
			}
			if name == "hidden" {
				snapshot.Test.Data.Results.ShowResult = false
			}
			source := readmePreviewSource{snapshot, expected.snapshotRevisions}
			owner := previewOwner{testID: snapshot.Test.ID, adminID: answerID1}
			now := initial.ServerTime
			sessions := newPreviewSessions(func() time.Time { return now })
			p, err := sessions.prepare(context.Background(), source, owner, start.revisions)
			if err != nil {
				t.Fatal(err)
			}
			// Фиксируем только случайный идентификатор и часы для воспроизведения примера.
			sessions.entries[initial.PreviewID] = p
			checkBuilderJSON(t, p.response(initial.PreviewID, now), string(examples["state"]))
			checkPlayerSecrets(t, examples["state"], false, false)
			now = now.Add(10 * time.Second)
			moved, err := sessions.apply(owner, move)
			if err != nil || moved == nil || moved.State == nil || moved.State.Position != 2 || moved.State.AnsweredCount != 1 {
				t.Fatalf("не удалось перейти ко второму вопросу: %v", err)
			}
			now = now.Add(10 * time.Second)
			result, err := sessions.apply(owner, finish)
			if err != nil {
				t.Fatal(err)
			}
			checkBuilderJSON(t, result, string(examples[name]))
		})
	}
}

func TestPreviewAttemptsREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-preview", "mixed-start", "state", "move", "attempt",
		"retry-state", "retry", "expired", "mixed-finish", "mixed-review")
	var initial previewOutput
	if err := json.Unmarshal(examples["state"], &initial); err != nil {
		t.Fatal(err)
	}
	request := func(name string) previewRequest {
		t.Helper()
		in, problem := readPreviewRequest(publishRequest(previewPath, string(examples[name])))
		if problem != nil {
			t.Fatalf("%s: %v", name, problem)
		}
		return in
	}
	start := request("mixed-start")
	for _, branch := range []string{"retry", "expired"} {
		t.Run(branch, func(t *testing.T) {
			source := readmeMixedPublication(t)
			owner := previewOwner{testID: source.snapshot.Test.ID, adminID: answerID1}
			now := initial.ServerTime
			sessions := newPreviewSessions(func() time.Time { return now })
			p, err := sessions.prepare(context.Background(), source, owner, start.revisions)
			if err != nil {
				t.Fatal(err)
			}
			sessions.entries[initial.PreviewID] = p
			checkBuilderJSON(t, p.response(initial.PreviewID, now), string(examples["state"]))
			send := func(name string) *previewResponse {
				t.Helper()
				out, err := sessions.apply(owner, request(name))
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return out
			}
			now = now.Add(10 * time.Second)
			moved := send("move")
			now = now.Add(5 * time.Second)
			first := send("attempt")
			checkBuilderJSON(t, first, string(examples["retry-state"]))
			if moved.QuestionDeadline == nil || first.QuestionDeadline == nil ||
				!moved.QuestionDeadline.Equal(*first.QuestionDeadline) {
				t.Fatal("первая попытка изменила срок вопроса")
			}
			if branch == "expired" {
				now = *first.QuestionDeadline
				if _, err := sessions.apply(owner, request("retry")); err != errPreviewConflict {
					t.Fatalf("на границе срока ожидался конфликт версии, получено %v", err)
				}
				state, err := sessions.apply(owner, previewRequest{action: "state", id: initial.PreviewID})
				if err != nil {
					t.Fatal(err)
				}
				checkBuilderJSON(t, state, string(examples["expired"]))
				result := send("mixed-finish").Result
				review := result.Sections[0].Review[1]
				if result.Score != "1.0000" || review.playerSolution == nil || review.Answer == nil ||
					review.Answer.Text != "см" || review.IsCorrect == nil || *review.IsCorrect {
					t.Fatal("после истечения срока должен сохраниться первый ответ")
				}
				return
			}
			now = now.Add(5 * time.Second)
			second := send("retry")
			state := second.State
			if state == nil || state.AnswerLocked == nil || !*state.AnswerLocked ||
				state.AttemptsUsed == nil || *state.AttemptsUsed != 2 ||
				state.AttemptsRemaining == nil || *state.AttemptsRemaining != 1 ||
				second.QuestionDeadline == nil || !second.QuestionDeadline.Equal(*first.QuestionDeadline) {
				t.Fatal("повторная попытка должна заблокировать ввод и сохранить срок")
			}
			result := send("mixed-finish").Result
			if result.Score != "3.0000" || result.MaxScore != result.Score {
				t.Fatal("верный ответ со второй попытки должен дать полный балл")
			}
			checkBuilderJSON(t, result.Sections[0].Review[1], string(examples["mixed-review"]))
		})
	}
}

func TestPreviewAssignmentREADME(t *testing.T) {
	raw := readmeTestExamples(t, "test-preview", "sequence")["sequence"]
	var steps []struct{ Request, Response json.RawMessage }
	if err := json.Unmarshal(raw, &steps); err != nil {
		t.Fatal(err)
	}
	actions := []string{"start", "finish", "advance_wait", "next_attempt", "finish", "finalize"}
	if len(steps) != len(actions) {
		t.Fatalf("в примере двух прохождений ожидается %d запросов", len(actions))
	}
	var first previewOutput
	if err := json.Unmarshal(steps[0].Response, &first); err != nil {
		t.Fatal(err)
	}
	source := readmeExtendedPublication(t)
	owner := previewOwner{testID: source.snapshot.Test.ID, adminID: answerID1}
	now := first.ServerTime
	sessions := newPreviewSessions(func() time.Time { return now })
	for i, step := range steps {
		in, problem := readPreviewRequest(publishRequest(previewPath, string(step.Request)))
		if problem != nil || in.action != actions[i] {
			t.Fatalf("запрос %d (%s): %v", i+1, actions[i], problem)
		}
		if i == 0 {
			p, err := sessions.prepare(context.Background(), source, owner, in.revisions)
			if err != nil {
				t.Fatal(err)
			}
			sessions.entries[first.PreviewID] = p
			checkBuilderJSON(t, p.response(first.PreviewID, now), string(step.Response))
			continue
		}
		// Оба ответа занимают по пять секунд. Минуту ожидания моделирует сам сервер.
		if in.action == "finish" {
			now = now.Add(5 * time.Second)
		}
		out, err := sessions.apply(owner, in)
		if err != nil {
			t.Fatalf("запрос %d (%s): %v", i+1, in.action, err)
		}
		checkBuilderJSON(t, out, string(step.Response))
	}
}

func TestPreviewAnswersREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-preview", "answers")
	var answers map[questionType]json.RawMessage
	if err := json.Unmarshal(examples["answers"], &answers); err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?ms)^```json question\\r?\\n(.+?)^```\\r?$")
	questions := blocks.FindAllSubmatch(readme, -1)
	if len(questions) != 6 || len(answers) != len(questions) {
		t.Fatal("ожидались вопросы и ответы всех шести типов")
	}
	for _, block := range questions {
		var in questionInput
		if err := json.Unmarshal(block[1], &in); err != nil {
			t.Fatal(err)
		}
		data, problem := validateActiveQuestion(in)
		if problem != nil {
			t.Fatal(problem)
		}
		q := snapshotQuestion{questionFields: in.questionFields, Data: data}
		item := variantItem{source: &snapshotItem{ID: snapshotTestID, Question: q}, maxPoints: 10000}
		item.prepareAnswers(rotateVariant)
		raw := string(answers[in.Type])
		grade := checkTestGrade(t, &item, raw, true)
		checkBuilderJSON(t, grade.answer, raw)
	}
}

func TestPreviewHTTP(t *testing.T) {
	f := newPreviewFixture(t)
	for _, tc := range []struct{ body, field string }{
		{"", "body"}, {"[]", "body"}, {previewStart + "{}", "body"}, {"{}", "action"},
		{`{"action":"other"}`, "action"}, {`{"action":"state","action":"close"}`, "action"},
		{`{"action":"start","revision":1}`, "question_revisions"},
		{`{"action":"state","preview_id":""}`, "preview_id"},
		{`{"action":"state","preview_id":"x","score":1}`, "score"},
		{`{"action":"close","preview_id":"x"}`, "state_version"},
		{`{"action":"close","preview_id":"x","state_version":0}`, "state_version"},
		{`{"action":"attempt"}`, "preview_id"},
		{`{"action":"attempt","preview_id":"x"}`, "state_version"},
		{`{"action":"attempt","preview_id":"x","state_version":1}`, "item_id"},
		{`{"action":"attempt","preview_id":"x","state_version":1,"item_id":"x"}`, "answer"},
		{`{"action":"attempt","preview_id":"x","state_version":1,"item_id":"x","answer":null}`, "answer"},
		{`{"action":"attempt","preview_id":"x","state_version":1,"item_id":"x","answer":{},"position":2}`, "position"},
		{`{"action":"finish","preview_id":"x","state_version":1,"item_id":"x"}`, "answer"},
		{`{"action":"move","preview_id":"x","state_version":1,"item_id":"x","answer":null}`, "position"},
		{`{"action":"move","preview_id":"x","state_version":1,"item_id":"x","answer":null,"position":2,"next_section":true}`, "position"},
	} {
		checkQuestionHTTPError(t, f.post(tc.body), 400, "test_validation_failed", tc.field)
	}
	checkQuestionHTTPError(t, questionRequest(f.handler, "POST", testsPath+"/bad/preview", previewStart), 400, "test_validation_failed", "id")
	f.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, f.post(previewStart), 404, "test_not_found", "id")
	f.err = errors.New("внутреннее сообщение")
	checkQuestionResponse(t, f.post(previewStart), 500, `{"error":"Internal Server Error"}`)
	if len(f.sessions.entries) != 0 || f.sessions.starting != 0 {
		t.Fatal("неудачный запуск занял место")
	}
}

func TestPreviewPreparationTime(t *testing.T) {
	f := newPreviewFixture(t)
	started := f.now
	f.sessions.now = func() time.Time {
		now := f.now
		f.now = started.Add(4 * time.Second)
		return now
	}
	w := f.post(previewStart)
	out := questionResult[previewOutput](t, w, 200)
	if timing := w.Header().Get("Server-Timing"); timing != "preview;dur=4000" || out.ServerTime != f.now {
		t.Fatalf("время подготовки %q, время выдачи %v", timing, out.ServerTime)
	}
	if !out.SectionDeadline.Equal(f.now.Add(30 * time.Second)) {
		t.Fatal("время подготовки сократило срок раздела")
	}
	if timing := f.post(previewState(out.PreviewID)).Header().Get("Server-Timing"); timing != "" {
		t.Fatalf("при повторном чтении вернулось время подготовки %q", timing)
	}
}

func TestPreviewAssignmentRequests(t *testing.T) {
	f := newAssignmentFixture(t)
	out := f.ok(t, previewStart)
	// Команды постоянного прохождения и предпросмотр используют общий
	// движок, но ключи журнала и редакция назначения в HTTP не принимаются.
	for _, body := range []string{previewStart, previewState(out.PreviewID), previewSubmit(out, "finish", wrongChoice)} {
		for _, field := range []string{"assignment_id", "attempt_id", "request_id", "expected_revision"} {
			value := `"` + answerID1 + `"`
			if field == "expected_revision" {
				value = "1"
			}
			request := strings.TrimSuffix(body, "}") + `,"` + field + `":` + value + `}`
			checkQuestionHTTPError(t, f.post(request), 400, "test_validation_failed", field)
		}
	}
	for _, action := range []string{"next_attempt", "advance_wait", "finalize"} {
		command := previewAction(out, action)
		prefix := fmt.Sprintf(`{"action":%q`, action)
		invalid := func(body, field string) {
			t.Helper()
			checkQuestionHTTPError(t, f.post(body), 400, "test_validation_failed", field)
		}
		invalid(prefix+`}`, "preview_id")
		invalid(prefix+`,"preview_id":"x"}`, "state_version")
		invalid(strings.Replace(command, out.PreviewID, "", 1), "preview_id")
		invalid(strings.Replace(command, `"state_version":1`, `"state_version":0`, 1), "state_version")
		for _, field := range []string{"state_version", "attempt_number", "score", "is_passed", "credited_result",
			"can_start_next", "assignment", "next_attempt_at", "start_before", "interval_seconds", "answer", "item_id"} {
			invalid(strings.TrimSuffix(command, "}")+`,"`+field+`":1}`, field)
		}
		invalid(command, "action") // Попытка ещё идёт.
		checkQuestionHTTPError(t, f.post(strings.Replace(command, out.PreviewID, "unknown", 1)), 410, "test_preview_expired", "preview_id")
		checkQuestionHTTPError(t, questionRequest(f.handler, "POST", builderCardPath+"/preview", command), 410, "test_preview_expired", "preview_id")
		f.auth.u.ID = answerID2
		checkQuestionHTTPError(t, f.post(command), 410, "test_preview_expired", "preview_id")
		f.auth.u.ID = answerID1
		f.auth.u.Role = "employee"
		if w := f.post(command); w.Code != 403 {
			t.Fatalf("%s доступно сотруднику, HTTP %d", action, w.Code)
		}
		f.auth.u.Role = "admin"
		f.auth.err = pgx.ErrNoRows
		if w := f.post(command); w.Code != 401 {
			t.Fatalf("%s доступно без сессии, HTTP %d", action, w.Code)
		}
		f.auth.err = nil
	}
	if w := f.post(previewAction(out, "finalize") + strings.Repeat(" ", 1<<20)); w.Code != 413 {
		t.Fatal("нарушен лимит размера запроса", w.Code)
	}
	if !reflect.DeepEqual(out, f.ok(t, previewState(out.PreviewID))) {
		t.Fatal("отклонённые запросы изменили состояние")
	}
}

func TestPreviewAssignmentHTTP(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.Data.Attempts.IntervalSeconds = 3600
	f.snapshot.Test.Data.Results.ShowCorrectAnswers = false
	f.snapshot.Test.Data.Results.ShowFeedback = false
	first := f.ok(t, previewStart)
	state := previewState(first.PreviewID)
	read := func(w *httptest.ResponseRecorder) previewOutput {
		t.Helper()
		checkPlayerSecrets(t, w.Body.Bytes(), false, false)
		return questionResult[previewOutput](t, w, 200)
	}
	check := func(out previewOutput, want string) {
		t.Helper()
		w := f.post(state)
		if !reflect.DeepEqual(read(w), out) {
			t.Fatal("state не восстановил ответ сервера")
		}
		fields := questionResult[map[string]json.RawMessage](t, w, 200)
		checkBuilderJSON(t, fields["assignment"], want)
		if out.State != nil && (fields["result"] != nil || fields["credited_result"] != nil) {
			t.Fatal("вместе с вопросом выдан результат")
		}
	}
	check(first, `{"attempt_number":1,"attempt_limit":3,"attempts_remaining":2,"can_start_next":false,"is_final":false}`)
	done := read(f.post(previewSubmit(first, "finish", wrongChoice)))
	check(done, `{"attempt_number":1,"attempt_limit":3,"attempts_remaining":2,"can_start_next":false,
		"next_attempt_at":"2026-12-29T13:00:00Z","is_final":false}`)
	checkQuestionResponse(t, f.post(previewAction(done, "next_attempt")), 400,
		`{"error":"test_validation_failed","field":"action","message":"Интервал между попытками ещё не истёк"}`)
	// Повторная доставка каждого запроса должна дать ровно один переход.
	transition := func(from previewOutput, action string) previewOutput {
		t.Helper()
		body := previewAction(from, action)
		var out previewOutput
		for _, w := range f.concurrentRequests(body, 8) {
			if w.Code == 200 && out.PreviewID == "" {
				out = read(w)
				continue
			}
			checkQuestionHTTPError(t, w, 409, "test_preview_state_conflict", "state_version")
		}
		if out.PreviewID != from.PreviewID || out.StateVersion != from.StateVersion+1 {
			t.Fatalf("потерян переход %s", action)
		}
		checkQuestionHTTPError(t, f.post(body), 409, "test_preview_state_conflict", "state_version")
		return out
	}
	ready := transition(done, "advance_wait")
	check(ready, `{"attempt_number":1,"attempt_limit":3,"attempts_remaining":2,"can_start_next":true,
		"start_before":"2027-01-05T12:00:00Z","is_final":false}`)
	checkQuestionHTTPError(t, f.post(previewAction(ready, "advance_wait")), 400, "test_validation_failed", "action")
	second := transition(ready, "next_attempt")
	check(second, `{"attempt_number":2,"attempt_limit":3,"attempts_remaining":1,"can_start_next":false,"is_final":false}`)
	if second.State == nil || !second.ServerTime.Equal(f.now.Add(time.Hour)) || second.State.Answer != nil {
		t.Fatal("неверный запуск после ожидания")
	}
	done = read(f.post(previewSubmit(second, "finish", wrongChoice)))
	final := transition(done, "finalize")
	check(final, `{"attempt_number":2,"attempt_limit":3,"attempts_remaining":0,"can_start_next":false,"is_final":true}`)
	for _, action := range []string{"next_attempt", "finalize", "advance_wait"} {
		checkQuestionHTTPError(t, f.post(previewAction(final, action)), 400, "test_validation_failed", "action")
	}
}

func TestPreviewNextPreparationTime(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.Data.Attempts.IntervalSeconds = 3600
	first := f.ok(t, previewStart)
	done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
	ready := questionResult[previewOutput](t, f.post(previewAction(done, "advance_wait")), 200)
	start := f.now
	f.sessions.now = func() time.Time {
		now := f.now
		f.now = start.Add(250 * time.Millisecond)
		return now
	}
	w := f.post(previewAction(ready, "next_attempt"))
	second := questionResult[previewOutput](t, w, 200)
	if timing := w.Header().Get("Server-Timing"); timing != "preview;dur=250" ||
		!second.ServerTime.Equal(f.now.Add(time.Hour)) || !second.TestDeadline.Equal(second.ServerTime.Add(90*time.Second)) {
		t.Fatalf("время подготовки %q не должно учитывать смоделированный час ожидания", timing)
	}
}

func TestPreviewAssignmentCapacity(t *testing.T) {
	f := newAssignmentFixture(t)
	first := f.ok(t, previewStart)
	done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
	for i := 1; i < maxPreviews; i++ {
		f.ok(t, previewStart)
	}
	checkQuestionHTTPError(t, f.post(previewStart), 429, "test_preview_limit", "action")
	// Повторная попытка использует уже занятое место в реестре.
	second := f.nextAttempt(t, done)
	if second.Assignment.AttemptNumber != 2 || len(f.sessions.entries) != maxPreviews {
		t.Fatal("повторный запуск изменил число назначений")
	}
	f.now = f.now.Add(previewLifetime)
	for _, action := range []string{"next_attempt", "advance_wait", "finalize"} {
		checkQuestionHTTPError(t, f.post(previewAction(second, action)), 410, "test_preview_expired", "preview_id")
	}
}

func TestPreviewPermissions(t *testing.T) {
	f := newPreviewFixture(t)
	for _, cookie := range []string{"", "lms_portal_session"} {
		r := publishRequest(previewPath, previewStart)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: cookie, Value: strings.Repeat("A", 43)})
		}
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal("доступ без сессии Admin", w.Code)
		}
	}
	f.auth.u.Role = "employee"
	if w := f.post(previewStart); w.Code != 403 {
		t.Fatal("доступ сотрудника", w.Code)
	}
	f.auth.u.Role = "admin"
	out := f.ok(t, previewStart)
	if id, err := base64.RawURLEncoding.DecodeString(out.PreviewID); err != nil || len(id) != 32 || out.StateVersion != 1 {
		t.Fatal("неверный идентификатор или версия")
	}
	state := previewState(out.PreviewID)
	denied := func(w *httptest.ResponseRecorder) {
		t.Helper()
		checkQuestionHTTPError(t, w, 410, "test_preview_expired", "preview_id")
	}
	denied(questionRequest(f.handler, "POST", builderCardPath+"/preview", state))
	f.auth.u.ID = answerID2
	denied(f.post(previewClose(out)))
	f.auth.u.ID = answerID1
	r := publishRequest(previewPath, state)
	r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("B", 42) + "A"})
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	denied(w)
	f.auth.err = pgx.ErrNoRows
	if w := f.post(state); w.Code != 401 {
		t.Fatal("истекла административная сессия", w.Code)
	}
	f.auth.err = nil
	if !reflect.DeepEqual(out, f.ok(t, state)) {
		t.Fatal("чужой запрос изменил состояние")
	}
	if w := f.post(previewClose(out)); w.Code != 204 || w.Body.Len() != 0 {
		t.Fatal("ошибка закрытия предпросмотра", w.Code)
	}
	denied(f.post(state))
}

func TestPreviewDisclosure(t *testing.T) {
	f := newAttemptFixture(t, 3)
	first, second := &f.snapshot.Sections[0], &f.snapshot.Sections[1]
	first.Items, second.Items = first.Items[2:], second.Items[:1]
	seconds := 10
	first.Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	second.Items[0].Question.Data.Hint = ptr(" \t\n ")
	f.snapshot.Test.Data.Results.ShowCorrectAnswers = false
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	checkPrivate := func(source, raw string, extra ...string) {
		t.Helper()
		secrets := []string{"Сверьтесь", "Учебник", "Личный ответ", "для чтения", "Ответ приведён", "Литература", "0.000007"}
		for _, secret := range append(secrets, extra...) {
			if strings.Contains(raw, secret) {
				t.Fatalf("%s содержит запрещённое значение %q", source, secret)
			}
		}
	}

	out := f.ok(t, previewStart)
	end := f.now.Add(10 * time.Second)
	const hint = " Сверьтесь\nс оглавлением "
	if out.State.Question.Hint != hint {
		t.Fatal("потеряны исходные пробелы или переносы в подсказке")
	}
	checkAttempts(t, out, 3, 0, false)
	checkQuestionTimer(t, out, end, false, false)
	state := previewState(out.PreviewID)
	if !reflect.DeepEqual(f.ok(t, state), out) {
		t.Fatal("чтение подсказки изменило состояние")
	}
	denied := func(body string, status int, code, field string) {
		t.Helper()
		w := f.post(body)
		checkQuestionHTTPError(t, w, status, code, field)
		checkPlayerSecrets(t, w.Body.Bytes(), false, false)
		checkPrivate("Сообщение об ошибке", w.Body.String())
	}
	const wrong = `{"text":"Личный ответ"}`
	denied(previewSubmit(out, "next", wrong), 400, "test_validation_failed", "answer")
	command := previewSubmit(out, "attempt", wrong)
	out = f.expectAnswer(t, command, wrong)
	checkAttempts(t, out, 3, 1, false)
	denied(command, 409, "test_preview_state_conflict", "state_version")
	// Принятый ответ совпадает с одним из эталонов. Его можно вернуть
	// только как собственный ввод, без других решений и признака правильности.
	const right = `{"text":"Учебник"}`
	out = f.expectAnswer(t, previewSubmit(out, "attempt", right), right)
	checkAttempts(t, out, 3, 2, true)
	checkQuestionTimer(t, out, end, false, true)
	if out.State.Question.Hint != hint || !reflect.DeepEqual(f.expectAnswer(t, state, right), out) {
		t.Fatal("при повторном чтении изменились подсказка или принятый ответ")
	}
	denied(previewSubmit(out, "attempt", right), 400, "test_validation_failed", "answer")
	out = f.ok(t, previewSubmit(out, "next", "null"))
	if out.State.Question.Hint != "" || out.QuestionDeadline != nil {
		t.Fatal("подсказка или срок предыдущего вопроса перешли на следующий")
	}
	denied(previewSubmit(out, "finish", right), 400, "test_validation_failed", "answer")
	finish := previewSubmit(out, "finish", "null")
	for _, body := range []string{finish, state} {
		w := f.post(body)
		done := questionResult[previewOutput](t, w, 200)
		checkPlayerSecrets(t, w.Body.Bytes(), false, true)
		if done.Result == nil || done.Result.Sections[0].Review[0].Feedback != "Да" ||
			done.Result.Sections[1].Review[0].Feedback != "Пропущено" {
			t.Fatal("не выдана разрешённая обратная связь")
		}
		checkPrivate("Разбор с одной обратной связью", w.Body.String(), `"answer":`, `"hint":`)
	}
	f.err = errors.New("внутренние данные: Учебник")
	checkQuestionResponse(t, f.post(previewStart), 500, `{"error":"Internal Server Error"}`)
	checkPrivate("Журнал предпросмотра", logs.String(), out.PreviewID)
}

func TestPreviewAllQuestions(t *testing.T) {
	f := newPreviewFixture(t)
	first := f.ok(t, previewStart)
	out := first
	var finish string
	for i, section := range f.snapshot.Sections {
		for j, item := range section.Items {
			state := out.State
			if state.SectionNumber != i+1 || state.Position != j+1 || state.Question.ItemID != item.ID ||
				state.AnsweredCount != i*3+j || state.QuestionsCount != 6 || state.Answer != nil ||
				out.PreviewID != first.PreviewID || out.StateVersion != int64(state.QuestionNumber) {
				t.Fatal("нарушен порядок выдачи или прогресс", state)
			}
			target := fmt.Sprint(j + 2)
			if j == 2 {
				target = []string{"next", "finish"}[i]
			}
			answer := correctTestAnswers(&item.Question)[0]
			command := previewSubmit(out, target, string(builderJSON(t, answer)))
			out = f.ok(t, command)
			if target == "finish" {
				finish = command
			}
		}
	}
	if out.StateVersion != 7 || out.Result == nil || !*out.Result.IsPassed ||
		out.Result.Score != out.Result.MaxScore || out.Result.ScorePercent != "100.00" {
		t.Fatalf("неверный результат: %+v", out.Result)
	}
	for _, section := range out.Result.Sections {
		for _, review := range section.Review {
			if review.IsCorrect == nil || !*review.IsCorrect || review.Feedback != "Верно!" {
				t.Fatal("потерян ответ", review)
			}
		}
	}
	for _, command := range []string{finish, strings.Replace(finish, `"state_version":6`, `"state_version":7`, 1), previewClose(first)} {
		checkQuestionHTTPError(t, f.post(command), 409, "test_preview_state_conflict", "state_version")
	}
	f.now = f.now.Add(previewResultLifetime - time.Nanosecond)
	if !reflect.DeepEqual(out.Result, f.ok(t, previewState(out.PreviewID)).Result) {
		t.Fatal("результат изменился при повторном чтении")
	}
	f.now = f.now.Add(time.Nanosecond)
	checkQuestionHTTPError(t, f.post(previewState(out.PreviewID)), 410, "test_preview_expired", "preview_id")
}

func TestPreviewNavigation(t *testing.T) {
	f := newPreviewFixture(t)
	first := &f.snapshot.Sections[0]
	first.Data.Navigation.AllowSkip = new(bool)
	out := f.ok(t, previewStart)
	deny := func(body, field string) {
		t.Helper()
		checkQuestionHTTPError(t, f.post(body), 400, "test_validation_failed", field)
		if !reflect.DeepEqual(out, f.ok(t, previewState(out.PreviewID))) {
			t.Fatal("отклонённый запрос изменил состояние")
		}
	}
	choice := `{"option_id":"` + answerID1 + `"}`
	deny(previewSubmit(out, "2", "null"), "answer")
	deny(previewSubmit(out, "2", `{"value":1}`), "answer.option_id")
	deny(previewSubmit(out, "2", `{"option_id":"`+answerID1+`","score":100}`), "answer.score")
	deny(strings.Replace(previewSubmit(out, "2", choice), out.State.Question.ItemID, answerID2, 1), "item_id")
	for _, target := range []string{"0", "1", "3", "4", "next"} {
		deny(previewSubmit(out, target, choice), "position")
	}
	deny(previewSubmit(out, "finish", choice), "action")
	old := out
	out = f.ok(t, previewSubmit(out, "2", choice))
	checkQuestionHTTPError(t, f.post(previewSubmit(old, "2", choice)), 409, "test_preview_state_conflict", "state_version")
	multi := answerIDs("option_ids", answerID1)
	deny(previewSubmit(out, "1", multi), "position")
	out = f.ok(t, previewSubmit(out, "3", multi))
	deny(previewSubmit(out, "next", "null"), "answer")
	out = f.ok(t, previewSubmit(out, "next", `{"text":"неверный"}`))
	deny(previewSubmit(out, "next", "null"), "action")
	deny(previewSubmit(out, "0", "null"), "position")
	deny(previewSubmit(out, "2", `{"text":"чужой тип"}`), "answer.value")
	out = f.ok(t, previewSubmit(out, "3", `{"value":0}`))
	out = f.expectAnswer(t, previewSubmit(out, "1", "null"), `{"value":0}`)
	if out.State.SectionNumber != 2 || out.State.Answer == nil || out.State.Answer.Value == nil ||
		*out.State.Answer.Value != 0 || out.State.AnsweredCount != 4 ||
		!reflect.DeepEqual(out.State.SectionAnswered, []bool{true, false, false}) {
		t.Fatalf("ответ не восстановлен: %+v", out.State)
	}
	out = f.ok(t, previewSubmit(out, "finish", "null"))
	if out.Result.Score != "99999999.9999" || out.Result.Sections[1].Review[0].IsCorrect != nil {
		t.Fatal("замена ответа пропуском не учтена")
	}
}

func TestPreviewSequential(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot.Test.Data.Navigation = testNavigation{Mode: "sequential", AllowBack: true}
	f.snapshot.Sections = f.snapshot.Sections[:1]
	f.snapshot.Sections[0].Data.Navigation = testNavigationOverrides{}
	out := f.ok(t, previewStart)
	choice := `{"option_id":"` + answerID2 + `"}`
	for _, target := range []string{"3", "finish"} {
		checkQuestionHTTPError(t, f.post(previewSubmit(out, target, choice)), 400, "test_validation_failed", "position")
	}
	out = f.ok(t, previewSubmit(out, "2", choice))
	out = f.expectAnswer(t, previewSubmit(out, "1", answerIDs("option_ids", answerID1)), choice)
	if out.State.Answer.OptionID != answerID2 {
		t.Fatal("потерян ответ при возврате")
	}
}

func TestPreviewRestoresSubmittedAnswers(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot.Sections[0].Data.Navigation.AllowBack = nil
	items := f.snapshot.Sections[1].Items
	// Делаем правые части различимыми, чтобы обмен был ошибкой.
	items[1].Question.Data.Answers[1].(*matchAnswer).Right.Text = "Италия"
	pairs := correctTestAnswers(&items[1].Question)[0]
	a, b := &pairs.Pairs[0], &pairs.Pairs[1]
	a.RightID, b.RightID = b.RightID, a.RightID
	match := string(builderJSON(t, pairs))
	order := answerIDs("ordered_ids", answerID2, answerID1)
	text := `{"text":"Эталон с другим текстом"}`
	out := f.ok(t, previewStart)
	out = f.ok(t, previewSubmit(out, "3", "null"))
	out = f.ok(t, previewSubmit(out, "1", text))
	out = f.expectAnswer(t, previewSubmit(out, "3", "null"), text)
	out = f.ok(t, previewSubmit(out, "next", text))
	out = f.ok(t, previewSubmit(out, "2", "null"))
	out = f.ok(t, previewSubmit(out, "3", match))
	out = f.expectAnswer(t, previewSubmit(out, "2", order), match)
	out = f.expectAnswer(t, previewSubmit(out, "3", match), order)
	out = f.ok(t, previewSubmit(out, "finish", order))
	for _, row := range out.Result.Sections[1].Review[1:] {
		if row.IsCorrect == nil || *row.IsCorrect {
			t.Fatal("ошибочный ответ был заменён правильным")
		}
	}
}

func TestPreviewDeadlines(t *testing.T) {
	f := newPreviewFixture(t)
	started := f.now
	out := f.ok(t, previewStart)
	if !out.TestDeadline.Equal(started.Add(90*time.Second)) || !out.SectionDeadline.Equal(started.Add(30*time.Second)) {
		t.Fatal("не выданы серверные границы времени")
	}
	state := previewState(out.PreviewID)
	f.now = out.SectionDeadline.Add(-time.Nanosecond)
	out = f.ok(t, previewSubmit(out, "2", `{"option_id":"`+answerID1+`"}`))
	f.now = *out.SectionDeadline
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "3", answerIDs("option_ids", answerID1, answerID2))),
		409, "test_preview_state_conflict", "state_version")
	out = f.ok(t, state)
	if out.StateVersion != 3 || out.State.SectionNumber != 2 || out.State.Position != 1 ||
		out.State.AnsweredCount != 1 || out.SectionDeadline != nil {
		t.Fatal("неверный переход на границе раздела")
	}
	f.now = *out.TestDeadline
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "finish", `{"value":0}`)),
		409, "test_preview_state_conflict", "state_version")
	out = f.ok(t, state)
	if out.StateVersion != 4 || out.Result.Score != "99999999.9999" || out.TestDeadline != nil ||
		out.Result.Sections[0].Review[1].Answer != nil || out.Result.Sections[1].Review[0].Answer != nil {
		t.Fatal("учтён просроченный ответ или потерян принятый ответ")
	}
}

func checkQuestionTimer(t *testing.T, out previewOutput, deadline time.Time, expired, locked bool) {
	t.Helper()
	s := out.State
	if out.QuestionDeadline == nil || !out.QuestionDeadline.Equal(deadline) ||
		s == nil || s.TimeExpired == nil || *s.TimeExpired != expired ||
		s.AnswerLocked == nil || *s.AnswerLocked != locked ||
		len(s.SectionExpired) != len(s.SectionAnswered) || s.SectionExpired[s.Position-1] != expired {
		t.Fatalf("ожидался срок %v, истечение %t, блокировка %t, получено %s", deadline, expired, locked, builderJSON(t, out))
	}
}

func TestPreviewQuestionDeadline(t *testing.T) {
	f := newAttemptFixture(t, 1)
	f.snapshot.Sections = f.snapshot.Sections[:1]
	f.snapshot.Test.Data.Navigation.AllowSkip = false
	items := f.snapshot.Sections[0].Items
	seconds := 5
	items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	items[2].Question.Data.Settings.TimeLimitSeconds = &seconds
	out := f.ok(t, previewStart)
	state := previewState(out.PreviewID)
	end := f.now.Add(5 * time.Second)
	checkQuestionTimer(t, out, end, false, false)
	if out.State.Display.ShowTimer || !reflect.DeepEqual(out.State.SectionExpired, []bool{false, false, false}) {
		t.Fatal("ожидался скрытый таймер без истёкших вопросов")
	}
	f.now = end.Add(-time.Nanosecond)
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "2", "null")), 400, "test_validation_failed", "answer")
	checkQuestionTimer(t, f.ok(t, state), end, false, false)
	f.now = end
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "2", rightChoice)), 409, "test_preview_state_conflict", "state_version")
	out = f.ok(t, state)
	checkQuestionTimer(t, out, end, true, true)
	if out.StateVersion != 2 || out.State.Position != 1 || out.State.AnsweredCount != 0 ||
		!reflect.DeepEqual(out.State.SectionAnswered, []bool{false, false, false}) {
		t.Fatal("истечение срока изменило позицию или засчитало ответ")
	}
	f.now = end.Add(time.Nanosecond)
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "2", rightChoice)), 400, "test_validation_failed", "answer")
	wrongID := strings.Replace(previewSubmit(out, "2", "null"), out.State.Question.ItemID, answerID2, 1)
	checkQuestionHTTPError(t, f.post(wrongID), 400, "test_validation_failed", "item_id")
	// Нельзя перескочить через второй вопрос, время которого не истекло.
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "3", "null")), 400, "test_validation_failed", "position")
	out = f.ok(t, previewSubmit(out, "2", "null"))
	if out.StateVersion != 3 || out.QuestionDeadline != nil || out.State.TimeExpired != nil || out.State.AnswerLocked != nil ||
		!reflect.DeepEqual(out.State.SectionExpired, []bool{true, false, false}) {
		t.Fatal("истечение срока перенеслось на другой вопрос")
	}
	out = f.ok(t, previewSubmit(out, "3", answerIDs("option_ids", answerID1, answerID2)))
	end = f.now.Add(5 * time.Second)
	checkQuestionTimer(t, out, end, false, false)
	f.now = end.Add(time.Nanosecond)
	out = f.ok(t, state)
	checkQuestionTimer(t, out, end, true, true)
	if out.StateVersion != 5 || out.State.AnsweredCount != 1 ||
		!reflect.DeepEqual(out.State.SectionExpired, []bool{true, false, true}) ||
		!reflect.DeepEqual(out.State.SectionAnswered, []bool{false, true, false}) {
		t.Fatal("перепутаны принятые ответы и просроченные вопросы")
	}
	done := f.ok(t, previewSubmit(out, "finish", "null"))
	if done.QuestionDeadline != nil || done.Result.Score != "9.8765" ||
		done.Result.Sections[0].Review[0].Answer != nil || done.Result.Sections[0].Review[2].Answer != nil {
		t.Fatal("неверный результат после двух пропусков по времени")
	}
}

func TestPreviewQuestionExpiryWhileAway(t *testing.T) {
	f := newAttemptFixture(t, 1)
	f.snapshot.Sections = f.snapshot.Sections[:1]
	items := f.snapshot.Sections[0].Items
	seconds := 5
	items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	items[1].Question.Data.Settings.TimeLimitSeconds = &seconds
	out := f.ok(t, previewStart)
	firstEnd := f.now.Add(5 * time.Second)
	f.now = firstEnd.Add(-time.Nanosecond)
	out = f.ok(t, previewSubmit(out, "2", rightChoice))
	secondEnd := f.now.Add(5 * time.Second)
	checkQuestionTimer(t, out, secondEnd, false, false)
	f.now = firstEnd
	f.sessions.cleanup()
	f.sessions.cleanup()
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "1", "null")), 409, "test_preview_state_conflict", "state_version")
	out = f.ok(t, previewState(out.PreviewID))
	checkQuestionTimer(t, out, secondEnd, false, false)
	if out.StateVersion != 3 || !reflect.DeepEqual(out.State.SectionExpired, []bool{true, false, false}) ||
		!reflect.DeepEqual(out.State.SectionAnswered, []bool{true, false, false}) {
		t.Fatal("очистка должна однократно закрыть первый вопрос и сохранить его ответ")
	}
	out = f.expectAnswer(t, previewSubmit(out, "1", "null"), rightChoice)
	checkQuestionTimer(t, out, firstEnd, true, true)
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "finish", wrongChoice)), 400, "test_validation_failed", "answer")
	done := f.ok(t, previewSubmit(out, "finish", "null"))
	if done.Result.Score != "99999999.9999" || done.Result.Sections[0].Review[0].Answer.OptionID != answerID1 {
		t.Fatal("переход после истечения времени затёр принятый ответ")
	}
}

func TestPreviewQuestionTimerPriority(t *testing.T) {
	for _, tc := range []struct {
		name        string
		testSeconds int
	}{
		{"Test", 30},
		{"Section", 90},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAttemptFixture(t, 1)
			f.snapshot.Test.TimeLimitSeconds = &tc.testSeconds
			first, second := &f.snapshot.Sections[0], &f.snapshot.Sections[1]
			first.Items[0].Question.Data.Settings.TimeLimitSeconds = first.TimeLimitSeconds
			seconds := 2
			second.Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
			out := f.ok(t, previewStart)
			checkQuestionTimer(t, out, *out.SectionDeadline, false, false)
			f.now = *out.SectionDeadline
			f.sessions.cleanup()
			f.now = f.now.Add(10 * time.Second)
			f.sessions.cleanup()
			out = f.ok(t, previewState(out.PreviewID))
			if out.StateVersion != 2 {
				t.Fatal("совпавшие границы должны дать одну смену состояния", out.StateVersion)
			}
			if tc.name == "Test" {
				if out.Result == nil || out.QuestionDeadline != nil || out.Result.Score != "0.0000" {
					t.Fatal("время теста должно завершить прохождение")
				}
				return
			}
			// Раздел сменился при очистке, но вопрос выдан только сейчас.
			checkQuestionTimer(t, out, f.now.Add(2*time.Second), false, false)
			if out.State.SectionNumber != 2 || !reflect.DeepEqual(out.State.SectionExpired, []bool{false, false, false}) {
				t.Fatal("сроки предыдущего раздела перешли в следующий")
			}
		})
	}
}

func TestPreviewQuestionTimerIdle(t *testing.T) {
	for _, seconds := range []int{1, 3600} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			f := newAttemptFixture(t, 1)
			f.snapshot.Test.TimeLimitSeconds = nil
			first := &f.snapshot.Sections[0]
			first.TimeLimitSeconds = nil
			first.Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
			out := f.ok(t, previewStart)
			f.now = out.ServerTime.Add(previewIdle - time.Nanosecond)
			f.sessions.cleanup()
			if f.sessions.entries[out.PreviewID] == nil {
				t.Fatal("преждевременное удаление прохождения")
			}
			f.now = out.ServerTime.Add(previewIdle)
			checkQuestionHTTPError(t, f.post(previewState(out.PreviewID)), 410, "test_preview_expired", "preview_id")
		})
	}
}

func TestPreviewElapsedSections(t *testing.T) {
	for _, limit := range []int{0, 30, 40, 90} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			f := newPreviewFixture(t)
			started := f.now
			s := f.snapshot
			s.Test.TimeLimitSeconds = nil
			if limit != 0 {
				s.Test.TimeLimitSeconds = &limit
			}
			// Три раздела по одному вопросу с границами 30, 45, 70.
			src := s.Sections[0]
			s.Sections = nil
			for i, seconds := range []int{30, 15, 25} {
				part := src
				part.Items = src.Items[i : i+1]
				part.SortOrder = i + 1
				part.TimeLimitSeconds = &seconds
				s.Sections = append(s.Sections, part)
			}
			out := f.ok(t, previewStart)
			state := previewState(out.PreviewID)
			f.now = started.Add(60 * time.Second)
			out = f.ok(t, state)
			end := limit
			if limit == 0 || limit == 90 {
				end = 70
				if out.StateVersion != 3 || out.State.SectionNumber != 3 ||
					!out.SectionDeadline.Equal(started.Add(70*time.Second)) || out.State.AnsweredCount != 0 {
					t.Fatal("пропущены границы разделов")
				}
				f.now = started.Add(70 * time.Second)
				out = f.ok(t, state)
			}
			if out.Result == nil || out.Result.Score != "0.0000" || out.StateVersion != map[int]int64{30: 2, 40: 3, 70: 4}[end] {
				t.Fatal("неверное завершение по времени")
			}
			f.now = started.Add(time.Duration(end)*time.Second + previewResultLifetime)
			checkQuestionHTTPError(t, f.post(state), 410, "test_preview_expired", "preview_id")
		})
	}
}

func TestPreviewHiddenTimersAfterWait(t *testing.T) {
	f := newPreviewFixture(t)
	s := variantSnapshotV3(t, false)
	f.snapshot = s
	days, seconds := 1, 15
	s.Test.CompletionPeriodDays, s.Test.Data.DeadlinePolicy = &days, "hard"
	s.Test.Data.Attempts.IntervalSeconds = 86400 - 45 - 30
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount = "all", nil
	first.Items = first.Items[2:]
	first.Items[0].Question.Data.Settings.TimeLimitSeconds = first.TimeLimitSeconds
	s.Sections[1].TimeLimitSeconds = &seconds
	start := f.now
	due := start.Add(24 * time.Hour)
	out := f.ok(t, previewStart)
	id := out.PreviewID
	p := f.sessions.entries[id]
	checkQuestionTimer(t, out, *out.SectionDeadline, false, false)
	if out.State.Display.ShowTimer {
		t.Fatal("таймер должен быть скрыт")
	}
	// Запросов не было до истечения двух разделов. Вопрос и первый
	// раздел закончились одновременно, второй раздел длился 15 секунд.
	f.now = start.Add(50 * time.Second)
	done := f.ok(t, previewState(id))
	if done.StateVersion != out.StateVersion+2 || !p.assignment.finishedAt.Equal(start.Add(45*time.Second)) ||
		!p.assignment.nextAt.Equal(due.Add(-30*time.Second)) {
		t.Fatal("интервал не учитывает пропущенные границы разделов")
	}
	ready := f.assignmentAction(t, id, done.StateVersion, "advance_wait")
	second := f.assignmentAction(t, id, ready.StateVersion, "next_attempt")
	if !second.TestDeadline.Equal(due) || !second.SectionDeadline.Equal(due) || !second.QuestionDeadline.Equal(due) {
		t.Fatal("ожидалось совпадение срока назначения и трёх таймеров")
	}
	f.now = f.now.Add(30 * time.Second)
	f.sessions.cleanup()
	got := questionResult[previewOutput](t, f.post(previewState(id)), 200)
	if !got.ServerTime.Equal(due) || got.StateVersion != second.StateVersion+1 || got.Result == nil ||
		!p.assignment.final || !p.assignment.finishedAt.Equal(due) {
		t.Fatal("общий срок должен завершить попытку без отдельного истечения вопроса и перехода в раздел")
	}
}

func TestPreviewLegacyCompletionPeriod(t *testing.T) {
	for _, f := range []*previewFixture{newPreviewFixture(t), newAttemptFixture(t, 1)} {
		days, seconds := 1, 86401
		test := &f.snapshot.Test
		test.CompletionPeriodDays, test.TimeLimitSeconds = &days, &seconds
		test.Data.DeadlinePolicy = "require_full_time"
		out := f.ok(t, previewStart)
		if !out.TestDeadline.Equal(f.now.Add(86401*time.Second)) || f.sessions.entries[out.PreviewID].assignment.dueAt != nil {
			t.Fatal("срок назначения изменил предпросмотр конструктора версии 1")
		}
	}
}

func TestPreviewCleanup(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot.Test.TimeLimitSeconds = nil
	f.snapshot.Sections[0].TimeLimitSeconds = nil
	start := f.now
	out := f.ok(t, previewStart)
	if out.TestDeadline != nil || out.SectionDeadline != nil {
		t.Fatal("неожиданный лимит")
	}
	state := previewState(out.PreviewID)
	ids := map[string]bool{out.PreviewID: true}
	for _, w := range f.concurrentRequests(previewStart, maxPreviews+4) {
		if w.Code == 429 {
			checkQuestionHTTPError(t, w, 429, "test_preview_limit", "action")
			continue
		}
		id := questionResult[previewOutput](t, w, 200).PreviewID
		if ids[id] {
			t.Fatal("повтор идентификатора")
		}
		ids[id] = true
	}
	if len(ids) != maxPreviews || len(f.sessions.entries) != maxPreviews {
		t.Fatal("нарушен предел одновременных запусков")
	}
	f.now = start.Add(previewIdle - time.Second)
	f.ok(t, state)
	f.now = start.Add(previewIdle)
	f.ok(t, previewStart)
	if len(f.sessions.entries) != 2 || f.sessions.entries[out.PreviewID] == nil {
		t.Fatal("новый запуск должен освободить только неактивные записи")
	}
	f.now = f.now.Add(previewIdle - time.Second)
	checkQuestionHTTPError(t, f.post(state), 410, "test_preview_expired", "preview_id")
	limit := 25 * 60 * 60
	f.snapshot.Test.TimeLimitSeconds = &limit
	out = f.ok(t, previewStart)
	f.now = f.now.Add(24*time.Hour - time.Nanosecond)
	if got := f.ok(t, previewState(out.PreviewID)); got.State == nil {
		t.Fatal("преждевременное завершение прохождения")
	}
	f.now = f.now.Add(time.Nanosecond)
	checkQuestionHTTPError(t, f.post(previewState(out.PreviewID)), 410, "test_preview_expired", "preview_id")
	f.ok(t, previewStart)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.sessions.run(ctx)
	if len(f.sessions.entries) != 0 {
		t.Fatal("состояние осталось после остановки API")
	}
}

func TestPreviewCancelledDuringStart(t *testing.T) {
	f := newPreviewFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Часы читаются при запуске таймеров уже сформированного варианта.
	f.sessions.now = func() time.Time {
		cancel()
		return f.now
	}
	in, problem := readPreviewRequest(publishRequest(previewPath, previewStart))
	if problem != nil {
		t.Fatal(problem)
	}
	out, err := f.sessions.start(ctx, f, previewOwner{testID: snapshotTestID}, in.revisions)
	if !errors.Is(err, context.Canceled) || out != nil || len(f.sessions.entries) != 0 || f.sessions.starting != 0 {
		t.Fatalf("отменённый запуск занял место: %v, %v", out, err)
	}
}

func TestPreviewSizeLimits(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot.Test.Data.Description = strings.Repeat("x", maxSnapshotBytes)
	checkQuestionHTTPError(t, f.post(previewStart), 400, "test_validation_failed", "sections")
	f.snapshot.Test.Data.Description = ""
	first := &f.snapshot.Sections[0]
	first.Data.Navigation.AllowBack = nil
	first.Items[2].Question.Data.Answers[0].(*textCondition).Text = "я"
	out := f.ok(t, previewStart)
	out = f.ok(t, previewSubmit(out, "3", "null"))
	p := f.sessions.entries[out.PreviewID]
	p.active.extraTextBytes = maxAttemptExtraTextBytes - 1
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "2", `{"text":"аб"}`)), 400, "test_validation_failed", "answer.text")
	out = f.ok(t, previewSubmit(out, "2", `{"text":"я!"}`))
	if p.active.extraTextBytes != maxAttemptExtraTextBytes || out.State.AnsweredCount != 1 {
		t.Fatal("ошибка учёта размера ответов")
	}
	out = f.expectAnswer(t, previewSubmit(out, "3", "null"), `{"text":"я!"}`)
	out = f.ok(t, previewSubmit(out, "2", `{"text":"abc"}`))
	out = f.expectAnswer(t, previewSubmit(out, "3", "null"), `{"text":"abc"}`)
	out = f.ok(t, previewSubmit(out, "next", "null"))
	if p.active.extraTextBytes != maxAttemptExtraTextBytes-1 || out.State.AnsweredCount != 0 {
		t.Fatal("после замены и пропуска не освободилось место для текста")
	}
}

func TestPreviewRequiredTextAnswers(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot.Test.TimeLimitSeconds = nil
	f.snapshot.Test.CompletionPeriodDays = nil
	f.snapshot.Test.Data.Navigation = testNavigation{Mode: "sequential"}
	f.snapshot.Test.Data.Results.ShowCorrectAnswers = false
	f.snapshot.Test.Data.Results.ShowPercent = true
	// Первые пять ответов занимают ровно 4 МиБ. Каждый запрос меньше 1 МиБ.
	sizes := []int{850000, 850000, 850000, 850000, 794304, 1}
	var answers []string
	for i := range f.snapshot.Sections {
		section := &f.snapshot.Sections[i]
		section.TimeLimitSeconds = nil
		section.Data.Navigation = testNavigationOverrides{}
		for j := range section.Items {
			q := &section.Items[j].Question
			text := strings.Repeat("x", sizes[len(answers)])
			options := textElement(answerID1, "y") + "," + textElement(answerID2, text)
			input := validationInput(questionGapFill, options, "")
			q.Type = input.Type
			q.Data = checkQuestionValidation(t, input, "", "")
			answers = append(answers, string(builderJSON(t, testAnswer{Text: text})))
		}
	}
	if _, problem := parseTestSnapshot(builderJSON(t, f.snapshot)); problem != nil {
		t.Fatal(problem)
	}
	out := f.ok(t, previewStart)
	attempt := f.sessions.entries[out.PreviewID].active
	for i, target := range []string{"2", "3", "next", "2", "3", "finish"} {
		if out.State.Navigation.AllowSkip || out.State.Navigation.AllowBack {
			t.Fatal("ожидался запрет пропуска и возврата")
		}
		out = f.ok(t, previewSubmit(out, target, answers[i]))
		if attempt.extraTextBytes != 0 {
			t.Fatal("текст эталона израсходовал общий запас")
		}
	}
	if out.Result == nil || out.Result.ScorePercent != "100.00" {
		t.Fatal("ожидалось завершение со всеми правильными ответами")
	}
}

func (f *previewFixture) concurrentRequests(command string, workers int) []*httptest.ResponseRecorder {
	return concurrentPreviewCalls(workers, func() *httptest.ResponseRecorder { return f.post(command) })
}

func concurrentPreviewCalls[T any](workers int, call func() T) []T {
	replies := make([]T, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range replies {
		go func() {
			defer wg.Done()
			<-start
			replies[i] = call()
		}()
	}
	close(start)
	wg.Wait()
	return replies
}

func TestPreviewConcurrent(t *testing.T) {
	f := newPreviewFixture(t)
	out := f.ok(t, previewStart)
	for _, target := range []string{"2", "next", "finish"} {
		command := previewSubmit(out, target, "null")
		success := 0
		for _, w := range f.concurrentRequests(command, 12) {
			if w.Code == 200 {
				success++
			} else {
				checkQuestionHTTPError(t, w, 409, "test_preview_state_conflict", "state_version")
			}
		}
		next := f.ok(t, previewState(out.PreviewID))
		if success != 1 || next.StateVersion != out.StateVersion+1 {
			t.Fatal("повторное применение перехода", success, next.StateVersion)
		}
		out = next
	}
	if out.Result == nil {
		t.Fatal("потерян результат")
	}
}
