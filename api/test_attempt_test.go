package main

import (
	"reflect"
	"testing"
	"time"
)

func TestAttemptNavigation(t *testing.T) {
	for _, tc := range []struct {
		name, mode           string
		allowBack, allowSkip bool
		from, to             int
		answer, field        string
	}{
		{"Free", "free", false, true, 1, 3, rightChoice, ""},
		{"Sequential", "sequential", true, true, 1, 3, rightChoice, "position"},
		{"PreviousMissing", "free", true, false, 1, 3, rightChoice, "position"},
		{"CurrentMissing", "free", true, false, 1, 2, "null", "answer"},
		{"Back", "sequential", true, true, 2, 1, "null", ""},
		{"NoBack", "free", false, true, 2, 1, "null", "position"},
		{"Same", "free", true, true, 1, 1, rightChoice, "position"},
		{"Outside", "free", true, true, 1, 4, rightChoice, "position"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := playerVariant(t)
			v.sections[0].navigation = testNavigation{Mode: tc.mode, AllowBack: tc.allowBack, AllowSkip: tc.allowSkip}
			now := time.Unix(0, 0).UTC()
			a := newTestAttempt(v, now, nil, nil)
			a.position = tc.from - 1
			state, _ := a.issueState(now)
			cmd := attemptCommand{action: moveQuestion, itemID: state.Question.ItemID, position: tc.to, answer: []byte(tc.answer)}
			problem := a.submit(cmd, now)
			if tc.field != "" {
				if problem == nil || problem.Field != tc.field || a.position != tc.from-1 || len(a.answers) != 0 {
					t.Fatalf("отклонённый переход изменил попытку или вернул неверную ошибку: %v", problem)
				}
				return
			}
			if problem != nil || a.position != tc.to-1 || a.section != 0 || a.result != nil {
				t.Fatalf("не удалось перейти к вопросу %d: %v", tc.to, problem)
			}
			if (a.answers[cmd.itemID].answer != nil) != (tc.answer != "null") {
				t.Fatal("ответ не соответствует принятой команде")
			}
		})
	}
}

func TestAttemptAnswerChanges(t *testing.T) {
	f := newAttemptFixture(t, 1)
	v := resultVariant(t, f.snapshot)
	start := f.now
	a := newTestAttempt(v, start, nil, nil)
	first := v.sections[0].items[0].source.ID
	for i, step := range []struct {
		action   attemptAction
		answer   string
		position int
		field    string
		want     string
	}{
		{"unknown", rightChoice, 0, "action", ""},
		{submitAnswer, rightChoice, 0, "action", ""},
		{finishAttempt, rightChoice, 0, "action", ""},
		{moveQuestion, wrongChoice, 2, "", answerID2},
		{moveQuestion, "null", 1, "", answerID2},
		{moveQuestion, rightChoice, 2, "", answerID1},
		{moveQuestion, "null", 1, "", answerID1},
		{moveQuestion, "null", 2, "", ""},
	} {
		now := start.Add(time.Duration(i) * time.Second)
		state, _ := a.issueState(now)
		cmd := attemptCommand{action: step.action, itemID: state.Question.ItemID, position: step.position, answer: []byte(step.answer)}
		problem := a.submit(cmd, now)
		if step.field == "" && problem != nil || step.field != "" && (problem == nil || problem.Field != step.field) {
			t.Fatalf("команда %d, ожидалось поле %q, получено %v", i, step.field, problem)
		}
		q := a.currentSection().questions[0]
		grade := a.answers[first]
		if !q.startedAt.Equal(start) || q.answeredAt.IsZero() != (step.want == "") || grade.attemptsUsed != 0 {
			t.Fatalf("команда %d изменила время открытия, счётчик или дату ответа", i)
		}
		if step.want == "" {
			if grade.answer != nil || grade.correct != nil || grade.score != 0 {
				t.Fatal("у пропуска остался ответ или оценка")
			}
		} else if grade.answer == nil || grade.answer.OptionID != step.want || *grade.correct != (step.want == answerID1) {
			t.Fatal("не сохранилась последняя принятая правка")
		}
	}
}

func TestAttemptFullResultBeforePreviewRelease(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout bool
		reason  attemptFinishReason
	}{
		{"Finish", false, attemptSubmitted},
		{"Timeout", true, attemptTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAttemptFixture(t, 2)
			f.snapshot.Test.Data.Results.ShowResult = false
			out := f.ok(t, previewStart)
			p := f.sessions.entries[out.PreviewID]
			a := p.active
			start, first := f.now, out.State.Question.ItemID
			f.now = start.Add(time.Second)
			out = f.expectAnswer(t, previewSubmit(out, "attempt", rightChoice), rightChoice)
			f.now = start.Add(2 * time.Second)
			out = f.ok(t, previewSubmit(out, "next", "null"))
			finished := start.Add(3 * time.Second)
			if tc.timeout {
				finished = *out.TestDeadline
				f.now = finished.Add(time.Second)
				out = f.ok(t, previewState(out.PreviewID))
			} else {
				f.now = finished
				out = f.ok(t, previewSubmit(out, "finish", "null"))
			}
			if p.active != nil || out.State != nil || out.Result == nil || out.Result.Score != "" || out.Result.Sections != nil {
				t.Fatal("предпросмотр удерживает попытку или раскрывает скрытый результат")
			}
			want := calculateTestResult(a.variant, a.answers)
			if !reflect.DeepEqual(a.result, &want) || a.result.score != 999_999_999_999 || len(a.result.sections) != 2 ||
				a.result.sections[0].score != a.result.score || a.result.sections[1].score != 0 {
				t.Fatal("потеряны внутренние баллы или результаты разделов")
			}
			q := a.sections[0].questions[0]
			if !q.startedAt.Equal(start) || !q.answeredAt.Equal(start.Add(time.Second)) || a.answers[first].attemptsUsed != 1 ||
				!a.answers[first].answerLocked || a.sections[0].reason != attemptSubmitted ||
				!a.sections[0].finishedAt.Equal(a.sections[1].startedAt) || !a.sections[1].finishedAt.Equal(finished) ||
				a.sections[1].reason != tc.reason {
				t.Fatal("потеряны сроки разделов, причина завершения или состояние вопроса")
			}
			if problem := a.submit(attemptCommand{action: finishAttempt}, f.now); problem == nil || a.advance(f.now) != 0 {
				t.Fatal("завершённая попытка приняла ещё одну команду или тайм-аут")
			}
		})
	}
}

func TestAttemptSeriesNextStart(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	before := now.Add(10 * time.Second)
	pass, fail := true, false
	for _, tc := range []struct {
		name              string
		started, interval int
		passed            *bool
		allow             bool
		phase             assignmentPhase
	}{
		{"Exhausted", 2, 0, &fail, false, assignmentFinal},
		{"Passed", 1, 0, &pass, false, assignmentFinal},
		{"Improve", 1, 0, &pass, true, assignmentReady},
		{"Diagnostic", 1, 5, nil, false, assignmentWaiting},
		{"Available", 1, 9, &fail, false, assignmentWaiting},
		{"TooLate", 1, 10, &fail, false, assignmentFinal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := attemptSeries{started: tc.started, startBefore: before, settings: testAttempts{
				Limit: 2, AllowAfterPass: tc.allow, IntervalSeconds: tc.interval, ResultPolicy: "best",
			}}
			s.recordResult(testResult{testScore: testScore{passed: tc.passed}}, now)
			if s.phase(false, now) != tc.phase || s.final != (tc.phase == assignmentFinal) ||
				s.nextAt.IsZero() != (tc.phase != assignmentWaiting) || s.credited != s.latest || s.latest.number != tc.started {
				t.Fatalf("неверное состояние повторного запуска: %+v", s)
			}
			if tc.phase == assignmentWaiting {
				next := now.Add(time.Duration(tc.interval) * time.Second)
				if !s.nextAt.Equal(next) || s.phase(false, next) != assignmentReady || s.phase(false, before) != assignmentFinal {
					t.Fatal("неверные границы интервала")
				}
			}
		})
	}
}
