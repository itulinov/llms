package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Выдаём все шесть вопросов со сдвигом вариантов. В множественном
// выборе есть два верных варианта и один лишний.
func gradingItems(t *testing.T) map[questionType]*variantItem {
	t.Helper()
	s := variantSnapshot(t)
	first := &s.Sections[0]
	first.SelectionMode, first.SelectionCount = "all", nil
	multi := first.Items[1].Question.Data
	multi.Answers = append(multi.Answers, &choiceAnswer{
		textAnswer: textAnswer{questionElement: questionElement{ID: answerID3}, Text: "Сосна"},
	})
	*multi.Settings.ShuffleAnswers = true
	s, problem := parseTestSnapshot(builderJSON(t, s))
	if problem != nil {
		t.Fatal(problem)
	}
	v, problem := buildTestVariant(s, rotateVariant)
	if problem != nil {
		t.Fatal(problem)
	}
	items := make(map[questionType]*variantItem)
	for _, section := range v.sections {
		for i := range section.items {
			item := &section.items[i]
			items[item.source.Question.Type] = item
		}
	}
	return items
}

func checkTestGrade(t *testing.T, item *variantItem, raw string, correct bool) *gradedAnswer {
	t.Helper()
	input := json.RawMessage(raw)
	grade, problem := gradeTestAnswer(item, item.source.ID, input)
	if problem != nil || grade == nil || grade.answer == nil || grade.correct == nil {
		t.Fatalf("%s: ожидался принятый ответ, получено %+v, ошибка %v", raw, grade, problem)
	}
	var score int64
	if correct {
		score = item.maxPoints
	}
	if *grade.correct != correct || grade.score != score {
		t.Fatalf("%s: получено %t, %d, ожидалось %t, %d", raw, *grade.correct, grade.score, correct, score)
	}
	clear(input)
	return grade
}

func checkInvalidAnswer(t *testing.T, item *variantItem, id, raw, field string) {
	t.Helper()
	grade, problem := gradeTestAnswer(item, id, json.RawMessage(raw))
	if grade != nil || problem == nil || problem.Code != "test_validation_failed" || problem.Field != field {
		t.Fatalf("%s: ожидалась ошибка в %s, получено %+v, ошибка %v", raw, field, grade, problem)
	}
}

func answerIDs(key string, ids ...string) string {
	raw, _ := json.Marshal(ids)
	return fmt.Sprintf(`{"%s":%s}`, key, raw)
}

func TestGradingAnswers(t *testing.T) {
	items := gradingItems(t)
	if items[questionMultipleChoice].maxPoints != 999_999_999_999 || items[questionOrder].maxPoints != 98_765 {
		t.Fatal("ожидались переопределённые и наследуемые баллы")
	}
	for _, tc := range []struct {
		kind    questionType
		raw     string
		correct bool
	}{
		{questionMultipleChoice, `{"option_id":"` + answerID1 + `"}`, true},
		{questionMultipleChoice, `{"option_id":"` + answerID2 + `"}`, false},
		{questionMultipleResponse, answerIDs("option_ids", answerID2, answerID1), true},
		{questionMultipleResponse, answerIDs("option_ids", answerID1), false},
		{questionMultipleResponse, answerIDs("option_ids", answerID3, answerID2), false},
		{questionGapFill, `{"text":"  Эталон  с пробелами "}`, true},
		{questionGapFill, `{"text":"Эталон  с пробелами"}`, false},
		{questionNumerical, `{"value":0}`, true},
		{questionNumerical, `{"value":0.000001}`, false},
		{questionOrder, answerIDs("ordered_ids", answerID1, answerID2), true},
		{questionOrder, answerIDs("ordered_ids", answerID2, answerID1), false},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			grade := checkTestGrade(t, items[tc.kind], tc.raw, tc.correct)
			checkBuilderJSON(t, grade.answer, tc.raw)
		})
	}
	multi := items[questionMultipleResponse]
	all := answerIDs("option_ids", answerID1, answerID2, answerID3)
	checkInvalidAnswer(t, multi, multi.source.ID, all, "answer.option_ids")
	multi.source.Question.Data.Settings.MaxChoices = nil
	checkTestGrade(t, multi, all, false)
}

func TestGradingSkipAndPlacement(t *testing.T) {
	for kind, item := range gradingItems(t) {
		t.Run(string(kind), func(t *testing.T) {
			grade, problem := gradeTestAnswer(item, item.source.ID, []byte(" \nnull\t"))
			if problem != nil || grade == nil || *grade != (gradedAnswer{}) {
				t.Fatalf("пропуск: %+v, ошибка %v", grade, problem)
			}
			checkBuilderJSON(t, grade.answer, "null")
			for _, id := range []string{"", "123", item.source.QuestionID, snapshotTestID} {
				checkInvalidAnswer(t, item, id, "null", "item_id")
			}
			for _, raw := range []string{"", "null {}", "[]", "false", "\xff"} {
				checkInvalidAnswer(t, item, item.source.ID, raw, "answer")
			}
		})
	}
}

func TestGradingText(t *testing.T) {
	item := gradingItems(t)[questionGapFill]
	data := item.source.Question.Data
	data.Answers = append(data.Answers, &textCondition{questionElement: questionElement{ID: answerID2}, Text: " Straße  Ёж "})
	for _, tc := range []struct {
		sensitive, trim bool
		text            string
		correct         bool
	}{
		{true, false, " Straße  Ёж ", true},
		{true, false, " Straße  ёж ", false},
		{true, true, "\tStraße  Ёж\u00a0", true},
		{true, true, "STRASSE  Ёж", false},
		{false, false, " STRASSE  ёЖ ", true},
		{false, false, "STRASSE  ёж", false},
		{false, true, "\n STRASSE  ёж", true},
		{false, true, "текст STRASSE  ёж", false},
		{false, true, "STRASSE ёж", false},
		{false, true, "STRASSE\tЁж", false},
	} {
		data.Grading = questionGrading{CaseSensitive: &tc.sensitive, TrimSpaces: &tc.trim}
		raw := string(builderJSON(t, map[string]string{"text": tc.text}))
		grade := checkTestGrade(t, item, raw, tc.correct)
		checkBuilderJSON(t, grade.answer, raw)
	}
}

func TestGradingTextConditionsV2(t *testing.T) {
	item := gradingItems(t)[questionGapFill]
	const answers = `{"id":"` + answerID1 + `","operator":"eq","text":"  Книга "},
		{"id":"` + answerID2 + `","operator":"contains","text":" Straße  .*\nЁж "}`
	for _, tc := range []struct {
		sensitive, trim bool
		text            string
		correct         bool
	}{
		{false, true, "\tКНИГА\u00a0", true},
		{false, true, "Моя книга", false},
		{true, true, "книга", false},
		{true, false, "  Книга ", true},
		{true, false, "Книга", false},
		{false, true, "До:STRASSE  .*\nёж!\n", true},
		{false, true, "До:STRASSE  текст\nёж!", false},
		{false, true, "STRASSE .*\nёж", false},
		{false, true, "STRASSE  .* ёж", false},
		{false, false, "До:STRASSE  .*\nёж!", false},
		{false, false, "До STRASSE  .*\nёж после", true},
		{true, true, "До:STRASSE  .*\nЁж!", false},
		{true, true, "До:Straße  .*\nЁж!", true},
	} {
		extra := fmt.Sprintf(`,"grading":{"case_sensitive":%t,"trim_spaces":%t}`, tc.sensitive, tc.trim)
		in := validationInputV2(questionGapFill, answers, extra)
		item.source.Question.Data = checkQuestionValidation(t, in, "", "")
		before := builderJSON(t, item.source)
		raw := string(builderJSON(t, map[string]string{"text": tc.text}))
		grade := checkTestGrade(t, item, raw, tc.correct)
		checkBuilderJSON(t, grade.answer, raw)
		if !bytes.Equal(before, builderJSON(t, item.source)) {
			t.Fatal("Проверка изменила исходные эталоны")
		}
	}
	checkInvalidAnswer(t, item, item.source.ID, `{"text":" \n\t "}`, "answer.text")
	checkInvalidAnswer(t, item, item.source.ID, `{"text":"\u0085"}`, "answer.text")
	checkTestGrade(t, item, `{"text":"\ufeff"}`, false)
	checkInvalidAnswer(t, item, item.source.ID, `{"text":"Книга","operator":"eq"}`, "answer.operator")
}

func TestGradingNumerical(t *testing.T) {
	item := gradingItems(t)[questionNumerical]
	data := item.source.Question.Data
	// Крайнее отрицательное значение и нулевой допуск взяты из снимка.
	for _, tc := range []struct {
		number  string
		correct bool
	}{
		{"-999999999.999999", true}, {"-999999999.999998", true}, {"-999999999.999997", false},
		{"999999999.999999", false}, {"-0", true}, {"-1e-6", false},
	} {
		checkTestGrade(t, item, `{"value":`+tc.number+`}`, tc.correct)
	}

	// Интервалы пересекаются. Сравнение по обеим границам включительное.
	input := validationInput(questionNumerical,
		`{"id":"`+answerID1+`","value":-0.1,"tolerance":0.2},
		 {"id":"`+answerID2+`","value":0.25,"tolerance":0.200001}`, "")
	data.Answers = checkQuestionValidation(t, input, "", "").Answers
	for _, tc := range []struct {
		number  string
		correct bool
	}{
		{"-0.300001", false}, {"-0.3", true}, {"-0.299999", true}, {"0.05", true},
		{"0.1", true}, {"0.450001", true}, {"450001e-6", true}, {"0.450002", false},
	} {
		checkTestGrade(t, item, `{"value":`+tc.number+`}`, tc.correct)
	}
	for _, number := range []string{"null", "true", `"0"`, `""`, "0.0000001", "1e-7", "1e9999", "-1000000000", "1000000000"} {
		checkInvalidAnswer(t, item, item.source.ID, `{"value":`+number+`}`, "answer.value")
	}
}

func TestGradingNumericalConditionsV2(t *testing.T) {
	item := gradingItems(t)[questionNumerical]
	for _, tc := range []struct {
		operator, operands string
		accepted, rejected []string
	}{
		{"eq", `"value":-10`, []string{"-10", "-1e1"}, []string{"-10.000001", "-9.999999"}},
		{"gt", `"value":-10`, []string{"-9.999999"}, []string{"-10", "-10.000001"}},
		{"lt", `"value":-10`, []string{"-10.000001"}, []string{"-10", "-9.999999"}},
		{"gte", `"value":-10`, []string{"-10", "-9.999999"}, []string{"-10.000001"}},
		{"lte", `"value":-10`, []string{"-10.000001", "-10"}, []string{"-9.999999"}},
		{"range", `"value":-0.1,"upper_bound":0.2`, []string{"-0.1", "0", "0.2"}, []string{"-0.100001", "0.200001"}},
		{"range", `"value":999999999.999999,"upper_bound":999999999.999999`,
			[]string{"999999999.999999"}, []string{"999999999.999998"}},
		{"tolerance", `"value":-0.1,"tolerance":0.2`, []string{"-0.3", "-0.1", "0.1"}, []string{"-0.300001", "0.100001"}},
		{"tolerance", `"value":0,"tolerance":0`, []string{"-0"}, []string{"-1e-6", "1e-6"}},
		{"tolerance", `"value":-999999999.999999,"tolerance":999999999.999999`,
			[]string{"-999999999.999999", "0"}, []string{"0.000001", "999999999.999999"}},
	} {
		t.Run(tc.operator, func(t *testing.T) {
			answers := fmt.Sprintf(`{"id":%q,"operator":%q,%s}`, answerID1, tc.operator, tc.operands)
			in := validationInputV2(questionNumerical, answers, "")
			item.source.Question.Data = checkQuestionValidation(t, in, "", "")
			for _, number := range tc.accepted {
				checkTestGrade(t, item, `{"value":`+number+`}`, true)
			}
			for _, number := range tc.rejected {
				checkTestGrade(t, item, `{"value":`+number+`}`, false)
			}
		})
	}
	checkInvalidAnswer(t, item, item.source.ID, `{"value":0.0000001}`, "answer.value")
	checkInvalidAnswer(t, item, item.source.ID, `{"value":0,"operator":"gt"}`, "answer.operator")
}

func TestGradingMissingToleranceV1(t *testing.T) {
	item := gradingItems(t)[questionNumerical]
	in := validationInput(questionNumerical, `{"id":"`+answerID1+`","value":-1}`, "")
	checkQuestionValidation(t, in, "data.answers[0].tolerance", "Заполните допуск")
	// При чтении старого документа без проверки статуса допуск равен нулю.
	data, problem := parseQuestionData(in.Type, in.Data)
	if problem != nil {
		t.Fatal(problem)
	}
	item.source.Question.Data = data
	checkTestGrade(t, item, `{"value":-1}`, true)
	checkTestGrade(t, item, `{"value":-0.999999}`, false)
}

func TestGradingMatch(t *testing.T) {
	item := gradingItems(t)[questionMatchItem]
	answers := item.source.Question.Data.Answers
	first, second := answers[0].(*matchAnswer), answers[1].(*matchAnswer)
	first.Right.Text, second.Right.Text = " Российская  Федерация ", "РОССИЙСКАЯ\tфедерация"
	item.prepareAnswers(rotateVariant)
	pairs := func(p ...testAnswerPair) string {
		return string(builderJSON(t, testAnswer{Pairs: p}))
	}
	a := testAnswerPair{first.Left.ID, first.Right.ID}
	b := testAnswerPair{second.Left.ID, second.Right.ID}
	swapped := pairs(testAnswerPair{a.LeftID, b.RightID}, testAnswerPair{b.LeftID, a.RightID})
	for _, raw := range []string{pairs(b, a), swapped} {
		grade := checkTestGrade(t, item, raw, true)
		checkBuilderJSON(t, grade.answer, raw)
	}

	for _, tc := range []struct {
		raw, field string
	}{
		{pairs(a), "answer.pairs"},
		{pairs(a, b, b), "answer.pairs"},
		{pairs(a, testAnswerPair{strings.ToUpper(a.LeftID), b.RightID}), "answer.pairs[1].left_id"},
		{pairs(a, testAnswerPair{b.LeftID, strings.ToUpper(a.RightID)}), "answer.pairs[1].right_id"},
		{pairs(a, testAnswerPair{b.RightID, b.LeftID}), "answer.pairs[1].left_id"},
		{pairs(a, testAnswerPair{b.LeftID, second.ID}), "answer.pairs[1].right_id"},
		{pairs(a, testAnswerPair{b.LeftID, "123"}), "answer.pairs[1].right_id"},
		{`{"pairs":[null]}`, "answer.pairs[0]"},
		{`{"pairs":[{"left_id":"` + a.LeftID + `"}]}`, "answer.pairs[0].right_id"},
		{strings.Replace(swapped, `"left_id":`, `"left_id":"x","left_id":`, 1), "answer.pairs[0].left_id"},
		{strings.Replace(swapped, `"left_id":`, `"text":"текст","left_id":`, 1), "answer.pairs[0].text"},
	} {
		checkInvalidAnswer(t, item, item.source.ID, tc.raw, tc.field)
	}

	second.Right.Text = "Другая страна"
	item.prepareAnswers(rotateVariant)
	checkTestGrade(t, item, swapped, false)
	checkTestGrade(t, item, pairs(b, a), true)
}

func TestGradingInvalidAnswers(t *testing.T) {
	items := gradingItems(t)
	for _, tc := range []struct {
		kind       questionType
		raw, field string
	}{
		{questionMultipleChoice, `{}`, "option_id"},
		{questionMultipleChoice, `{"option_id":null}`, "option_id"},
		{questionMultipleChoice, `{"option_id":"` + answerID3 + `"}`, "option_id"},
		{questionMultipleChoice, `{"option_id":"` + answerID1 + `","option_ids":[]}`, "option_ids"},
		{questionMultipleChoice, `{"option_id":"` + answerID1 + `","is_correct":true}`, "is_correct"},
		{questionMultipleChoice, `{"option_id":"` + answerID1 + `","points":10}`, "points"},
		{questionMultipleResponse, `{"option_ids":[]}`, "option_ids"},
		{questionMultipleResponse, `{"option_ids":[null]}`, "option_ids[0]"},
		{questionMultipleResponse, answerIDs("option_ids", answerID1, strings.ToUpper(answerID1)), "option_ids[1]"},
		{questionMultipleResponse, answerIDs("option_ids", answerID3, snapshotTestID), "option_ids[1]"},
		{questionGapFill, `{"text":""}`, "text"},
		{questionGapFill, `{"text":" \t "}`, "text"},
		{questionGapFill, `{"text":"a\u0000"}`, "text"},
		{questionGapFill, `{"text":123}`, "text"},
		{questionGapFill, `{"text":"a","text":"b"}`, "text"},
		{questionGapFill, `{"text":"a","Text":null}`, "Text"},
		{questionGapFill, `{"text":"a","type":"gap_fill"}`, "type"},
		{questionGapFill, `{"text":"a","grading":{}}`, "grading"},
		{questionNumerical, `{"value":0,"tolerance":1}`, "tolerance"},
		{questionNumerical, `{"value":0,"answers":[]}`, "answers"},
		{questionOrder, `{"ordered_ids":[]}`, "ordered_ids"},
		{questionOrder, answerIDs("ordered_ids", answerID1), "ordered_ids"},
		{questionOrder, answerIDs("ordered_ids", answerID2, answerID1, answerID3), "ordered_ids"},
		{questionOrder, answerIDs("ordered_ids", answerID2, answerID2), "ordered_ids[1]"},
		{questionOrder, answerIDs("ordered_ids", answerID2, answerID3), "ordered_ids[1]"},
		{questionOrder, `{"ordered_ids":[],"correct_order":1}`, "correct_order"},
	} {
		item := items[tc.kind]
		checkInvalidAnswer(t, item, item.source.ID, tc.raw, "answer."+tc.field)
	}
	unknown := items[questionGapFill]
	unknown.source.Question.Type = "unsupported"
	checkInvalidAnswer(t, unknown, unknown.source.ID, "{}", "answer")
}

func TestGradingIsolation(t *testing.T) {
	items := gradingItems(t)
	item := items[questionMultipleResponse]
	item.source.ID = strings.ToUpper(answerID3)
	before := builderJSON(t, item.source)
	raw := answerIDs("option_ids", strings.ToUpper(answerID1), answerID2)
	grade, problem := gradeTestAnswer(item, answerID3, []byte(raw))
	if problem != nil || grade.correct == nil || !*grade.correct {
		t.Fatalf("разный регистр UUID: %+v, ошибка %v", grade, problem)
	}
	checkInvalidAnswer(t, item, items[questionMultipleChoice].source.ID, raw, "item_id")
	checkInvalidAnswer(t, item, item.source.ID, answerIDs("option_ids", answerID1, answerID1), "answer.option_ids[1]")
	checkTestGrade(t, item, answerIDs("option_ids", answerID3), false)
	checkBuilderJSON(t, grade.answer, answerIDs("option_ids", answerID1, answerID2))
	if !bytes.Equal(before, builderJSON(t, item.source)) || !reflect.DeepEqual(item.options, gradingItems(t)[questionMultipleResponse].options) {
		t.Fatal("проверка ответа изменила снимок или выданные варианты")
	}
}
