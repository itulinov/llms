package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func validationInput(kind questionType, answers, extra string) questionInput {
	return questionWithData(kind, `{"schema_version":1,"answers":[`+answers+`]`+extra+`}`)
}

func validationInputV2(kind questionType, answers, extra string) questionInput {
	return questionWithData(kind, `{"schema_version":2,"answers":[`+answers+`]`+extra+`}`)
}

func questionWithData(kind questionType, raw string) questionInput {
	content := "  Формулировка\nвопроса  "
	return questionInput{
		questionFields: questionFields{
			Title: "Заголовок", Type: kind, Status: questionActive, Content: &content, DefaultPoints: "1",
		},
		Data: json.RawMessage(raw),
	}
}

func checkQuestionValidation(t *testing.T, in questionInput, field, message string) *questionData {
	t.Helper()
	data, problem := validateQuestion(in)
	if field == "" {
		if problem != nil || data == nil {
			t.Fatalf("%s %s: ожидался допустимый вопрос, получено %v", in.Type, in.Status, problem)
		}
		return data
	}
	code := "question_validation_failed"
	switch field {
	case "status":
		code = "question_invalid_status"
	case "type":
		code = "question_invalid_type"
	case "data.schema_version":
		code = "question_unsupported_schema_version"
	}
	want := questionError{Code: code, Field: field, Message: message}
	if data != nil || problem == nil || *problem != want {
		t.Fatalf("%s %s: получено %#v, ожидалось %#v без документа", in.Type, in.Status, problem, want)
	}
	return nil
}

func TestQuestionValidationBase(t *testing.T) {
	for _, tc := range []struct {
		name           string
		change         func(*questionInput)
		field, message string
	}{
		{"empty title", func(q *questionInput) { q.Title = "" }, "title", "Заполните заголовок вопроса"},
		{"spaces", func(q *questionInput) { q.Title = "\n\t \u00a0" }, "title", "Заполните заголовок вопроса"},
		{"type", func(q *questionInput) { q.Type = "other" }, "type", "Неизвестный тип вопроса"},
		{"status", func(q *questionInput) { q.Status = "closed" }, "status", "Неизвестный статус вопроса"},
		{"no data", func(q *questionInput) { q.Data = nil }, "data", "Некорректный JSON вопроса"},
		{"version", func(q *questionInput) { q.Data = json.RawMessage(`{"schema_version":3}`) },
			"data.schema_version", "Поддерживаются только версии 1 и 2 документа вопроса"},
		{"structure", func(q *questionInput) {
			q.Data = json.RawMessage(`{"schema_version":1,"grading":{"trim_spaces":true}}`)
		},
			"data.grading.trim_spaces", "Поле не поддерживается для этого типа вопроса"},
		{"UUID", func(q *questionInput) { q.Data = json.RawMessage(`{"schema_version":1,"answers":[{},{}]}`) },
			"data.answers[0].id", "Требуется полный UUID элемента"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in := validationInput(questionMultipleChoice, "", "")
				in.Status = status
				tc.change(&in)
				checkQuestionValidation(t, in, tc.field, tc.message)
			}
		})
	}
}

func TestQuestionValidationPoints(t *testing.T) {
	for _, tc := range []struct {
		points json.Number
		valid  bool
	}{
		{"0.0001", true}, {"99999999.9999", true}, {"1e-4", true}, {"999999999999E-4", true},
		{"1.23456e1", true}, {"1.0000", true}, {"1e7", true},
		{"", false}, {"0", false}, {"-0.0001", false}, {"0.00001", false}, {"1.00001", false},
		{"1.00000", false}, {"100000000", false}, {"99999999.99991", false},
		{"1e8", false}, {"1e-5", false}, {"1.2345e-1", false}, {"1e2147483647", false},
		{"NaN", false}, {"0,5", false}, {"null", false}, {"1.2.3", false},
	} {
		t.Run(tc.points.String(), func(t *testing.T) {
			in := validationInput(questionGapFill, textElement(answerID1, "Эталон"), "")
			in.DefaultPoints = questionPoints(tc.points)
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				if tc.valid {
					checkQuestionValidation(t, in, "", "")
				} else {
					checkQuestionValidation(t, in, "default_points", "Укажите баллы от 0,0001 до 99999999,9999 с точностью до 4 знаков после запятой")
				}
			}
		})
	}
}

func TestQuestionValidationPointsJSON(t *testing.T) {
	const maxPoints = "99999999.9999"
	var points questionPoints
	if err := json.Unmarshal([]byte(maxPoints), &points); err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(points); err != nil || string(raw) != maxPoints {
		t.Fatalf("изменились тип или точность баллов: %s, %v", raw, err)
	}
	for _, raw := range []string{`"1"`, `"0.0001"`, "null", "true", "[]", "{}"} {
		var in questionInput
		err := json.Unmarshal([]byte(`{"default_points":`+raw+`}`), &in)
		problem, ok := err.(*questionError)
		if !ok || problem.Code != "question_validation_failed" || problem.Field != "default_points" || problem.Message != "Укажите баллы числом" {
			t.Errorf("default_points = %s: получено %v", raw, err)
		}
	}
}

func textElement(id, text string) string {
	return fmt.Sprintf(`{"id":"%s","text":%q}`, id, text)
}

func TestQuestionValidationStatuses(t *testing.T) {
	const incomplete = `{"id":"` + answerID1 + `"}`
	const pair = `{"id":"` + answerID1 + `","left":{"id":"` + answerID2 + `"},"right":{"id":"` + answerID3 + `"}}`
	for _, tc := range []struct {
		kind                  questionType
		incomplete, min, hint string
	}{
		{questionMultipleChoice, incomplete, incomplete, "Добавьте хотя бы два варианта ответа"},
		{questionMultipleResponse, incomplete, incomplete, "Добавьте хотя бы два варианта ответа"},
		{questionGapFill, incomplete, "", "Добавьте хотя бы один допустимый ответ"},
		{questionNumerical, incomplete, "", "Добавьте хотя бы одно числовое значение"},
		{questionMatchItem, pair, pair, "Добавьте хотя бы две пары"},
		{questionOrder, incomplete, incomplete, "Добавьте хотя бы два элемента"},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			for _, status := range []questionStatus{questionDraft, questionArchive} {
				for _, answers := range []string{"", tc.incomplete} {
					in := validationInput(tc.kind, answers, "")
					in.Status, in.Content = status, nil
					checkQuestionValidation(t, in, "", "")
				}
			}
			in := validationInput(tc.kind, tc.min, "")
			checkQuestionValidation(t, in, "data.answers", tc.hint)
			spaces := "\t\u00a0\n"
			for _, content := range []*string{nil, new(string), &spaces} {
				in.Content = content
				checkQuestionValidation(t, in, "content", "Заполните формулировку вопроса")
			}
		})
	}
}

func TestValidateActiveQuestion(t *testing.T) {
	in := validationInput(questionGapFill, textElement(answerID1, "Ответ"), "")
	if data, err := validateActiveQuestion(in); err != nil || data == nil {
		t.Fatalf("допустимый активный вопрос: %v", err)
	}
	for _, status := range []questionStatus{questionDraft, questionArchive} {
		in.Status = status
		if data, err := validateActiveQuestion(in); data != nil || err == nil || err.Field != "status" {
			t.Fatalf("к публикации допущен вопрос со статусом %s", status)
		}
	}
	in.Status = questionActive
	in.Title = ""
	if data, err := validateActiveQuestion(in); data != nil || err == nil || err.Field != "title" {
		t.Fatal("полная проверка не выполнила базовую валидацию")
	}
}

func TestQuestionValidationChoices(t *testing.T) {
	for _, tc := range []struct {
		kind             questionType
		first, second    bool
		text, field, msg string
	}{
		{questionMultipleChoice, false, true, "Б", "", ""},
		{questionMultipleChoice, false, false, "Б", "data.answers[0].is_correct", "Отметьте один правильный ответ"},
		{questionMultipleChoice, true, true, "Б", "data.answers[1].is_correct", "Можно отметить только один правильный ответ"},
		{questionMultipleResponse, false, false, "Б", "data.answers[0].is_correct", "Отметьте хотя бы один правильный ответ"},
		{questionMultipleResponse, true, true, "Б", "", ""},
		{questionMultipleChoice, true, false, "\n\t ", "data.answers[1].text", "Заполните текст ответа"},
		{questionMultipleResponse, true, false, "", "data.answers[1].text", "Заполните текст ответа"},
		{questionMultipleChoice, true, false, "нижний  НОВГОРОД", "data.answers[1].text", "Вариант ответа повторяется"},
		{questionMultipleResponse, true, false, "\tНИЖНИЙ\u00a0новгород ", "data.answers[1].text", "Вариант ответа повторяется"},
	} {
		const original = "  Нижний\nНовгород  "
		answers := fmt.Sprintf(`{"id":"%s","text":%q,"is_correct":%t},{"id":"%s","text":%q,"is_correct":%t}`,
			answerID1, original, tc.first, answerID2, tc.text, tc.second)
		in := validationInput(tc.kind, answers, "")
		data := checkQuestionValidation(t, in, tc.field, tc.msg)
		if data != nil && data.Answers[0].(*choiceAnswer).Text != original {
			t.Fatal("нормализация изменила исходный текст")
		}
		for _, status := range []questionStatus{questionDraft, questionArchive} {
			in.Status = status
			checkQuestionValidation(t, in, "", "")
		}
	}
}

func TestQuestionValidationMaxChoices(t *testing.T) {
	oneCorrect := `{"id":"` + answerID1 + `","text":"А","is_correct":true},` + textElement(answerID2, "Б")
	checkQuestionValidation(t, validationInput(questionMultipleResponse, oneCorrect, `,"settings":{"max_choices":1}`), "", "")

	var answers []string
	for i := 1; i <= 5; i++ {
		answers = append(answers, fmt.Sprintf(`{"id":"00000000-0000-4000-8000-%012d","text":"Ответ %d","is_correct":%t}`, i, i, i <= 3))
	}
	const positive = "Укажите положительное целое число вариантов"
	const bounds = "Максимальное количество вариантов должно быть от 3 до 5"
	for _, tc := range []struct{ limit, base, active string }{
		{"null", "", ""}, {"-1", positive, positive}, {"0", positive, positive},
		{"1", "", bounds}, {"2", "", bounds}, {"3", "", ""}, {"4", "", ""}, {"5", "", ""}, {"6", "", bounds},
		{"1.5", "Неверный тип значения", "Неверный тип значения"},
		{`"3"`, "Неверный тип значения", "Неверный тип значения"},
	} {
		t.Run(tc.limit, func(t *testing.T) {
			in := validationInput(questionMultipleResponse, strings.Join(answers, ","), `,"settings":{"max_choices":`+tc.limit+`}`)
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				msg := tc.base
				if status == questionActive {
					msg = tc.active
				}
				if msg == "" {
					checkQuestionValidation(t, in, "", "")
				} else {
					checkQuestionValidation(t, in, "data.settings.max_choices", msg)
				}
			}
		})
	}
}

func TestQuestionUnicodeDuplicates(t *testing.T) {
	answers := textElement(answerID1, "ΟΣ") + "," + textElement(answerID2, "ος")
	choice := `{"id":"` + answerID1 + `","text":"ΟΣ","is_correct":true},` + textElement(answerID2, "ος")
	in := validationInput(questionMultipleChoice, choice, "")
	checkQuestionValidation(t, in, "data.answers[1].text", "Вариант ответа повторяется")
	in = validationInput(questionGapFill, answers, "")
	checkQuestionValidation(t, in, "data.answers[1].text", "Допустимый ответ повторяется")
	in = validationInput(questionGapFill, answers, `,"grading":{"case_sensitive":true}`)
	checkQuestionValidation(t, in, "", "")
}

func TestQuestionValidationGapFill(t *testing.T) {
	for _, tc := range []struct {
		text, grading, message string
	}{
		{"синий кот", "{}", "Допустимый ответ повторяется"},
		{" \tСиний кот\n", `{"case_sensitive":true}`, "Допустимый ответ повторяется"},
		{"синий кот", `{"case_sensitive":true}`, ""},
		{" Синий кот", `{"trim_spaces":false}`, ""},
		{"СИНИЙ КОТ", `{"trim_spaces":false}`, "Допустимый ответ повторяется"},
		{"Синий  кот", "{}", ""},
		{"Синий\nкот", "{}", ""},
		{"\n \t", `{"trim_spaces":false,"case_sensitive":true}`, "Заполните текст ответа"},
		{"", "{}", "Заполните текст ответа"},
	} {
		answers := textElement(answerID1, "Синий кот") + "," + textElement(answerID2, tc.text)
		in := validationInput(questionGapFill, answers, `,"grading":`+tc.grading)
		if tc.message == "" {
			data := checkQuestionValidation(t, in, "", "")
			if data.Answers[1].(*textCondition).Text != tc.text {
				t.Fatal("изменён текст эталона")
			}
		} else {
			checkQuestionValidation(t, in, "data.answers[1].text", tc.message)
		}
	}
}

func TestQuestionValidationNumbers(t *testing.T) {
	const number = "Укажите число от -999999999.999999 до 999999999.999999 с точностью до 6 знаков после запятой"
	const tolerance = "Укажите допуск от 0 до 999999999.999999 с точностью до 6 знаков после запятой"
	const duplicate = "Числовое значение с таким допуском уже есть"
	const first = `{"id":"` + answerID1 + `","value":0.5,"tolerance":0.5},`
	for _, tc := range []struct {
		value, tolerance, field, message string
		activeOnly                       bool
	}{
		{"-999999999.999999", "0", "", "", false},
		{"999999999.999999", "999999999.999999", "", "", false},
		{"0", "0", "", "", false},
		{"-1e-6", "1.0000001e1", "", "", false},
		{"-999999999999999E-6", "999999999999999e-6", "", "", false},
		{"-1000000000", "0", "value", number, false},
		{"1000000000", "0", "value", number, false},
		{"0", "-0.000001", "tolerance", "Допуск не может быть отрицательным", false},
		{"0", "1000000000", "tolerance", tolerance, false},
		{"0.0000001", "0", "value", number, false},
		{"0", "0.0000001", "tolerance", tolerance, false},
		{"1e-7", "0", "value", number, false},
		{"0", "1.234567e-1", "tolerance", tolerance, false},
		{"1e9", "0", "value", number, false},
		{"0", "1e9", "tolerance", tolerance, false},
		{"null", "0", "value", "Заполните числовое значение", true},
		{"0", "null", "tolerance", "Заполните допуск", true},
		{"null", "null", "value", "Заполните числовое значение", true},
		{"0.500000", "0.5", "value", duplicate, true},
		{"0.5", "0.500000", "value", duplicate, true},
		{"5e-1", "50e-2", "value", duplicate, true},
		{"0.5", "0.500001", "", "", false},
		{"0.499999", "0.5", "", "", false},
	} {
		t.Run(tc.value+"/"+tc.tolerance, func(t *testing.T) {
			second := fmt.Sprintf(`{"id":"%s","value":%s,"tolerance":%s}`, answerID2, tc.value, tc.tolerance)
			in := validationInput(questionNumerical, first+second, "")
			for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
				in.Status = status
				if tc.field != "" && (!tc.activeOnly || status == questionActive) {
					checkQuestionValidation(t, in, "data.answers[1]."+tc.field, tc.message)
					continue
				}
				data := checkQuestionValidation(t, in, "", "")
				a := data.Answers[1].(*numericalAnswer)
				if (a.Value == nil) != (tc.value == "null") || (a.Tolerance == nil) != (tc.tolerance == "null") ||
					(tc.value == "0" && *a.Value != 0) || (tc.tolerance == "0" && *a.Tolerance != 0) {
					t.Fatalf("потеря значения или допуска: %+v", a)
				}
			}
		})
	}
}

func TestQuestionValidationMissingNumbers(t *testing.T) {
	for _, tc := range []struct{ field, provided, message string }{
		{"value", `"tolerance":0`, "Заполните числовое значение"},
		{"tolerance", `"value":0`, "Заполните допуск"},
	} {
		in := validationInput(questionNumerical, `{"id":"`+answerID1+`",`+tc.provided+`}`, "")
		checkQuestionValidation(t, in, "data.answers[0]."+tc.field, tc.message)
		for _, status := range []questionStatus{questionDraft, questionArchive} {
			in.Status = status
			data := checkQuestionValidation(t, in, "", "")
			a := data.Answers[0].(*numericalAnswer)
			if a.Tolerance == nil || *a.Tolerance != 0 {
				t.Fatal("пропущенный допуск должен получить начальное значение 0")
			}
		}
	}
}

func TestQuestionValidationAttemptSettings(t *testing.T) {
	const attempts = "Укажите количество попыток целым числом от 1 до 2147483647"
	const seconds = "Укажите длительность от 1 до 2147483647 целых секунд"
	for _, in := range questionSamples() {
		t.Run(string(in.Type), func(t *testing.T) {
			// Используем заполненные вопросы всех шести типов, чтобы проверить и активацию.
			var doc map[string]json.RawMessage
			if err := json.Unmarshal(in.Data, &doc); err != nil {
				t.Fatal(err)
			}
			doc["schema_version"] = json.RawMessage("2")
			switch in.Type {
			case questionGapFill:
				doc["answers"] = json.RawMessage(`[{"id":"` + answerID1 + `","operator":"contains","text":"А"}]`)
			case questionNumerical:
				doc["answers"] = json.RawMessage(`[{"id":"` + answerID1 + `","operator":"eq","value":0}]`)
			}
			for _, tc := range []struct{ settings, field, message string }{
				{`{}`, "", ""},
				{`{"max_attempts":1,"time_limit_seconds":null}`, "", ""},
				{`{"max_attempts":2,"time_limit_seconds":1}`, "", ""},
				{`{"max_attempts":2147483647,"time_limit_seconds":2147483647}`, "", ""},
				{`{"max_attempts":null}`, "max_attempts", "Значение null недопустимо"},
				{`{"max_attempts":-1}`, "max_attempts", attempts},
				{`{"max_attempts":0}`, "max_attempts", attempts},
				{`{"max_attempts":2147483648}`, "max_attempts", attempts},
				{`{"max_attempts":"1"}`, "max_attempts", "Неверный тип значения"},
				{`{"time_limit_seconds":-1}`, "time_limit_seconds", seconds},
				{`{"time_limit_seconds":0}`, "time_limit_seconds", seconds},
				{`{"time_limit_seconds":2147483648}`, "time_limit_seconds", seconds},
				{`{"time_limit_seconds":1.5}`, "time_limit_seconds", "Неверный тип значения"},
			} {
				doc["settings"] = json.RawMessage(tc.settings)
				in.Data = questionBody(t, doc)
				field := ""
				if tc.field != "" {
					field = "data.settings." + tc.field
					rejectQuestionData(t, in.Type, string(in.Data), "question_validation_failed", field)
				}
				for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
					in.Status = status
					checkQuestionValidation(t, in, field, tc.message)
				}
			}
		})
	}
}

func TestQuestionValidationConditionFields(t *testing.T) {
	for _, tc := range []struct {
		kind                  questionType
		fields, path, message string
	}{
		{questionGapFill, `"operator":"eq","text":"А"`, "", ""},
		{questionGapFill, `"operator":"contains"`, "text", "Заполните текст ответа"},
		{questionGapFill, `"operator":"eq","text":" \u00a0\n"`, "text", "Заполните текст ответа"},
		{questionGapFill, `"operator":"eq","text":"\u0085"`, "text", "Заполните текст ответа"},
		{questionGapFill, `"operator":"eq","text":"\ufeff"`, "", ""},
		{questionNumerical, `"operator":"gte","value":0`, "", ""},
		{questionNumerical, `"operator":"gt","value":999999999.999999`, "value", "Нет выполнимых условий в допустимом диапазоне чисел"},
		{questionNumerical, `"operator":"lt","value":-999999999.999999`, "value", "Нет выполнимых условий в допустимом диапазоне чисел"},
		{questionNumerical, `"operator":"eq"`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"gt","value":null`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"lt","value":null`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"gte","value":null`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"lte","value":null`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"range","value":0,"upper_bound":1`, "", ""},
		{questionNumerical, `"operator":"range","value":null,"upper_bound":-1`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"range","value":0`, "upper_bound", "Заполните верхнюю границу"},
		{questionNumerical, `"operator":"range","value":1,"upper_bound":null`, "upper_bound", "Заполните верхнюю границу"},
		{questionNumerical, `"operator":"tolerance","value":null,"tolerance":0`, "value", "Заполните числовое значение"},
		{questionNumerical, `"operator":"tolerance","value":0`, "tolerance", "Заполните допуск"},
		{questionNumerical, `"operator":"tolerance","value":0,"tolerance":null`, "tolerance", "Заполните допуск"},
	} {
		in := validationInputV2(tc.kind, `{"id":"`+answerID1+`",`+tc.fields+`}`, "")
		for _, status := range []questionStatus{questionDraft, questionArchive, questionActive} {
			in.Status = status
			if status == questionActive && tc.path != "" {
				checkQuestionValidation(t, in, "data.answers[0]."+tc.path, tc.message)
				continue
			}
			data := checkQuestionValidation(t, in, "", "")
			if data.SchemaVersion != 2 || data.Answers[0].answerID() != answerID1 {
				t.Fatal("изменились версия документа или UUID эталона")
			}
		}
	}
}

func TestQuestionNumericalAlternatives(t *testing.T) {
	const impossible = `{"id":"` + answerID1 + `","operator":"gt","value":999999999.999999},
		{"id":"` + answerID2 + `","operator":"lt","value":-999999999.999999}`
	in := validationInputV2(questionNumerical, impossible, "")
	checkQuestionValidation(t, in, "data.answers[0].value", "Нет выполнимых условий в допустимом диапазоне чисел")
	for _, condition := range []string{
		`"operator":"gt","value":999999999.999998`,
		`"operator":"lt","value":-999999999.999998`,
		`"operator":"gte","value":999999999.999999`,
		`"operator":"lte","value":-999999999.999999`,
	} {
		answers := impossible + `,{"id":"` + answerID3 + `",` + condition + `}`
		checkQuestionValidation(t, validationInputV2(questionNumerical, answers, ""), "", "")
	}
}

func TestQuestionValidationMatch(t *testing.T) {
	const first = `{"id":"` + answerID1 + `","left":{"id":"` + answerID2 + `","text":"Нижний Новгород"},
		"right":{"id":"` + answerID3 + `","text":"Россия"}},`
	for _, tc := range []struct {
		left, right, field, msg string
	}{
		{"Москва", "Россия", "", ""},
		{"Москва", "\nРОССИЯ ", "", ""},
		{"НИЖНИЙ \nновгород ", "Другое", "data.answers[1].left.text", "Левый элемент пары повторяется"},
		{"  ", "Россия", "data.answers[1].left.text", "Заполните левый элемент пары"},
		{"Казань", "\t\n", "data.answers[1].right.text", "Заполните правый элемент пары"},
	} {
		second := fmt.Sprintf(`{"id":"c76e5e77-8a94-4da6-ac40-f5183fa08df0","left":%s,"right":%s}`,
			textElement("5512b787-dd5b-4bfc-a0bc-226cb53abb1c", tc.left),
			textElement("178aecb1-46b9-4ebe-ab89-978749f76b9f", tc.right))
		in := validationInput(questionMatchItem, first+second, "")
		checkQuestionValidation(t, in, tc.field, tc.msg)
	}
}

func TestQuestionValidationOrder(t *testing.T) {
	for _, tc := range []struct {
		first, second    int
		text, field, msg string
	}{
		{1, 2, "Второй", "", ""},
		{1, 2, " \n ", "data.answers[1].text", "Заполните текст ответа"},
		{1, 2, " первый\tЭЛЕМЕНТ ", "data.answers[1].text", "Элемент ранжирования повторяется"},
		{0, 1, "Второй", "data.answers[0].correct_order", "Порядок элемента должен совпадать с его позицией"},
		{2, 1, "Второй", "data.answers[0].correct_order", "Порядок элемента должен совпадать с его позицией"},
		{1, 1, "Второй", "data.answers[1].correct_order", "Порядок элемента должен совпадать с его позицией"},
		{1, 3, "Второй", "data.answers[1].correct_order", "Порядок элемента должен совпадать с его позицией"},
	} {
		answers := fmt.Sprintf(`{"id":"%s","text":"Первый элемент","correct_order":%d},{"id":"%s","text":%q,"correct_order":%d}`,
			answerID1, tc.first, answerID2, tc.text, tc.second)
		in := validationInput(questionOrder, answers, "")
		checkQuestionValidation(t, in, tc.field, tc.msg)
	}
}

func TestQuestionValidationBadRequest(t *testing.T) {
	in := validationInput(questionNumerical, `{"id":"`+answerID1+`","value":1e-7}`, "")
	_, problem := validateQuestion(in)
	if problem == nil {
		t.Fatal("пропущена ошибка точности")
	}
	w := httptest.NewRecorder()
	problem.writeBadRequest(w)
	var body map[string]string
	if w.Code != http.StatusBadRequest || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 3 ||
		body["error"] != "question_validation_failed" || body["field"] != "data.answers[0].value" ||
		body["message"] != problem.Message {
		t.Fatalf("неверный ответ: %d %s", w.Code, w.Body)
	}
}
