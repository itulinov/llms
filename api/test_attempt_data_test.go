package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

var attemptStartTime = time.Date(2026, 12, 30, 10, 0, 0, 123456000, time.UTC)

func TestAttemptDataREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-attempt", "order", "active", "history", "result")
	s, problem := parseTestSnapshot(publicationExamples(t)["snapshot"])
	if problem != nil {
		t.Fatal(problem)
	}
	_, rows := storedVariant(t, s)
	checkBuilderJSON(t, rows[0].data, string(examples["order"]))
	rows[0].data = examples["order"]
	if _, err := restoreAttemptVariant(s, rows, false); err != nil {
		t.Fatal(err)
	}

	// Восстанавливаем первую попытку «Мер длины» с документами из README
	// до ответа и после него. Остальные колонки формирует тот же движок.
	s = readmeExtendedPublication(t).snapshot
	v, _ := storedVariant(t, s)
	now := attemptStartTime.Truncate(time.Second)
	a := newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)
	a.issueQuestion(now)
	for _, name := range []string{"active", "result"} {
		var example struct{ Data json.RawMessage }
		if err := json.Unmarshal(examples[name], &example); err != nil {
			t.Fatal(err)
		}
		r, err := a.record(now, false)
		if err != nil {
			t.Fatal(err)
		}
		checkBuilderJSON(t, r.data, string(example.Data))
		if err := json.Unmarshal(example.Data, &r.data); err != nil {
			t.Fatal(err)
		}
		a, err = r.restore(s, nil)
		if err != nil {
			t.Fatal(err)
		}
		if name == "active" {
			now = now.Add(5 * time.Second)
			cmd := finishStep(`{"text":"м"}`)
			cmd.itemID = r.questions[0].itemID
			if problem := a.submit(cmd, now); problem != nil {
				t.Fatal(problem)
			}
		}
	}
}

func roundTripAttempt(t *testing.T, a *testAttempt, lastActivity time.Time, limit *int, due *time.Time) *testAttempt {
	t.Helper()
	r, err := a.record(lastActivity, false)
	if err != nil {
		t.Fatal(err)
	}
	raw := builderJSON(t, r.data)
	r.data = attemptData{}
	if err := json.Unmarshal(raw, &r.data); err != nil {
		t.Fatalf("не читается состояние разделов: %v", err)
	}
	s, problem := parseTestSnapshot(builderJSON(t, a.variant.snapshot))
	if problem != nil {
		t.Fatal(problem)
	}
	if !sameAttemptTime(r.effectiveDueAt, due) {
		t.Fatalf("срок попытки %v вместо %v", r.effectiveDueAt, due)
	}
	reloaded, err := r.restore(s, limit)
	if err != nil {
		t.Fatalf("раздел %d, позиция %d, статус %s: %v", a.section, a.position, r.status, err)
	}
	again, err := reloaded.record(lastActivity, false)
	if err != nil || !reflect.DeepEqual(r, again) || !reflect.DeepEqual(a.sections, reloaded.sections) ||
		!reflect.DeepEqual(a.variant.sections, reloaded.variant.sections) || !reflect.DeepEqual(a.result, reloaded.result) ||
		a.extraTextBytes != reloaded.extraTextBytes || a.deadlineReason != reloaded.deadlineReason ||
		a.position != reloaded.position || a.section != reloaded.section {
		t.Fatalf("раздел %d, позиция %d: повторная запись изменила прохождение: %v", a.section, a.position, err)
	}
	return reloaded
}

func TestAttemptDataRoundTrip(t *testing.T) {
	for _, version := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("V%d", version), func(t *testing.T) {
			s := storedSnapshot(t, version)
			v, _ := storedVariant(t, s)
			now, limit := attemptStartTime, s.Test.TimeLimitSeconds
			a := newTestAttempt(v, now, limit, nil)
			const text = "  Длинный ответ\nс пробелами  и переносами\t  "
			for i := 0; i < 6; i++ {
				state, _ := a.issueState(now)
				a = roundTripAttempt(t, a, now, limit, nil)
				after, _ := a.issueState(now)
				if !reflect.DeepEqual(state, after) || state.QuestionNumber != i+1 {
					t.Fatal("после восстановления изменился вопрос или позиция")
				}
				item := a.variant.sections[a.section].items[a.position]
				answer := correctTestAnswers(&item.source.Question)[0]
				switch item.source.Question.Type {
				case questionMultipleResponse:
					slices.Reverse(answer.OptionIDs)
				case questionGapFill:
					answer.Text = text
				case questionNumerical:
					value := questionDecimal(0)
					if version == 2 {
						value = -999999999999999
					}
					answer.Value = &value
				case questionMatchItem:
					slices.Reverse(answer.Pairs)
				}
				cmd := attemptCommand{action: moveQuestion, itemID: item.source.ID, answer: builderJSON(t, answer)}
				now = now.Add(time.Second)
				if item.maxAttempts() > 1 {
					cmd.action = submitAnswer
					if problem := a.submit(cmd, now); problem != nil {
						t.Fatal(problem)
					}
					a = roundTripAttempt(t, a, now, limit, nil)
					cmd.action, cmd.answer = moveQuestion, []byte("null")
				}
				switch i {
				case 2:
					cmd.nextSection = true
				case 5:
					cmd.action = finishAttempt
				default:
					cmd.position = state.Position + 1
				}
				if problem := a.submit(cmd, now); problem != nil {
					t.Fatal(problem)
				}
				if a.result == nil {
					a.issueState(now)
				}
				a = roundTripAttempt(t, a, now, limit, nil)
				if !reflect.DeepEqual(a.answers[cmd.itemID].answer, &answer) {
					t.Fatalf("изменился ответ %s", item.source.Question.Type)
				}
			}
			if a.extraTextBytes == 0 || a.result == nil || len(a.result.sections) != 2 ||
				a.result.sections[1].passed != nil || a.result.sections[0].passed == nil {
				t.Fatal("потерян расход текста или результаты разделов")
			}
		})
	}
}

func TestAttemptStorageTimers(t *testing.T) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation.AllowSkip = false
	seconds := 5
	s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	v, _ := storedVariant(t, s)
	start, limit := attemptStartTime, 66
	a := newTestAttempt(v, start, &limit, nil)
	state, _ := a.issueState(start)
	now := start.Add(time.Second)
	cmd := attemptCommand{action: moveQuestion, itemID: state.Question.ItemID, answer: []byte(rightChoice), position: 2}
	if problem := a.submit(cmd, now); problem != nil {
		t.Fatal(problem)
	}
	a.issueState(now)
	a = roundTripAttempt(t, a, now, &limit, nil)
	if a.advance(start.Add(5*time.Second)) != 1 {
		t.Fatal("перестал работать таймер открытого вопроса")
	}
	a = roundTripAttempt(t, a, now, &limit, nil)
	if grade := a.answers[cmd.itemID]; !grade.answerLocked || grade.score != 999999999999 {
		t.Fatal("истечение срока потеряло ответ или блокировку")
	}
	if a.advance(start.Add(50*time.Second)) != 1 {
		t.Fatal("не обработан срок раздела")
	}
	a = roundTripAttempt(t, a, now, &limit, nil)
	if a.section != 1 || a.position != 0 || len(a.currentSection().questions) != 0 {
		t.Fatal("фоновая смена раздела открыла вопрос")
	}
	a.advance(start.Add(70 * time.Second))
	a = roundTripAttempt(t, a, now, &limit, nil)
	if a.result == nil || a.currentSection().reason != attemptTimeout {
		t.Fatal("пропущен общий тайм-аут после восстановления")
	}

	s.Test.Data.DeadlinePolicy = "hard"
	due := start.Add(5 * time.Second)
	a = newTestAttempt(v, start, &limit, &due)
	a.issueState(start)
	a = roundTripAttempt(t, a, start, &limit, &due)
	a.advance(due)
	a = roundTripAttempt(t, a, start, &limit, &due)
	if a.sections[0].reason != attemptDeadline || a.sections[0].questions[0].expired ||
		!a.sections[1].startedAt.IsZero() || a.result.sections[1].score != 0 {
		t.Fatal("совпавшие сроки обработаны в неверном порядке")
	}
}

func TestAttemptRestoreBackNavigation(t *testing.T) {
	s := storedSnapshot(t, 1)
	s.Test.Data.Navigation.AllowSkip = true
	s.Test.Data.Navigation.AllowBack = true
	s.Sections[0].Data.Navigation.AllowSkip = nil
	s.Sections[0].Data.Navigation.AllowBack = nil
	v, _ := storedVariant(t, s)
	now := attemptStartTime
	a := newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)
	for _, position := range []int{2, 1} {
		state, _ := a.issueState(now)
		cmd := moveStep(position, "null")
		cmd.itemID = state.Question.ItemID
		if problem := a.submit(cmd, now); problem != nil {
			t.Fatal(problem)
		}
	}
	a = roundTripAttempt(t, a, now, nil, nil)
	r, err := a.record(now, false)
	if err != nil {
		t.Fatal(err)
	}
	// Возврат определяется по открытию следующего вопроса даже без ответа на него.
	s.Test.Data.Navigation.AllowBack = false
	if _, err := r.restore(s, nil); err != errAttemptData {
		t.Fatalf("восстановлен запрещённый возврат к первому вопросу: %v", err)
	}
}

func TestAttemptRestoreBackWithoutSkip(t *testing.T) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation = testNavigation{Mode: "sequential", AllowBack: true}
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	s.Sections[0].Items[0].Question.Data.Settings.MaxAttempts = 2
	seconds := 5
	s.Sections[0].Items[1].Question.Data.Settings.TimeLimitSeconds = &seconds
	v, _ := storedVariant(t, s)
	now := attemptStartTime
	a := newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)
	step := func(cmd attemptCommand) {
		t.Helper()
		cmd.itemID = a.variant.sections[a.section].items[a.position].source.ID
		if problem := a.submit(cmd, now); problem != nil {
			t.Fatal(problem)
		}
		a.issueQuestion(now)
		a = roundTripAttempt(t, a, now, nil, nil)
	}
	reject := func(reason string, change func(*attemptRecord)) {
		t.Helper()
		r, err := a.record(now, true)
		if err != nil {
			t.Fatal(err)
		}
		change(r)
		if _, err := r.restore(s, nil); err != errAttemptData {
			t.Errorf("восстановлен недопустимый переход (%s): %v", reason, err)
		}
	}
	a.issueQuestion(now)
	step(answerStep(wrongChoice))
	step(moveStep(2, "null"))
	reject("возврат без ответа на второй вопрос", func(r *attemptRecord) {
		r.currentPosition = 1
	})

	now = now.Add(5 * time.Second)
	a.advance(now)
	step(moveStep(1, "null"))
	reject("таймер истёк уже после возврата", func(r *attemptRecord) {
		r.lastActivityAt = now.Add(-time.Microsecond)
	})
	step(answerStep(rightChoice))
	reject("единственная отправка первого ответа после открытия второго вопроса", func(r *attemptRecord) {
		r.questions[0].attemptsUsed = 1
	})
}

func TestAttemptRestoreOpeningOrder(t *testing.T) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	seconds := 5
	s.Sections[0].Items[1].Question.Data.Settings.TimeLimitSeconds = &seconds
	v, _ := storedVariant(t, s)
	now := attemptStartTime
	a := newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)
	a.issueState(now)
	// В свободном режиме второй вопрос можно впервые открыть после третьего.
	// При последовательном переходе его таймер уже должен был начаться.
	for _, position := range []int{3, 2} {
		now = now.Add(time.Second)
		cmd := moveStep(position, "null")
		cmd.itemID = a.variant.sections[0].items[a.position].source.ID
		if problem := a.submit(cmd, now); problem != nil {
			t.Fatal(problem)
		}
		a.issueState(now)
		a = roundTripAttempt(t, a, now, nil, nil)
		r, err := a.record(now, true)
		if err != nil {
			t.Fatal(err)
		}
		s.Test.Data.Navigation.Mode = "sequential"
		if _, err := r.restore(s, nil); err != errAttemptData {
			t.Errorf("восстановлена невозможная последовательная выдача при позиции %d: %v", position, err)
		}
		s.Test.Data.Navigation.Mode = "free"
	}
}

func TestAttemptOpeningBoundaries(t *testing.T) {
	start := attemptStartTime
	move := start.Add(5 * time.Second)
	later := move.Add(time.Microsecond)
	nav := testNavigation{Mode: "free", AllowSkip: true}
	rows := []attemptQuestionRecord{
		{startedAt: &start, answeredAt: &move}, {}, {startedAt: &move},
	}
	if !validQuestionOpenings(rows, nav) {
		t.Fatal("отклонён ответ в момент перехода через вопрос")
	}
	rows[0].answeredAt = &later
	if validQuestionOpenings(rows, nav) {
		t.Fatal("принят ответ после перехода через вопрос без права возврата")
	}
	nav.AllowBack = true
	if !validQuestionOpenings(rows, nav) {
		t.Fatal("отклонён ответ после разрешённого возврата")
	}
	nav.AllowSkip = false
	rows[0] = attemptQuestionRecord{startedAt: &start, expired: true, deadline: &move}
	rows = rows[:2]
	rows[1].startedAt = &move
	if !validQuestionOpenings(rows, nav) {
		t.Fatal("отклонён переход в момент истечения таймера")
	}
	rows[0].deadline = &later
	if validQuestionOpenings(rows, nav) {
		t.Fatal("принят запрещённый пропуск до истечения таймера")
	}
}

func TestAttemptRestoreSubmittedSection(t *testing.T) {
	s := storedSnapshot(t, 1)
	s.Test.Data.Navigation.AllowSkip = true
	s.Sections[0].Data.Navigation.AllowSkip = nil
	v, _ := storedVariant(t, s)
	now := attemptStartTime
	a := newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)
	state, _ := a.issueState(now)
	cmd := sectionStep(rightChoice)
	cmd.itemID = state.Question.ItemID
	if problem := a.submit(cmd, now); problem != nil {
		t.Fatal(problem)
	}
	a.issueState(now)
	a = roundTripAttempt(t, a, now, nil, nil)
	r, err := a.record(now, false)
	if err != nil {
		t.Fatal(err)
	}
	// При запрете пропуска нельзя было сдать раздел после первого ответа.
	s.Test.Data.Navigation.AllowSkip = false
	if _, err := r.restore(s, nil); err != errAttemptData {
		t.Fatalf("принят сданный раздел с пропущенными вопросами: %v", err)
	}
}

func TestAttemptStorageLegacy(t *testing.T) {
	s := storedSnapshot(t, 1)
	v, _ := storedVariant(t, s)
	start := attemptStartTime.In(time.FixedZone("MSK", 3*3600)).Add(987 * time.Nanosecond)
	a := newTestAttempt(v, start, s.Test.TimeLimitSeconds, nil)
	state, _ := a.issueState(start)
	cmd := attemptCommand{action: moveQuestion, itemID: state.Question.ItemID, answer: []byte(rightChoice), position: 2}
	if problem := a.submit(cmd, start); problem != nil {
		t.Fatal(problem)
	}
	a.issueState(start)
	r, err := a.record(start, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"legacy":true,"schema_version":1}`), &r.data); err != nil {
		t.Fatal(err)
	}
	first := &r.questions[0]
	first.data = bytes.Replace(first.data, []byte("{"), []byte(`{"attempts_used":0,"answer_locked":false,"time_expired":false,`), 1)
	first.answer = []byte(`{"option_id":"` + answerID1 + `","schema_version":1}`)
	restored, err := r.restore(s, nil)
	if err != nil || restored.position != 1 || restored.answers[cmd.itemID].answer.OptionID != answerID1 ||
		restored.sections[0].startedAt != attemptStartTime || !r.data.Legacy {
		t.Fatalf("не продолжена попытка схемы 012: %v", err)
	}
	next, err := restored.record(start, r.data.Legacy)
	if err != nil || !next.data.Legacy {
		t.Fatal("утрачен признак старой попытки")
	}
	if _, err := r.restore(s, new(int)); err != errAttemptData {
		t.Fatal("принят нулевой лимит времени")
	}
	r.effectiveDueAt = &attemptStartTime
	if _, err := r.restore(s, nil); err != errAttemptData {
		t.Fatal("принят запуск в момент окончания срока назначения")
	}
	r.effectiveDueAt = nil
	r.questions[0].data = []byte(`{"schema_version":1}`)
	if _, err := r.restore(s, s.Test.TimeLimitSeconds); err != errAttemptData {
		t.Fatal("утраченный порядок подменён новым")
	}
}

func TestAttemptDataRejectsInvalidDocuments(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"schema_version":1}`, `{"schema_version":1,"sections":null}`,
		`{"schema_version":1,"legacy":false,"sections":[]}`,
		`{"schema_version":2,"sections":[]}`, `{"schema_version":1,"sections":[],"sections":[]}`,
		`{"schema_version":1,"legacy":true,"sections":[{}]}`,
		`{"schema_version":1,"sections":[],"results":[{"section_id":"` + answerID1 + `","score":0,"max_score":1,"score_percent":0}]}`,
		`{"schema_version":1,"sections":[],"secret":"Эталон"}`,
	} {
		var data attemptData
		if err := json.Unmarshal([]byte(raw), &data); err != errAttemptData || strings.Contains(err.Error(), "Эталон") {
			t.Fatalf("ожидался безопасный отказ при чтении %s: %v", raw, err)
		}
	}
}

func TestAttemptRejectsCorruptState(t *testing.T) {
	s := storedSnapshot(t, 3)
	v, _ := storedVariant(t, s)
	start := attemptStartTime
	now := start.Add(time.Second)
	limit := s.Test.TimeLimitSeconds
	a := newTestAttempt(v, start, limit, nil)
	state, _ := a.issueState(start)
	cmd := attemptCommand{action: submitAnswer, itemID: state.Question.ItemID, answer: []byte(wrongChoice)}
	if problem := a.submit(cmd, now); problem != nil {
		t.Fatal(problem)
	}
	a = roundTripAttempt(t, a, now, limit, nil)
	check := func(name string, change func(*attemptRecord)) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			record, err := a.record(now, false)
			if err != nil {
				t.Fatal(err)
			}
			change(record)
			if restored, err := record.restore(s, limit); err != errAttemptData || restored != nil {
				t.Fatalf("ожидался безопасный отказ при восстановлении: %v", err)
			}
		})
	}
	check("Version", func(r *attemptRecord) { r.data.SchemaVersion = 2 })
	check("Count", func(r *attemptRecord) { r.issuedCount-- })
	check("Section", func(r *attemptRecord) { r.currentSectionID = answerID1 })
	check("Position", func(r *attemptRecord) { r.currentPosition = 4 })
	check("Unissued", func(r *attemptRecord) { r.currentPosition = 3 })
	check("TestDeadline", func(r *attemptRecord) { r.expiresAt = nil })
	check("SectionStart", func(r *attemptRecord) { r.sectionStartedAt = now })
	check("SectionDeadline", func(r *attemptRecord) { r.sectionDeadline = nil })
	check("AfterSection", func(r *attemptRecord) { r.lastActivityAt = *r.sectionDeadline })
	check("LaterSection", func(r *attemptRecord) { r.questions[3].startedAt = &now })
	check("LaterAnswer", func(r *attemptRecord) { r.questions[2].attemptsUsed = 1 })
	check("ResultBeforeCompletion", func(r *attemptRecord) { r.data.Results = []attemptSectionResult{{}} })
	for name, change := range map[string]func(*attemptQuestionRecord){
		"LostAnswer":    func(q *attemptQuestionRecord) { q.answer = nil },
		"JSONNull":      func(q *attemptQuestionRecord) { q.answer = []byte("null") },
		"AnswerVersion": func(q *attemptQuestionRecord) { q.answer = []byte(`{"schema_version":2}`) },
		"WrongKind":     func(q *attemptQuestionRecord) { q.answer = []byte(`{"schema_version":1,"text":"Эталон"}`) },
		"WrongID": func(q *attemptQuestionRecord) {
			q.answer = []byte(`{"schema_version":1,"option_id":"` + answerID3 + `"}`)
		},
		"Correct": func(q *attemptQuestionRecord) { q.correct = nil },
		"FalseGrade": func(q *attemptQuestionRecord) {
			q.answer = bytes.Replace(q.answer, []byte(answerID2), []byte(answerID1), 1)
		},
		"Score":     func(q *attemptQuestionRecord) { *q.score++ },
		"Counter":   func(q *attemptQuestionRecord) { q.attemptsUsed = 0 },
		"OverLimit": func(q *attemptQuestionRecord) { q.attemptsUsed = 3 },
		"Lock":      func(q *attemptQuestionRecord) { q.locked = true },
		"Unopened":  func(q *attemptQuestionRecord) { q.startedAt = nil },
		"Time":      func(q *attemptQuestionRecord) { q.answeredAt = attemptTimestamp(start.Add(-time.Microsecond)) },
		"Premature": func(q *attemptQuestionRecord) { q.startedAt = attemptTimestamp(start.Add(-time.Microsecond)) },
		"Deadline":  func(q *attemptQuestionRecord) { q.deadline = &now },
		"Expired":   func(q *attemptQuestionRecord) { q.expired, q.locked = true, true },
	} {
		check(name, func(r *attemptRecord) { change(&r.questions[0]) })
	}
	if problem := a.submit(cmd, now); problem != nil {
		t.Fatal(problem)
	}
	a = roundTripAttempt(t, a, now, limit, nil)
	if grade := a.answers[cmd.itemID]; grade.attemptsUsed != 2 || !grade.answerLocked || grade.score != 0 {
		t.Fatal("исчерпание лимита не сохранилось")
	}
	check("Unlock", func(r *attemptRecord) { r.questions[0].locked = false })
	a.advance(start.Add(2 * time.Minute))
	a = roundTripAttempt(t, a, now, limit, nil)
	check("MissingSection", func(r *attemptRecord) { r.data.Sections = r.data.Sections[1:] })
	check("SectionTime", func(r *attemptRecord) { r.data.Sections[0].FinishedAt = now })
	check("FinishReason", func(r *attemptRecord) { r.finishReason = attemptSubmitted })
	check("MissingResult", func(r *attemptRecord) { r.data.Results = nil })
	check("SectionScore", func(r *attemptRecord) { r.data.Results[0].Score = "0.0001" })
	check("SectionPercent", func(r *attemptRecord) { r.data.Results[0].ScorePercent = "0.001" })
	check("Diagnostic", func(r *attemptRecord) { r.data.Results[1].IsPassed = new(bool) })
	check("Unanswered", func(r *attemptRecord) { r.questions[1].score = nil })
}

func TestAttemptRejectsLateAnswer(t *testing.T) {
	s := storedSnapshot(t, 2)
	seconds := 5
	s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	v, _ := storedVariant(t, s)
	start := attemptStartTime
	limit := s.Test.TimeLimitSeconds
	a := newTestAttempt(v, start, limit, nil)
	state, _ := a.issueState(start)
	now := start.Add(5 * time.Second)
	cmd := attemptCommand{action: moveQuestion, itemID: state.Question.ItemID, answer: []byte(rightChoice), position: 2}
	if problem := a.submit(cmd, now.Add(-time.Microsecond)); problem != nil {
		t.Fatal(problem)
	}
	a.issueState(now)
	a.advance(now)
	a = roundTripAttempt(t, a, now, limit, nil)
	r, err := a.record(now, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*attemptQuestionRecord){
		func(q *attemptQuestionRecord) { q.answeredAt = &now },
		func(q *attemptQuestionRecord) { q.expired, q.locked = false, false },
		func(q *attemptQuestionRecord) { q.deadline = nil },
	} {
		first := r.questions[0]
		change(&r.questions[0])
		if _, err := r.restore(s, limit); err != errAttemptData {
			t.Fatal("принято нарушение срока ответа")
		}
		r.questions[0] = first
	}
}
