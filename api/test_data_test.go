package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

const minimalTestDocument = `{"schema_version":1}`

func builderJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Сравниваем JSON без учёта порядка ключей и без округления чисел.
func checkBuilderJSON(t *testing.T, value any, want string) {
	t.Helper()
	decode := func(raw []byte) any {
		t.Helper()
		var result any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	got := builderJSON(t, value)
	if !reflect.DeepEqual(decode(got), decode([]byte(want))) {
		t.Fatalf("получено %s, ожидалось %s", got, want)
	}
}

func TestBuilderREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-builder", "minimal", "settings", "section-inherited",
		"section-overrides", "item-inherited", "item-custom", "scale", "card")

	checkBuilderJSON(t, examples["minimal"], minimalTestDocument)
	for _, name := range []string{"minimal", "settings"} {
		data, problem := parseTestData(examples[name])
		if problem != nil {
			t.Fatalf("%s: %v", name, problem)
		}
		checkBuilderJSON(t, data, string(examples["settings"]))
	}
	var card testCard
	if err := json.Unmarshal(examples["card"], &card); err != nil {
		t.Fatal(err)
	}
	// Обратная сериализация выявляет лишние и пропущенные поля ответа API.
	checkBuilderJSON(t, card, string(examples["card"]))
	if len(card.Sections) != 2 || len(card.Sections[0].Items) != 1 || len(card.Sections[1].Items) != 2 {
		t.Fatal("в примере нужны два раздела с одним и двумя вопросами")
	}
	if !card.CanPublish || len(card.publicationWarnings()) != 0 || !card.HasUnpublishedChanges ||
		card.PublishedVersion != nil || card.PublishedAt != nil || card.Status != "active" {
		t.Fatal("ожидался готовый активный тест без публикации")
	}

	// Проверяем тот же набор полей, который сервер сравнивает при повторе POST.
	fields := testCreationFields(card.testInput)
	in := checkBuilderInput(t, builderJSON(t, fields), "")
	checkBuilderJSON(t, in.Data.GradingScale, string(examples["scale"]))
	for i, name := range []string{"section-inherited", "section-overrides"} {
		section := in.Sections[i]
		section.Items = []testItem{}
		checkBuilderJSON(t, section, string(examples[name]))
	}
	for i, name := range []string{"item-inherited", "item-custom"} {
		checkBuilderJSON(t, in.Sections[i].Items[0], string(examples[name]))
	}
}

func readmeExtendedBuilder(t *testing.T) *testInput {
	t.Helper()
	raw := readmeTestExamples(t, "test-builder", "extended")["extended"]
	in, problem := validateTestInput(readTestRoot(raw), true)
	if problem != nil {
		t.Fatal(problem)
	}
	if len(in.Sections) != 1 || len(in.Sections[0].Items) != 1 {
		t.Fatal("в тесте «Меры длины» нужен один раздел с одним вопросом")
	}
	return in
}

func TestExtendedBuilderREADME(t *testing.T) {
	in := readmeExtendedBuilder(t)
	section := in.Sections[0]
	item := section.Items[0]
	want := testAttempts{Limit: 3, AllowAfterPass: true, IntervalSeconds: 60, ResultPolicy: "best"}
	if in.Data.SchemaVersion != 2 || in.Data.attemptSettings() != want ||
		in.passingMode() != "points" || in.PassingPoints == nil || *in.PassingPoints != "1.2500" ||
		section.Data.SchemaVersion != 2 || section.passingMode() != "none" ||
		item.MaxAnswerAttempts == nil || *item.MaxAnswerAttempts != 1 {
		t.Fatal("проверьте пороги и независимые лимиты прохождения и ответа в README")
	}
	again := checkBuilderInput(t, builderJSON(t, in), "")
	if !reflect.DeepEqual(in, again) {
		t.Fatal("настройки версии 2 изменились при повторном чтении")
	}
}

func TestBuilderDataDocuments(t *testing.T) {
	const defaults = `{
		"schema_version":1, "description":"", "instructions":"", "completion_message":"",
		"navigation":{"mode":"sequential","allow_back":true,"allow_skip":true},
		"display":{"show_section_name":true,"show_question_number":true,"show_progress":true,"show_timer":true},
		"results":{"show_result":true,"show_points":true,"show_percent":true,"show_grade":true,
			"show_correct_answers":false,"show_feedback":false},
		"deadline_policy":"hard", "require_all_sections":false,
		"grading_scale":{"enabled":false,"boundaries":[]}
	}`
	const full = `{
		"schema_version":1, "description":"  Первый\nвторой  ", "instructions":"<текст>", "completion_message":"Готово!",
		"navigation":{"mode":"free","allow_back":false,"allow_skip":false},
		"display":{"show_section_name":false,"show_question_number":false,"show_progress":false,"show_timer":false},
		"results":{"show_result":false,"show_points":false,"show_percent":false,"show_grade":false,
			"show_correct_answers":true,"show_feedback":true},
		"deadline_policy":"require_full_time", "require_all_sections":true,
		"grading_scale":{"enabled":true,"boundaries":[
			{"percent":0,"grade":"  Плохо  "},{"percent":65.25,"grade":"Хорошо"},{"percent":100,"grade":"Отлично"}
		]}
	}`
	for _, tc := range []struct{ name, raw, want string }{
		{"минимальный", minimalTestDocument, defaults},
		{"пустые группы", `{"schema_version":1,"navigation":{},"display":{},"results":{},"grading_scale":{}}`, defaults},
		{"полный", full, full},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, problem := parseTestData([]byte(tc.raw))
			if problem != nil {
				t.Fatal(problem)
			}
			checkBuilderJSON(t, data, tc.want)
			again, problem := parseTestData(builderJSON(t, data))
			if problem != nil || !reflect.DeepEqual(again, data) {
				t.Fatalf("изменился документ при повторном разборе: %#v, %v", again, problem)
			}
		})
	}
	data, problem := parseTestData([]byte(`{"schema_version":1,"navigation":{"allow_back":false},
		"display":{"show_timer":false},"results":{"show_result":false}}`))
	if problem != nil || data.Navigation.AllowBack || !data.Navigation.AllowSkip ||
		data.Display.ShowTimer || !data.Display.ShowProgress || data.Results.ShowResult || !data.Results.ShowPoints {
		t.Fatalf("частичные настройки: %#v, %v", data, problem)
	}
}

func TestBuilderSectionDocuments(t *testing.T) {
	const inherited = `{"schema_version":1,"instructions":"","navigation":{"mode":null,"allow_back":null,"allow_skip":null}}`
	const explicit = `{"schema_version":1,"instructions":"  Начало\nстроки  ","navigation":{"mode":"free","allow_back":false,"allow_skip":true}}`
	const partial = `{"schema_version":1,"navigation":{"mode":"sequential","allow_skip":false}}`
	for _, tc := range []struct{ raw, want string }{
		{minimalTestDocument, inherited},
		{inherited, inherited},
		{explicit, explicit},
		{partial, `{"schema_version":1,"instructions":"","navigation":{"mode":"sequential","allow_back":null,"allow_skip":false}}`},
	} {
		data, problem := parseTestSectionData([]byte(tc.raw), "data")
		if problem != nil {
			t.Fatal(problem)
		}
		checkBuilderJSON(t, data, tc.want)
	}
}

func TestBuilderSectionNavigationRoundTrip(t *testing.T) {
	allow, deny := true, false
	flags := []*bool{nil, &deny, &allow}
	for _, mode := range []*string{nil, ptr("free"), ptr("sequential")} {
		for _, back := range flags {
			for _, skip := range flags {
				want := testNavigationOverrides{Mode: mode, AllowBack: back, AllowSkip: skip}
				in := checkBuilderInput(t, []byte(builderInputJSON), "")
				in.Sections[0].Data.Navigation = want
				for _, parent := range []testNavigation{
					defaultTestData().Navigation, {Mode: "free"},
				} {
					in.Data.Navigation = parent
					in = checkBuilderInput(t, builderJSON(t, in), "")
					got := in.Sections[0].Data.Navigation
					if !reflect.DeepEqual(got, want) || in.Data.Navigation != parent {
						t.Fatalf("навигация теста %+v, раздел %s, ожидалось %s", parent, builderJSON(t, got), builderJSON(t, want))
					}
				}
			}
		}
	}
}

func TestBuilderPlacementDocuments(t *testing.T) {
	for _, raw := range []string{
		minimalTestDocument,
		`{"schema_version":1,"label":"\\u0000"}`,
		`{"schema_version":1,"attempts":[{"n":1e400},{"n":1234567890123456789.00000000001}],"max_answer_attempts":0}`,
		`{"schema_version":1,"flag":false,"extra":{"text":"  Текст  ","values":[null,9007199254740993,0.00000000001]}}`,
	} {
		buf := []byte(raw)
		data, problem := parseTestQuestionData(buf, "data")
		if problem != nil {
			t.Fatal(problem)
		}
		clear(buf)
		checkBuilderJSON(t, data, raw)
	}
	for _, raw := range []string{
		`{"schema_version":1,"\u0000":true}`,
		`{"schema_version":1,"extra":[{"key":"a\u0000b"}]}`,
		`{"schema_version":1,"extra":{"\u0000":42}}`,
		`{"schema_version":1,"extra":[{"key":1,"k\u0065y":2}]}`,
	} {
		data, problem := parseTestQuestionData([]byte(raw), "data")
		checkTestProblem(t, problem, "test_validation_failed", "data")
		if data != nil {
			t.Fatal("недопустимый для JSONB параметр размещения")
		}
	}
}

func checkTestProblem(t *testing.T, problem *testError, code, field string) {
	t.Helper()
	if problem == nil || problem.Code != code || problem.Field != field || problem.Message == "" ||
		problem.Error() != field+": "+problem.Message {
		t.Fatalf("ожидалась ошибка %s в %s, получено %#v", code, field, problem)
	}
}

func TestBuilderInvalidDocuments(t *testing.T) {
	const invalid = "test_validation_failed"
	const version = "test_unsupported_schema_version"
	for _, tc := range []struct{ raw, code, field string }{
		{"", invalid, "data"},
		{"\xff", invalid, "data"},
		{`{"schema_version":1`, invalid, "data"},
		{`{"schema_version":1}{}`, invalid, "data"},
		{`null`, invalid, "data"},
		{`[]`, invalid, "data"},
		{`{}`, version, "data.schema_version"},
		{`{"schema_version":0}`, version, "data.schema_version"},
		{`{"schema_version":3,"future":true}`, version, "data.schema_version"},
		{`{"schema_version":"1"}`, invalid, "data.schema_version"},
		{`{"schema_version":1.0}`, invalid, "data.schema_version"},
		{`{"schema_version":null}`, invalid, "data.schema_version"},
		{`{"schema_version":1,"schema_version":1}`, invalid, "data.schema_version"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			raw := []byte(tc.raw)
			data, problem := parseTestData(raw)
			checkTestProblem(t, problem, tc.code, tc.field)
			section, problem := parseTestSectionData(raw, "sections[1].data")
			checkTestProblem(t, problem, tc.code, "sections[1]."+tc.field)
			item, problem := parseTestQuestionData(raw, "sections[1].items[2].data")
			checkTestProblem(t, problem, tc.code, "sections[1].items[2]."+tc.field)
			if data != nil || section != nil || item != nil || string(raw) != tc.raw {
				t.Fatal("повреждённый или неизвестный документ нельзя заменять")
			}
		})
	}
}

func TestBuilderInvalidSettings(t *testing.T) {
	for _, tc := range []struct{ fragment, field string }{
		{`"other":false`, "other"},
		{`"passing_mode":"percent"`, "passing_mode"},
		{`"attempts":{}`, "attempts"},
		{`"navigation":{"show_question_map":null}`, "navigation.show_question_map"},
		{`"description":null`, "description"},
		{`"instructions":"до\u0000после"`, "instructions"},
		{`"completion_message":1`, "completion_message"},
		{`"require_all_sections":"true"`, "require_all_sections"},
		{`"deadline_policy":"later"`, "deadline_policy"},
		{`"navigation":[]`, "navigation"},
		{`"navigation":{"mode":"random"}`, "navigation.mode"},
		{`"navigation":{"allow_skip":null}`, "navigation.allow_skip"},
		{`"display":{"Show_Timer":false}`, "display.Show_Timer"},
		{`"results":{"show_grade":true,"show_grade":false}`, "results.show_grade"},
		{`"grading_scale":{"enabled":1}`, "grading_scale.enabled"},
		{`"grading_scale":{"boundaries":null}`, "grading_scale.boundaries"},
		{`"grading_scale":{"boundaries":[null]}`, "grading_scale.boundaries[0]"},
		{`"grading_scale":{"boundaries":[{"grade":"А"}]}`, "grading_scale.boundaries[0].percent"},
		{`"grading_scale":{"boundaries":[{"percent":"0","grade":"А"}]}`, "grading_scale.boundaries[0].percent"},
		{`"grading_scale":{"boundaries":[{"percent":0}]}`, "grading_scale.boundaries[0].grade"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			data, problem := parseTestData([]byte(`{"schema_version":1,` + tc.fragment + `}`))
			checkTestProblem(t, problem, "test_validation_failed", "data."+tc.field)
			if data != nil {
				t.Fatal("ожидался отказ от чтения документа")
			}
		})
	}
	for _, tc := range []struct{ fragment, field string }{
		{`"instructions":false`, "instructions"},
		{`"passing_mode":"none"`, "passing_mode"},
		{`"navigation":{"show_question_map":true}`, "navigation.show_question_map"},
		{`"navigation":null`, "navigation"},
		{`"navigation":{"mode":"random"}`, "navigation.mode"},
		{`"navigation":{"allow_back":"false"}`, "navigation.allow_back"},
		{`"navigation":{"allow_skip":0}`, "navigation.allow_skip"},
		{`"navigation":{"unknown":true}`, "navigation.unknown"},
	} {
		section, problem := parseTestSectionData([]byte(`{"schema_version":1,`+tc.fragment+`}`), "sections[0].data")
		checkTestProblem(t, problem, "test_validation_failed", "sections[0].data."+tc.field)
		if section != nil {
			t.Fatal("ожидался отказ от чтения раздела")
		}
	}
}

const builderAttemptsJSON = `{"limit":1,"allow_after_pass":false,"interval_seconds":0,"result_policy":"best","reselect_questions":true}`

func TestBuilderV2Documents(t *testing.T) {
	legacy := defaultTestData()
	checkBuilderJSON(t, legacy.attemptSettings(), builderAttemptsJSON)
	for _, tc := range []struct{ mode, attempts, want string }{
		{"percent", "", builderAttemptsJSON},
		{"points", `,"attempts":{"limit":2147483647,"interval_seconds":2147483647}`,
			`{"limit":2147483647,"allow_after_pass":false,"interval_seconds":2147483647,"result_policy":"best","reselect_questions":true}`},
		// Отключённые в интерфейсе настройки остаются в документе.
		{"none", `,"attempts":{"limit":1,"allow_after_pass":true,"interval_seconds":600,"result_policy":"last","reselect_questions":false}`,
			`{"limit":1,"allow_after_pass":true,"interval_seconds":600,"result_policy":"last","reselect_questions":false}`},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			raw := `{"schema_version":2,"passing_mode":"` + tc.mode + `"` + tc.attempts + `}`
			data, problem := parseTestData([]byte(raw))
			if problem != nil {
				t.Fatal(problem)
			}
			if data.SchemaVersion != 2 || data.PassingMode != tc.mode {
				t.Fatalf("потеряна версия или режим: %s", builderJSON(t, data))
			}
			checkBuilderJSON(t, data.Attempts, tc.want)
			checkBuilderJSON(t, data.attemptSettings(), tc.want)
			again, problem := parseTestData(builderJSON(t, data))
			if problem != nil || !reflect.DeepEqual(again, data) {
				t.Fatalf("изменились настройки: %+v, %v", again, problem)
			}
		})
	}
}

func TestBuilderV2QuestionMap(t *testing.T) {
	for _, value := range []string{"null", "true", "false"} {
		raw := []byte(`{"schema_version":2,"passing_mode":"none","navigation":{"mode":"free","show_question_map":` + value + `}}`)
		test, problem := parseTestData(raw)
		if problem != nil {
			t.Fatal(problem)
		}
		section, problem := parseTestSectionData(raw, "sections[0].data")
		if problem != nil {
			t.Fatal(problem)
		}
		checkBuilderJSON(t, test.Navigation.ShowQuestionMap, value)
		checkBuilderJSON(t, section.Navigation.ShowQuestionMap, value)
		again, problem := parseTestData(builderJSON(t, test))
		if problem != nil || !reflect.DeepEqual(again, test) {
			t.Fatalf("изменились настройки теста: %+v, %v", again, problem)
		}
		saved, problem := parseTestSectionData(builderJSON(t, section), "sections[0].data")
		if problem != nil || !reflect.DeepEqual(saved, section) {
			t.Fatalf("изменились настройки раздела: %+v, %v", saved, problem)
		}
	}
}

func TestBuilderV2InvalidSettings(t *testing.T) {
	const invalid = "test_validation_failed"
	for _, tc := range []struct{ fragment, field string }{
		{``, "passing_mode"},
		{`,"passing_mode":null`, "passing_mode"},
		{`,"passing_mode":true`, "passing_mode"},
		{`,"passing_mode":""`, "passing_mode"},
		{`,"passing_mode":"absolute"`, "passing_mode"},
		{`,"passing_mode":"none","passing_mode":"percent"`, "passing_mode"},
		{`,"passing_mode":"points","future":1`, "future"},
		{`,"passing_mode":"none","navigation":{"show_question_map":"false"}`, "navigation.show_question_map"},
		{`,"passing_mode":"none","navigation":{"show_question_map":0}`, "navigation.show_question_map"},
		{`,"passing_mode":"none","navigation":{"show_question_map":true,"show_question_map":null}`, "navigation.show_question_map"},
	} {
		t.Run(tc.fragment, func(t *testing.T) {
			raw := []byte(`{"schema_version":2` + tc.fragment + `}`)
			data, problem := parseTestData(raw)
			checkTestProblem(t, problem, invalid, "data."+tc.field)
			section, problem := parseTestSectionData(raw, "sections[1].data")
			checkTestProblem(t, problem, invalid, "sections[1].data."+tc.field)
			if data != nil || section != nil {
				t.Fatal("неверные настройки приняты")
			}
		})
	}
	const prefix = `{"schema_version":2,"passing_mode":"none","attempts":`
	_, problem := parseTestSectionData([]byte(prefix+builderAttemptsJSON+"}"), "sections[1].data")
	checkTestProblem(t, problem, invalid, "sections[1].data.attempts")
	for _, tc := range []struct{ value, field string }{
		{`null`, ""}, {`[]`, ""}, {`false`, ""},
		{`{"limit":0}`, ".limit"}, {`{"limit":-1}`, ".limit"}, {`{"limit":2147483648}`, ".limit"},
		{`{"limit":"2"}`, ".limit"}, {`{"limit":1.5}`, ".limit"}, {`{"limit":null}`, ".limit"},
		{`{"limit":2,"l\u0069mit":3}`, ".limit"}, {`{"Limit":2}`, ".Limit"},
		{`{"interval_seconds":-1}`, ".interval_seconds"}, {`{"interval_seconds":2147483648}`, ".interval_seconds"},
		{`{"interval_seconds":1.5}`, ".interval_seconds"}, {`{"interval_seconds":null}`, ".interval_seconds"},
		{`{"allow_after_pass":0}`, ".allow_after_pass"}, {`{"allow_after_pass":null}`, ".allow_after_pass"},
		{`{"result_policy":"first"}`, ".result_policy"}, {`{"result_policy":null}`, ".result_policy"},
		{`{"reselect_questions":"true"}`, ".reselect_questions"}, {`{"reselect_questions":null}`, ".reselect_questions"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			data, problem := parseTestData([]byte(prefix + tc.value + "}"))
			checkTestProblem(t, problem, invalid, "data.attempts"+tc.field)
			if data != nil {
				t.Fatal("неверные настройки попыток приняты")
			}
		})
	}
}
