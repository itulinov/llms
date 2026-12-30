package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

const builderInputJSON = `{
	"code":"Т-01","name":" Основы ","status":"active","access_mode":"assigned",
	"passing_percent":0,"time_limit_seconds":90,"completion_period_days":7,"result_validity_days":365,
	"data":{"schema_version":1},
	"sections":[{
		"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","code":null,"name":"Основной","sort_order":1,
		"selection_mode":"all","selection_count":null,"order_mode":"random",
		"passing_percent":65.25,"time_limit_seconds":30,"data":{"schema_version":1},
		"items":[{
			"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","question_id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc",
			"sort_order":1,"is_required":true,"points":1.25,"data":{"schema_version":1,"extra":[12345678901234567]}
		},{
			"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","question_id":"eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
			"sort_order":2,"is_required":false,"points":null,"data":{"schema_version":1}
		}]
	}]
}`

const builderFirstItem = "sections[0].items[0]."

func checkBuilderInput(t *testing.T, raw json.RawMessage, field string) *testInput {
	t.Helper()
	in, problem := validateTestInput(readTestRoot(raw), false)
	if field == "" {
		if problem != nil || in == nil {
			t.Fatalf("ожидалась допустимая карточка, получено %v", problem)
		}
		return in
	}
	checkTestProblem(t, problem, "test_validation_failed", field)
	if in != nil {
		t.Fatalf("при ошибке в %s получена карточка", field)
	}
	return nil
}

func TestBuilderInput(t *testing.T) {
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	s := in.Sections[0]
	if in.Name != " Основы " || in.PassingPercent == nil || *in.PassingPercent != "0" ||
		s.PassingPercent == nil || *s.PassingPercent != "65.25" || s.Items[1].Points != nil ||
		*s.Items[0].Points != "1.25" || !s.Items[0].IsRequired || s.Items[0].TestQuestionInfo != nil ||
		string(s.Items[0].Data["extra"]) != "[12345678901234567]" {
		t.Fatalf("потеряны поля карточки: %s", builderJSON(t, in))
	}
	again := checkBuilderInput(t, builderJSON(t, in), "")
	if !reflect.DeepEqual(in, again) {
		t.Fatalf("изменились данные после записи и чтения: %s", builderJSON(t, again))
	}
	in.AccessMode = "open"
	in.PassingPercent, in.TimeLimitSeconds, in.CompletionPeriodDays, in.ResultValidityDays = nil, nil, nil, nil
	in.Sections[0].PassingPercent, in.Sections[0].TimeLimitSeconds = nil, nil
	in.Sections[0].Items = []testItem{}
	again = checkBuilderInput(t, builderJSON(t, in), "")
	if !reflect.DeepEqual(in, again) {
		t.Fatalf("изменились пустые поля: %s", builderJSON(t, again))
	}
	if again.passingMode() != "percent" || again.Sections[0].passingMode() != "none" {
		t.Fatal("пустой процент в версии 1 оставляет общий порог незаполненным и отключает порог раздела")
	}
}

func TestBuilderInputTypes(t *testing.T) {
	for _, raw := range []string{"", `{"name":`, `null`, `[]`, `{} {}`} {
		checkBuilderInput(t, []byte(raw), "body")
	}
	for _, tc := range []struct{ from, to, field string }{
		{`"code":"Т-01"`, `"code":1`, "code"},
		{`"name":" Основы "`, `"name":"\u0000"`, "name"},
		{`"status":"active"`, `"status":null`, "status"},
		{`"access_mode":"assigned"`, `"access_mode":false`, "access_mode"},
		{`"sections":[`, `"sections":null,"sections":[`, "sections"},
		{`"name":"Основной"`, `"name":null`, "sections[0].name"},
		{`"selection_count":null`, `"selection_count":1.5`, "sections[0].selection_count"},
		{`"order_mode":"random"`, `"order_mode":1`, "sections[0].order_mode"},
		{`"items":[`, `"items":false,"items":[`, "sections[0].items"},
		{`"is_required":true`, `"is_required":null`, builderFirstItem + "is_required"},
		{`"is_required":true`, `"is_required":"true"`, builderFirstItem + "is_required"},
		{`"data":{"schema_version":1}`, `"data":null`, "data"},
		{`"data":{"schema_version":1}`, `"data":{"schema_version":1,"display":true}`, "data.display"},
		{`"time_limit_seconds":30,"data"`, `"time_limit_seconds":30,"unknown"`, "sections[0].data"},
		{`"points":1.25,"data"`, `"points":1.25,"other"`, builderFirstItem + "data"},
		{`"code":"Т-01"`, `"published_version":3`, "published_version"},
		{`"code":"Т-01"`, `"can_publish":true`, "can_publish"},
		{`"is_required":true`, `"question_status":"active"`, builderFirstItem + "question_status"},
		{`"points":1.25`, `"effective_points":1`, builderFirstItem + "effective_points"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			raw := strings.Replace(builderInputJSON, tc.from, tc.to, 1)
			checkBuilderInput(t, []byte(raw), tc.field)
		})
	}
	for i, field := range []string{"data", "sections[0].data", builderFirstItem + "data"} {
		parts := strings.Split(builderInputJSON, `"schema_version":1`)
		raw := strings.Join(parts[:i+1], `"schema_version":1`) + `"schema_version":3` +
			strings.Join(parts[i+1:], `"schema_version":1`)
		in, problem := validateTestInput(readTestRoot([]byte(raw)), false)
		checkTestProblem(t, problem, "test_unsupported_schema_version", field+".schema_version")
		if in != nil {
			t.Fatalf("неизвестную версию %s нельзя перезаписывать", field)
		}
	}
}

func TestBuilderNumericLimits(t *testing.T) {
	percentOK := []string{"null", "0", "0.00", "0.01", "99.99", "100", "100.00", "1e2", "1e-2"}
	percentBad := []string{"-0.01", "0.001", "100.01", "1.000", "1e-3", "1e3", "99.9999999999999999", `"50"`, "false"}
	integerOK := []string{"null", "1", "2147483647"}
	integerBad := []string{"0", "-1", "1.5", "2147483648", "9223372036854775808", `"1"`, "false"}
	for _, tc := range []struct {
		field, key, initial string
		valid, invalid      []string
	}{
		{"passing_percent", "passing_percent", "0", percentOK, percentBad},
		{"sections[0].passing_percent", "passing_percent", "65.25", percentOK, percentBad},
		{"time_limit_seconds", "time_limit_seconds", "90", integerOK, integerBad},
		{"sections[0].time_limit_seconds", "time_limit_seconds", "30", integerOK, integerBad},
		{"completion_period_days", "completion_period_days", "7", integerOK, integerBad},
		{"result_validity_days", "result_validity_days", "365", integerOK, integerBad},
		{builderFirstItem + "points", "points", "1.25",
			[]string{"null", "0.0001", "1e-4", "1.2345", "99999999.9999", "999999999999e-4"},
			[]string{"0", "-1", "1e-5", "0.00001", "1.00000", "99999999.99991", "100000000", "1e2147483647", `"1"`, "[]"}},
	} {
		t.Run(tc.field, func(t *testing.T) {
			key := `"` + tc.key + `":`
			check := func(v, field string) {
				t.Helper()
				raw := strings.Replace(builderInputJSON, key+tc.initial, key+v, 1)
				if !strings.Contains(builderInputJSON, key+tc.initial) {
					t.Fatalf("не удалось заменить %s", key)
				}
				checkBuilderInput(t, []byte(raw), field)
			}
			for _, v := range tc.valid {
				check(v, "")
			}
			for _, v := range tc.invalid {
				check(v, tc.field)
			}
		})
	}
}

func TestBuilderStructure(t *testing.T) {
	const secondItem = "sections[0].items[1]."
	for _, tc := range []struct {
		field  string
		change func(*testInput, *testSection)
	}{
		{"name", func(in *testInput, _ *testSection) { in.Name = " \t\n\u00a0" }},
		{"status", func(in *testInput, _ *testSection) { in.Status = "published" }},
		{"access_mode", func(in *testInput, _ *testSection) { in.AccessMode = "public" }},
		{"sections", func(in *testInput, _ *testSection) { in.Sections = []testSection{} }},
		{"sections[0].id", func(_ *testInput, s *testSection) { s.ID = "xyz" }},
		{"sections[0].name", func(_ *testInput, s *testSection) { s.Name = "\t\n  " }},
		{"sections[0].sort_order", func(_ *testInput, s *testSection) { s.SortOrder = 0 }},
		{"sections[0].selection_mode", func(_ *testInput, s *testSection) { s.SelectionMode = "some" }},
		{"sections[0].selection_count", func(_ *testInput, s *testSection) { s.SelectionCount = &s.SortOrder }},
		{"sections[0].selection_count", func(_ *testInput, s *testSection) { s.SelectionMode = "random" }},
		{"sections[0].order_mode", func(_ *testInput, s *testSection) { s.OrderMode = "all" }},
		{builderFirstItem + "id", func(_ *testInput, s *testSection) { s.Items[0].ID = "" }},
		{builderFirstItem + "id", func(_ *testInput, s *testSection) { s.Items[0].ID = s.ID }},
		{builderFirstItem + "question_id", func(_ *testInput, s *testSection) { s.Items[0].QuestionID = "bad-id" }},
		{builderFirstItem + "sort_order", func(_ *testInput, s *testSection) { s.Items[0].SortOrder = -1 }},
		{secondItem + "id", func(_ *testInput, s *testSection) { s.Items[1].ID = strings.ToUpper(s.Items[0].ID) }},
		{secondItem + "question_id", func(_ *testInput, s *testSection) { s.Items[1].QuestionID = s.Items[0].QuestionID }},
		{secondItem + "sort_order", func(_ *testInput, s *testSection) { s.Items[1].SortOrder = 1 }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			in := checkBuilderInput(t, []byte(builderInputJSON), "")
			tc.change(in, &in.Sections[0])
			checkBuilderInput(t, builderJSON(t, in), tc.field)
		})
	}
}

func TestBuilderIDsAndOrderAcrossSections(t *testing.T) {
	for _, tc := range []struct {
		field  string
		change func(*testSection, *testSection)
	}{
		{"", func(a, b *testSection) { b.Items[0].QuestionID = strings.ToUpper(b.Items[0].QuestionID) }},
		{"sections[1].id", func(a, b *testSection) { b.ID = strings.ToUpper(a.ID) }},
		{"sections[1].sort_order", func(a, b *testSection) { b.SortOrder = a.SortOrder }},
		{"sections[1].items[0].id", func(a, b *testSection) { b.Items[0].ID = a.Items[0].ID }},
		{"sections[1].items[0].question_id", func(a, b *testSection) {
			b.Items[0].QuestionID = strings.ToUpper(a.Items[0].QuestionID)
		}},
	} {
		in := checkBuilderInput(t, []byte(builderInputJSON), "")
		next := in.Sections[0]
		next.ID = "ffffffff-ffff-4fff-8fff-ffffffffffff"
		next.SortOrder = 2
		next.Items = next.Items[1:]
		next.Items[0].SortOrder = 1
		in.Sections[0].Items = in.Sections[0].Items[:1]
		tc.change(&in.Sections[0], &next)
		in.Sections = append(in.Sections, next)
		got := checkBuilderInput(t, builderJSON(t, in), tc.field)
		if got != nil && got.Sections[1].Items[0].QuestionID != strings.ToLower(next.Items[0].QuestionID) {
			t.Fatal("UUID вопроса не приведён к формату PostgreSQL")
		}
	}
}

func TestBuilderStatusReadinessAndPublication(t *testing.T) {
	version := 5
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, status := range []string{"draft", "active", "closed", "archive"} {
		for _, ready := range []bool{false, true} {
			for _, published := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/готов=%t/опубликован=%t", status, ready, published), func(t *testing.T) {
					in := checkBuilderInput(t, []byte(builderInputJSON), "")
					in.Status = status
					if !ready {
						in.PassingPercent = nil
					}
					saved := checkBuilderInput(t, builderJSON(t, in), "")
					card := testCard{testInput: *saved, CanPublish: ready}
					for i := range card.Sections[0].Items {
						card.Sections[0].Items[i].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionActive, DefaultPoints: "1"}
					}
					if published {
						card.PublishedVersion = &version
						card.PublishedAt = &at
					}
					before := builderJSON(t, card)
					warnings := card.publicationWarnings()
					if (len(warnings) == 0) != ready || card.Status != status ||
						(card.PublishedVersion != nil) != published || (card.PublishedAt != nil) != published ||
						!reflect.DeepEqual(before, builderJSON(t, card)) {
						t.Fatalf("изменились независимые признаки карточки: %s, %v", builderJSON(t, card), warnings)
					}
				})
			}
		}
	}
}

func TestBuilderHiddenResults(t *testing.T) {
	// При отключении результата пропущенные флаги получают обычные значения
	// по умолчанию, а переданные остаются в документе до повторного включения.
	const data = `{"schema_version":1,"results":{"show_result":false,
		"show_points":false,"show_correct_answers":true,"show_feedback":true}}`
	raw := strings.Replace(builderInputJSON, minimalTestDocument, data, 1)
	in := checkBuilderInput(t, []byte(raw), "")
	want := testResults{ShowPercent: true, ShowGrade: true, ShowCorrectAnswers: true, ShowFeedback: true}
	if in.Data.Results != want {
		t.Fatalf("потеряны настройки скрытого результата: %+v", in.Data.Results)
	}
	in.Data.Results.ShowResult = true
	want.ShowResult = true
	saved := checkBuilderInput(t, builderJSON(t, in), "")
	if saved.Data.Results != want {
		t.Fatalf("изменились настройки при включении результата: %+v", saved.Data.Results)
	}
	invalid := strings.Replace(raw, `"show_feedback":true`, `"show_feedback":"true"`, 1)
	checkBuilderInput(t, []byte(invalid), "data.results.show_feedback")
}

func TestBuilderDeadlinePolicy(t *testing.T) {
	for _, policy := range []string{"hard", "soft", "require_full_time"} {
		for _, hasPeriod := range []bool{false, true} {
			for _, hasTimer := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/срок=%t/таймер=%t", policy, hasPeriod, hasTimer), func(t *testing.T) {
					in := checkBuilderInput(t, []byte(builderInputJSON), "")
					in.Data.DeadlinePolicy = policy
					if !hasPeriod {
						in.CompletionPeriodDays = nil
					}
					if !hasTimer {
						in.TimeLimitSeconds = nil
					}
					field := ""
					if policy != "hard" && hasPeriod && !hasTimer {
						field = "time_limit_seconds"
					}
					raw := builderJSON(t, in)
					checkBuilderInput(t, raw, field)
					created, problem := validateTestInput(readTestRoot(raw), true)
					if field != "" {
						checkTestProblem(t, problem, "test_validation_failed", field)
					} else if problem != nil || created.Data.DeadlinePolicy != policy {
						t.Fatalf("политика времени при создании: %+v, %v", created, problem)
					}
				})
			}
		}
	}
}

func TestBuilderGradingScale(t *testing.T) {
	const boundaries = "data.grading_scale.boundaries"
	for _, tc := range []struct {
		name    string
		enabled bool
		values  []testGradeBoundary
		field   string
	}{
		{"отключена", false, []testGradeBoundary{{"10", ""}}, ""},
		{"отключена с лишним знаком", false, []testGradeBoundary{{"10.000", ""}}, boundaries + "[0].percent"},
		{"нулевая граница", true, []testGradeBoundary{{"0", "Зачёт"}}, ""},
		{"диапазон", true, []testGradeBoundary{{"0.00", "А"}, {"0.01", "Б"}, {"100", "В"}}, ""},
		{"пустая", true, []testGradeBoundary{}, boundaries},
		{"первая", true, []testGradeBoundary{{"0.01", "А"}}, boundaries + "[0].percent"},
		{"отрицательная", true, []testGradeBoundary{{"-0.01", "А"}}, boundaries + "[0].percent"},
		{"максимум", true, []testGradeBoundary{{"0", "А"}, {"100.01", "Б"}}, boundaries + "[1].percent"},
		{"точность", true, []testGradeBoundary{{"0", "А"}, {"0.001", "Б"}}, boundaries + "[1].percent"},
		{"лишний ноль", true, []testGradeBoundary{{"0", "А"}, {"75.000", "Б"}}, boundaries + "[1].percent"},
		{"без округления", true, []testGradeBoundary{{"0", "А"}, {"74.9999999999999999", "Б"}}, boundaries + "[1].percent"},
		{"дубль", true, []testGradeBoundary{{"0", "А"}, {"75.00", "Б"}, {"75", "В"}}, boundaries + "[2].percent"},
		{"порядок", true, []testGradeBoundary{{"0", "А"}, {"75", "Б"}, {"74.99", "В"}}, boundaries + "[2].percent"},
		{"оценка", true, []testGradeBoundary{{"0", " \t\n"}}, boundaries + "[0].grade"},
		{"нулевой символ", false, []testGradeBoundary{{"0", "А\x00"}}, boundaries + "[0].grade"},
		{"вторая оценка", true, []testGradeBoundary{{"0", "А"}, {"75", "\u00a0\u0085"}}, boundaries + "[1].grade"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := checkBuilderInput(t, []byte(builderInputJSON), "")
			in.Data.GradingScale = testGradingScale{Enabled: tc.enabled, Boundaries: tc.values}
			raw := builderJSON(t, in)
			got := checkBuilderInput(t, raw, tc.field)
			created, problem := validateTestInput(readTestRoot(raw), true)
			if tc.field != "" {
				checkTestProblem(t, problem, "test_validation_failed", tc.field)
				return
			}
			if problem != nil || !reflect.DeepEqual(created, got) || !reflect.DeepEqual(got.Data.GradingScale, in.Data.GradingScale) {
				t.Fatalf("шкала после POST и PUT должна совпадать с исходной, ошибка %v", problem)
			}
			if *got.PassingPercent != "0" || *got.Sections[0].PassingPercent != "65.25" {
				t.Fatal("шкала изменила проходные баллы")
			}
		})
	}
}

func TestBuilderGradingThresholds(t *testing.T) {
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	if in.Data.RequireAllSections || in.Data.GradingScale.Enabled {
		t.Fatal("по умолчанию оба параметра должны быть выключены")
	}
	boundaries := []testGradeBoundary{{"0", "Низкая"}, {"60", "Средняя"}, {"90", "Высокая"}}
	threshold := testNumber("75.01")
	for _, enabled := range []bool{false, true} {
		for _, require := range []bool{false, true} {
			in.Data.GradingScale = testGradingScale{Enabled: enabled, Boundaries: boundaries}
			in.Data.RequireAllSections = require
			for _, percent := range []*testNumber{nil, &threshold} {
				in.PassingPercent, in.Sections[0].PassingPercent = percent, percent
				got := checkBuilderInput(t, builderJSON(t, in), "")
				if !reflect.DeepEqual(got, in) {
					t.Fatalf("пороги и шкала должны сохраняться независимо: %s", builderJSON(t, got))
				}
			}
		}
	}
}

// Контракт будущего проигрывателя на фиксированных примерах. Точность
// сравнения задают сотые процента из документа, а не процент на экране.
func TestBuilderComparisonBeforeRounding(t *testing.T) {
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	threshold := testNumber("75")
	in.PassingPercent = &threshold
	in.Data.GradingScale = testGradingScale{Enabled: true, Boundaries: []testGradeBoundary{
		{"0", "Низкая"}, {"60", "Удовлетворительно"}, {"75.00", "Хорошо"}, {"90", "Отлично"},
	}}
	saved := checkBuilderInput(t, builderJSON(t, in), "")
	for _, tc := range []struct {
		score, maxScore int64
		passed          bool
		grade           string
		display         int64 // сотые процента после half_up
	}{
		{0, 4, false, "Низкая", 0},
		{74985, 100000, false, "Удовлетворительно", 7499},
		{74994, 100000, false, "Удовлетворительно", 7499},
		{74995, 100000, false, "Удовлетворительно", 7500},
		{74999, 100000, false, "Удовлетворительно", 7500},
		{3, 4, true, "Хорошо", 7500},
		{89999, 100000, true, "Хорошо", 9000},
		{9, 10, true, "Отлично", 9000},
		{4, 4, true, "Отлично", 10000},
	} {
		reached := func(percent testNumber) bool {
			units, ok := testPercent(percent)
			if !ok {
				t.Fatalf("недопустимый процент %s", percent)
			}
			return tc.score*10000 >= units*tc.maxScore
		}
		passed := reached(*saved.PassingPercent)
		var grade string
		for _, boundary := range saved.Data.GradingScale.Boundaries {
			if reached(boundary.Percent) {
				grade = boundary.Grade
			}
		}
		display := (tc.score*10000 + tc.maxScore/2) / tc.maxScore
		if passed != tc.passed || grade != tc.grade || display != tc.display {
			t.Errorf("%d/%d: успех %t, оценка %q, сотых процента %d", tc.score, tc.maxScore, passed, grade, display)
		}
	}
}

func TestBuilderSelectionAndWarnings(t *testing.T) {
	for _, tc := range []struct {
		count    int
		required int
		rejected bool
		warning  string
	}{
		{-1, 0, true, ""},
		{0, 0, true, ""},
		{2147483648, 0, true, ""},
		{1, 1, false, ""},
		{2, 1, false, ""},
		{2, 2, false, ""},
		{3, 1, false, "Размер выборки превышает число вопросов"},
		{2147483647, 0, false, "Размер выборки превышает число вопросов"},
		{1, 2, false, "Обязательных вопросов больше размера выборки"},
	} {
		t.Run(fmt.Sprintf("K=%d/R=%d", tc.count, tc.required), func(t *testing.T) {
			in := checkBuilderInput(t, []byte(builderInputJSON), "")
			s := &in.Sections[0]
			s.SelectionMode = "random"
			s.SelectionCount = &tc.count
			s.OrderMode = "sequential"
			for i := range s.Items {
				s.Items[i].IsRequired = i < tc.required
			}
			const field = "sections[0].selection_count"
			if tc.rejected {
				checkBuilderInput(t, builderJSON(t, in), field)
				return
			}
			saved := checkBuilderInput(t, builderJSON(t, in), "")
			card := testCard{testInput: *saved}
			if got := card.Sections[0].selectedCount(); got != tc.count {
				t.Fatalf("к выдаче %d, ожидалось %d", got, tc.count)
			}
			for i := range card.Sections[0].Items {
				card.Sections[0].Items[i].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionActive, DefaultPoints: "1"}
			}
			var want []testWarning
			if tc.warning != "" {
				want = []testWarning{{field, tc.warning}}
			}
			if got := card.publicationWarnings(); !reflect.DeepEqual(got, want) {
				t.Fatalf("получены предупреждения %v, ожидались %v", got, want)
			}
		})
	}
}

func TestBuilderThresholdWarnings(t *testing.T) {
	zero, equal, above := testNumber("0"), testNumber("6.2500"), testNumber("6.2501")
	maximum := testNumber("99999999999999.9999")
	for _, tc := range []struct {
		mode            string
		percent, points *testNumber
		field           string
	}{
		{"none", nil, nil, ""},
		{"percent", nil, nil, "passing_percent"},
		{"percent", &zero, nil, ""},
		{"points", nil, nil, "passing_points"},
		{"points", nil, &zero, ""},
		{"points", nil, &equal, ""},
		{"points", nil, &above, "passing_points"},
		{"points", nil, &maximum, "passing_points"},
	} {
		for _, section := range []bool{false, true} {
			in := checkBuilderInput(t, []byte(builderInputJSON), "")
			s := &in.Sections[0]
			in.Data.SchemaVersion, in.Data.PassingMode, in.PassingPercent = 2, "none", nil
			s.Data.SchemaVersion, s.Data.PassingMode, s.PassingPercent = 2, "none", nil
			field := tc.field
			if section {
				s.Data.PassingMode, s.PassingPercent, s.PassingPoints = tc.mode, tc.percent, tc.points
				if field != "" {
					field = "sections[0]." + field
				}
			} else {
				in.Data.PassingMode, in.PassingPercent, in.PassingPoints = tc.mode, tc.percent, tc.points
			}
			// Даже недостижимый порог не мешает сохранить черновик.
			card := testCard{testInput: *checkBuilderInput(t, builderJSON(t, in), "")}
			for i := range card.Sections[0].Items {
				card.Sections[0].Items[i].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionActive, DefaultPoints: "5"}
			}
			warnings := card.publicationWarnings()
			if field == "" && len(warnings) != 0 || field != "" && (len(warnings) != 1 || warnings[0].Field != field) {
				t.Errorf("%s, раздел %t: ожидалось поле %q, получено %v", tc.mode, section, field, warnings)
			}
		}
	}
}

func TestBuilderIncompleteActiveTest(t *testing.T) {
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	in.PassingPercent = nil
	empty := in.Sections[0]
	empty.ID = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	empty.SortOrder = 2
	empty.Items = []testItem{}
	in.Sections = append(in.Sections, empty)
	saved := checkBuilderInput(t, builderJSON(t, in), "")
	card := testCard{testInput: *saved}
	card.Sections[0].Items[0].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionDraft}
	card.Sections[0].Items[1].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionArchive}
	var fields []string
	for _, warning := range card.publicationWarnings() {
		fields = append(fields, warning.Field)
	}
	want := []string{"passing_percent", builderFirstItem + "question_id", "sections[0].items[1].question_id", "sections[1].items"}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("получены предупреждения %v, ожидались %v", fields, want)
	}
	card.Sections = nil
	if warnings := card.publicationWarnings(); len(warnings) != 2 || warnings[1].Field != "sections" {
		t.Fatalf("тест без разделов: %v", warnings)
	}
}

// Сверяем предупреждения с v_tests после изменений конструктора и банка.
// У всех состояний одна и та же карточка, а после публикации и одна версия.
func TestBuilderPostgresReadiness(t *testing.T) {
	url := os.Getenv("AUTH_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("Для сверки с v_tests требуется AUTH_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newTestDatabase(t, ctx, url)
	_, err := db.Exec(ctx, `
		INSERT INTO accounts(login, password_hash, role) VALUES ('author', 'hash', 'admin');
		INSERT INTO tests(name, passing_percent) VALUES ('Тест', 0);
		INSERT INTO test_sections(test_id, name, sort_order) SELECT id, 'Основной', 1 FROM tests;
		INSERT INTO questions(title, content, status) VALUES ('А', 'А', 'active'), ('Б', 'Б', 'active');
	`)
	if err != nil {
		t.Fatal(err)
	}
	var id string
	var actor user
	if err := db.QueryRow(ctx, "SELECT t.id::text, a.id::text, a.login FROM tests t CROSS JOIN accounts a").
		Scan(&id, &actor.ID, &actor.Login); err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, userKey{}, actor)
	store := pgTestStore{db}
	for _, step := range []struct {
		sql, status      string
		ready, published bool
	}{
		{`UPDATE tests SET status='active'`, "active", false, false},
		{`INSERT INTO test_questions(test_id, section_id, question_id, sort_order, is_required)
		  SELECT s.test_id, s.id, q.id, row_number() OVER (ORDER BY q.title), true
		  FROM test_sections s CROSS JOIN questions q`, "active", true, false},
		{`UPDATE tests SET status='draft'`, "draft", true, false},
		{`INSERT INTO test_versions(test_id, version, source_revision, published_by, published_by_login, data)
		  SELECT t.id, 1, t.revision, a.id, a.login, '{"schema_version":1}' FROM tests t CROSS JOIN accounts a`, "draft", true, true},
		{`UPDATE tests SET status='active', passing_percent=NULL`, "active", false, true},
		{`UPDATE tests SET passing_percent=0`, "active", true, true},
		{`UPDATE test_sections SET selection_mode='random', selection_count=1`, "active", false, true},
		{`UPDATE test_sections SET selection_count=3`, "active", false, true},
		{`UPDATE test_sections SET selection_count=2`, "active", true, true},
		{`UPDATE questions SET status='archive' WHERE title='Б'`, "active", false, true},
		{`UPDATE tests SET status='closed'`, "closed", false, true},
		{`UPDATE questions SET status='active'`, "closed", true, true},
		{`UPDATE tests SET status='archive'`, "archive", true, true},
	} {
		if _, err := db.Exec(ctx, step.sql); err != nil {
			t.Fatal(err)
		}
		card, err := store.read(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		section := card.Sections[0]
		if got := section.selectedCount(); int64(got) != card.SelectedQuestionsCount {
			t.Fatalf("после %s к выдаче %d, в v_tests %d", step.sql, got, card.SelectedQuestionsCount)
		}
		warnings := card.Warnings
		if card.Status != step.status || card.CanPublish != step.ready || (len(warnings) == 0) != card.CanPublish ||
			(card.PublishedVersion != nil) != step.published || (card.PublishedAt != nil) != step.published ||
			(step.published && *card.PublishedVersion != 1) {
			t.Fatalf("после %s получено %s, предупреждения %v", step.sql, builderJSON(t, card), warnings)
		}
	}
	t.Run("Thresholds", func(t *testing.T) {
		testPostgresThresholds(t, ctx, store, id)
	})
}

func testPostgresThresholds(t *testing.T, ctx context.Context, store pgTestStore, id string) {
	// Первый раздел выдаёт обязательные 3 балла и один из вопросов на 5, 7, 9.
	// Второй добавляет 0,0001 ко всем вариантам.
	_, err := store.pool.Exec(ctx, `
		UPDATE tests SET passing_percent=NULL, passing_points=8.0001, data='{"schema_version":2,"passing_mode":"points"}';
		UPDATE test_questions SET points=3 WHERE sort_order=1;
		UPDATE test_questions SET is_required=false WHERE sort_order=2;
		UPDATE questions SET default_points=5 WHERE title='Б';
		INSERT INTO test_sections(test_id, name, sort_order) SELECT id, 'Второй', 2 FROM tests;
		WITH added AS (
			INSERT INTO questions(title, content, status, default_points)
			VALUES ('В','В','active',7), ('Г','Г','active',9), ('Д','Д','active',0.0001) RETURNING id, title
		)
		INSERT INTO test_questions(test_id, section_id, question_id, sort_order)
		SELECT s.test_id, s.id, q.id, row_number() OVER (ORDER BY q.title)+2
		FROM test_sections s JOIN added q ON s.sort_order=CASE WHEN q.title='Д' THEN 2 ELSE 1 END`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE questions SET type='gap_fill', data=$1", gapDocumentV2); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ sql, field string }{
		{`UPDATE questions SET default_points=0.0001 WHERE title='А'`, ""},
		{`UPDATE tests SET passing_points=8.0002`, "passing_points"},
		{`UPDATE test_sections SET selection_count=5 WHERE sort_order=1`, "sections[0].selection_count"},
		{`UPDATE test_sections SET selection_count=2 WHERE sort_order=1`, "passing_points"},
		{`UPDATE tests SET passing_points=8.0001`, ""},
		{`UPDATE questions SET default_points=4.9999 WHERE title='Б'`, "passing_points"},
		{`UPDATE tests SET passing_points=NULL, data='{"schema_version":2,"passing_mode":"none"}'`, ""},
		{`UPDATE test_sections SET passing_points=8, data='{"schema_version":2,"passing_mode":"points"}' WHERE sort_order=1`, "sections[0].passing_points"},
		{`UPDATE questions SET default_points=5 WHERE title='Б'`, ""},
		{`UPDATE test_sections SET passing_points=NULL WHERE sort_order=1`, "sections[0].passing_points"},
		{`UPDATE test_sections SET passing_points=0 WHERE sort_order=1`, ""},
		{`UPDATE test_sections SET data='{"schema_version":2,"passing_mode":"percent"}' WHERE sort_order=2`, "sections[1].passing_percent"},
		{`UPDATE test_sections SET passing_percent=0 WHERE sort_order=2`, ""},
	} {
		if _, err := store.pool.Exec(ctx, step.sql); err != nil {
			t.Fatal(err)
		}
		card, err := store.read(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ready := step.field == ""
		if card.CanPublish != ready || (len(card.Warnings) == 0) != ready ||
			(!ready && (len(card.Warnings) != 1 || card.Warnings[0].Field != step.field)) {
			t.Fatalf("после %s ожидалось поле %q, v_tests.can_publish=%t, Go %v", step.sql, step.field, card.CanPublish, card.Warnings)
		}
		expected := expectedSnapshot(card)
		_, err = store.previewSnapshot(ctx, id, expected)
		if ready {
			if err != nil {
				t.Fatalf("после %s отказано в предпросмотре: %v", step.sql, err)
			}
			continue
		}
		input := testPublishInput{snapshotRevisions: expected, ExpectedPublishedVersion: card.PublishedVersion}
		_, publishErr := store.publish(ctx, id, input, answerID1)
		for _, failure := range []error{err, publishErr} {
			var problem *testError
			if !errors.As(failure, &problem) || problem.Field != step.field {
				t.Fatalf("после %s под блокировкой ожидалось поле %s, получено %v", step.sql, step.field, failure)
			}
		}
	}
	checkPublicationCount(t, ctx, store.pool, id, 1)
}

func builderV2Input(rootMode, sectionMode string) string {
	raw := builderInputJSON
	for _, mode := range []string{rootMode, sectionMode} {
		raw = strings.Replace(raw, minimalTestDocument, `{"schema_version":2,"passing_mode":"`+mode+`"}`, 1)
	}
	return raw
}

func TestBuilderV2Thresholds(t *testing.T) {
	for _, tc := range []struct{ mode, percent, points, field string }{
		{"none", "null", "null", ""},
		{"none", "0", "null", "passing_percent"},
		{"none", "null", "0", "passing_points"},
		{"percent", "null", "null", ""},
		{"percent", "0", "null", ""},
		{"percent", "100.00", "null", ""},
		{"percent", "100.01", "null", "passing_percent"},
		{"percent", "0.001", "null", "passing_percent"},
		{"percent", "0", "1", "passing_points"},
		{"percent", "null", "1", "passing_points"},
		{"points", "null", "null", ""},
		{"points", "0", "null", "passing_percent"},
		{"points", "1", "1", "passing_percent"},
		{"points", "null", "0", ""},
		{"points", "null", "0.0001", ""},
		{"points", "null", "99999999999999.9999", ""},
		{"points", "null", "999999999999999999e-4", ""},
		{"points", "null", "100000000000000", "passing_points"},
		{"points", "null", "-0.0001", "passing_points"},
		{"points", "null", "1.00000", "passing_points"},
		{"points", "null", "1e-5", "passing_points"},
		{"points", "null", "1e2147483647", "passing_points"},
		{"points", "null", `"1"`, "passing_points"},
		{"points", "null", "false", "passing_points"},
	} {
		t.Run(tc.mode+"/"+tc.percent+"/"+tc.points, func(t *testing.T) {
			for _, section := range []bool{false, true} {
				raw := builderV2Input(tc.mode, "percent")
				original, field := `"passing_percent":0`, tc.field
				if section {
					raw = builderV2Input("percent", tc.mode)
					original = `"passing_percent":65.25`
					if field != "" {
						field = "sections[0]." + field
					}
				}
				raw = strings.Replace(raw, original, `"passing_percent":`+tc.percent+`,"passing_points":`+tc.points, 1)
				in := checkBuilderInput(t, []byte(raw), field)
				if in == nil {
					continue
				}
				mode, percent, points := in.passingMode(), in.PassingPercent, in.PassingPoints
				if section {
					s := &in.Sections[0]
					mode, percent, points = s.passingMode(), s.PassingPercent, s.PassingPoints
				}
				if mode != tc.mode {
					t.Fatalf("режим %s, ожидался %s", mode, tc.mode)
				}
				checkBuilderJSON(t, percent, tc.percent)
				checkBuilderJSON(t, points, tc.points)
				saved := builderJSON(t, in)
				if got := checkBuilderInput(t, saved, ""); !reflect.DeepEqual(in, got) {
					t.Fatalf("изменились настройки после чтения: %s", saved)
				}
			}
		})
	}
}

func TestBuilderV2PlacementLimits(t *testing.T) {
	// Раздел первой версии может содержать индивидуальный лимит в тесте второй версии.
	raw := strings.Replace(builderInputJSON, minimalTestDocument, `{"schema_version":2,"passing_mode":"percent"}`, 1)
	const field = builderFirstItem + "max_answer_attempts"
	for _, tc := range []struct{ value, field string }{
		{"null", ""}, {"1", ""}, {"2147483647", ""},
		{"0", field}, {"-1", field}, {"2147483648", field}, {"1.5", field}, {`"2"`, field}, {"false", field},
	} {
		t.Run(tc.value, func(t *testing.T) {
			body := strings.Replace(raw, `"points":1.25`, `"max_answer_attempts":`+tc.value, 1)
			in := checkBuilderInput(t, []byte(body), tc.field)
			if in == nil {
				return
			}
			again := checkBuilderInput(t, builderJSON(t, in), "")
			item := again.Sections[0].Items[0]
			checkBuilderJSON(t, item.MaxAnswerAttempts, tc.value)
			checkBuilderJSON(t, item.Data, `{"schema_version":1,"extra":[12345678901234567]}`)
		})
	}
}

func TestBuilderVersionCombinations(t *testing.T) {
	for _, tc := range []struct{ from, to, field string }{
		{`"passing_percent":0`, `"passing_points":0`, "passing_points"},
		{`"passing_percent":65.25`, `"passing_points":1`, "sections[0].passing_points"},
		{`"time_limit_seconds":30,"data":{"schema_version":1}`, `"data":{"schema_version":2,"passing_mode":"percent"}`, "sections[0].data.schema_version"},
		{`"points":1.25`, `"max_answer_attempts":1`, builderFirstItem + "max_answer_attempts"},
		{`"points":1.25`, `"max_answer_attempts":null`, ""},
		{`"passing_percent":0`, `"passing_points":null`, ""},
	} {
		raw := strings.Replace(builderInputJSON, tc.from, tc.to, 1)
		checkBuilderInput(t, []byte(raw), tc.field)
	}
	_, problem := parseTestQuestionData([]byte(`{"schema_version":2,"extra":1}`), "data")
	checkTestProblem(t, problem, "test_unsupported_schema_version", "data.schema_version")
}
