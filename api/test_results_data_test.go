package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const resultREADMEKey = "19000000-0000-4000-8000-000000000001"

type resultExamples struct {
	list                        testPage[resultListItem]
	card                        resultCard
	attempts                    testPage[resultAttempt]
	sections                    resultAttemptDetail
	protocol                    testPage[resultQuestion]
	events                      testPage[resultEvent]
	portal, hidden, invalidated portalResult
	portalAttempts              testPage[portalResultAttempt]
	review                      json.RawMessage
	invalidate                  json.RawMessage
	confirmation                assignmentConfirmation
	conflict                    assignmentError
}

func readResultExamples(t *testing.T) resultExamples {
	t.Helper()
	var e resultExamples
	blocks := readmeTestExamples(t, "test-result")
	targets := map[string]any{
		"list": &e.list, "card": &e.card, "attempts": &e.attempts, "sections": &e.sections,
		"protocol": &e.protocol, "events": &e.events, "portal": &e.portal, "portal-attempts": &e.portalAttempts,
		"review": &e.review, "hidden": &e.hidden, "invalidated": &e.invalidated,
		"invalidate": &e.invalidate, "confirmation": &e.confirmation, "conflict": &e.conflict,
	}
	if len(blocks) != len(targets) {
		t.Fatalf("в README ожидается %d примеров test-result, получено %d", len(targets), len(blocks))
	}
	for name, out := range targets {
		if err := json.Unmarshal(blocks[name], out); err != nil {
			t.Fatalf("test-result %s: %v", name, err)
		}
		// Обратная сериализация выявляет лишние и пропущенные поля без округления чисел.
		checkBuilderJSON(t, out, string(blocks[name]))
	}
	if len(e.list.Items) != 1 || len(e.attempts.Items) != 2 || len(e.sections.Sections) != 1 ||
		len(e.protocol.Items) != 1 || len(e.events.Items) != 1 || e.portal.Summary == nil {
		t.Fatal("в примерах ожидаются один результат, две попытки, раздел, вопрос и событие")
	}
	return e
}

func TestResultREADME(t *testing.T) {
	e := readResultExamples(t)
	player := readPortalPlayerExamples(t)
	final := player.sequence[len(player.sequence)-1].Response
	var pub testPublication
	blocks := readmeTestExamples(t, "test-publication", "extended-published")
	if err := json.Unmarshal(blocks["extended-published"], &pub); err != nil {
		t.Fatal(err)
	}
	card := e.card
	if card.ID != final.AssignmentID || card.Revision != final.Revision ||
		card.TestID != pub.TestID || card.TestVersionID != pub.ID || card.Version != pub.Version ||
		card.CreditedAttemptID != player.sequence[0].Response.AttemptID ||
		e.attempts.Items[1].ID != player.sequence[3].Response.AttemptID ||
		!card.FinishedAt.Equal(final.ServerTime) || card.ServerTime.Before(e.list.Items[0].ServerTime) ||
		e.list.Items[0].ServerTime.Before(card.FinishedAt) {
		t.Fatal("результат не соответствует публикации или прохождению из README")
	}
	row := e.list.Items[0]
	row.ServerTime = card.ServerTime
	checkBuilderJSON(t, row, string(builderJSON(t, card.resultListItem)))
	checkBuilderJSON(t, e.sections.resultAttempt, string(builderJSON(t, e.attempts.Items[0])))
	q := e.protocol.Items[0]
	checkLastEvent(t, e.events.Items[0], q)
	// В разборе Portal лимит отправок из протокола Admin не показывается.
	q.MaxAttempts = 0
	checkBuilderJSON(t, testPage[portalResultReview]{Total: 1, Items: []portalResultReview{{
		SectionID: e.sections.Sections[0].SectionID, QuestionNumber: 1,
		playerReview: playerReview{playerQuestion: q.playerQuestion, playerSolution: &q.playerSolution, Feedback: q.Feedback},
	}}}, string(e.review))
	checkBuilderJSON(t, e.hidden, string(builderJSON(t, player.hidden.Result)))
	checkBuilderJSON(t, e.invalidated, string(builderJSON(t, portalResult{CompletionMessage: invalidatedResultMessage})))

	var in resultInvalidateInput
	req := publishRequest(testResultsPath+"/"+card.ID+"/invalidate", string(e.invalidate), resultREADMEKey)
	w, key := assignmentInputHTTP(req, &in)
	if w.Code != 204 || key != resultREADMEKey || in.Revision != card.Revision ||
		e.confirmation.AssignmentID != card.ID || e.confirmation.Revision != in.Revision+1 ||
		!questionUUID.MatchString(e.confirmation.OperationID) {
		t.Fatal("неверный запрос или подтверждение аннулирования из README")
	}
	checkBuilderJSON(t, in, string(e.invalidate))
	checkBuilderJSON(t, errAssignmentChanged, string(builderJSON(t, e.conflict)))
}

func TestResultAdminJSON(t *testing.T) {
	const totals = `"score":99999999999999.9998,"max_score":99999999999999.9999,"score_percent":100.00,
		"is_passed":null,"grade":null,"finish_reason":"timeout","duration_seconds":12.000001`
	const row = `"id":"` + answerID1 + `","collaborator_id":"` + answerID2 + `","collaborator_fullname":"Петров",
		"test_id":"` + answerID3 + `","test_name":"Диагностика","test_version_id":"` + answerID1 + `","version":3,
		"finished_at":"2026-12-31T14:00:00Z","credited_attempt_id":"` + answerID2 + `","credited_attempt_number":1,
		"valid_until":null,"validity":"invalidated","server_time":"2026-12-31T14:02:00Z",` + totals
	const attempt = `"id":"` + answerID2 + `","assignment_id":"` + answerID1 + `","attempt_number":1,"is_credited":true,
		"started_at":"2026-12-31T12:00:00Z","finished_at":"2026-12-31T12:00:12.000001Z",
		"effective_due_at":null,"issued_count":0,"legacy":true,` + totals
	for _, tc := range []struct {
		name string
		out  any
		body string
	}{
		{"List", &testPage[resultListItem]{}, `{"items":[{` + row + `}],"total":1}`},
		{"Card", &resultCard{}, `{` + row + `,"revision":9007199254740993,"test_code":null,
			"position_id":null,"position_name":null,"org_id":null,"org_name":null,
			"subdivision_id":null,"subdivision_name":null,"source_type":"self",
			"assigned_at":"2026-12-31T11:30:00Z","started_at":"2026-12-31T12:00:00Z",
			"result_policy":"best","attempts_started":2,"credited_started_at":"2026-12-31T12:00:00Z",
			"credited_finished_at":"2026-12-31T12:00:12.000001Z","invalidated_at":"2026-12-31T14:01:00Z",
			"invalidated_by":"` + answerID3 + `","invalidated_by_login":"admin","invalidation_reason":"Ошибка"}`},
		{"Attempts", &testPage[resultAttempt]{}, `{"items":[{` + attempt + `}],"total":1}`},
		{"Legacy", &resultAttemptDetail{}, `{` + attempt + `,"require_all_sections":false,"sections":[]}`},
		{"UnopenedSection", &resultSection{}, `{"section_id":"` + answerID3 + `","section_number":2,"name":"Введение",
			"started_at":null,"finished_at":null,"duration_seconds":null,"finish_reason":null,
			"issued_count":3,"answered_count":0,"score":0.0000,"max_score":10.0000,"score_percent":0.00,
			"is_passed":false,"passing_percent":null,"passing_points":0.0001}`},
		{"Question", &resultQuestion{}, `{"attempt_id":"` + answerID2 + `","section_id":"` + answerID3 + `",
			"position":5,"section_position":2,"question_id":"` + answerID1 + `","question_revision":3,
			"item_id":"` + answerID2 + `","type":"numerical_fill_in_blank","content":"Число","max_attempts":3,
			"started_at":"2026-12-31T12:00:00Z","question_deadline":"2026-12-31T12:00:10Z",
			"answered_at":"2026-12-31T12:00:01Z","attempts_used":2,"cleared":false,"time_expired":true,
			"answer":{"value":0},"is_correct":false,"score":0.0000,"max_score":99999999.9999,
			"correct_conditions":[{"operator":"range","value":-999999999.999999,"upper_bound":-0.000001}],
			"feedback":"Ошибка","explanation":"Нужно отрицательное число"}`},
		{"Events", &testPage[resultEvent]{}, `{"items":[
			{"sequence_number":1,"event_type":"legacy","attempt_number":null,"answered_at":null,
				"answer":{"value":-0.000001},"is_correct":null,"score":null},
			{"sequence_number":2,"event_type":"submitted","attempt_number":null,"answered_at":"2026-12-31T12:00:02Z",
				"answer":{"value":0},"is_correct":false,"score":0.0000},
			{"sequence_number":3,"event_type":"cleared","attempt_number":null,"answered_at":"2026-12-31T12:00:03Z",
				"answer":null,"is_correct":null,"score":0.0000}],"total":3}`},
		{"Submission", &resultEvent{}, `{"sequence_number":9007199254740993,"event_type":"submitted","attempt_number":2,
			"answered_at":"2026-12-31T12:00:02Z","answer":{"text":"Да"},"is_correct":true,"score":0.0001}`},
		{"Confirmation", &assignmentConfirmation{}, `{"operation_id":"` + answerID3 + `","assignment_id":"` + answerID1 + `","revision":9007199254740994}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(tc.body), tc.out); err != nil {
				t.Fatal(err)
			}
			checkBuilderJSON(t, tc.out, tc.body)
		})
	}
}

func TestResultRoundedScore(t *testing.T) {
	threshold := testNumber("75")
	score := calculateTestScore(74999, 100000, &threshold, nil, testGradingScale{})
	totals := resultTotals{
		Score: pointsForPlayer(score.score), MaxScore: pointsForPlayer(score.maxScore),
		ScorePercent: scorePercentNumber(score.percent), IsPassed: score.passed,
		DurationSeconds: "0", FinishReason: attemptSubmitted,
	}
	checkBuilderJSON(t, totals, `{"score":7.4999,"max_score":10.0000,"score_percent":75.00,
		"is_passed":false,"grade":null,"duration_seconds":0,"finish_reason":"submitted"}`)
}

func TestResultPortalJSON(t *testing.T) {
	at := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	failed := false
	for _, tc := range []struct {
		name string
		out  any
		want string
	}{
		{"Hidden", portalResult{CompletionMessage: "Готово"}, `{"completion_message":"Готово"}`},
		{"Invalidated", portalResult{CompletionMessage: "Результат аннулирован"}, `{"completion_message":"Результат аннулирован"}`},
		{"Summary", portalResult{CompletionMessage: "Готово", Summary: &portalResultSummary{
			TestName: "Тест", Version: 3, FinishedAt: at, CreditedAttemptNumber: 1,
			Validity: "current", CanReview: true, Sections: []portalResultSection{{SectionID: answerID1}},
			playerTotals: playerTotals{playerScore: playerScore{IsPassed: &failed, ScorePercent: "0.00"}},
		}}, `{"completion_message":"Готово","summary":{"test_name":"Тест","version":3,
			"finished_at":"2026-12-31T12:00:00Z","credited_attempt_number":1,"valid_until":null,"validity":"current",
			"legacy":false,"can_review":true,"sections":[{"section_id":"` + answerID1 + `"}],"is_passed":false,"score_percent":0.00}}`},
		{"Attempt", portalResultAttempt{
			AttemptNumber: 2, StartedAt: at, FinishedAt: at.Add(time.Minute),
			playerTotals: playerTotals{playerScore: playerScore{Score: "0.0000", MaxScore: "99999999999999.9999"}},
		}, `{"attempt_number":2,"is_credited":false,"started_at":"2026-12-31T12:00:00Z","finished_at":"2026-12-31T12:01:00Z",
			"score":0.0000,"max_score":99999999999999.9999}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkBuilderJSON(t, tc.out, tc.want)
		})
	}
}

func TestResultPortalReviewJSON(t *testing.T) {
	v := playerVariant(t)
	item := &v.sections[1].items[0]
	grade := checkTestGrade(t, item, `{"value":0}`, true)
	item.source.Question.Data.Feedback.Explanation = ptr("Пояснение")
	common := `"section_id":"` + answerID1 + `","item_id":"` + item.source.ID + `",
		"type":"numerical_fill_in_blank","content":"  Формулировка\nвопроса  "`
	const solution = `,"answer":{"value":0},"is_correct":true,"correct_answers":[{"value":-999999999.999999},{"value":0}]`
	for _, tc := range []struct {
		answers, feedback bool
		number            int
		want              string
	}{
		{false, true, 0, `,"feedback":"Верно!"`},
		{true, false, 0, solution},
		{true, true, 4, solution + `,"question_number":4,"feedback":"Верно!","explanation":"Пояснение"`},
	} {
		settings := testResults{ShowResult: true, ShowCorrectAnswers: tc.answers, ShowFeedback: tc.feedback}
		review := portalResultReview{
			SectionID: answerID1, QuestionNumber: tc.number, playerReview: reviewForPlayer(item, *grade, settings),
		}
		checkBuilderJSON(t, review, "{"+common+tc.want+"}")
		checkPlayerSecrets(t, builderJSON(t, review), tc.answers, tc.feedback)
	}
}

func TestResultErrorsHTTP(t *testing.T) {
	for _, tc := range []struct {
		err         error
		status      int
		code, field string
	}{
		{invalidAssignmentField("reason", "Укажите причину"), 400, "test_assignment_validation_failed", "reason"},
		{invalidAssignmentPeriod("finished_to", "Неверная дата"), 400, "test_assignment_invalid_period", "finished_to"},
		{errPortalSession, 401, "Unauthorized", ""},
		{pgx.ErrNoRows, 404, "test_result_not_found", "id"},
		{errAssignmentMissing, 404, "test_result_not_found", "id"},
		{errAssignmentNotFound, 404, "test_result_not_found", "id"},
		{errResultMissing, 404, "test_result_not_found", "id"},
		{errAssignmentChanged, 409, "test_assignment_revision_conflict", "revision"},
		{errAssignmentRevision, 409, "test_assignment_revision_conflict", "revision"},
		{errAssignmentKeyConflict, 409, "test_assignment_request_conflict", "Idempotency-Key"},
		{errResultInvalidation, 409, "test_result_invalidation_unavailable", "id"},
		{errResultAlreadyInvalidated, 409, "test_result_already_invalidated", "id"},
		{errResultData, 500, "test_result_invalid_data", "result"},
		{errAttemptData, 500, "test_result_invalid_data", "result"},
		{invalidTestField("answers", "Секретный ответ").forQuestion(answerID1), 500, "test_result_invalid_data", "result"},
		{errors.New("Секретная причина аннулирования"), 500, "test_result_invalid_data", "result"},
	} {
		w := httptest.NewRecorder()
		writeResultError(w, fmt.Errorf("Секрет: %w", tc.err))
		p := questionResult[assignmentError](t, w, tc.status)
		if p.Code != tc.code || p.Field != tc.field || tc.status != 401 && p.Message == "" ||
			p.ID != "" || strings.Contains(w.Body.String(), "Секрет") || strings.Contains(w.Body.String(), answerID1) ||
			w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%v: небезопасный или неверный ответ %s", tc.err, w.Body)
		}
		if tc.status == 404 && p != *errResultMissing {
			t.Errorf("различаются ответы о недоступном результате: %s", w.Body)
		}
	}
}
