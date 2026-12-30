package main

import (
	"testing"
	"time"
)

func TestAttemptTimerPriority(t *testing.T) {
	for _, tc := range []struct {
		name, policy            string
		limit, period, question int
		changes                 int64
		end                     int
		reason                  attemptFinishReason
	}{
		{"TestAndSection", "soft", 30, 10, 30, 1, 30, attemptTimeout},
		{"HardDeadline", "hard", 90, 30, 30, 1, 30, attemptDeadline},
		{"QuestionBeforeTest", "hard", 20, 30, 19, 2, 20, attemptTimeout},
		{"SectionAndQuestion", "soft", 90, 10, 30, 1, 30, attemptTimeout},
		{"QuestionBeforeSection", "hard", 90, 60, 29, 2, 30, attemptTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAttemptFixture(t, 2)
			f.snapshot.Test.Data.DeadlinePolicy = tc.policy
			f.snapshot.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &tc.question
			due := f.now.Add(time.Duration(tc.period) * time.Second)
			a := newTestAttempt(resultVariant(t, f.snapshot), f.now, &tc.limit, &due)
			state, _ := a.issueState(f.now)
			cmd := attemptCommand{action: submitAnswer, itemID: state.Question.ItemID, answer: []byte(wrongChoice)}
			if problem := a.submit(cmd, f.now); problem != nil {
				t.Fatal(problem)
			}
			end := f.now.Add(time.Duration(tc.end) * time.Second)
			if n := a.advance(end); n != tc.changes || a.advance(end) != 0 {
				t.Fatalf("ожидалось %d однократных событий, получено %d", tc.changes, n)
			}
			first := a.sections[0]
			grade := a.answers[cmd.itemID]
			if first.reason != tc.reason || !first.finishedAt.Equal(end) || first.questions[0].expired != (tc.question < tc.end) ||
				grade.answerLocked != first.questions[0].expired || grade.answer.OptionID != answerID2 || grade.attemptsUsed != 1 {
				t.Fatal("ошибка приоритета таймеров или потерян принятый ответ")
			}
			if tc.limit <= tc.end || tc.policy == "hard" && tc.period <= tc.end {
				if a.result == nil || !a.sections[1].startedAt.IsZero() || a.result.score != 0 {
					t.Fatal("общий таймер должен завершить попытку без открытия второго раздела")
				}
			} else if a.result != nil || a.section != 1 || !a.currentSection().startedAt.Equal(end) || len(a.currentSection().questions) != 0 {
				t.Fatal("фоновая смена раздела должна сохранить срок и отложить выдачу вопроса")
			}
		})
	}
}

func TestAttemptDelayedIssue(t *testing.T) {
	f := newAttemptFixture(t, 2)
	f.snapshot.Test.Data.Navigation.AllowSkip = false
	seconds := 5
	f.snapshot.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	a := newTestAttempt(resultVariant(t, f.snapshot), f.now, nil, nil)
	a.issueState(f.now)
	now := f.now.Add(time.Minute)
	if a.advance(now) != 1 || a.section != 1 || len(a.currentSection().questions) != 0 {
		t.Fatal("переход к разделу запустил таймер вопроса")
	}
	id := a.variant.sections[1].items[0].source.ID
	cmd := attemptCommand{action: submitAnswer, itemID: id, answer: []byte(`{"value":-50}`)}
	if problem := a.submit(cmd, now); problem == nil || problem.Field != "item_id" {
		t.Fatal("принят ответ на невыданный вопрос")
	}
	first, deadline := a.issueState(now)
	end := now.Add(5 * time.Second)
	if first.Question.ItemID != id || !deadline.Equal(end) || a.advance(end.Add(-time.Microsecond)) != 0 {
		t.Fatal("срок вопроса отсчитан от начала раздела")
	}
	if a.advance(end) != 1 || a.advance(end) != 0 {
		t.Fatal("таймер вопроса должен сработать один раз")
	}
	expired, same := a.issueState(end)
	if !same.Equal(end) || !*expired.TimeExpired || !*expired.AnswerLocked || expired.AnsweredCount != 0 {
		t.Fatal("повторная выдача открыла истёкший вопрос или засчитала пропуск")
	}
	if problem := a.submit(cmd, end); problem == nil || problem.Field != "answer" || a.answers[id].attemptsUsed != 0 {
		t.Fatal("расход попытки после истечения времени")
	}
	move := attemptCommand{action: moveQuestion, itemID: id, position: 2, answer: []byte("null")}
	if problem := a.submit(move, end); problem != nil || a.position != 1 {
		t.Fatalf("истёкший вопрос не разрешил переход: %v", problem)
	}
}

func TestAttemptTimeWindow(t *testing.T) {
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	due, problem := completionPeriodEnd(start, 1)
	if problem != nil || due.Location() != time.UTC || !due.Equal(start.Add(24*time.Hour)) {
		t.Fatalf("срок должен быть вычислен в UTC: %v, %v", due, problem)
	}
	limit := 60
	for _, tc := range []struct {
		policy  string
		seconds *int
		want    time.Time
	}{
		{"hard", nil, due},
		{"soft", nil, time.Time{}},
		{"soft", &limit, due},
		{"require_full_time", nil, time.Time{}},
		{"require_full_time", &limit, due.Add(-time.Minute + time.Nanosecond)},
	} {
		before, problem := attemptStartBefore(due, tc.policy, tc.seconds)
		if (problem != nil) != tc.want.IsZero() || !before.Equal(tc.want) {
			t.Fatalf("граница %s, получено %v, %v", tc.policy, before, problem)
		}
	}
}

func TestAttemptDeadlineExtension(t *testing.T) {
	for _, policy := range []string{"hard", "soft", "require_full_time"} {
		t.Run(policy, func(t *testing.T) {
			f := newAttemptFixture(t, 2)
			f.snapshot.Test.Data.DeadlinePolicy = policy
			limit, section, question := 50, 30, 7
			f.snapshot.Sections[1].TimeLimitSeconds = &section
			f.snapshot.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &question
			start := attemptStartTime
			due := start.Add(34 * time.Second)
			if policy == "require_full_time" {
				due = start.Add(50 * time.Second)
			}
			a := newTestAttempt(resultVariant(t, f.snapshot), start, &limit, &due)
			a.issueQuestion(start)
			now := start.Add(31 * time.Second)
			if a.advance(now) != 1 || a.section != 1 {
				t.Fatal("ожидалось открытие второго раздела")
			}
			a.issueQuestion(now)
			// Продлеваем во втором разделе. При равенстве таймеров
			// приоритет у hard, после следующего продления — у лимита.
			for _, seconds := range []int{45, 50, 65} {
				extended := start.Add(time.Duration(seconds) * time.Second)
				if !extended.After(due) {
					continue
				}
				a.setDeadline(&limit, &extended)
				a = roundTripAttempt(t, a, now, &limit, &extended)
				end, reason := start.Add(50*time.Second), attemptTimeout
				if policy == "hard" && seconds <= limit {
					end, reason = extended, attemptDeadline
				}
				next, err := a.nextTimeout()
				if err != nil || a.deadlineReason != reason || !sameAttemptTime(a.testDeadline, &end) ||
					!sameAttemptTime(a.currentSection().deadline, attemptTimestamp(start.Add(time.Minute))) ||
					!sameAttemptTime(next, attemptTimestamp(now.Add(7*time.Second))) {
					t.Fatalf("после продления до %v изменились таймеры или приоритет: %v", extended, err)
				}
			}
		})
	}
}
