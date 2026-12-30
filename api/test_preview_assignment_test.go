package main

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// Один вопрос, одна отправка ответа и несколько прохождений теста.
func newAssignmentFixture(t *testing.T) *previewFixture {
	t.Helper()
	f := newPreviewFixture(t)
	s := variantSnapshotV3(t, false)
	s.Sections = s.Sections[:1]
	section := &s.Sections[0]
	section.SelectionMode, section.SelectionCount = "all", nil
	section.Items = section.Items[:1]
	item := &section.Items[0]
	item.MaxAnswerAttempts, item.EffectiveMaxAnswerAttempts = nil, 1
	f.snapshot = s
	return f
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
	f.now = f.now.Add(15 * time.Minute)
	resumed, err := f.sessions.apply(owner, next)
	if err != nil || resumed.State == nil || resumed.PreviewID != id || resumed.StateVersion != done.StateVersion+1 {
		t.Fatalf("не удалось продолжить назначение: %v", err)
	}
}

// Переход внутри реестра, без расширения HTTP-протокола.
func (f *previewFixture) nextAttempt(t *testing.T, done previewOutput) previewOutput {
	t.Helper()
	id := done.PreviewID
	p := f.sessions.entries[id]
	in := previewRequest{action: "next_attempt", id: id, version: done.StateVersion}
	out, err := f.sessions.apply(p.owner, in)
	if err != nil || out.State == nil || out.Result != nil || out.PreviewID != id || out.StateVersion != in.version+1 {
		t.Fatalf("ошибка запуска следующей попытки: %+v, %v", out, err)
	}
	return f.ok(t, previewState(id))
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
			if p.phase(f.now) != previewReady || first != a.latest || first.number != 1 ||
				first.score != first.maxScore || (first.passed == nil) != tc.diagnostic || len(out.Result.Sections) != 0 {
				t.Fatal("неверный промежуточный результат или преждевременный разбор")
			}
			out = f.nextAttempt(t, out)
			if p.phase(f.now) != previewActive || a.credited != first || a.latest != first || a.started != 2 {
				t.Fatal("незавершённая попытка заменила предыдущий результат")
			}
			out = f.ok(t, previewSubmit(out, "finish", wrongChoice))
			if p.phase(f.now) != previewFinal || a.latest.number != 2 || a.latest.score != 0 ||
				a.credited.number != tc.want || a.selection.snapshot != nil || a.selection.fixedItems != nil {
				t.Fatalf("неверная итоговая попытка или сохранён снимок: %+v", a)
			}
			if tc.hidden {
				checkBuilderJSON(t, a.creditedResult, `{"completion_message":"Готово"}`)
				checkBuilderJSON(t, a.latestSummary, `{"completion_message":"Готово"}`)
				return
			}
			if out.Result.Score != "0.0000" || a.creditedResult.Score != pointsForPlayer(a.credited.score) {
				t.Fatal("перепутаны результаты последней и засчитанной попыток")
			}
			review := a.creditedResult.Sections[0].Review[0]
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
	for _, action := range []string{"next_attempt", "finalize"} {
		if _, err := f.sessions.apply(p.owner, previewRequest{action: action, id: out.PreviewID, version: out.StateVersion}); err == nil {
			t.Fatalf("во время прохождения разрешено %s", action)
		}
	}
	out = f.ok(t, previewSubmit(out, "finish", wrongChoice))
	out = f.nextAttempt(t, out)
	out = f.ok(t, previewSubmit(out, "finish", rightChoice))
	if p.phase(f.now) != previewFinal || p.assignment.credited.number != 2 || !*out.Result.IsPassed {
		t.Fatal("успешная попытка при запрете улучшения должна стать окончательной")
	}
	for _, action := range []string{"next_attempt", "finalize", "finish", "attempt", "move"} {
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
	if p.extraTextBytes == 0 || p.assignment.selection.fixedItems != nil {
		t.Fatal("не учтён дополнительный текст или зафиксирована случайная выборка")
	}
	out = f.ok(t, previewSubmit(out, "finish", "null"))
	if !reflect.DeepEqual(p.previewAttempt, previewAttempt{}) {
		t.Fatal("завершённая попытка продолжает хранить вариант, таймеры или ответы")
	}
	out = f.nextAttempt(t, out)
	checkAttempts(t, out, 2, 0, false)
	if out.State.Position != 1 || out.State.SectionNumber != 1 || out.State.AnsweredCount != 0 ||
		len(p.answers) != 0 || p.extraTextBytes != 0 || len(p.questionTimers) != 0 ||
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
		a.latest.number != 1 || a.latest.score != 0 || p.phase(f.now) != previewReady || !a.finishedAt.Equal(f.now) {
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
		for _, action := range []string{"next_attempt", "finalize", "close", "state"} {
			in := previewRequest{action: action, id: id, version: done.StateVersion}
			if _, err := f.sessions.apply(owner, in); err != errPreviewExpired {
				t.Fatalf("другая сессия получила доступ к %s: %v", action, err)
			}
		}
	}
	if p.phase(f.now) != previewWaiting || !reflect.DeepEqual(done, f.ok(t, previewState(id))) {
		t.Fatal("чужая сессия изменила состояние ожидания")
	}
	f.now = f.now.Add(20 * time.Minute)
	in := previewRequest{action: "finalize", id: id, version: done.StateVersion}
	final, err := f.sessions.apply(p.owner, in)
	if err != nil || final.StateVersion != in.version+1 || p.phase(f.now) != previewFinal ||
		final.Result != p.assignment.creditedResult || p.assignment.selection.snapshot != nil || !p.assignment.nextAt.IsZero() {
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
	required, optional := p.variant.sections[0].items[0].source, p.variant.sections[0].items[1].source
	for i := 1; i <= 50; i++ {
		// Не сохраняем историю даже при предельном лимите. При равенстве
		// остаются первая засчитанная и последняя завершённая попытки.
		if i > 1 {
			out = f.nextAttempt(t, out)
		}
		items := p.variant.sections[0].items
		if len(items) != 2 || items[0].source != required || items[1].source != optional {
			t.Fatal("изменилась зафиксированная выборка")
		}
		out = f.ok(t, previewSubmit(out, "finish", "null"))
		if a.started != i || a.latest.number != i || a.credited.number != 1 ||
			!reflect.DeepEqual(p.previewAttempt, previewAttempt{}) || len(f.sessions.entries) != 1 {
			t.Fatalf("неверное состояние после попытки %d", i)
		}
	}
}
