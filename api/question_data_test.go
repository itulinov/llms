package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	answerID1 = "41fb819c-57dd-4f2c-8102-c5ffadb51592"
	answerID2 = "06c2fdf4-50e1-4b9e-852d-372355b38308"
	answerID3 = "82ac229c-3471-4810-a5cb-c5d139549780"

	gapDocumentV2 = `{"schema_version":2,"answers":[
		{"id":"` + answerID1 + `","text":"  Книг\nдля чтения  ","operator":"contains"},
		{"id":"` + answerID2 + `","text":"Учебник","operator":"eq"}],
		"settings":{"max_attempts":73,"time_limit_seconds":481},
		"grading":{"case_sensitive":true,"trim_spaces":false},
		"hint":" Сверьтесь\nс оглавлением ","feedback":{"correct":"Да","incorrect":"Нет",
		"explanation":" Ответ приведён\nв предисловии "},"comment":"Литература"}`
	numericDocumentV2 = `{"schema_version":2,"answers":[
		{"id":"` + answerID1 + `","operator":"range","value":-24.560001,"upper_bound":999999999.999999},
		{"id":"` + answerID2 + `","operator":"tolerance","value":-50,"tolerance":0.000007}],
		"settings":{"max_attempts":3,"time_limit_seconds":null},"grading":{},
		"hint":"","feedback":{"correct":"","incorrect":"","explanation":""},"comment":""}`
)

func roundTripQuestionData(t *testing.T, kind questionType, raw, expected string) *questionData {
	t.Helper()
	data, problem := parseQuestionData(kind, []byte(raw))
	if problem != nil {
		t.Fatal(problem)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	checkQuestionJSON(t, encoded, expected)
	reloaded, problem := parseQuestionData(kind, encoded)
	if problem != nil || !reflect.DeepEqual(data, reloaded) {
		t.Fatalf("повторное чтение %s: %#v, ошибка %v", encoded, reloaded, problem)
	}
	return data
}

// Сравниваем и десятичную запись, не преобразуя числа в float64.
func checkQuestionJSON(t *testing.T, encoded []byte, expected string) {
	t.Helper()
	decodeJSON := func(s string) any {
		t.Helper()
		var value any
		decoder := json.NewDecoder(strings.NewReader(s))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if !reflect.DeepEqual(decodeJSON(string(encoded)), decodeJSON(expected)) {
		t.Fatalf("получено %s, ожидалось %s", encoded, expected)
	}
}

func TestQuestionDataREADME(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	// Те же блоки json question читает tests/questions.test.mjs.
	examples := regexp.MustCompile("(?ms)^```json question\\r?\\n(.+?)^```\\r?$")
	var types []questionType
	for i, match := range examples.FindAllStringSubmatch(string(readme), -1) {
		req := httptest.NewRequest("POST", questionsPath, strings.NewReader(match[1]))
		var in questionUpdateInput
		if problem := decodeQuestion(req, &in); problem != nil {
			t.Fatalf("пример %d в README.md: %v", i+1, problem)
		}
		types = append(types, in.Type)
		t.Run(string(in.Type), func(t *testing.T) {
			if _, problem := validateActiveQuestion(in.questionInput); problem != nil {
				t.Fatal(problem)
			}
			raw := string(in.Data)
			roundTripQuestionData(t, in.Type, raw, raw)
		})
	}
	slices.Sort(types)
	want := []questionType{questionGapFill, questionMatchItem, questionMultipleChoice,
		questionMultipleResponse, questionNumerical, questionOrder}
	if !slices.Equal(types, want) {
		t.Fatalf("в README.md нужен один пример каждого типа, получено %v", types)
	}
}

func readmeQuestionV2(t *testing.T, name string) snapshotQuestion {
	t.Helper()
	raw := readmeTestExamples(t, "question-v2", name)[name]
	req := httptest.NewRequest("POST", questionsPath, strings.NewReader(string(raw)))
	var in questionUpdateInput
	if problem := decodeQuestion(req, &in); problem != nil {
		t.Fatal(problem)
	}
	data, problem := validateActiveQuestion(in.questionInput)
	if problem != nil {
		t.Fatal(problem)
	}
	if data.SchemaVersion != 2 {
		t.Fatalf("в примере %s ожидалась версия 2", name)
	}
	roundTripQuestionData(t, in.Type, string(in.Data), string(in.Data))
	return snapshotQuestion{questionFields: in.questionFields, Data: data}
}

func TestQuestionDataV2README(t *testing.T) {
	for _, tc := range []struct {
		name           string
		valid, invalid []string
	}{
		{"text", []string{`{"text":"километр"}`, `{"text":" М "}`, `{"text":"термометр"}`}, []string{`{"text":"см"}`}},
		{"number", []string{`{"value":5}`, `{"value":10}`, `{"value":20.000001}`},
			[]string{`{"value":10.000001}`, `{"value":20.000002}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := readmeQuestionV2(t, tc.name)
			item := variantItem{source: &snapshotItem{ID: snapshotTestID, Question: q}, maxPoints: 10000}
			for _, answer := range tc.valid {
				checkTestGrade(t, &item, answer, true)
			}
			for _, answer := range tc.invalid {
				checkTestGrade(t, &item, answer, false)
			}
		})
	}
}

func TestQuestionDataRoundTrip(t *testing.T) {
	const choice = `{"id":"` + answerID1 + `","text":"  Москва\n<b>РФ</b>  ","is_correct":true}`
	const pair = `{"id":"` + answerID1 + `","left":{"id":"` + answerID2 + `","text":"Казань"},
		"right":{"id":"` + answerID3 + `","text":"Россия"}}`
	for _, tc := range []struct {
		kind                      questionType
		answer, settings, grading string
	}{
		{questionMultipleChoice, choice, `{"shuffle_answers":false}`, `{}`},
		{questionMultipleResponse, choice, `{"shuffle_answers":true,"max_choices":2}`, `{}`},
		{questionGapFill, `{"id":"` + answerID1 + `","text":" А  Б "}`, `{}`, `{"case_sensitive":true,"trim_spaces":false}`},
		{questionNumerical, `{"id":"` + answerID1 + `","value":-1.234567,"tolerance":0.000001}`, `{}`, `{}`},
		{questionMatchItem, pair, `{}`, `{}`},
		{questionOrder, `{"id":"` + answerID1 + `","text":"**Первый**","correct_order":1}`, `{}`, `{}`},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			raw := fmt.Sprintf(`{"schema_version":1,"answers":[%s],"settings":%s,"grading":%s,
				"feedback":{"correct":"Да!","incorrect":"Нет.\nЕщё раз"},"comment":" <p>Текст</p> "}`,
				tc.answer, tc.settings, tc.grading)
			roundTripQuestionData(t, tc.kind, raw, raw)

			answer := tc.answer
			switch tc.kind {
			case questionGapFill:
				answer = strings.TrimSuffix(answer, "}") + `,"operator":"contains"}`
			case questionNumerical:
				answer = strings.TrimSuffix(answer, "}") + `,"operator":"tolerance"}`
			}
			settings := withAttemptSettings(tc.settings, `"max_attempts":3,"time_limit_seconds":60`)
			v2 := fmt.Sprintf(`{"schema_version":2,"answers":[%s],"settings":%s,"grading":%s,
				"hint":" Первая строка\nВторая ","feedback":{"correct":"Да!","incorrect":"Нет.\nЕщё раз",
				"explanation":" Решение\nпо шагам "},"comment":" <p>Текст</p> "}`, answer, settings, tc.grading)
			roundTripQuestionData(t, tc.kind, v2, v2)
		})
	}
}

func withAttemptSettings(settings, fields string) string {
	if settings == "{}" {
		return "{" + fields + "}"
	}
	return strings.TrimSuffix(settings, "}") + "," + fields + "}"
}

func TestQuestionDataDefaults(t *testing.T) {
	for _, tc := range []struct {
		kind              questionType
		settings, grading string
	}{
		{questionMultipleChoice, `{"shuffle_answers":false}`, `{}`},
		{questionMultipleResponse, `{"shuffle_answers":false,"max_choices":null}`, `{}`},
		{questionGapFill, `{}`, `{"case_sensitive":false,"trim_spaces":true}`},
		{questionNumerical, `{}`, `{}`},
		{questionMatchItem, `{}`, `{}`},
		{questionOrder, `{}`, `{}`},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			expected := fmt.Sprintf(`{"schema_version":1,"answers":[],"settings":%s,"grading":%s,
				"feedback":{"correct":"","incorrect":""},"comment":""}`, tc.settings, tc.grading)
			roundTripQuestionData(t, tc.kind, `{"schema_version":1}`, expected)

			settings := withAttemptSettings(tc.settings, `"max_attempts":1,"time_limit_seconds":null`)
			expected = fmt.Sprintf(`{"schema_version":2,"answers":[],"settings":%s,"grading":%s,
				"hint":"","feedback":{"correct":"","incorrect":"","explanation":""},"comment":""}`, settings, tc.grading)
			roundTripQuestionData(t, tc.kind, `{"schema_version":2}`, expected)
		})
	}
	roundTripQuestionData(t, questionNumerical,
		`{"schema_version":1,"answers":[{"id":"`+answerID1+`"}],"feedback":{"correct":"Да"}}`,
		`{"schema_version":1,"answers":[{"id":"`+answerID1+`","value":null,"tolerance":0}],
			"settings":{},"grading":{},"feedback":{"correct":"Да","incorrect":""},"comment":""}`)
}

func TestQuestionDataVersionFields(t *testing.T) {
	for _, tc := range []struct {
		version      int
		fields, path string
	}{
		{1, `"hint":""`, "hint"},
		{1, `"feedback":{"explanation":""}`, "feedback.explanation"},
		{1, `"settings":{"max_attempts":1}`, "settings.max_attempts"},
		{1, `"settings":{"time_limit_seconds":null}`, "settings.time_limit_seconds"},
		{2, `"schema_version":1`, "schema_version"},
		{2, `"hint":"А","hint":"Б"`, "hint"},
		{2, `"hint":null`, "hint"},
		{2, `"hint":"\u0000"`, "hint"},
		{2, `"Hint":"текст"`, "Hint"},
		{2, `"feedback":{"explanation":null}`, "feedback.explanation"},
		{2, `"feedback":{"explanation":{}}`, "feedback.explanation"},
		{2, `"feedback":{"explanation":"А","explanation":"Б"}`, "feedback.explanation"},
		{2, `"feedback":{"hint":""}`, "feedback.hint"},
		{2, `"settings":{"max_attempts":null}`, "settings.max_attempts"},
		{2, `"settings":{"max_attempts":1.5}`, "settings.max_attempts"},
		{2, `"settings":{"max_attempts":1,"max_\u0061ttempts":2}`, "settings.max_attempts"},
		{2, `"settings":{"time_limit_seconds":"3"}`, "settings.time_limit_seconds"},
		{2, `"settings":{"time_limit_seconds":false}`, "settings.time_limit_seconds"},
		{2, `"settings":{"time_limit_seconds":null,"time_limit_seconds":1}`, "settings.time_limit_seconds"},
		{2, `"settings":{"max_choices":1}`, "settings.max_choices"},
		{2, `"grading":{"operator":"eq"}`, "grading.operator"},
	} {
		raw := fmt.Sprintf(`{"schema_version":%d,%s}`, tc.version, tc.fields)
		rejectQuestionData(t, questionGapFill, raw, "question_validation_failed", "data."+tc.path)
	}
	rejectQuestionData(t, "unknown", `{"schema_version":2}`, "question_invalid_type", "type")
}

func TestQuestionDataNumbers(t *testing.T) {
	const doc = `{"schema_version":1,"answers":[{"id":"` + answerID1 + `","value":%s,"tolerance":%s}],
		"settings":{},"grading":{},"feedback":{"correct":"","incorrect":""},"comment":""}`
	for _, tc := range []struct {
		value, tolerance, wantValue, wantTolerance string
		millionths                                 int64
	}{
		{"-999999999.999999", "0", "-999999999.999999", "0", -999999999999999},
		{"999999999.999999", "999999999.999999", "999999999.999999", "999999999.999999", 999999999999999},
		{"0", "null", "0", "null", 0},
		{"-0.000000", "0.5", "0", "0.5", 0},
		{"null", "null", "null", "null", 0},
		{"0.500000", "0.000001", "0.5", "0.000001", 500000},
		{"-1E-6", "5e-1", "-0.000001", "0.5", -1},
		{"999999999999999e-6", "1.2345678e+1", "999999999.999999", "12.345678", 999999999999999},
	} {
		t.Run(tc.value, func(t *testing.T) {
			data := roundTripQuestionData(t, questionNumerical, fmt.Sprintf(doc, tc.value, tc.tolerance),
				fmt.Sprintf(doc, tc.wantValue, tc.wantTolerance))
			answer := data.Answers[0].(*numericalAnswer)
			if tc.value != "null" && (answer.Value == nil || int64(*answer.Value) != tc.millionths) {
				t.Fatalf("ожидалось %d миллионных", tc.millionths)
			}
		})
	}
}

func rejectQuestionData(t *testing.T, kind questionType, raw, code, field string) {
	t.Helper()
	data, problem := parseQuestionData(kind, []byte(raw))
	if data != nil || problem == nil || problem.Code != code || problem.Field != field || problem.Message == "" {
		t.Fatalf("%s %s: получено %#v, ошибка %#v, ожидалось %s (%s)", kind, raw, data, problem, code, field)
	}
}

func TestQuestionDataInvalidNumbers(t *testing.T) {
	for _, field := range []string{"value", "tolerance"} {
		values := []string{"1000000000", "0.0000001", "0.5000000", "1e-7", "1e9", "1e2147483647",
			"1e-2147483648", "1e99999999999999999999", `"0.5"`, "true", "[]", "{}"}
		if field == "value" {
			values = append(values, "-1000000000", "-999999999.9999991")
		} else {
			values = append(values, "-0.000001")
		}
		for _, value := range values {
			raw := fmt.Sprintf(`{"schema_version":1,"answers":[{"id":"%s","value":null},
				{"id":"%s","%s":%s}]}`, answerID1, answerID2, field, value)
			rejectQuestionData(t, questionNumerical, raw, "question_validation_failed", "data.answers[1]."+field)
		}
	}
}

func TestQuestionDataRejectsIncompatibleDocuments(t *testing.T) {
	for _, raw := range []string{`{}`, `{"schema_version":0}`, `{"schema_version":3,"future":true}`} {
		rejectQuestionData(t, questionGapFill, raw, "question_unsupported_schema_version", "data.schema_version")
	}
	rejectQuestionData(t, "unknown", `{"schema_version":1}`, "question_invalid_type", "type")
	for _, raw := range []string{"", "null", "true", "[]", "{", `{"schema_version":1}{}`, "{\xff}"} {
		rejectQuestionData(t, questionGapFill, raw, "question_validation_failed", "data")
	}
	for _, tc := range []struct {
		kind          questionType
		fields, field string
	}{
		{questionOrder, `"schema_version":"1"`, "schema_version"},
		{questionOrder, `"schema_version":null`, "schema_version"},
		{questionOrder, `"schema_version":1.0`, "schema_version"},
		{questionOrder, `"schema_version":1,"schema_version":1`, "schema_version"},
		{questionOrder, `"schema_version":1,"future":true`, "future"},
		{questionGapFill, `"schema_version":1,"Comment":"text"`, "Comment"},
		{questionGapFill, `"schema_version":1,"comment":null`, "comment"},
		{questionGapFill, `"schema_version":1,"comment":123`, "comment"},
		{questionGapFill, `"schema_version":1,"answers":{}`, "answers"},
		{questionGapFill, `"schema_version":1,"answers":null`, "answers"},
		{questionGapFill, `"schema_version":1,"answers":[null]`, "answers[0]"},
		{questionGapFill, `"schema_version":1,"answers":[{"id":"` + answerID1 + `","text":false}]`, "answers[0].text"},
		{questionGapFill, `"schema_version":1,"answers":[{"id":"` + answerID1 + `","value":"старое"}]`, "answers[0].value"},
		{questionGapFill, `"schema_version":1,"grading":{"trim_spaces":null}`, "grading.trim_spaces"},
		{questionGapFill, `"schema_version":1,"settings":{"shuffle_answers":true}`, "settings.shuffle_answers"},
		{questionMultipleChoice, `"schema_version":1,"settings":{"max_choices":null}`, "settings.max_choices"},
		{questionMultipleChoice, `"schema_version":1,"answers":[{"is_correct":1}]`, "answers[0].is_correct"},
		{questionMultipleResponse, `"schema_version":1,"settings":{"max_choices":1.5}`, "settings.max_choices"},
		{questionMultipleResponse, `"schema_version":1,"settings":{"shuffle_answers":"true"}`, "settings.shuffle_answers"},
		{questionMultipleResponse, `"schema_version":1,"grading":{"case_sensitive":false}`, "grading.case_sensitive"},
		{questionNumerical, `"schema_version":1,"settings":null`, "settings"},
		{questionNumerical, `"schema_version":1,"grading":[]`, "grading"},
		{questionNumerical, `"schema_version":1,"feedback":false`, "feedback"},
		{questionNumerical, `"schema_version":1,"feedback":{"correct":"да","correct":"нет"}`, "feedback.correct"},
		{questionNumerical, `"schema_version":1,"feedback":{"other":"текст"}`, "feedback.other"},
		{questionMatchItem, `"schema_version":1,"answers":[{"id":"` + answerID1 + `","left":"текст"}]`, "answers[0].left"},
		{questionMatchItem, `"schema_version":1,"answers":[{"id":"` + answerID1 + `","left":{"extra":0}}]`, "answers[0].left.extra"},
		{questionOrder, `"schema_version":1,"answers":[{"correct_order":"1"}]`, "answers[0].correct_order"},
	} {
		rejectQuestionData(t, tc.kind, "{"+tc.fields+"}", "question_validation_failed", "data."+tc.field)
	}
}

func TestQuestionDataIdentifiers(t *testing.T) {
	const prefix = `{"schema_version":1,"answers":[`
	const suffix = `]}`
	for _, id := range []string{"", "a1", " " + answerID1, strings.ReplaceAll(answerID1, "-", ""),
		strings.ReplaceAll(answerID1, "-", "_"), "g" + answerID1[1:]} {
		raw := prefix + `{"id":"` + id + `","text":"А"}` + suffix
		rejectQuestionData(t, questionGapFill, raw, "question_validation_failed", "data.answers[0].id")
	}
	rejectQuestionData(t, questionGapFill, prefix+`{"text":""}`+suffix, "question_validation_failed", "data.answers[0].id")
	pair := func(id, left, right string) string {
		return fmt.Sprintf(`{"id":"%s","left":{"id":"%s","text":"Город"},"right":{"id":"%s","text":"Страна"}}`,
			id, left, right)
	}
	first := pair(answerID1, answerID2, answerID3)
	const pairID = "c76e5e77-8a94-4da6-ac40-f5183fa08df0"
	const sideID = "5512b787-dd5b-4bfc-a0bc-226cb53abb1c"
	for _, tc := range []struct{ answers, field string }{
		{pair(answerID1, answerID1, answerID3), "[0].left.id"},
		{pair(answerID1, answerID2, strings.ToUpper(answerID2)), "[0].right.id"},
		{pair(answerID1, "a1", answerID3), "[0].left.id"},
		{`{"id":"` + answerID1 + `","left":{"id":"` + answerID2 + `"}}`, "[0].right.id"},
		{first + "," + pair(strings.ToUpper(answerID3), answerID2, answerID1), "[1].id"},
		{first + "," + pair(pairID, answerID3, sideID), "[1].left.id"},
		{first + "," + pair(pairID, sideID, strings.ToUpper(answerID3)), "[1].right.id"},
	} {
		rejectQuestionData(t, questionMatchItem, prefix+tc.answers+suffix, "question_validation_failed", "data.answers"+tc.field)
	}
	raw := prefix + `{"id":"` + answerID1 + `","text":"1"},{"id":"` + strings.ToUpper(answerID1) + `","text":"2"}` + suffix
	rejectQuestionData(t, questionGapFill, raw, "question_validation_failed", "data.answers[1].id")
}

func TestQuestionModels(t *testing.T) {
	const input = `{"code":"0001","title":"Вопрос","type":"multiple_choice","status":"draft",
		"content":null,"default_points":99999999.9999,"data":{"schema_version":1},
		"revision":7,"confirmation":{"tests_count":5}}`
	var update questionUpdateInput
	if err := json.Unmarshal([]byte(input), &update); err != nil {
		t.Fatal(err)
	}
	if update.Code == nil || *update.Code != "0001" || update.Title != "Вопрос" ||
		update.Type != questionMultipleChoice || update.Status != questionDraft ||
		update.Content != nil || update.DefaultPoints != "99999999.9999" || update.Revision != 7 ||
		update.Confirmation == nil || update.Confirmation.TestsCount != 5 {
		t.Fatalf("неверные поля запроса: %+v", update)
	}
	data, problem := parseQuestionData(update.Type, update.Data)
	if problem != nil {
		t.Fatal(problem)
	}

	card := questionCard{
		questionFields: update.questionFields, ID: answerID1, Data: data,
		Revision: update.Revision, TestsCount: update.Confirmation.TestsCount,
	}
	row := questionListItem{ID: card.ID, Title: card.Title, Type: card.Type, Status: card.Status}
	for _, tc := range []struct {
		model any
		keys  string
	}{
		{update.questionInput, "code title type status content default_points data"},
		{card, "id code title type status content default_points data revision answers_count tests_count created_at updated_at created_by updated_by"},
		{row, "id title type status"},
	} {
		raw, err := json.Marshal(tc.model)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range strings.Fields(tc.keys) {
			if _, ok := fields[key]; !ok {
				t.Errorf("отсутствует %s в %s", key, raw)
			}
			delete(fields, key)
		}
		if len(fields) != 0 {
			t.Errorf("лишние поля %v в %s", fields, raw)
		}
	}
}

func TestQuestionDecimalRejectsOverflowOnMarshal(t *testing.T) {
	for _, value := range []questionDecimal{maxQuestionDecimal + 1, -maxQuestionDecimal - 1} {
		if _, err := json.Marshal(value); err == nil {
			t.Errorf("число вне диапазона попало в JSON: %d", value)
		}
	}
}

func TestQuestionDataMatchKeepsDistinctIDsWithEqualText(t *testing.T) {
	const document = `{
		"schema_version":1,
		"answers":[
			{"id":"` + answerID1 + `","left":{"id":"` + answerID2 + `","text":"Москва"},
				"right":{"id":"` + answerID3 + `","text":"Россия"}},
			{"id":"C76E5E77-8A94-4DA6-AC40-F5183FA08DF0",
				"left":{"id":"5512b787-dd5b-4bfc-a0bc-226cb53abb1c","text":"Казань"},
				"right":{"id":"178aecb1-46b9-4ebe-ab89-978749f76b9f","text":"Россия"}}
		],
		"settings":{},"grading":{},"feedback":{"correct":"","incorrect":""},"comment":""
	}`
	roundTripQuestionData(t, questionMatchItem, document, document)
}
