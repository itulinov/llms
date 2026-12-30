package main

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Один вопрос, одна отправка ответа и несколько прохождений теста.
func newAssignmentFixture(t *testing.T) *previewFixture {
	t.Helper()
	f := newPreviewFixture(t)
	f.snapshot = singleQuestionAssignment(t)
	return f
}

func singleQuestionAssignment(t *testing.T) *testSnapshot {
	t.Helper()
	s := variantSnapshotV3(t, false)
	s.Sections = s.Sections[:1]
	section := &s.Sections[0]
	section.SelectionMode, section.SelectionCount = "all", nil
	section.Items = section.Items[:1]
	item := &section.Items[0]
	item.MaxAnswerAttempts, item.EffectiveMaxAnswerAttempts = nil, 1
	return s
}

func TestPreviewAssignmentConcurrent(t *testing.T) {
	f := newAssignmentFixture(t)
	out := f.ok(t, previewStart)
	id := out.PreviewID
	owner := f.sessions.entries[id].owner
	version := out.StateVersion
	for _, action := range []string{"finish", "next_attempt", "finish", "next_attempt", "finish"} {
		in := previewRequest{action: action, id: id, version: version}
		if action == "finish" {
			in.itemID, in.answer = out.State.Question.ItemID, []byte(wrongChoice)
		}
		// При потере ответа восстанавливаем состояние чтением. Повтор
		// той же операции не должен расходовать следующую попытку.
		results := concurrentPreviewCalls(12, func() error {
			_, err := f.sessions.apply(owner, in)
			return err
		})
		success := 0
		for _, err := range results {
			if err == nil {
				success++
			} else if err != errPreviewConflict {
				t.Fatalf("%s: неожиданный отказ: %v", action, err)
			}
		}
		out = f.ok(t, previewState(id))
		version++
		if success != 1 || out.StateVersion != version || (out.State != nil) != (action == "next_attempt") {
			t.Fatalf("%s: принято %d запросов, состояние %d вместо %d", action, success, out.StateVersion, version)
		}
		if _, err := f.sessions.apply(owner, in); err != errPreviewConflict {
			t.Fatalf("повтор %s: %v", action, err)
		}
	}
	if _, err := f.sessions.apply(owner, previewRequest{action: "next_attempt", id: id, version: version}); err == nil {
		t.Fatal("запущена четвёртая попытка при лимите три")
	}
}

func TestPreviewAssignmentWaiting(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.Data.Attempts.IntervalSeconds = 3600
	out := f.ok(t, previewStart)
	id := out.PreviewID
	owner := f.sessions.entries[id].owner
	w := f.post(previewSubmit(out, "finish", wrongChoice))
	checkPlayerSecrets(t, w.Body.Bytes(), false, false)
	done := questionResult[previewOutput](t, w, 200)
	next := previewRequest{action: "next_attempt", id: id, version: done.StateVersion}
	if _, err := f.sessions.apply(owner, next); err == nil {
		t.Fatal("разрешён запуск во время ожидания")
	}
	f.now = f.now.Add(45 * time.Minute)
	f.sessions.cleanup()
	if got := f.ok(t, previewState(id)); !reflect.DeepEqual(got.Result, done.Result) || got.StateVersion != done.StateVersion {
		t.Fatal("ожидание потеряло промежуточный результат")
	}
	f.now = f.now.Add(15*time.Minute - time.Nanosecond)
	if _, err := f.sessions.apply(owner, next); err == nil {
		t.Fatal("повторный запуск до границы интервала")
	}
	f.now = f.now.Add(time.Nanosecond)
	ready := f.ok(t, previewState(id))
	if !ready.Assignment.CanStartNext || ready.Assignment.NextAttemptAt != nil || ready.StateVersion != done.StateVersion {
		t.Fatal("чтение на границе интервала должно открыть запуск и сохранить версию")
	}
	resumed, err := f.sessions.apply(owner, next)
	if err != nil || resumed.State == nil || resumed.PreviewID != id || resumed.StateVersion != done.StateVersion+1 {
		t.Fatalf("не удалось продолжить назначение: %v", err)
	}
}

func (f *previewFixture) assignmentAction(t *testing.T, id string, version int64, action string) *previewResponse {
	t.Helper()
	p := f.sessions.entries[id]
	out, err := f.sessions.apply(p.owner, previewRequest{id: id, version: version, action: action})
	if err != nil || out.PreviewID != id || out.StateVersion != version+1 {
		t.Fatalf("ошибка перехода %s из состояния %d: %+v, %v", action, version, out, err)
	}
	return out
}

func TestPreviewAssignmentDeadlinePolicies(t *testing.T) {
	for _, tc := range []struct {
		policy              string
		remaining, duration int
	}{
		{"hard", 10, 10},
		{"soft", 10, 90},
		{"require_full_time", 90, 90},
		{"require_full_time", 89, 0},
		{"hard", 0, 0},
		{"soft", 0, 0},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			f := newAssignmentFixture(t)
			days := 1
			test := &f.snapshot.Test
			test.CompletionPeriodDays, test.Data.DeadlinePolicy = &days, tc.policy
			test.Data.Attempts.IntervalSeconds = 86400 - 5 - tc.remaining
			f.snapshot.Sections[0].TimeLimitSeconds = nil
			due := f.now.Add(24 * time.Hour)
			first := f.ok(t, previewStart)
			id := first.PreviewID
			p := f.sessions.entries[id]
			f.now = f.now.Add(5 * time.Second)
			done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
			advance := previewRequest{action: "advance_wait", id: id, version: done.StateVersion}
			if tc.duration == 0 {
				if !p.assignment.final || !p.assignment.nextAt.IsZero() {
					t.Fatal("ожидание недоступной попытки вместо окончательного завершения")
				}
				for _, action := range []string{"advance_wait", "next_attempt"} {
					in := previewRequest{action: action, id: id, version: done.StateVersion}
					if _, err := f.sessions.apply(p.owner, in); err == nil || p.assignment.started != 1 {
						t.Fatalf("срок назначения обойдён через %s", action)
					}
				}
				return
			}
			// Часть ожидания уже прошла. Моделируем только остаток.
			f.now = f.now.Add(2 * time.Hour)
			want := due.Add(-time.Duration(tc.remaining) * time.Second)
			ready := f.assignmentAction(t, id, done.StateVersion, "advance_wait")
			if !ready.ServerTime.Equal(want) || ready.State != nil || ready.Result == nil ||
				p.assignment.started != 1 || p.phase(ready.ServerTime) != assignmentReady {
				t.Fatalf("ожидалось окончание интервала в %v, получено %+v", want, ready)
			}
			if _, err := f.sessions.apply(p.owner, advance); err != errPreviewConflict {
				t.Fatalf("повтор перехода со старой версией: %v", err)
			}
			advance.version = ready.StateVersion
			if _, err := f.sessions.apply(p.owner, advance); err == nil {
				t.Fatal("повторное моделирование без ожидания")
			}
			second := f.assignmentAction(t, id, ready.StateVersion, "next_attempt")
			end := want.Add(time.Duration(tc.duration) * time.Second)
			if second.State == nil || !second.ServerTime.Equal(want) || !second.TestDeadline.Equal(end) {
				t.Fatalf("неверный срок повторного прохождения: %+v", second)
			}
			f.now = f.now.Add(time.Duration(tc.duration)*time.Second - time.Nanosecond)
			f.sessions.cleanup()
			if p.active == nil {
				t.Fatal("досрочно завершена вторая попытка")
			}
			f.now = f.now.Add(time.Nanosecond)
			f.sessions.cleanup()
			if !p.assignment.final || !p.assignment.finishedAt.Equal(end) || p.version != second.StateVersion+1 ||
				!p.expiresAt.Equal(f.now.Add(previewResultLifetime)) {
				t.Fatal("нарушен срок прохождения или срок хранения результата")
			}
		})
	}
}

func TestPreviewAssignmentFirstDeadline(t *testing.T) {
	f := newAssignmentFixture(t)
	test := &f.snapshot.Test
	days, seconds := 1, 86401
	test.CompletionPeriodDays, test.TimeLimitSeconds = &days, &seconds
	test.Data.DeadlinePolicy = "require_full_time"
	checkQuestionHTTPError(t, f.post(previewStart), 400, "test_validation_failed", "time_limit_seconds")
	days = math.MaxInt32
	checkQuestionHTTPError(t, f.post(previewStart), 400, "test_validation_failed", "completion_period_days")
	if len(f.sessions.entries) != 0 || f.sessions.starting != 0 {
		t.Fatal("отказ запуска занял место в реестре")
	}
	// Допустимая дата может находиться за пределами time.Duration.
	days = 200000
	test.Data.DeadlinePolicy, test.TimeLimitSeconds = "hard", nil
	out := f.ok(t, previewStart)
	if out.TestDeadline == nil || !out.TestDeadline.Equal(f.now.AddDate(0, 0, days)) {
		t.Fatal("искажён срок назначения без собственного таймера теста")
	}
}

func TestPreviewAssignmentDateRange(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.CompletionPeriodDays = nil
	f.snapshot.Test.Data.Attempts.IntervalSeconds = math.MaxInt32
	f.now = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	first := f.ok(t, previewStart)
	f.ok(t, previewSubmit(first, "finish", wrongChoice))
	p := f.sessions.entries[first.PreviewID]
	if !p.assignment.final || !p.assignment.nextAt.IsZero() {
		t.Fatal("предложен переход за пределы RFC 3339")
	}
	f.now = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	checkQuestionHTTPError(t, f.post(previewStart), 400, "test_validation_failed", "action")
}

func TestPreviewAssignmentStartWindow(t *testing.T) {
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		want    error
	}{
		{"Exact", time.Second, nil},
		{"TooLate", time.Second + time.Nanosecond, errPreviewConflict},
		{"Expired", previewLifetime, errPreviewExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAssignmentFixture(t)
			days, seconds := 1, 86399
			test := &f.snapshot.Test
			test.CompletionPeriodDays, test.TimeLimitSeconds = &days, &seconds
			test.Data.DeadlinePolicy = "require_full_time"
			first := f.ok(t, previewStart)
			id := first.PreviewID
			p := f.sessions.entries[id]
			done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
			if !p.assignment.nextAt.IsZero() || p.phase(f.now) != assignmentReady {
				t.Fatal("нулевой интервал вызвал ожидание")
			}
			want := f.now.Add(time.Second + time.Nanosecond)
			if before := done.Assignment.StartBefore; before == nil || !before.Equal(want) {
				t.Fatalf("граница запуска при require_full_time: %v, ожидалось %v", before, want)
			}
			// Часы меняются между проверкой запроса и готовностью варианта.
			start := f.now
			f.sessions.now = func() time.Time {
				now := f.now
				f.now = start.Add(tc.elapsed)
				return now
			}
			next, err := f.sessions.apply(p.owner, previewRequest{id: id, action: "next_attempt", version: done.StateVersion})
			if err != tc.want {
				t.Fatalf("после подготовки варианта ожидалось %v, получено %v", tc.want, err)
			}
			switch err {
			case nil:
				if !next.ServerTime.Equal(f.now) || !next.TestDeadline.Equal(start.Add(24*time.Hour)) ||
					!next.SectionDeadline.Equal(f.now.Add(30*time.Second)) {
					t.Fatal("подготовка варианта сократила время попытки")
				}
			case errPreviewConflict:
				if !p.assignment.final || p.assignment.started != 1 || p.version != done.StateVersion+1 {
					t.Fatal("запуск при недостатке времени не завершил назначение или израсходовал попытку")
				}
			case errPreviewExpired:
				if !p.closed || len(f.sessions.entries) != 0 {
					t.Fatal("истёкший предпросмотр остался в реестре")
				}
			}
		})
	}
}

func TestPreviewAssignmentRealLifetime(t *testing.T) {
	for _, idle := range []bool{true, false} {
		f := newAssignmentFixture(t)
		test := &f.snapshot.Test
		test.Data.Attempts.IntervalSeconds = 2 * 86400
		test.Data.DeadlinePolicy, test.TimeLimitSeconds = "hard", nil
		f.snapshot.Sections[0].TimeLimitSeconds = nil
		start := f.now
		first := f.ok(t, previewStart)
		id := first.PreviewID
		done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
		f.now = start.Add(time.Hour)
		ready := f.assignmentAction(t, id, done.StateVersion, "advance_wait")
		limit := start.Add(previewLifetime)
		if idle {
			f.assignmentAction(t, id, ready.StateVersion, "next_attempt")
			limit = f.now.Add(previewIdle)
		}
		f.now = limit.Add(-time.Nanosecond)
		f.sessions.cleanup()
		if f.sessions.entries[id] == nil {
			t.Fatal("моделирование сократило технический срок")
		}
		f.now = limit
		checkQuestionHTTPError(t, f.post(previewState(id)), 410, "test_preview_expired", "preview_id")
	}
}

func TestPreviewAssignmentReadyTimeout(t *testing.T) {
	f := newAssignmentFixture(t)
	test := &f.snapshot.Test
	test.Data.Attempts.IntervalSeconds = 7*86400 - 10
	first := f.ok(t, previewStart)
	id := first.PreviewID
	p := f.sessions.entries[id]
	done := f.ok(t, previewSubmit(first, "finish", wrongChoice))
	ready := f.assignmentAction(t, id, done.StateVersion, "advance_wait")
	// До конца назначения оставалось десять секунд, но запросов
	// не было ещё пять минут после закрытия окна запуска.
	end := f.now.Add(10 * time.Second)
	if before := ready.Assignment.StartBefore; before == nil || !before.Equal(ready.ServerTime.Add(10*time.Second)) {
		t.Fatalf("клиент получил неверную границу повторного запуска: %v", before)
	}
	f.now = end.Add(5 * time.Minute)
	f.sessions.cleanup()
	final := questionResult[previewOutput](t, f.post(previewState(id)), 200)
	if !final.ServerTime.Equal(ready.ServerTime.Add(310*time.Second)) ||
		!final.Assignment.IsFinal || final.Assignment.StartBefore != nil || final.CreditedResult == nil {
		t.Fatalf("вместо итога всё ещё предлагается повторный запуск: %+v", final)
	}
	if !p.assignment.final || p.assignment.started != 1 || p.version != ready.StateVersion+1 ||
		!p.expiresAt.Equal(end.Add(previewResultLifetime)) {
		t.Fatal("при истечении срока между попытками неверно определено время хранения итога")
	}
	f.now = p.expiresAt
	f.sessions.cleanup()
	if !p.closed {
		t.Fatal("истёкший итог не удалён")
	}
}

func TestPreviewAssignmentLongIntervals(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.CompletionPeriodDays = nil
	settings := f.snapshot.Test.Data.Attempts
	settings.Limit, settings.IntervalSeconds = 6, math.MaxInt32
	first := f.ok(t, previewStart)
	id := first.PreviewID
	p := f.sessions.entries[id]
	realEnd := f.now.Add(previewLifetime)
	want := f.now
	// Суммарный сдвиг превышает предел time.Duration уже на пятом переходе.
	for attempt := 1; attempt < settings.Limit; attempt++ {
		f.now = f.now.Add(40 * time.Second)
		want = want.Add(30 * time.Second)
		f.sessions.cleanup()
		if !p.assignment.finishedAt.Equal(want) || p.assignment.started != attempt {
			t.Fatalf("потеряно фактическое время тайм-аута попытки %d", attempt)
		}
		want = want.Add(math.MaxInt32 * time.Second)
		ready := f.assignmentAction(t, id, p.version, "advance_wait")
		if !ready.ServerTime.Equal(want) || !p.expiresAt.Equal(realEnd) {
			t.Fatalf("ошибка моделирования интервала %d: %v вместо %v", attempt, ready.ServerTime, want)
		}
		next := f.assignmentAction(t, id, ready.StateVersion, "next_attempt")
		if !next.SectionDeadline.Equal(want.Add(30*time.Second)) || !next.TestDeadline.Equal(want.Add(90*time.Second)) {
			t.Fatal("таймеры расходятся с моделируемым временем")
		}
	}
	// Очистка обнаружила тайм-аут через десять секунд после завершения.
	f.now = f.now.Add(40 * time.Second)
	f.sessions.cleanup()
	if !p.assignment.final || !p.expiresAt.Equal(f.now.Add(previewResultLifetime-10*time.Second)) {
		t.Fatal("срок хранения результата отсчитан от момента очистки или моделируемой даты")
	}
	f.now = p.expiresAt
	checkQuestionHTTPError(t, f.post(previewState(id)), 410, "test_preview_expired", "preview_id")
}

func (f *previewFixture) nextAttempt(t *testing.T, done previewOutput) previewOutput {
	t.Helper()
	out := f.ok(t, previewAction(done, "next_attempt"))
	if out.State == nil || out.CreditedResult != nil || out.PreviewID != done.PreviewID || out.StateVersion != done.StateVersion+1 {
		t.Fatalf("ошибка запуска следующей попытки: %+v", out)
	}
	return out
}

func TestPreviewAssignmentCredit(t *testing.T) {
	for _, tc := range []struct {
		name, policy       string
		diagnostic, hidden bool
		want               int
	}{
		{"Best", "best", false, false, 1},
		{"Last", "last", false, false, 2},
		{"Diagnostic", "best", true, false, 1},
		{"Hidden", "best", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAssignmentFixture(t)
			data := &f.snapshot.Test.Data
			data.Attempts.Limit, data.Attempts.ResultPolicy = 2, tc.policy
			data.Attempts.AllowAfterPass = !tc.diagnostic
			data.Results.ShowResult = !tc.hidden
			if tc.diagnostic {
				data.PassingMode, data.RequireAllSections = "none", false
				f.snapshot.Test.PassingPercent = nil
			}
			out := f.ok(t, previewStart)
			p := f.sessions.entries[out.PreviewID]
			a := &p.assignment
			out = f.ok(t, previewSubmit(out, "finish", rightChoice))
			first := a.credited
			if p.phase(f.now) != assignmentReady || first != a.latest || first.number != 1 ||
				first.score != first.maxScore || (first.passed == nil) != tc.diagnostic || len(out.Result.Sections) != 0 {
				t.Fatal("неверный промежуточный результат или преждевременный разбор")
			}
			out = f.nextAttempt(t, out)
			if p.phase(f.now) != assignmentActive || a.credited != first || a.latest != first || a.started != 2 {
				t.Fatal("незавершённая попытка заменила предыдущий результат")
			}
			out = f.ok(t, previewSubmit(out, "finish", wrongChoice))
			if p.phase(f.now) != assignmentFinal || a.latest.number != 2 || a.latest.score != 0 ||
				a.credited.number != tc.want || a.selection.snapshot != nil || a.selection.fixedItems != nil {
				t.Fatalf("неверная итоговая попытка или сохранён снимок: %+v", a)
			}
			if tc.hidden {
				if out.CreditedResult != nil {
					t.Fatal("раскрыт выбор скрытого результата")
				}
				checkBuilderJSON(t, a.creditedResult, `{"completion_message":"Готово"}`)
				checkBuilderJSON(t, a.latestSummary, `{"completion_message":"Готово"}`)
				return
			}
			credit := out.CreditedResult
			if out.Result.Score != "0.0000" || len(out.Result.Sections) != 0 || credit == nil ||
				credit.AttemptNumber != tc.want || credit.Score != pointsForPlayer(a.credited.score) ||
				(credit.IsPassed == nil) != tc.diagnostic || (out.Result.IsPassed == nil) != tc.diagnostic {
				t.Fatal("перепутаны результаты последней и засчитанной попыток")
			}
			review := credit.Sections[0].Review[0]
			if *review.IsCorrect != (tc.want == 1) || (review.Answer.OptionID == answerID1) != (tc.want == 1) {
				t.Fatal("разбор не соответствует засчитанной попытке")
			}
		})
	}
}

func TestPreviewAssignmentStopOnPass(t *testing.T) {
	f := newAssignmentFixture(t)
	out := f.ok(t, previewStart)
	p := f.sessions.entries[out.PreviewID]
	for _, action := range []string{"next_attempt", "advance_wait", "finalize"} {
		if _, err := f.sessions.apply(p.owner, previewRequest{action: action, id: out.PreviewID, version: out.StateVersion}); err == nil {
			t.Fatalf("во время прохождения разрешено %s", action)
		}
	}
	out = f.ok(t, previewSubmit(out, "finish", wrongChoice))
	out = f.nextAttempt(t, out)
	out = f.ok(t, previewSubmit(out, "finish", rightChoice))
	if p.phase(f.now) != assignmentFinal || p.assignment.credited.number != 2 || !*out.Result.IsPassed {
		t.Fatal("успешная попытка при запрете улучшения должна стать окончательной")
	}
	for _, action := range []string{"next_attempt", "advance_wait", "finalize", "finish", "attempt", "move"} {
		if _, err := f.sessions.apply(p.owner, previewRequest{action: action, id: out.PreviewID, version: out.StateVersion}); err == nil {
			t.Fatalf("после завершения разрешено %s", action)
		}
	}
	if !reflect.DeepEqual(out, f.ok(t, previewState(out.PreviewID))) {
		t.Fatal("отклонённый запрос изменил итоговое состояние")
	}
}

func TestPreviewAssignmentReset(t *testing.T) {
	f := newPreviewFixture(t)
	s := variantSnapshotV3(t, true)
	s.Test.Data.Attempts.AllowAfterPass = true
	s.Sections = s.Sections[:1]
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	seconds := 5
	first.Items[2].Question.Data.Settings.TimeLimitSeconds = &seconds
	f.snapshot = s
	out := f.ok(t, previewStart)
	p := f.sessions.entries[out.PreviewID]
	out = f.expectAnswer(t, previewSubmit(out, "attempt", rightChoice), rightChoice)
	checkAttempts(t, out, 2, 1, true)
	out = f.ok(t, previewSubmit(out, "3", "null"))
	answer := `{"text":"` + strings.Repeat("я", 100) + `"}`
	out = f.expectAnswer(t, previewSubmit(out, "attempt", answer), answer)
	f.now = *out.QuestionDeadline
	out = f.expectAnswer(t, previewState(out.PreviewID), answer)
	checkQuestionTimer(t, out, f.now, true, true)
	if p.active.extraTextBytes == 0 || p.assignment.selection.fixedItems != nil {
		t.Fatal("не учтён дополнительный текст или зафиксирована случайная выборка")
	}
	out = f.ok(t, previewSubmit(out, "finish", "null"))
	if p.active != nil {
		t.Fatal("завершённая попытка продолжает хранить вариант, таймеры или ответы")
	}
	out = f.nextAttempt(t, out)
	checkAttempts(t, out, 2, 0, false)
	if out.State.Position != 1 || out.State.SectionNumber != 1 || out.State.AnsweredCount != 0 ||
		len(p.active.answers) != 0 || p.active.extraTextBytes != 0 || len(p.active.currentSection().questions) != 1 ||
		!out.TestDeadline.Equal(f.now.Add(90*time.Second)) || !out.SectionDeadline.Equal(f.now.Add(30*time.Second)) {
		t.Fatal("новая попытка унаследовала состояние предыдущей")
	}
	out = f.ok(t, previewSubmit(out, "3", "null"))
	checkAttempts(t, out, 73, 0, false)
	checkQuestionTimer(t, out, f.now.Add(5*time.Second), false, false)
}

func TestPreviewAssignmentTimeout(t *testing.T) {
	f := newAssignmentFixture(t)
	out := f.ok(t, previewStart)
	p := f.sessions.entries[out.PreviewID]
	f.now = *out.SectionDeadline
	finish := previewRequest{action: "finish", id: out.PreviewID, version: out.StateVersion,
		itemID: out.State.Question.ItemID, answer: []byte(rightChoice)}
	// Поздние ответы и фоновая очистка одновременно обнаруживают тайм-аут.
	results := concurrentPreviewCalls(12, func() error {
		defer f.sessions.cleanup()
		_, err := f.sessions.apply(p.owner, finish)
		return err
	})
	for _, err := range results {
		if err != errPreviewConflict {
			t.Fatalf("принят просроченный ответ: %v", err)
		}
	}
	done := f.ok(t, previewState(out.PreviewID))
	a := &p.assignment
	if done.StateVersion != out.StateVersion+1 || a.started != 1 || a.credited != a.latest ||
		a.latest.number != 1 || a.latest.score != 0 || p.phase(f.now) != assignmentReady || !a.finishedAt.Equal(f.now) {
		t.Fatal("тайм-аут завершил попытку повторно или принял опоздавший ответ")
	}
	out = f.nextAttempt(t, done)
	if _, err := f.sessions.apply(p.owner, finish); err != errPreviewConflict {
		t.Fatal("старая отправка завершила новое прохождение")
	}
	f.now = *out.SectionDeadline
	f.sessions.cleanup()
	done = f.ok(t, previewState(out.PreviewID))
	if a.latest.number != 2 || a.credited.number != 1 || done.StateVersion != out.StateVersion+1 {
		t.Fatal("потерян предыдущий результат при повторном тайм-ауте")
	}
}

func TestPreviewAssignmentAccessAndCleanup(t *testing.T) {
	f := newAssignmentFixture(t)
	f.snapshot.Test.Data.Attempts.IntervalSeconds = 3600
	out := f.ok(t, previewStart)
	done := f.ok(t, previewSubmit(out, "finish", wrongChoice))
	id := out.PreviewID
	p := f.sessions.entries[id]
	others := []previewOwner{p.owner, p.owner, p.owner}
	others[0].testID = answerID3
	others[1].adminID = answerID2
	others[2].sessionHash[0] ^= 1
	for _, owner := range others {
		for _, action := range []string{"next_attempt", "advance_wait", "finalize", "close", "state"} {
			in := previewRequest{action: action, id: id, version: done.StateVersion}
			if _, err := f.sessions.apply(owner, in); err != errPreviewExpired {
				t.Fatalf("другая сессия получила доступ к %s: %v", action, err)
			}
		}
	}
	if p.phase(f.now) != assignmentWaiting || !reflect.DeepEqual(done, f.ok(t, previewState(id))) {
		t.Fatal("чужая сессия изменила состояние ожидания")
	}
	f.now = f.now.Add(20 * time.Minute)
	in := previewRequest{action: "finalize", id: id, version: done.StateVersion}
	final, err := f.sessions.apply(p.owner, in)
	if err != nil || final.StateVersion != in.version+1 || p.phase(f.now) != assignmentFinal ||
		final.Result != p.assignment.latestSummary || final.CreditedResult == nil ||
		!reflect.DeepEqual(final.CreditedResult.Sections, p.assignment.creditedResult.Sections) ||
		p.assignment.selection.snapshot != nil || !p.assignment.nextAt.IsZero() {
		t.Fatalf("ошибка добровольного завершения назначения во время ожидания: %v", err)
	}
	if _, err := f.sessions.apply(p.owner, in); err != errPreviewConflict {
		t.Fatal("повторное завершение должно быть отклонено")
	}
	f.now = f.now.Add(previewResultLifetime)
	f.sessions.cleanup()
	if !p.closed || len(f.sessions.entries) != 0 || !reflect.DeepEqual(p.assignment, previewAssignment{}) {
		t.Fatal("после истечения срока результата остались данные назначения")
	}

	out = f.ok(t, previewStart)
	done = f.ok(t, previewSubmit(out, "finish", wrongChoice))
	if w := f.post(previewClose(done)); w.Code != 204 || len(f.sessions.entries) != 0 {
		t.Fatal("закрытие во время ожидания не освободило место")
	}
}

func TestPreviewAssignmentVariantFailure(t *testing.T) {
	f := newAssignmentFixture(t)
	out := f.ok(t, previewStart)
	done := f.ok(t, previewSubmit(out, "finish", wrongChoice))
	p := f.sessions.entries[out.PreviewID]
	// Подменяем ссылку в фиксированной выборке для имитации сбоя
	// формирования варианта. Сам снимок остаётся неизменным.
	items := p.assignment.selection.fixedItems[0]
	original := items[0]
	invalid := *original
	invalid.EffectivePoints = "0"
	items[0] = &invalid
	in := previewRequest{action: "next_attempt", id: out.PreviewID, version: done.StateVersion}
	if _, err := f.sessions.apply(p.owner, in); err == nil {
		t.Fatal("вариант с недопустимой стоимостью запущен")
	}
	items[0] = original
	if p.assignment.started != 1 || !reflect.DeepEqual(done, f.ok(t, previewState(out.PreviewID))) {
		t.Fatal("ошибка формирования варианта израсходовала попытку")
	}
	f.nextAttempt(t, done)
}

func TestPreviewAssignmentFixedSelection(t *testing.T) {
	f := newPreviewFixture(t)
	s := variantSnapshotV3(t, false)
	s.Test.Data.Attempts.Limit = 2147483647
	s.Sections = s.Sections[:1]
	s.Sections[0].OrderMode = "sequential"
	f.snapshot = s
	out := f.ok(t, previewStart)
	p := f.sessions.entries[out.PreviewID]
	a := &p.assignment
	required, optional := p.active.variant.sections[0].items[0].source, p.active.variant.sections[0].items[1].source
	for i := 1; i <= 50; i++ {
		// Не сохраняем историю даже при предельном лимите. При равенстве
		// остаются первая засчитанная и последняя завершённая попытки.
		if i > 1 {
			out = f.nextAttempt(t, out)
		}
		items := p.active.variant.sections[0].items
		if len(items) != 2 || items[0].source != required || items[1].source != optional {
			t.Fatal("изменилась зафиксированная выборка")
		}
		out = f.ok(t, previewSubmit(out, "finish", "null"))
		if a.started != i || a.latest.number != i || a.credited.number != 1 ||
			p.active != nil || len(f.sessions.entries) != 1 {
			t.Fatalf("неверное состояние после попытки %d", i)
		}
	}
}

func TestPreviewRepeatAfterDelayedTimeout(t *testing.T) {
	f := newAssignmentFixture(t)
	settings := f.snapshot.Test.Data.Attempts
	settings.Limit, settings.IntervalSeconds, settings.AllowAfterPass = 2, 5, true
	item := &f.snapshot.Sections[0].Items[0]
	two := 2
	item.MaxAnswerAttempts, item.EffectiveMaxAnswerAttempts = &two, two

	first := f.ok(t, previewStart)
	first = f.expectAnswer(t, previewSubmit(first, "attempt", rightChoice), rightChoice)
	// О завершении раздела сервер узнаёт уже на границе повторного запуска.
	f.now = first.SectionDeadline.Add(5 * time.Second)
	ready := f.ok(t, previewState(first.PreviewID))
	if ready.StateVersion != 3 || !ready.Assignment.CanStartNext || ready.Assignment.NextAttemptAt != nil ||
		ready.Result.Score != "99999999.9999" || ready.CreditedResult.AttemptNumber != 1 ||
		len(ready.Result.Sections) != 0 || len(ready.CreditedResult.Sections) != 0 {
		t.Fatalf("неверный результат первой попытки: %+v", ready)
	}
	second := f.nextAttempt(t, ready)
	checkAttempts(t, second, 2, 0, false)
	if second.State.Question.ItemID != first.State.Question.ItemID || !second.SectionDeadline.Equal(f.now.Add(30*time.Second)) {
		t.Fatal("изменилось размещение или не перезапустился таймер")
	}
	second = f.expectAnswer(t, previewSubmit(second, "attempt", wrongChoice), wrongChoice)
	done := f.ok(t, previewSubmit(second, "finish", "null"))
	if done.StateVersion != 6 || !done.Assignment.IsFinal || done.Result.Score != "0.0000" ||
		done.CreditedResult.AttemptNumber != 1 || done.CreditedResult.Score != ready.Result.Score ||
		done.CreditedResult.Sections[0].Review[0].Answer.OptionID != answerID1 {
		t.Fatalf("после повтора потерян ответ засчитанной попытки: %+v", done)
	}
}
