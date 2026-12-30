package main

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	rightChoice = `{"option_id":"` + answerID1 + `"}`
	wrongChoice = `{"option_id":"` + answerID2 + `"}`
)

func newAttemptFixture(t *testing.T, limit int) *previewFixture {
	t.Helper()
	f := newPreviewFixture(t)
	s, problem := parseTestSnapshot(snapshotJSONV2(t, true))
	if problem != nil {
		t.Fatal(problem)
	}
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	first.Data.Navigation = testNavigationOverrides{}
	for _, section := range s.Sections {
		for _, item := range section.Items {
			item.Question.Data.Settings.MaxAttempts = limit
			item.Question.Data.Settings.TimeLimitSeconds = nil
		}
	}
	f.snapshot = s
	return f
}

func checkAttempts(t *testing.T, out previewOutput, limit, used int, locked bool) {
	t.Helper()
	s := out.State
	if s == nil || s.Question.MaxAttempts != limit || s.AttemptsUsed == nil || *s.AttemptsUsed != used ||
		s.AttemptsRemaining == nil || *s.AttemptsRemaining != limit-used ||
		s.AnswerLocked == nil || *s.AnswerLocked != locked {
		t.Fatalf("ожидалось попыток %d из %d, блокировка %t, получено %s", used, limit, locked, builderJSON(t, s))
	}
	if s.SectionAnswered[s.Position-1] != (used > 0) || (s.Answer != nil) != (used > 0) {
		t.Fatal("ответ и прогресс не соответствуют числу попыток")
	}
}

func TestPreviewAttemptAllTypes(t *testing.T) {
	f := newAttemptFixture(t, 3)
	f.snapshot.Test.Data.Navigation.AllowSkip = false
	match := &f.snapshot.Sections[1].Items[1].Question
	match.Data.Answers[1].(*matchAnswer).Right.Text = "Италия"
	pairs := correctTestAnswers(match)[0]
	correctPairs := string(builderJSON(t, pairs))
	a, b := &pairs.Pairs[0], &pairs.Pairs[1]
	a.RightID, b.RightID = b.RightID, a.RightID

	out := f.ok(t, previewStart)
	for i, tc := range []struct {
		wrong, right, target string
	}{
		{wrongChoice, rightChoice, "2"},
		{answerIDs("option_ids", answerID1), answerIDs("option_ids", answerID2, answerID1), "3"},
		{`{"text":"книги"}`, `{"text":"Есть  Книг\nдля чтения  много"}`, "next"},
		{`{"value":-24.560002}`, `{"value":-24.560001}`, "2"},
		{string(builderJSON(t, pairs)), correctPairs, "3"},
		{answerIDs("ordered_ids", answerID2, answerID1), answerIDs("ordered_ids", answerID1, answerID2), "finish"},
	} {
		checkAttempts(t, out, 3, 0, false)
		id := out.State.Question.ItemID
		for j, answer := range []string{tc.wrong, tc.right} {
			version := out.StateVersion
			out = f.expectAnswer(t, previewSubmit(out, "attempt", answer), answer)
			checkAttempts(t, out, 3, j+1, j == 1)
			if out.StateVersion != version+1 || out.State.Question.ItemID != id || out.State.AnsweredCount != i+1 {
				t.Fatal("попытка изменила позицию или исказила прогресс")
			}
		}
		checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", tc.wrong)), 400, "test_validation_failed", "answer")
		checkQuestionHTTPError(t, f.post(previewSubmit(out, tc.target, tc.wrong)), 400, "test_validation_failed", "answer")
		out = f.ok(t, previewSubmit(out, tc.target, "null"))
	}
	if out.StateVersion != 19 || out.Result == nil || out.Result.Score != "100000049.3824" ||
		out.Result.Score != out.Result.MaxScore || out.Result.ScorePercent != "100.00" {
		t.Fatalf("ожидался полный результат после повторных попыток, получено %+v", out.Result)
	}
	for _, section := range out.Result.Sections {
		for _, review := range section.Review {
			if review.IsCorrect == nil || !*review.IsCorrect || review.Answer == nil {
				t.Fatal("в разбор не попал последний проверенный ответ")
			}
		}
	}
}

func TestPreviewAttemptNavigation(t *testing.T) {
	f := newAttemptFixture(t, 2)
	f.snapshot.Sections = f.snapshot.Sections[:1]
	out := f.ok(t, previewStart)
	// Пропускаем первый вопрос, затем возвращаемся, сохранив ошибку на втором.
	out = f.ok(t, previewSubmit(out, "2", "null"))
	multi := answerIDs("option_ids", answerID1)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", multi), multi)
	out = f.ok(t, previewSubmit(out, "1", "null"))
	checkAttempts(t, out, 2, 0, false)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	out = f.expectAnswer(t, previewSubmit(out, "2", "null"), multi)
	checkAttempts(t, out, 2, 1, false)
	out = f.expectAnswer(t, previewSubmit(out, "1", "null"), wrongChoice)
	checkAttempts(t, out, 2, 1, false)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	checkAttempts(t, out, 2, 2, true)
	out = f.ok(t, previewSubmit(out, "3", "null"))
	out = f.expectAnswer(t, previewSubmit(out, "1", "null"), wrongChoice)
	checkAttempts(t, out, 2, 2, true)
	if out.State.AnsweredCount != 2 || !reflect.DeepEqual(out.State.SectionAnswered, []bool{true, true, false}) {
		t.Fatal("повторный ответ изменил прогресс")
	}
	for _, action := range []string{"attempt", "2", "finish"} {
		checkQuestionHTTPError(t, f.post(previewSubmit(out, action, rightChoice)), 400, "test_validation_failed", "answer")
	}
	out = f.ok(t, previewSubmit(out, "finish", "null"))
	review := out.Result.Sections[0].Review
	if out.Result.Score != "0.0000" || *review[0].IsCorrect || *review[1].IsCorrect || review[2].IsCorrect != nil {
		t.Fatal("потерян ошибочный ответ или пропуск")
	}
}

func TestPreviewPlacementNavigation(t *testing.T) {
	f := newPreviewFixture(t)
	f.snapshot = variantSnapshotV3(t, false)
	show, hide, seconds := true, false, 5
	f.snapshot.Test.Data.Navigation = testNavigation{Mode: "free", AllowSkip: true, ShowQuestionMap: &hide}
	first := &f.snapshot.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	first.Data.Navigation = testNavigationOverrides{
		Mode: ptr("sequential"), AllowBack: &show, AllowSkip: &hide, ShowQuestionMap: &show,
	}
	first.Items[2].Question.Data.Settings.TimeLimitSeconds = &seconds
	out := f.ok(t, previewStart)
	deny := func(target, answer, field string) {
		t.Helper()
		checkQuestionHTTPError(t, f.post(previewSubmit(out, target, answer)), 400, "test_validation_failed", field)
	}

	// Карта видна, но не даёт перескочить через вопрос или раздел.
	if visible := out.State.Navigation.ShowQuestionMap; visible == nil || !*visible {
		t.Fatal("раздел должен включить карту")
	}
	checkAttempts(t, out, 2, 0, false)
	deny("2", rightChoice, "answer")
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	deny("3", "null", "position")
	deny("next", "null", "position")
	deny("finish", "null", "action")
	out = f.ok(t, previewSubmit(out, "2", "null"))
	multi := answerIDs("option_ids", answerID1)
	out = f.expectAnswer(t, previewSubmit(out, "1", multi), wrongChoice)
	checkAttempts(t, out, 2, 1, false)
	// Теперь на второй вопрос уже ответили. Переход на третий
	// по-прежнему запрещён именно последовательным режимом.
	deny("3", "null", "position")
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	checkAttempts(t, out, 2, 2, true)
	deny("attempt", rightChoice, "answer")
	out = f.expectAnswer(t, previewSubmit(out, "2", "null"), multi)
	out = f.ok(t, previewSubmit(out, "3", multi))
	end := f.now.Add(5 * time.Second)
	checkQuestionTimer(t, out, end, false, false)
	deny("next", "null", "answer")
	f.now = end
	out = f.ok(t, previewState(out.PreviewID))
	checkQuestionTimer(t, out, end, true, true)
	checkAttempts(t, out, 73, 0, true)
	out = f.ok(t, previewSubmit(out, "next", "null"))

	// Скрытая карта не запрещает свободный переход. Размещение
	// числового вопроса оставляет одну попытку, ответ уходит с move.
	if visible := out.State.Navigation.ShowQuestionMap; visible == nil || *visible ||
		out.State.SectionNumber != 2 || out.State.AnsweredCount != 2 || out.QuestionDeadline != nil {
		t.Fatalf("нарушен переход в следующий раздел: %s", builderJSON(t, out.State))
	}
	deny("attempt", `{"value":0}`, "action")
	deny("next", "null", "action")
	out = f.ok(t, previewSubmit(out, "3", `{"value":0}`))
	deny("1", "null", "position")
	out = f.ok(t, previewSubmit(out, "finish", "null"))
	if out.Result == nil || out.Result.Score != "9.8765" {
		t.Fatalf("после пропуска должен засчитаться числовой ответ: %+v", out.Result)
	}
}

func TestPreviewAttemptDeadline(t *testing.T) {
	f := newAttemptFixture(t, 3)
	f.snapshot.Sections = f.snapshot.Sections[:1]
	seconds := 10
	f.snapshot.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	out := f.ok(t, previewStart)
	end := f.now.Add(10 * time.Second)
	checkQuestionTimer(t, out, end, false, false)
	f.now = f.now.Add(time.Second)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	checkQuestionTimer(t, out, end, false, false)
	out = f.ok(t, previewSubmit(out, "2", "null"))
	f.now = end.Add(-time.Nanosecond)
	out = f.expectAnswer(t, previewSubmit(out, "1", "null"), wrongChoice)
	checkQuestionTimer(t, out, end, false, false)
	checkAttempts(t, out, 3, 1, false)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	checkQuestionTimer(t, out, end, false, false)
	checkAttempts(t, out, 3, 2, false)
	f.now = end
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", rightChoice)), 409, "test_preview_state_conflict", "state_version")
	locked := f.expectAnswer(t, previewState(out.PreviewID), wrongChoice)
	checkQuestionTimer(t, locked, end, true, true)
	checkAttempts(t, locked, 3, 2, true)
	if locked.StateVersion != out.StateVersion+1 || locked.State.AnsweredCount != 1 {
		t.Fatal("истечение срока должно изменить только версию и блокировку")
	}
	for _, target := range []string{"attempt", "2", "finish"} {
		checkQuestionHTTPError(t, f.post(previewSubmit(locked, target, rightChoice)), 400, "test_validation_failed", "answer")
	}
	done := f.ok(t, previewSubmit(locked, "finish", "null"))
	if done.Result.Score != "0.0000" || done.Result.Sections[0].Review[0].Answer.OptionID != answerID2 {
		t.Fatal("после истечения срока должен сохраниться последний принятый ответ")
	}
}

func TestPreviewAttemptValidation(t *testing.T) {
	f := newAttemptFixture(t, 2)
	f.snapshot.Test.Data.Navigation = testNavigation{Mode: "sequential"}
	out := f.ok(t, previewStart)
	deny := func(body, field string) {
		t.Helper()
		checkQuestionHTTPError(t, f.post(body), 400, "test_validation_failed", field)
	}
	for _, action := range []string{"attempt", "2", "next"} {
		command := previewSubmit(out, action, "null")
		if action == "attempt" {
			command = previewSubmit(out, action, rightChoice)
		}
		deny(strings.Replace(command, out.State.Question.ItemID, answerID2, 1), "item_id")
		deny(previewSubmit(out, action, "null"), "answer")
	}
	deny(previewSubmit(out, "2", rightChoice), "answer")
	deny(previewSubmit(out, "attempt", `{}`), "answer.option_id")
	deny(previewSubmit(out, "attempt", `{"option_id":"`+answerID3+`"}`), "answer.option_id")
	deny(previewSubmit(out, "attempt", `{"option_id":"`+answerID1+`","score":1}`), "answer.score")
	if !reflect.DeepEqual(out, f.ok(t, previewState(out.PreviewID))) {
		t.Fatal("отклонённый запрос изменил состояние")
	}
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	deny(previewSubmit(out, "next", "null"), "position")
	deny(previewSubmit(out, "3", "null"), "position")
	out = f.ok(t, previewSubmit(out, "2", "null"))
	multi := answerIDs("option_ids", answerID1)
	deny(previewSubmit(out, "attempt", answerIDs("option_ids", answerID1, answerID1)), "answer.option_ids[1]")
	out = f.expectAnswer(t, previewSubmit(out, "attempt", multi), multi)
	deny(previewSubmit(out, "1", "null"), "position")
	out = f.ok(t, previewSubmit(out, "3", "null"))
	deny(previewSubmit(out, "attempt", `{"text":""}`), "answer.text")
	out = f.expectAnswer(t, previewSubmit(out, "attempt", `{"text":"Учебник"}`), `{"text":"Учебник"}`)
	out = f.ok(t, previewSubmit(out, "next", "null"))
	deny(previewSubmit(out, "attempt", `{"value":0.0000001}`), "answer.value")
	deny(previewSubmit(out, "finish", "null"), "answer")
	checkAttempts(t, f.ok(t, previewState(out.PreviewID)), 2, 0, false)
}

func TestPreviewAttemptNullKeepsPreviousAnswer(t *testing.T) {
	f := newAttemptFixture(t, 2)
	out := f.ok(t, previewStart)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	// В HTTP null уже отсекается при разборе запроса. Внутри сессии
	// пропуск тоже не должен заменять принятый ответ или тратить попытку.
	session := f.sessions.entries[out.PreviewID]
	in := previewRequest{action: "attempt", itemID: out.State.Question.ItemID, answer: []byte("null")}
	if problem := session.submit(in, f.now); problem == nil || problem.Field != "answer" {
		t.Fatalf("ожидалась ошибка поля answer, получено %v", problem)
	}
	if !reflect.DeepEqual(out, f.expectAnswer(t, previewState(out.PreviewID), wrongChoice)) {
		t.Fatal("пустая попытка изменила состояние сессии")
	}
	out = f.expectAnswer(t, previewSubmit(out, "attempt", rightChoice), rightChoice)
	checkAttempts(t, out, 2, 2, true)
}

func TestPreviewAttemptSingle(t *testing.T) {
	for _, f := range []*previewFixture{newPreviewFixture(t), newAttemptFixture(t, 1)} {
		f.snapshot.Sections[0].Data.Navigation.AllowBack = nil
		out := f.ok(t, previewStart)
		s := out.State
		if s.Question.MaxAttempts != 0 || s.AttemptsUsed != nil || s.AttemptsRemaining != nil || s.AnswerLocked != nil {
			t.Fatal("у вопроса с одной попыткой изменился формат выдачи")
		}
		checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", rightChoice)), 400, "test_validation_failed", "action")
		out = f.ok(t, previewSubmit(out, "2", wrongChoice))
		out = f.expectAnswer(t, previewSubmit(out, "1", "null"), wrongChoice)
		out = f.ok(t, previewSubmit(out, "next", rightChoice))
		out = f.ok(t, previewSubmit(out, "finish", "null"))
		if out.Result.Score != "99999999.9999" {
			t.Fatal("потеряна правка при возврате к вопросу с одной попыткой")
		}
	}
}

func TestPreviewAttemptConcurrent(t *testing.T) {
	f := newAttemptFixture(t, 3)
	out := f.ok(t, previewStart)
	body := previewSubmit(out, "attempt", wrongChoice)
	success := 0
	for _, w := range f.concurrentRequests(body, 12) {
		if w.Code == 200 {
			success++
		} else {
			checkQuestionHTTPError(t, w, 409, "test_preview_state_conflict", "state_version")
		}
	}
	if success != 1 {
		t.Fatalf("принято %d одновременных попыток вместо одной", success)
	}
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", rightChoice)), 409, "test_preview_state_conflict", "state_version")
	out = f.expectAnswer(t, previewState(out.PreviewID), wrongChoice)
	checkAttempts(t, out, 3, 1, false)
	if out.StateVersion != 2 {
		t.Fatal("повторная отправка изменила версию")
	}
	out = f.expectAnswer(t, previewSubmit(out, "attempt", rightChoice), rightChoice)
	checkAttempts(t, out, 3, 2, true)
	f.now = *out.TestDeadline
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", wrongChoice)), 409, "test_preview_state_conflict", "state_version")
	done := f.ok(t, previewState(out.PreviewID))
	out.StateVersion = done.StateVersion
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", wrongChoice)), 409, "test_preview_state_conflict", "state_version")
	if done.Result.Score != "99999999.9999" {
		t.Fatal("при завершении по времени потерян последний ответ")
	}
}

func TestPreviewAttemptTextLimit(t *testing.T) {
	f := newAttemptFixture(t, 4)
	q := f.snapshot.Sections[0].Items[2].Question.Data
	q.Answers[0].(*textCondition).Text = "я"
	q.Answers = q.Answers[:1]
	out := f.ok(t, previewStart)
	out = f.ok(t, previewSubmit(out, "3", "null"))
	p := f.sessions.entries[out.PreviewID]
	// Учитываются байты UTF-8 сверх двух байтов, зарезервированных под «я».
	const base = maxAttemptExtraTextBytes - 2
	p.active.extraTextBytes = base
	for i, answer := range []string{`{"text":"аб"}`, `{"text":"вг"}`, `{"text":"xyz"}`, `{"text":"я"}`} {
		out = f.expectAnswer(t, previewSubmit(out, "attempt", answer), answer)
		checkAttempts(t, out, 4, i+1, i == 3)
		want := base + []int{2, 2, 1, 0}[i]
		if p.active.extraTextBytes != want || len(p.active.answers) != 1 {
			t.Fatalf("после замены сохранено %d ответов, учтено %d байтов вместо %d", len(p.active.answers), p.active.extraTextBytes, want)
		}
		if i == 0 {
			checkQuestionHTTPError(t, f.post(previewSubmit(out, "attempt", `{"text":"аб!"}`)), 400, "test_validation_failed", "answer.text")
			if p.active.extraTextBytes != want || !reflect.DeepEqual(out, f.expectAnswer(t, previewState(out.PreviewID), answer)) {
				t.Fatal("превышение лимита изменило принятую попытку")
			}
			out = f.ok(t, previewSubmit(out, "2", "null"))
			if p.active.extraTextBytes != want {
				t.Fatal("переход освободил место принятого ответа")
			}
			out = f.expectAnswer(t, previewSubmit(out, "3", "null"), answer)
		}
	}
}

func TestPreviewElapsedQuestionsAndSection(t *testing.T) {
	f := newAttemptFixture(t, 2)
	first := &f.snapshot.Sections[0]
	seconds := 5
	for i := range 2 {
		first.Items[i].Question.Data.Settings.TimeLimitSeconds = &seconds
	}
	out := f.ok(t, previewStart)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", wrongChoice), wrongChoice)
	out = f.ok(t, previewSubmit(out, "2", "null"))
	multi := answerIDs("option_ids", answerID1, answerID2)
	out = f.expectAnswer(t, previewSubmit(out, "attempt", multi), multi)
	// За время отсутствия истекли два вопроса и раздел. Ни повторная
	// очистка, ни запоздалый переход не должны изменить принятые ответы.
	f.now = out.SectionDeadline.Add(time.Second)
	f.sessions.cleanup()
	f.sessions.cleanup()
	checkQuestionHTTPError(t, f.post(previewSubmit(out, "next", "null")), 409, "test_preview_state_conflict", "state_version")
	next := f.ok(t, previewState(out.PreviewID))
	if next.StateVersion != 7 || next.State.SectionNumber != 2 || next.State.Position != 1 ||
		next.State.AnsweredCount != 2 || next.State.SectionExpired != nil || next.QuestionDeadline != nil {
		t.Fatalf("неверное состояние после трёх тайм-аутов: %+v", next)
	}
	done := f.ok(t, previewSubmit(next, "finish", "null"))
	if done.StateVersion != 8 || done.Result.Score != "9.8765" || len(done.Result.Sections) != 2 {
		t.Fatalf("неверный результат после тайм-аутов: %+v", done)
	}
	review := done.Result.Sections[0].Review
	if review[0].Answer.OptionID != answerID2 || *review[0].IsCorrect || !*review[1].IsCorrect || review[2].Answer != nil {
		t.Fatal("в разборе перепутаны ошибочный ответ, правильный ответ и пропуск")
	}
}
