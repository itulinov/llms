package main

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	portalPlayerRequest = `,"request_id":"` + answerID1 + `","expected_revision":9223372036854775807`
	portalPlayerItem    = `,"attempt_id":"` + answerID2 + `","item_id":"` + answerID3 + `"`
	portalPlayerMove    = `{"action":"move"` + portalPlayerRequest + portalPlayerItem + `,"answer":null`
	portalPlayerSubmit  = `{"action":"attempt"` + portalPlayerRequest + portalPlayerItem + `,"answer":`
)

type portalPlayerExamples struct {
	list        portalPlayerList
	instruction portalPlayerDetail
	sequence    []struct {
		Request  json.RawMessage     `json:"request"`
		Response portalPlayerReceipt `json:"response"`
	}
	replay   portalPlayerReceipt
	conflict struct {
		Request  json.RawMessage `json:"request"`
		Response testError       `json:"response"`
	}
	hidden portalPlayerReceipt
}

func readPortalPlayerExamples(t *testing.T) portalPlayerExamples {
	t.Helper()
	var e portalPlayerExamples
	blocks := readmeTestExamples(t, "test-player", "list", "instruction", "sequence", "replay", "conflict", "hidden")
	for name, value := range map[string]any{
		"list": &e.list, "instruction": &e.instruction, "sequence": &e.sequence,
		"replay": &e.replay, "conflict": &e.conflict, "hidden": &e.hidden,
	} {
		if err := json.Unmarshal(blocks[name], value); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// В том числе отклоняем поля разбора, которые исчезли бы при чтении в структуру.
		checkBuilderJSON(t, value, string(blocks[name]))
	}
	if e.list.Total != 1 || len(e.list.Items) != 1 || e.instruction.Instruction == nil || len(e.sequence) != 6 {
		t.Fatal("ожидались одно назначение, инструкция и шесть шагов прохождения")
	}
	return e
}

func TestPortalPlayerREADME(t *testing.T) {
	e := readPortalPlayerExamples(t)
	row := e.list.Items[0]
	if !row.CanStart || row.AssignedAt.After(row.ServerTime) || row.ServerTime.After(e.instruction.ServerTime) {
		t.Fatal("неверная доступность или хронология назначения")
	}
	row.ServerTime = e.instruction.ServerTime
	checkBuilderJSON(t, row, string(builderJSON(t, e.instruction.portalPlayerListItem)))
	snapshot := readmeExtendedPublication(t).snapshot
	var card assignmentReadRow
	card.ID, card.Version, card.Status, card.AssignedAt = row.ID, 1, "assigned", row.AssignedAt
	card.fillProgress(snapshot, row.ServerTime)
	want := portalPlayerDetail{portalPlayerListItem: card.portalItem(), Revision: 1, Instruction: card.portalInstruction(snapshot)}
	checkBuilderJSON(t, want, string(builderJSON(t, e.instruction)))

	actions := []attemptAction{startAttempt, finishAttempt, readAttempt, nextAttempt, finishAttempt, finalizeAssignment}
	revision, now := e.instruction.Revision, row.ServerTime
	seen := make(map[string]bool)
	for i, step := range e.sequence {
		cmd, problem := parsePortalPlayerCommand(row.ID, step.Request)
		r := step.Response
		if problem != nil || cmd.action != actions[i] || r.AssignmentID != row.ID || r.ServerTime.Before(now) {
			t.Fatalf("шаг %d: неверная команда, назначение или время: %v", i+1, problem)
		}
		now = r.ServerTime
		if cmd.action == readAttempt {
			if r.PortalPlayerConfirmation != nil {
				t.Fatal("state содержит подтверждение")
			}
		} else {
			if cmd.expectedRevision != revision || seen[cmd.requestID] || r.PortalPlayerConfirmation == nil ||
				r.RequestID != cmd.requestID || r.Replayed || r.AcceptedRevision != revision+1 {
				t.Fatalf("шаг %d: неверная редакция или подтверждение", i+1)
			}
			seen[cmd.requestID] = true
			revision++
		}
		if r.Revision != revision {
			t.Fatalf("шаг %d: ожидалась редакция %d", i+1, revision)
		}
	}
	conflict, problem := parsePortalPlayerCommand(row.ID, e.conflict.Request)
	if problem != nil || seen[conflict.requestID] || conflict.expectedRevision >= revision {
		t.Fatalf("ожидалась команда со старой редакцией и новым ключом: %v", problem)
	}
	checkBuilderJSON(t, errAssignmentRevision.testError, string(builderJSON(t, e.conflict.Response)))
	first := e.sequence[1].Response
	if e.replay.PortalPlayerConfirmation == nil || !e.replay.Replayed || e.replay.RequestID != first.RequestID ||
		e.replay.AcceptedRevision != first.Revision || e.replay.AcceptedAttemptID != first.AcceptedAttemptID ||
		e.replay.Revision != revision || e.hidden.AssignmentID == row.ID || !questionUUID.MatchString(e.hidden.AssignmentID) {
		t.Fatal("неверное подтверждение повтора или UUID назначения со скрытым результатом")
	}
}

func TestPortalPlayerCommands(t *testing.T) {
	for _, tc := range []struct {
		action attemptAction
		answer string
		target string
		pos    int
		next   bool
	}{
		{readAttempt, "", "", 0, false},
		{startAttempt, "", "", 0, false},
		{nextAttempt, "", "", 0, false},
		{finalizeAssignment, "", "", 0, false},
		{submitAnswer, `{"value":0}`, "", 0, false},
		{moveQuestion, "null", `,"position":1`, 1, false},
		{moveQuestion, `{"text":"  Строка\n  "}`, `,"position":2147483647`, math.MaxInt32, false},
		{moveQuestion, "null", `,"next_section":true`, 0, true},
		{finishAttempt, "null", "", 0, false},
		{finishAttempt, `{"option_id":"` + answerID1 + `"}`, "", 0, false},
	} {
		t.Run(string(tc.action), func(t *testing.T) {
			want := assignmentCommand{assignmentID: snapshotTestID, attemptCommand: attemptCommand{
				action: tc.action, position: tc.pos, nextSection: tc.next,
			}}
			body := `{"action":"` + string(tc.action) + `"`
			if tc.action != readAttempt {
				body += portalPlayerRequest
				want.requestID, want.expectedRevision = answerID1, math.MaxInt64
			}
			if tc.answer != "" {
				body += portalPlayerItem + `,"answer":` + tc.answer
				want.attemptID, want.itemID, want.answer = answerID2, answerID3, json.RawMessage(tc.answer)
			}
			cmd, problem := parsePortalPlayerCommand(snapshotTestID, []byte(body+tc.target+"}"))
			if problem != nil || !reflect.DeepEqual(cmd, want) {
				t.Fatalf("неверно разобрана команда %s, ошибка %v", tc.action, problem)
			}
			hash, err := cmd.fingerprint()
			if err != nil || (hash == commandHash{}) != (tc.action == readAttempt) {
				t.Fatalf("неверный отпечаток %s, ошибка %v", tc.action, err)
			}
		})
	}
}

func TestPortalPlayerAnswerFormats(t *testing.T) {
	const ids = `["` + answerID2 + `","` + answerID1 + `"]`
	for _, tc := range []struct {
		name, raw, normalized string
	}{
		{"multiple_choice", `{"option_id":"` + answerID1 + `"}`, ""},
		{"multiple_response", `{"option_ids":` + ids + `}`, ""},
		{"gap_fill", `{"text":"  Аа\nБб \t "}`, ""},
		{"numerical_fill_in_blank", `{"value":-999999999.999999}`, ""},
		{"maximum", `{"value":999999999.999999}`, ""},
		{"zero", `{"value":-0.000000}`, `{"value":0}`},
		{"millionth", `{"value":1e-6}`, `{"value":0.000001}`},
		{"match_item", `{"pairs":[{"right_id":"` + answerID2 + `","left_id":"` + answerID1 + `"}]}`, ""},
		{"order", `{"ordered_ids":` + ids + `}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd, problem := parsePortalPlayerCommand(snapshotTestID, []byte(portalPlayerSubmit+tc.raw+"}"))
			if problem != nil {
				t.Fatal(problem)
			}
			answer, problem := commandAnswer(cmd.answer)
			if problem != nil {
				t.Fatal(problem)
			}
			want := tc.normalized
			if want == "" {
				want = tc.raw
			}
			checkBuilderJSON(t, answer, want)
			original, err := cmd.fingerprint()
			if err != nil {
				t.Fatal(err)
			}
			cmd.answer = builderJSON(t, answer)
			cmd.attemptID, cmd.itemID = strings.ToUpper(cmd.attemptID), strings.ToUpper(cmd.itemID)
			if normalized, err := cmd.fingerprint(); err != nil || original != normalized {
				t.Fatalf("представление ответа изменило отпечаток, ошибка %v", err)
			}
		})
	}
}

func checkPortalPlayerError(t *testing.T, id, body, field string) {
	t.Helper()
	cmd, problem := parsePortalPlayerCommand(id, []byte(body))
	if problem == nil || problem.Code != "test_validation_failed" || problem.Field != field ||
		problem.Message == "" || problem.QuestionID != "" || !reflect.DeepEqual(cmd, assignmentCommand{}) {
		t.Fatalf("ожидалась ошибка поля %q без команды, получено %v", field, problem)
	}
}

func TestPortalPlayerInvalidCommands(t *testing.T) {
	const start = `{"action":"start"` + portalPlayerRequest
	const finish = `{"action":"finish"` + portalPlayerRequest + portalPlayerItem
	const state = `{"action":"state"}`
	for _, id := range []string{"", "1", " " + snapshotTestID, snapshotTestID[:35] + "g"} {
		checkPortalPlayerError(t, id, state, "assignment_id")
	}
	for _, tc := range []struct{ body, field string }{
		{"", "body"}, {"null", "body"}, {"[]", "body"}, {"{", "body"},
		{state + state, "body"}, {state + " x", "body"}, {"{\"action\":\"\xff\"}", "body"},
		{"{}", "action"}, {`{"action":null}`, "action"}, {`{"action":1}`, "action"},
		{`{"action":"close"}`, "action"}, {`{"action":"advance_wait"}`, "action"},
		{`{"action":"START"}`, "action"}, {`{"action":"state","\u0061ction":"state"}`, "action"},
		{`{"action":"start","expected_revision":1}`, "request_id"},
		{`{"action":"next_attempt","request_id":"` + answerID1 + `"}`, "expected_revision"},
		{start + `,"request_id":"` + answerID1 + `"}`, "request_id"},
		{start + `,"expected_revision":2}`, "expected_revision"},
		{start + `,"REQUEST_ID":null}`, "REQUEST_ID"},
		{strings.Replace(start, answerID1, "1", 1) + "}", "request_id"},
		{strings.Replace(start, `"`+answerID1+`"`, "null", 1) + "}", "request_id"},
		{strings.Replace(finish, answerID2, "1", 1) + `,"answer":null}`, "attempt_id"},
		{strings.Replace(finish, answerID3, "1", 1) + `,"answer":null}`, "item_id"},
		{finish + `,"answer":null,"answer":null}`, "answer"},
		{portalPlayerSubmit + "null}", "answer"},
		{portalPlayerMove + "}", "position"},
		{portalPlayerMove + `,"next_section":true,"position":0}`, "position"},
		{portalPlayerMove + `,"next_section":true,"position":1}`, "position"},
		{portalPlayerMove + `,"next_section":false,"position":1}`, "next_section"},
		{portalPlayerMove + `,"next_section":false}`, "next_section"},
		{portalPlayerMove + `,"next_section":"true"}`, "next_section"},
		{portalPlayerMove + `,"next_section":null}`, "next_section"},
		{portalPlayerMove + `,"position":1,"position":1}`, "position"},
	} {
		checkPortalPlayerError(t, snapshotTestID, tc.body, tc.field)
	}
	for _, n := range []string{"0", "-1", "1.0", "1e0", `"1"`, "null", "true", "9223372036854775808"} {
		checkPortalPlayerError(t, snapshotTestID, strings.Replace(start, "9223372036854775807", n, 1)+"}", "expected_revision")
		checkPortalPlayerError(t, snapshotTestID, portalPlayerMove+`,"position":`+n+"}", "position")
	}
	checkPortalPlayerError(t, snapshotTestID, portalPlayerMove+`,"position":2147483648}`, "position")
}

// Лишнее поле запрещено и с нулевым значением. По одному удаляем
// обязательные поля, чтобы проверку не подменял первый отсутствующий UUID.
func TestPortalPlayerCommandFields(t *testing.T) {
	for _, action := range []attemptAction{readAttempt, startAttempt, nextAttempt, finalizeAssignment, submitAnswer, moveQuestion, finishAttempt} {
		t.Run(string(action), func(t *testing.T) {
			fields := map[string]any{"action": action}
			if action != readAttempt {
				fields["request_id"], fields["expected_revision"] = answerID1, 1
			}
			if action == submitAnswer || action == moveQuestion || action == finishAttempt {
				fields["attempt_id"], fields["item_id"] = answerID2, answerID3
				fields["answer"] = testAnswer{Text: "Ответ"}
			}
			if action == moveQuestion {
				fields["position"] = 1
			}
			if _, problem := parsePortalPlayerCommand(snapshotTestID, builderJSON(t, fields)); problem != nil {
				t.Fatal(problem)
			}
			for key, extra := range map[string]any{
				"action": "", "request_id": "", "expected_revision": 0, "attempt_id": "", "item_id": "",
				"answer": nil, "position": 0, "next_section": false, "assignment_id": snapshotTestID,
				"collaborator_id": answerID1, "test_version_id": answerID2, "author": "admin", "score": 0,
				"is_correct": false, "time_limit_seconds": nil, "server_time": nil, "preview_id": "",
			} {
				if old, required := fields[key]; required {
					delete(fields, key)
					checkPortalPlayerError(t, snapshotTestID, string(builderJSON(t, fields)), key)
					fields[key] = old
				} else {
					fields[key] = extra
					checkPortalPlayerError(t, snapshotTestID, string(builderJSON(t, fields)), key)
					delete(fields, key)
				}
			}
		})
	}
}

func TestPortalPlayerInvalidAnswers(t *testing.T) {
	for _, tc := range []struct{ raw, field string }{
		{`{}`, "answer"}, {`[]`, "answer"}, {`true`, "answer"}, {`{"other":1}`, "answer"},
		{`{"value":1,"text":"1"}`, "answer"}, {`{"value":1,"is_correct":true}`, "answer"},
		{`{"text":"a","text":"b"}`, "answer.text"}, {`{"text":null}`, "answer.text"},
		{`{"text":"\u0000"}`, "answer.text"}, {`{"text":"  \n "}`, "answer"},
		{`{"text":1}`, "answer.text"}, {`{"option_id":123}`, "answer.option_id"},
		{`{"option_id":"invalid"}`, "answer.option_id"}, {`{"option_ids":[]}`, "answer"},
		{`{"option_ids":[null]}`, "answer.option_ids[0]"},
		{`{"option_ids":["` + answerID1 + `","` + strings.ToUpper(answerID1) + `"]}`, "answer.option_ids[1]"},
		{`{"ordered_ids":null}`, "answer.ordered_ids"}, {`{"ordered_ids":[""]}`, "answer.ordered_ids[0]"},
		{`{"ordered_ids":["` + answerID1 + `","` + answerID1 + `"]}`, "answer.ordered_ids[1]"},
		{`{"pairs":[]}`, "answer"}, {`{"pairs":[null]}`, "answer.pairs[0]"},
		{`{"pairs":[{"left_id":"a"}]}`, "answer.pairs[0].right_id"},
		{`{"pairs":[{"left_id":"a","right_id":"b"}]}`, "answer.pairs[0].left_id"},
		{`{"pairs":[{"left_id":"` + answerID1 + `","right_id":"b"}]}`, "answer.pairs[0].right_id"},
		{`{"pairs":[{"left_id":"a","right_id":"b","right_id":"c"}]}`, "answer.pairs[0].right_id"},
		{`{"pairs":[{"left_id":"a","right_id":"b","text":"c"}]}`, "answer.pairs[0].text"},
	} {
		checkPortalPlayerError(t, snapshotTestID, portalPlayerSubmit+tc.raw+"}", tc.field)
	}
	for _, n := range []string{"1000000000", "-1000000000", "1e9", "1e-7", "0.0000001", "1.0000000", `"0"`, "false", "null"} {
		checkPortalPlayerError(t, snapshotTestID, portalPlayerSubmit+`{"value":`+n+"}}", "answer.value")
	}
}

func TestPortalPlayerListAndInstructionJSON(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	item := portalPlayerListItem{
		ID: snapshotTestID, TestName: "Меры длины", Version: 3, AssignedAt: now, Status: "assigned",
		assignmentProgress: assignmentProgress{
			Availability: "available", CanStart: true, AttemptsLimit: 2, AttemptsRemaining: 2, ServerTime: now,
		},
	}
	const fields = `"id":"` + snapshotTestID + `","test_name":"Меры длины","version":3,
		"assigned_at":"2026-12-31T10:00:00Z","status":"assigned","available_from":null,"due_at":null,
		"availability":"available","attempts_started":0,"attempts_limit":2,"attempts_remaining":2,
		"can_start":true,"can_continue":false,"can_start_next_attempt":false,"can_finalize":false,
		"next_attempt_at":null,"effective_due_at":null,"server_time":"2026-12-31T10:00:00Z"`
	checkBuilderJSON(t, portalPlayerList{Items: []portalPlayerListItem{item}, Total: 1},
		`{"items":[{`+fields+`}],"total":1}`)
	seconds, points := 120, testNumber("900719925474.0993")
	detail := portalPlayerDetail{portalPlayerListItem: item, Revision: 1, Instruction: &portalPlayerInstruction{
		Description: "Единицы", Instructions: "Выберите ответ", SectionsCount: 1, QuestionsCount: 3,
		TimeLimitSeconds: &seconds, DeadlinePolicy: "hard", PassingMode: "points", PassingPoints: &points,
		Attempts: testAttempts{Limit: 2, IntervalSeconds: 10, ResultPolicy: "last"},
	}}
	checkBuilderJSON(t, detail, `{`+fields+`,"revision":1,"instruction":{
		"description":"Единицы","instructions":"Выберите ответ","sections_count":1,"questions_count":3,
		"time_limit_seconds":120,"deadline_policy":"hard","completion_period_days":null,
		"passing_mode":"points","passing_points":900719925474.0993,"passing_percent":null,"require_all_sections":false,
		"attempts":{"limit":2,"allow_after_pass":false,"interval_seconds":10,"result_policy":"last","reselect_questions":false}}}`)
}

func TestPortalPlayerConfirmationJSON(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	test, section, question := now.Add(time.Hour), now.Add(time.Minute), now.Add(time.Second)
	cmd := assignmentCommand{assignmentID: snapshotTestID, requestID: answerID1, attemptCommand: attemptCommand{action: startAttempt}}
	r := assignmentReceipt{
		revision: 11, status: "in_progress", serverTime: now, attemptID: answerID3,
		assignment: &playerAssignment{AttemptNumber: 2, AttemptLimit: 2},
		state: &playerState{Name: "Тест", Question: playerQuestion{ItemID: answerID1, Type: questionGapFill, Content: "Вопрос"},
			Answer: &testAnswer{Text: "Ответ"}},
		testDeadline: &test, sectionDeadline: &section, questionDeadline: &question,
		acceptedRevision: 2, acceptedAttemptID: answerID2, replayed: true,
	}
	active := `"assignment_id":"` + snapshotTestID + `","revision":11,"status":"in_progress","server_time":"2026-12-31T10:00:00Z",
		"attempt_id":"` + answerID3 + `","test_deadline":"2026-12-31T11:00:00Z","section_deadline":"2026-12-31T10:01:00Z",
		"question_deadline":"2026-12-31T10:00:01Z","assignment":{"attempt_number":2,"attempt_limit":2,
		"attempts_remaining":0,"can_start_next":false,"is_final":false},"state":` + string(builderJSON(t, r.state))
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+active+`,"request_id":"`+answerID1+`",
		"accepted_revision":2,"accepted_attempt_id":"`+answerID2+`","replayed":true}`)
	r.acceptedRevision, r.acceptedAttemptID, r.replayed = 11, answerID3, false
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+active+`,"request_id":"`+answerID1+`",
		"accepted_revision":11,"accepted_attempt_id":"`+answerID3+`","replayed":false}`)
	cmd.action, cmd.requestID = readAttempt, ""
	r.acceptedRevision, r.acceptedAttemptID = 0, ""
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+active+`}`)
	for _, r.status = range []string{"cancelled", "expired", "assigned"} {
		checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{"assignment_id":"`+snapshotTestID+`",
			"revision":11,"status":"`+r.status+`","server_time":"2026-12-31T10:00:00Z"}`)
	}
}

func TestPortalPlayerSummaryJSON(t *testing.T) {
	cmd := assignmentCommand{assignmentID: snapshotTestID, attemptCommand: attemptCommand{action: readAttempt}}
	data := snapshotTestData{testData: defaultTestData()}
	data.CompletionMessage = "Готово"
	passed := true
	last := resultSummaryForPlayer(&data, testScore{maxScore: 25000, passed: new(bool), grade: "Ниже порога"})
	credit := resultSummaryForPlayer(&data, testScore{
		score: 9007199254740993, maxScore: 9999999999999999, percent: 9007, passed: &passed, grade: "Зачёт",
	})
	// Даже при включённом разборе обе сводки содержат только общие показатели.
	last.Sections = []playerSectionResult{{Name: "Скрытый раздел", Review: []playerReview{{
		playerSolution: &playerSolution{IsCorrect: &passed, CorrectAnswers: []testAnswer{{Text: "Эталон"}},
			CorrectConditions: []playerCondition{{Operator: "equal"}}, Explanation: "Объяснение"},
		Feedback: "Верно",
	}}}}
	r := assignmentReceipt{
		serverTime: time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC), status: "completed", revision: 7,
		assignment: &playerAssignment{AttemptNumber: 2, AttemptLimit: 2, IsFinal: true},
		result:     &last, creditedResult: &playerCreditedResult{AttemptNumber: 1, playerTotals: credit.playerTotals, Sections: last.Sections},
	}
	const base = `"assignment_id":"` + snapshotTestID + `","revision":7,"server_time":"2026-12-31T10:00:00Z"`
	const final = base + `,"status":"completed","assignment":{"attempt_number":2,"attempt_limit":2,
		"attempts_remaining":0,"can_start_next":false,"is_final":true}`
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+final+`,
		"result":{"completion_message":"Готово","score":0.0000,"max_score":2.5000,"score_percent":0.00,
			"is_passed":false,"grade":"Ниже порога"},
		"credited_result":{"attempt_number":1,"score":900719925474.0993,"max_score":999999999999.9999,
			"score_percent":90.07,"is_passed":true,"grade":"Зачёт"}}`)

	data.Results = testResults{ShowResult: true, ShowPercent: true}
	diagnostic := resultSummaryForPlayer(&data, testScore{score: 1, maxScore: 3, percent: 3333, grade: "Скрыто"})
	r.result, r.creditedResult = &diagnostic, nil
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+final+`,
		"result":{"completion_message":"Готово","score_percent":33.33}}`)

	data.Results = testResults{}
	hidden := resultSummaryForPlayer(&data, testScore{score: 1, maxScore: 1, passed: &passed, grade: "Скрыто"})
	r.status, r.result = "in_progress", &hidden
	r.assignment = &playerAssignment{AttemptNumber: 1, AttemptLimit: 2, AttemptsRemaining: 1, CanStartNext: true}
	checkBuilderJSON(t, portalPlayerResponse(cmd, &r), `{`+base+`,"status":"in_progress",
		"assignment":{"attempt_number":1,"attempt_limit":2,"attempts_remaining":1,"can_start_next":true,"is_final":false},
		"result":{"completion_message":"Готово"}}`)
}
