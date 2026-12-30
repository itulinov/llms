package main

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"testing"
)

func playerVariant(t *testing.T) *testVariant {
	t.Helper()
	s := variantSnapshot(t)
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	for _, section := range s.Sections {
		for _, item := range section.Items {
			item.Question.Data.Feedback = questionFeedback{Correct: "Верно!", Incorrect: "Ошибка!"}
		}
	}
	return resultVariant(t, s)
}

func checkPlayerSecrets(t *testing.T, raw []byte, solutions, feedback bool) {
	t.Helper()
	forbidden := []string{
		`"data":`, `"comment":`, `"grading":`, `"case_sensitive":`, `"trim_spaces":`, `"correct_order":`, `"shuffle_answers":`,
		`"settings":`, `"extra":`, `"question_id":`, `"default_points":`, `"effective_points":`,
		`"assignment_id":`, `"attempt_id":`, `"credited_attempt_id":`, `"request_id":`, `"request_hash":`,
		`"expected_revision":`, `"accepted_revision":`, `"accepted_attempt_id":`,
		`"grading_scale":`, `"passing_percent":`, `"passing_points":`, `"passing_mode":`,
		`"attempts":`, `"result_policy":`, `"allow_after_pass":`, "Заметка", "Заголовок", "Литература",
	}
	if !solutions {
		forbidden = append(forbidden, `"is_correct":`, `"correct_answers":`, `"correct_conditions":`, `"operator":`,
			`"upper_bound":`, `"tolerance":`, `"pairs":`, `"ordered_ids":`, "Эталон", "-999999999.999999")
	}
	if !solutions || !feedback {
		forbidden = append(forbidden, `"explanation":`, "Ответ приведён")
	}
	if !feedback {
		forbidden = append(forbidden, `"feedback":`, "Верно!", "Ошибка!", "Пропущено")
	}
	for _, secret := range forbidden {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("в выдаче обнаружено %s: %s", secret, raw)
		}
	}
}

func TestPlayerState(t *testing.T) {
	v := playerVariant(t)
	first, second := v.sections[0].items, v.sections[1].items
	answers := testAnswers{
		first[0].source.ID:  *checkTestGrade(t, &first[0], `{"option_id":"`+answerID2+`"}`, false),
		first[1].source.ID:  {},
		second[0].source.ID: *checkTestGrade(t, &second[0], `{"value":0}`, true),
	}
	checkBuilderJSON(t, stateForPlayer(v, answers, 1, 0), `{
		"name":" Основы ",
		"display":{"show_section_name":true,"show_progress":true,"show_question_number":true,"show_timer":false},
		"navigation":{"mode":"free","allow_back":true,"allow_skip":true},
		"section_number":2,"sections_count":2,"section_name":"Ещё раздел","section_instructions":"",
		"position":1,"section_answered":[true,false,false],
		"question_number":4,"questions_count":6,"answered_count":2,
		"question":{"item_id":"`+second[0].source.ID+`","type":"numerical_fill_in_blank","content":"  Формулировка\nвопроса  "},
		"answer":{"value":0}
	}`)
	v.snapshot.Test.Data.Display.ShowSectionName = false
	for i, section := range v.sections {
		for j := range section.items {
			item := &section.items[j]
			state := stateForPlayer(v, answers, i, j)
			raw := builderJSON(t, state)
			checkPlayerSecrets(t, raw, false, false)
			for _, key := range []string{"score", "max_score", "score_percent", "grade", "is_passed", "section_name", "completion_message"} {
				if bytes.Contains(raw, []byte(`"`+key+`":`)) {
					t.Fatalf("лишнее поле %s в состоянии: %s", key, raw)
				}
			}
			legacyNav := section.navigation
			legacyNav.ShowQuestionMap = nil
			if state.SectionInstructions != section.source.Data.Instructions || state.Navigation != legacyNav ||
				state.Answer != answers[item.source.ID].answer || state.Position != j+1 || state.QuestionNumber != i*3+j+1 {
				t.Fatalf("изменилось состояние вопроса: %s", raw)
			}
			q := state.Question
			if q.ItemID != item.source.ID || q.Type != item.source.Question.Type ||
				!slices.Equal(q.Options, item.options) || !slices.Equal(q.Left, item.left) || !slices.Equal(q.Right, item.right) {
				t.Fatalf("потерян UUID или порядок выданных элементов: %s", raw)
			}
			if q.Type == questionMultipleResponse {
				if q.MaxChoices == nil || *q.MaxChoices != 2 {
					t.Fatal("не выдано ограничение выбора")
				}
			} else if q.MaxChoices != nil {
				t.Fatalf("ограничение выбора у %s", q.Type)
			}
		}
	}
}

func TestPlayerQuestionMap(t *testing.T) {
	show, hide := true, false
	s := variantSnapshotV3(t, false)
	for _, tc := range []struct {
		mode     string
		parent   *bool
		override *string
		section  *bool
		wantMode string
		wantMap  bool
	}{
		{"free", nil, nil, nil, "free", true},
		{"sequential", nil, nil, nil, "sequential", false},
		{"free", nil, ptr("sequential"), nil, "sequential", false},
		{"sequential", nil, ptr("free"), nil, "free", true},
		{"free", &show, ptr("sequential"), nil, "sequential", true},
		{"sequential", &hide, ptr("free"), nil, "free", false},
		{"free", &show, nil, &hide, "free", false},
		{"sequential", &hide, nil, &show, "sequential", true},
	} {
		s.Test.Data.Navigation = testNavigation{Mode: tc.mode, ShowQuestionMap: tc.parent}
		s.Sections[0].Data.Navigation = testNavigationOverrides{Mode: tc.override, ShowQuestionMap: tc.section}
		before := builderJSON(t, s)
		v := resultVariant(t, s)
		nav := stateForPlayer(v, nil, 0, 0).Navigation
		if nav.Mode != tc.wantMode || nav.ShowQuestionMap == nil || *nav.ShowQuestionMap != tc.wantMap {
			t.Errorf("тест %s, раздел %s: ожидалась видимость %t, получено %s", tc.mode, tc.wantMode, tc.wantMap, builderJSON(t, nav))
		}
		if !bytes.Equal(before, builderJSON(t, s)) {
			t.Fatal("вычисление навигации изменило настройки снимка")
		}
	}
}

func TestPlayerPlacementAttempts(t *testing.T) {
	s := variantSnapshotV3(t, true)
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount, first.OrderMode = "all", nil, "sequential"
	v := resultVariant(t, s)
	for i, limit := range []int{2, 1, 73, 1, 1, 1} {
		state := stateForPlayer(v, nil, i/3, i%3)
		raw := builderJSON(t, state)
		checkPlayerSecrets(t, raw, false, false)
		if bytes.Contains(raw, []byte("max_answer_attempts")) {
			t.Fatalf("раскрыты настройки размещения: %s", raw)
		}
		if limit == 1 {
			if state.Question.MaxAttempts != 0 || state.AttemptsUsed != nil || state.AttemptsRemaining != nil || state.AnswerLocked != nil {
				t.Errorf("лишние счётчики у вопроса %d: %s", i+1, raw)
			}
		} else {
			checkAttempts(t, previewOutput{State: &state}, limit, 0, false)
		}
	}
}

func TestPlayerResultSettings(t *testing.T) {
	t.Run("V1", func(t *testing.T) {
		checkPlayerResultSettings(t, playerVariant(t), 0, 0)
	})
	t.Run("V2", func(t *testing.T) {
		s := newAttemptFixture(t, 3).snapshot
		for _, section := range s.Sections {
			for _, item := range section.Items {
				data := item.Question.Data
				data.Hint = ptr("Подсказка")
				data.Feedback = questionFeedback{
					Correct: "Верно!", Incorrect: "Ошибка!", Explanation: ptr("Ответ приведён в учебнике"),
				}
			}
		}
		checkPlayerResultSettings(t, resultVariant(t, s), 2, 6)
	})
}

func playerResultSettings(mask int) testResults {
	return testResults{
		ShowResult: mask&1 != 0, ShowPoints: mask&2 != 0, ShowPercent: mask&4 != 0,
		ShowGrade: mask&8 != 0, ShowCorrectAnswers: mask&16 != 0, ShowFeedback: mask&32 != 0,
	}
}

func TestPlayerAssignmentResultSettings(t *testing.T) {
	f := newPreviewFixture(t)
	s := variantSnapshotV3(t, false)
	s.Test.Data.PassingMode, s.Test.PassingPercent = "none", nil
	s.Test.Data.RequireAllSections = false
	s.Sections = s.Sections[:1]
	section := &s.Sections[0]
	section.SelectionMode, section.SelectionCount = "all", nil
	section.Items = section.Items[2:] // Текстовый вопрос версии 2 с объяснением.
	one := 1
	section.Items[0].MaxAnswerAttempts, section.Items[0].EffectiveMaxAnswerAttempts = &one, one
	f.snapshot = s

	for mask := range 64 {
		settings := playerResultSettings(mask)
		s.Test.Data.Results = settings
		start := f.ok(t, previewStart)
		check := func(body string, final bool) previewOutput {
			t.Helper()
			w := f.post(body)
			out := questionResult[previewOutput](t, w, 200)
			if out.Assignment.IsFinal != final || out.Assignment.CanStartNext == final {
				t.Fatal("настройки результата изменили доступность повторного прохождения")
			}
			raw := w.Body.Bytes()
			solutions := final && settings.ShowResult && settings.ShowCorrectAnswers
			feedback := final && settings.ShowResult && settings.ShowFeedback
			checkPlayerSecrets(t, raw, solutions, feedback)
			if !settings.ShowResult {
				fields := questionResult[map[string]json.RawMessage](t, w, 200)
				checkBuilderJSON(t, fields["result"], `{"completion_message":"Готово"}`)
				if len(fields) != 5 || fields["credited_result"] != nil {
					t.Fatalf("лишние данные при скрытом результате: %s", raw)
				}
				return out
			}
			credit := out.CreditedResult
			if credit == nil || credit.AttemptNumber != 1 || credit.playerTotals != out.Result.playerTotals ||
				credit.IsPassed != nil || (credit.Score != "") != settings.ShowPoints ||
				(credit.MaxScore != "") != settings.ShowPoints || (credit.ScorePercent != "") != settings.ShowPercent ||
				(credit.Grade != "") != settings.ShowGrade || len(out.Result.Sections) != 0 || (len(credit.Sections) != 0) != final {
				t.Fatalf("неверная сводка диагностического теста при настройках %+v: %s", settings, raw)
			}
			for _, field := range []struct {
				key   string
				allow bool
			}{
				{`"review":`, solutions || feedback}, {`"feedback":`, feedback},
				{`"answer":`, solutions}, {`"correct_conditions":`, solutions}, {"Учебник", solutions},
				{`"explanation":`, solutions && feedback},
			} {
				if bytes.Contains(raw, []byte(field.key)) != field.allow {
					t.Fatalf("неверная видимость %s при настройках %+v: %s", field.key, settings, raw)
				}
			}
			return out
		}
		done := check(previewSubmit(start, "finish", `{"text":"Мой ответ"}`), false)
		check(previewState(start.PreviewID), false)
		final := check(previewAction(done, "finalize"), true)
		check(previewState(start.PreviewID), true)
		if w := f.post(previewClose(final)); w.Code != 204 {
			t.Fatal("не удалось закрыть предпросмотр", w.Code)
		}
	}
}

func checkPlayerResultSettings(t *testing.T, v *testVariant, conditions, explanations int) {
	t.Helper()
	first := v.sections[0].items
	answers := testAnswers{
		first[0].source.ID: *checkTestGrade(t, &first[0], `{"option_id":"`+answerID1+`"}`, true),
		first[2].source.ID: *checkTestGrade(t, &first[2], `{"text":"Другой ответ"}`, false),
	}
	result := calculateTestResult(v, answers)
	for mask := range 64 {
		settings := playerResultSettings(mask)
		v.snapshot.Test.Data.Results = settings
		out := resultForPlayer(v, answers, result)
		if !settings.ShowResult {
			checkBuilderJSON(t, out, `{"completion_message":"Готово"}`)
			continue
		}
		raw := builderJSON(t, out)
		checkPlayerSecrets(t, raw, settings.ShowCorrectAnswers, settings.ShowFeedback)
		count := func(key string, enabled bool, n int) {
			t.Helper()
			if !enabled {
				n = 0
			}
			if got := bytes.Count(raw, []byte(`"`+key+`":`)); got != n {
				t.Fatalf("настройки %+v: %s встречается %d раз вместо %d: %s", settings, key, got, n, raw)
			}
		}
		count("score", settings.ShowPoints, 3)
		count("max_score", settings.ShowPoints, 3)
		count("score_percent", settings.ShowPercent, 3)
		count("grade", settings.ShowGrade, 1)
		count("is_passed", true, 2)
		count("review", settings.ShowCorrectAnswers || settings.ShowFeedback, 2)
		count("hint", false, 0)
		count("max_attempts", false, 0)
		count("correct_answers", settings.ShowCorrectAnswers, 6-conditions)
		count("correct_conditions", settings.ShowCorrectAnswers, conditions)
		count("explanation", settings.ShowCorrectAnswers && settings.ShowFeedback, explanations)
		count("answer", settings.ShowCorrectAnswers, 6)
		count("is_correct", settings.ShowCorrectAnswers, 6)
		count("feedback", settings.ShowFeedback, 6)
		if out.CompletionMessage != "Готово" || !*out.IsPassed || settings.ShowGrade && out.Grade != "Зачёт" {
			t.Fatalf("неверный итог при настройках %+v: %s", settings, raw)
		}
		if settings.ShowFeedback {
			review := out.Sections[0].Review
			if review[0].Feedback != "Верно!" || review[1].Feedback != "Пропущено" || review[2].Feedback != "Ошибка!" {
				t.Fatalf("обратная связь: %s", raw)
			}
		}
	}
}

func TestPlayerHiddenResultMessage(t *testing.T) {
	v := playerVariant(t)
	data := &v.snapshot.Test.Data
	data.Results.ShowResult = false
	result := calculateTestResult(v, nil)
	for _, message := range []string{"", " \n\t "} {
		data.CompletionMessage = message
		checkBuilderJSON(t, resultForPlayer(v, nil, result), `{"completion_message":"Тест завершён."}`)
	}
	data.CompletionMessage = " Спасибо! "
	checkBuilderJSON(t, resultForPlayer(v, nil, result), `{"completion_message":" Спасибо! "}`)
}

func TestPlayerDiagnosticResult(t *testing.T) {
	s := variantSnapshotV3(t, true)
	s.Test.Data.PassingMode, s.Test.PassingPercent = "none", nil
	s.Test.Data.RequireAllSections = false
	s.Test.Data.Display.ShowSectionName = false
	s.Test.Data.Results = defaultTestData().Results
	zero := testNumber("0")
	first := &s.Sections[0]
	first.Data.PassingMode, first.PassingPercent, first.PassingPoints = "points", nil, &zero
	v := resultVariant(t, s)
	result := calculateTestResult(v, nil)
	checkBuilderJSON(t, resultForPlayer(v, nil, result), `{
		"completion_message":"Готово","score":0.0000,"max_score":100000039.5059,
		"score_percent":0.00,"grade":"Повторить",
		"sections":[
			{"is_passed":true,"score":0.0000,"max_score":100000009.8764,"score_percent":0.00},
			{"score":0.0000,"max_score":29.6295,"score_percent":0.00}
		]
	}`)
	s.Test.Data.Results = testResults{ShowResult: true}
	checkBuilderJSON(t, resultForPlayer(v, nil, result),
		`{"completion_message":"Готово","sections":[{"is_passed":true},{}]}`)
	s.Test.Data.Results.ShowResult = false
	checkBuilderJSON(t, resultForPlayer(v, nil, result), `{"completion_message":"Готово"}`)
}

func TestPlayerResultNumbers(t *testing.T) {
	v := playerVariant(t)
	data := &v.snapshot.Test.Data
	data.GradingScale.Enabled = false
	data.Display.ShowSectionName = false
	data.Results = defaultTestData().Results
	checkBuilderJSON(t, resultForPlayer(v, nil, calculateTestResult(v, nil)), `{
		"completion_message":"Готово","is_passed":false,"score":0.0000,
		"max_score":100000049.3824,"score_percent":0.00,
		"sections":[
			{"is_passed":false,"score":0.0000,"max_score":100000019.7529,"score_percent":0.00},
			{"score":0.0000,"max_score":29.6295,"score_percent":0.00}
		]
	}`)
	threshold := testNumber("75")
	score := calculateTestScore(74999, 100000, &threshold, nil, testGradingScale{})
	checkBuilderJSON(t, scoreForPlayer(score, data.Results),
		`{"is_passed":false,"score":7.4999,"max_score":10.0000,"score_percent":75.00}`)
	score = calculateTestScore(math.MaxInt64-1, math.MaxInt64, nil, nil, testGradingScale{})
	checkBuilderJSON(t, scoreForPlayer(score, data.Results),
		`{"score":922337203685477.5806,"max_score":922337203685477.5807,"score_percent":100.00}`)
}

func TestPlayerCorrectAnswers(t *testing.T) {
	v := playerVariant(t)
	// Порядок хранения не должен подменять correct_order.
	slices.Reverse(v.sections[1].items[2].source.Question.Data.Answers)
	text := v.sections[0].items[2].source.Question.Data
	text.Answers = append(text.Answers, &textCondition{questionElement: questionElement{ID: answerID2}, Text: "Второй"})
	before := builderJSON(t, v.snapshot)
	out := resultForPlayer(v, nil, calculateTestResult(v, nil))
	for i, section := range v.sections {
		for j := range section.items {
			item := &section.items[j]
			review := out.Sections[i].Review[j]
			if review.ItemID != item.source.ID || review.Answer != nil || review.IsCorrect != nil {
				t.Fatalf("при пропуске неверный разбор: %s", builderJSON(t, review))
			}
			n := 1
			if review.Type == questionGapFill || review.Type == questionNumerical {
				n = 2
			}
			if len(review.CorrectAnswers) != n {
				t.Fatalf("%s: ожидалось %d эталонов", review.Type, n)
			}
			for _, answer := range review.CorrectAnswers {
				checkTestGrade(t, item, string(builderJSON(t, answer)), true)
			}
		}
	}
	checkBuilderJSON(t, out.Sections[1].Review[0].CorrectAnswers, `[{"value":-999999999.999999},{"value":0}]`)
	checkBuilderJSON(t, out.Sections[0].Review[2].CorrectAnswers, `[{"text":"  Эталон  с пробелами "},{"text":"Второй"}]`)
	if !bytes.Equal(before, builderJSON(t, v.snapshot)) {
		t.Fatal("разбор изменил исходный снимок")
	}
}

func TestPlayerMixedReview(t *testing.T) {
	s := newAttemptFixture(t, 3).snapshot
	legacy := variantSnapshot(t)
	// В одном снимке проверяем обе версии каждого типа ввода.
	first := s.Sections[0].Items
	first[0].Question.Type, first[0].Question.Data = questionGapFill, legacy.Sections[0].Items[2].Question.Data
	first[1].Question.Type, first[1].Question.Data = questionNumerical, legacy.Sections[1].Items[0].Question.Data
	v := resultVariant(t, s)
	text := &v.sections[0].items[2]
	number := &v.sections[1].items[0]
	answers := testAnswers{
		text.source.ID:   *checkTestGrade(t, text, `{"text":"Мой ответ"}`, false),
		number.source.ID: *checkTestGrade(t, number, `{"value":0}`, true),
	}
	before := builderJSON(t, s)
	out := resultForPlayer(v, answers, calculateTestResult(v, answers))
	review := out.Sections[0].Review
	checkBuilderJSON(t, review[0].playerSolution, `{"answer":null,"is_correct":null,
		"correct_answers":[{"text":"  Эталон  с пробелами "}]}`)
	checkBuilderJSON(t, review[1].playerSolution, `{"answer":null,"is_correct":null,
		"correct_answers":[{"value":-999999999.999999},{"value":0}]}`)
	checkBuilderJSON(t, review[2], `{
		"item_id":"`+text.source.ID+`","type":"gap_fill","content":"  Формулировка\nвопроса  ",
		"answer":{"text":"Мой ответ"},"is_correct":false,"feedback":"Нет",
		"correct_conditions":[{"operator":"contains","text":"  Книг\nдля чтения  "},{"operator":"eq","text":"Учебник"}],
		"explanation":" Ответ приведён\nв предисловии "
	}`)
	checkBuilderJSON(t, out.Sections[1].Review[0], `{
		"item_id":"`+number.source.ID+`","type":"numerical_fill_in_blank","content":"  Формулировка\nвопроса  ",
		"answer":{"value":0},"is_correct":true,
		"correct_conditions":[{"operator":"range","value":-24.560001,"upper_bound":999999999.999999},
			{"operator":"tolerance","value":-50,"tolerance":0.000007}]
	}`)
	if !bytes.Equal(before, builderJSON(t, s)) {
		t.Fatal("разбор изменил смешанный снимок")
	}
}

func TestPlayerNumericalConditions(t *testing.T) {
	v := playerVariant(t)
	item := &v.sections[1].items[0]
	for _, fields := range []string{
		`"operator":"eq","value":0`, `"operator":"gt","value":10`, `"operator":"lt","value":-0.000001`,
		`"operator":"gte","value":-999999999.999999`, `"operator":"lte","value":999999999.999999`,
		`"operator":"range","value":-1,"upper_bound":0`, `"operator":"tolerance","value":0,"tolerance":0`,
	} {
		in := validationInputV2(questionNumerical, `{"id":"`+answerID1+`",`+fields+`}`, "")
		item.source.Question.Data = checkQuestionValidation(t, in, "", "")
		review := reviewForPlayer(item, gradedAnswer{}, v.snapshot.Test.Data.Results)
		checkBuilderJSON(t, review.playerSolution, `{"answer":null,"is_correct":null,"correct_conditions":[{`+fields+`}]}`)
	}
}
