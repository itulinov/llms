package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestUnknownConditionDoesNotMatch(t *testing.T) {
	// Даже при совпадении операндов неизвестный оператор нельзя
	// интерпретировать как неявное условие версии 1.
	if textOperator("unknown").matches("книга", "книга") {
		t.Fatal("неизвестный текстовый оператор засчитал ответ")
	}
	value := questionDecimal(0)
	answer := numericalAnswer{Operator: "unknown", Value: &value}
	if answer.matches(value) {
		t.Fatal("неизвестный числовой оператор засчитал ответ")
	}
}

func TestQuestionTextConditions(t *testing.T) {
	const document = `{"schema_version":2,"answers":[
		{"id":"` + answerID1 + `","text":"  Город\nМосква  ","operator":"eq"},
		{"id":"` + answerID2 + `","text":"  Город\nМосква  ","operator":"contains"}],
		"settings":{"max_attempts":1,"time_limit_seconds":null},"grading":{"case_sensitive":false,"trim_spaces":true},
		"hint":"","feedback":{"correct":"","incorrect":"","explanation":""},"comment":""}`
	data := roundTripQuestionData(t, questionGapFill, document, document)
	for i, op := range []textOperator{textEqual, textContains} {
		a, ok := data.Answers[i].(*textCondition)
		if !ok || a.Operator != op || a.Text != "  Город\nМосква  " {
			t.Fatalf("потерян оператор или исходный текст эталона %d", i)
		}
	}
}

func TestQuestionTextConditionDuplicates(t *testing.T) {
	const original = " \u00a0Straße\nΣ  "
	const duplicate = "Допустимый ответ повторяется"
	for _, tc := range []struct {
		name, first, second, text, grading, message string
	}{
		{"equal", "eq", "eq", "STRASSE\nς", `{}`, duplicate},
		{"contains", "contains", "contains", "strasse\nσ", `{}`, duplicate},
		{"different operators", "eq", "contains", "STRASSE\nς", `{}`, ""},
		{"case", "contains", "contains", "STRASSE\nς", `{"case_sensitive":true}`, ""},
		{"spaces", "contains", "contains", "Straße\nΣ", `{"trim_spaces":false}`, ""},
		{"inner spaces", "contains", "contains", "Straße  Σ", `{}`, ""},
		{"line break", "eq", "eq", "Straße Σ", `{}`, ""},
		{"empty", "contains", "contains", "", `{}`, "Заполните текст ответа"},
		{"blank", "eq", "contains", " \t\n\u2003", `{"trim_spaces":false}`, "Заполните текст ответа"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers := fmt.Sprintf(`{"id":%q,"operator":%q,"text":%q},{"id":%q,"operator":%q,"text":%q}`,
				answerID1, tc.first, original, answerID2, tc.second, tc.text)
			in := validationInputV2(questionGapFill, answers, `,"grading":`+tc.grading)
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				if status == questionActive && tc.message != "" {
					checkQuestionValidation(t, in, "data.answers[1].text", tc.message)
					continue
				}
				data := checkQuestionValidation(t, in, "", "")
				if data.Answers[0].(*textCondition).Text != original || data.Answers[1].(*textCondition).Text != tc.text {
					t.Fatal("Проверка изменила исходные тексты эталонов")
				}
			}
		})
	}
}

func TestQuestionNumericalConditions(t *testing.T) {
	const doc = `{"schema_version":2,"answers":[{"id":"` + answerID1 + `","operator":"%s","value":-0.000001%s}],
		"settings":{"max_attempts":1,"time_limit_seconds":null},"grading":{},
		"hint":"","feedback":{"correct":"","incorrect":"","explanation":""},"comment":""}`
	for _, tc := range []struct {
		operator numericalOperator
		extra    string
	}{
		{numberEqual, ""}, {numberGreater, ""}, {numberLess, ""},
		{numberGreaterEqual, ""}, {numberLessEqual, ""},
		{numberRange, `,"upper_bound":999999999.999999`},
		{numberTolerance, `,"tolerance":0`},
	} {
		t.Run(string(tc.operator), func(t *testing.T) {
			raw := fmt.Sprintf(doc, tc.operator, tc.extra)
			data := roundTripQuestionData(t, questionNumerical, raw, raw)
			a := data.Answers[0].(*numericalAnswer)
			if a.Operator != tc.operator || a.Value == nil || *a.Value != -1 {
				t.Fatalf("потерян оператор или значение: %+v", a)
			}
			if tc.operator == numberRange && (a.UpperBound == nil || *a.UpperBound != maxQuestionDecimal) {
				t.Fatal("потеряна точность верхней границы")
			}
		})
	}
}

func TestQuestionNumericalConditionBounds(t *testing.T) {
	const inverted = "Верхняя граница не может быть меньше нижней"
	for _, tc := range []struct{ fields, field, message string }{
		{`"operator":"range","value":-999999999.999999,"upper_bound":999999999.999999`, "", ""},
		{`"operator":"range","value":-1.000001,"upper_bound":-1`, "", ""},
		{`"operator":"range","value":0,"upper_bound":0`, "", ""},
		{`"operator":"range","value":-1,"upper_bound":-1.000001`, "upper_bound", inverted},
		{`"operator":"range","value":999999999.999999,"upper_bound":999999999.999998`, "upper_bound", inverted},
		{`"operator":"range","value":0,"upper_bound":1000000000`, "upper_bound", errQuestionDecimal.Error()},
		{`"operator":"range","value":0,"upper_bound":0.0000001`, "upper_bound", errQuestionDecimal.Error()},
		{`"operator":"gt","value":-1000000000`, "value", errQuestionDecimal.Error()},
		{`"operator":"tolerance","value":-1,"tolerance":0`, "", ""},
		{`"operator":"tolerance","value":0,"tolerance":999999999.999999`, "", ""},
		{`"operator":"tolerance","value":0,"tolerance":-0.000001`, "tolerance", "Допуск не может быть отрицательным"},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			in := validationInputV2(questionNumerical, `{"id":"`+answerID1+`",`+tc.fields+`}`, "")
			field := ""
			if tc.field != "" {
				field = "data.answers[0]." + tc.field
				rejectQuestionData(t, in.Type, string(in.Data), "question_validation_failed", field)
			}
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				checkQuestionValidation(t, in, field, tc.message)
			}
		})
	}
}

func TestQuestionNumericalConditionDuplicates(t *testing.T) {
	const duplicate = "Числовое условие повторяется"
	for _, tc := range []struct{ first, second, message string }{
		{`"operator":"eq","value":0`, `"operator":"eq","value":-0`, duplicate},
		{`"operator":"gt","value":1`, `"operator":"gt","value":1.000000`, duplicate},
		{`"operator":"lt","value":-1`, `"operator":"lt","value":-10e-1`, duplicate},
		{`"operator":"gte","value":1e-6`, `"operator":"gte","value":0.000001`, duplicate},
		{`"operator":"lte","value":1`, `"operator":"lte","value":1`, duplicate},
		{`"operator":"gt","value":1`, `"operator":"gte","value":1`, ""},
		{`"operator":"lt","value":1`, `"operator":"lte","value":1`, ""},
		{`"operator":"eq","value":1`, `"operator":"tolerance","value":1,"tolerance":0`, ""},
		{`"operator":"range","value":1,"upper_bound":3`, `"operator":"range","value":1.0,"upper_bound":3e0`, duplicate},
		{`"operator":"range","value":1,"upper_bound":3`, `"operator":"range","value":1,"upper_bound":3.000001`, ""},
		{`"operator":"range","value":1,"upper_bound":3`, `"operator":"range","value":2,"upper_bound":4`, ""},
		{`"operator":"range","value":1,"upper_bound":3`, `"operator":"tolerance","value":1,"tolerance":3`, ""},
		{`"operator":"tolerance","value":1,"tolerance":0.1`, `"operator":"tolerance","value":1,"tolerance":0.100001`, ""},
		{`"operator":"tolerance","value":1,"tolerance":0.1`, `"operator":"tolerance","value":1.0,"tolerance":1e-1`,
			"Числовое значение с таким допуском уже есть"},
	} {
		t.Run(tc.second, func(t *testing.T) {
			answers := fmt.Sprintf(`{"id":%q,%s},{"id":%q,%s}`, answerID1, tc.first, answerID2, tc.second)
			in := validationInputV2(questionNumerical, answers, "")
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				if status == questionActive && tc.message != "" {
					checkQuestionValidation(t, in, "data.answers[1].value", tc.message)
				} else {
					checkQuestionValidation(t, in, "", "")
				}
			}
		})
	}
}

func TestQuestionUnfinishedConditions(t *testing.T) {
	const document = `{"schema_version":2,"answers":[
		{"id":"` + answerID1 + `","operator":"eq","value":null},
		{"id":"` + answerID2 + `","operator":"range","value":null,"upper_bound":null},
		{"id":"` + answerID3 + `","operator":"tolerance","value":0,"tolerance":null}],
		"settings":{"max_attempts":1,"time_limit_seconds":null},"grading":{},
		"hint":"","feedback":{"correct":"","incorrect":"","explanation":""},"comment":""}`
	withoutOperands := strings.NewReplacer(`,"value":null`, "", `,"upper_bound":null`, "", `,"tolerance":null`, "")
	roundTripQuestionData(t, questionNumerical, withoutOperands.Replace(document), document)
	roundTripQuestionData(t, questionNumerical, document, document)
}

func TestQuestionIncompatibleConditions(t *testing.T) {
	for _, tc := range []struct {
		version      int
		kind         questionType
		fields, path string
	}{
		{1, questionGapFill, `"operator":"eq"`, "operator"},
		{1, questionNumerical, `"operator":"tolerance"`, "operator"},
		{1, questionNumerical, `"upper_bound":null`, "upper_bound"},
		{2, questionMultipleChoice, `"operator":"eq"`, "operator"},
		{2, questionMultipleResponse, `"operator":"eq"`, "operator"},
		{2, questionOrder, `"operator":"eq"`, "operator"},
		{2, questionMatchItem, `"left":{"id":"` + answerID2 + `","operator":"eq"}`, "left.operator"},
		{2, questionGapFill, `"text":"текст"`, "operator"},
		{2, questionGapFill, `"operator":null`, "operator"},
		{2, questionGapFill, `"operator":"gt"`, "operator"},
		{2, questionGapFill, `"operator":"EQ"`, "operator"},
		{2, questionGapFill, `"operator":"eq","operator":"contains"`, "operator"},
		{2, questionGapFill, `"operator":"eq","text":null`, "text"},
		{2, questionGapFill, `"operator":"contains","value":null`, "value"},
		{2, questionNumerical, `"value":0,"tolerance":1`, "operator"},
		{2, questionNumerical, `"operator":""`, "operator"},
		{2, questionNumerical, `"operator":"contains"`, "operator"},
		{2, questionNumerical, `"operator":1`, "operator"},
		{2, questionNumerical, `"operator":"eq","text":""`, "text"},
		{2, questionNumerical, `"operator":"gt","tolerance":null`, "tolerance"},
		{2, questionNumerical, `"operator":"lt","upper_bound":1`, "upper_bound"},
		{2, questionNumerical, `"operator":"range","tolerance":0`, "tolerance"},
		{2, questionNumerical, `"operator":"tolerance","upper_bound":null`, "upper_bound"},
		{2, questionNumerical, `"operator":"range","upper_bound":"1"`, "upper_bound"},
		{2, questionNumerical, `"operator":"range","upper_bound":1e-7`, "upper_bound"},
		{2, questionNumerical, `"operator":"range","upper_bound":1,"upper_bound":1`, "upper_bound"},
		{2, questionNumerical, `"operator":"range","future":true`, "future"},
	} {
		raw := fmt.Sprintf(`{"schema_version":%d,"answers":[{"id":"%s",%s}]}`, tc.version, answerID1, tc.fields)
		rejectQuestionData(t, tc.kind, raw, "question_validation_failed", "data.answers[0]."+tc.path)
	}
	for _, tc := range []struct{ second, field string }{
		{`{"operator":"eq","text":"Б"}`, "id"},
		{`{"id":"` + strings.ToUpper(answerID1) + `","operator":"eq","text":"Б"}`, "id"},
		{`{"id":"` + answerID2 + `","text":"Б"}`, "operator"},
	} {
		raw := `{"schema_version":2,"answers":[{"id":"` + answerID1 + `","operator":"contains","text":"А"},` + tc.second + `]}`
		rejectQuestionData(t, questionGapFill, raw, "question_validation_failed", "data.answers[1]."+tc.field)
	}
}
