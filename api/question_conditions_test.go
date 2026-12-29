package main

import (
	"fmt"
	"strings"
	"testing"
)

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
