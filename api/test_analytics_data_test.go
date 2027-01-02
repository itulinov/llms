package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// В каждой строке и сводке идентификатор однозначно определяет метрику.
func TestAnalyticsCatalog(t *testing.T) {
	for _, report := range []analyticsReport{
		"summary", "assignments", "results", "tests", "publications", "employees", "organizations",
		"subdivisions", "positions", "attempts", "sections", "questions", "distribution", "events", "dynamics",
	} {
		rules, ok := report.rules()
		if !ok || len(rules.metrics) == 0 || len(rules.bases) == 0 || report != analyticsSummary && len(rules.groups) == 0 {
			t.Fatalf("Неполный контракт отчёта %s", report)
		}
		seen := make(map[analyticsMetricID]bool)
		for _, id := range rules.metrics {
			if id == "" || seen[id] {
				t.Fatalf("Некорректная метрика %q отчёта %s", id, report)
			}
			seen[id] = true
		}
	}
}

func TestAnalyticsNormalizedJSON(t *testing.T) {
	for _, tc := range []struct{ path, fields string }{
		{"summary", `"filters":{"has_due":false,"available_from":{"from":"2026-01-01T00:00:00Z"}}`},
		{"report", `"report":"results","filters":{"percent_bounds":[0,99.99,100],"score":{"min":0,"max":99999999999999.9999}}`},
		{"report", `"report":"distribution","filters":{` + analyticsDistributionFilter + `,"numeric_bounds":[-999999999.999999,0.000001]}`},
		{"options", `"report":"publications","q":"  Архив  ","filters":{"test_ids":["` + strings.ToUpper(answerID1) + `","` + answerID1 + `"]}`},
		{"details", `"report":"questions","metric":"issued","detail_part":"records","selection":{"question_id":"` + answerID1 + `","question_revision":9223372036854775807}`},
		{"export", `"report":"results","metric":"passed","detail_part":"records","format":"xlsx","include_personal_data":true`},
	} {
		in := parseAnalytics(t, tc.path, analyticsBody(tc.fields), "")
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		got := parseAnalytics(t, tc.path, string(raw), "")
		if !reflect.DeepEqual(in, got) {
			t.Fatalf("%s: параметры изменились после сериализации %s", tc.path, raw)
		}
	}
}

func TestAnalyticsResponseJSON(t *testing.T) {
	now := time.Date(2026, 12, 31, 0, 0, 0, 123456000, time.UTC)
	zero, points := testNumber("0"), testNumber("99999999999999.9999")
	offset := 0
	result := analyticsResponse[analyticsRecord]{
		ServerTime: now, Report: analyticsResults, Timezone: "UTC",
		Period: &analyticsPeriod{Basis: "finished_at", From: now.Add(-time.Hour), To: now},
		Totals: []analyticsMetric{
			{ID: "results", Unit: "count", Value: &zero, Basis: "finished_at", DetailParts: []string{"records"}},
			{ID: "passed_rate", Unit: "percent", Numerator: &zero, Denominator: &zero, Basis: "finished_at", DetailParts: []string{"numerator", "denominator"}},
		},
		Items:    []analyticsRecord{{AssignmentID: answerID1, AttemptID: answerID2, AttemptNumber: 2, QuestionOffset: &offset, Value: &points}},
		Total:    9007199254740993,
		Excluded: []analyticsExclusion{{Reason: "legacy", Count: 1}},
		Warnings: []string{},
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{
		`"server_time":"2026-12-31T00:00:00.123456Z"`, `"filters":{}`, `"value":0`, `"value":null`,
		`"sample_size":0`, `"numerator":0,"denominator":0`, `"question_offset":0`, `"value":99999999999999.9999`,
		`"total":9007199254740993`, `"excluded":[{"reason":"legacy","count":1}]`, `"warnings":[]`,
	} {
		if !strings.Contains(string(raw), fragment) {
			t.Fatalf("Нет %s в %s", fragment, raw)
		}
	}
	var decoded analyticsResponse[analyticsRecord]
	if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(result, decoded) {
		t.Fatalf("Потеря данных %v, %s", err, raw)
	}
}

func TestAnalyticsErrorJSON(t *testing.T) {
	r := httptest.NewRequest("POST", analyticsReportPath, strings.NewReader(analyticsBody(`"report":"results","filters":{"validity":"секрет"}`)))
	_, p := readAnalyticsRequest(r)
	if p == nil || !strings.Contains(p.Error(), "filters.validity") {
		t.Fatal(p)
	}
	raw, err := json.Marshal(p)
	var fields map[string]string
	if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || fields["field"] != "filters.validity" ||
		fields["error"] != "test_analytics_validation_failed" || fields["message"] == "" || strings.Contains(string(raw), "секрет") {
		t.Fatalf("Ошибка API %s, %v", raw, err)
	}
}

func analyticsExamples(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	names := []string{"summary-request", "summary", "assignments", "results", "groups", "publications", "attempts",
		"sections", "questions", "distribution", "events", "dynamics", "details", "export", "invalidated", "legacy", "validation-error"}
	blocks := readmeTestExamples(t, "test-analytics", names...)
	if len(blocks) != len(names) {
		t.Fatalf("ожидается %d примеров аналитики, получено %d", len(names), len(blocks))
	}
	return blocks
}

var privateAnalyticsField = regexp.MustCompile(`"(answer|answers|correct_answers|correct_conditions|solution|explanation|feedback|snapshot|password_hash|login|actor_login|invalidation_reason)"\s*:`)

func TestAnalyticsREADME(t *testing.T) {
	blocks := analyticsExamples(t)
	var summary analyticsResponse[analyticsGroup]
	if err := json.Unmarshal(blocks["summary"], &summary); err != nil {
		t.Fatal(err)
	}
	checkBuilderJSON(t, summary, string(blocks["summary"]))
	requests := map[string]analyticsRequest{}
	for name, raw := range blocks {
		if field := privateAnalyticsField.Find(raw); field != nil {
			t.Fatalf("закрытое поле в примере %s: %s", name, field)
		}
		path := "report"
		switch name {
		case "summary", "validation-error":
			continue
		case "summary-request":
			path = "summary"
		case "details", "export":
			path = name
		}
		in := parseAnalytics(t, path, string(raw), "")
		requests[name] = in
		// В запросах допустимы пропуски полей с серверными значениями по умолчанию.
		// Сверяем все явно заданные поля, сохраняя исходные литералы чисел.
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		var normalized map[string]json.RawMessage
		if err := json.Unmarshal(builderJSON(t, in), &normalized); err != nil {
			t.Fatal(err)
		}
		for key, v := range fields {
			checkBuilderJSON(t, normalized[key], string(v))
		}
	}
	get := func(group, name string, out any) {
		t.Helper()
		if err := json.Unmarshal(readmeTestExamples(t, group, name)[name], out); err != nil {
			t.Fatal(err)
		}
	}
	var created assignmentConfirmation
	var pub testPublication
	var history []struct {
		Run int `json:"run_number"`
	}
	get("test-assignment", "created", &created)
	get("test-publication", "extended-published", &pub)
	get("test-attempt", "history", &history)
	result := readResultExamples(t)
	player := readPortalPlayerExamples(t)
	final := player.sequence[len(player.sequence)-1].Response
	query := requests["summary-request"]
	if !reflect.DeepEqual(query.Filters, summary.Filters) || !reflect.DeepEqual(query.Period, summary.Period) ||
		query.Report != summary.Report || query.Interval != summary.Interval || query.Timezone != summary.Timezone ||
		!slices.Equal(query.Filters.TestIDs, []string{pub.TestID}) || pub.ID != result.card.TestVersionID ||
		result.card.ID != final.AssignmentID || final.ServerTime.Before(query.Period.From) || !final.ServerTime.Before(query.Period.To) ||
		!slices.Equal(requests["assignments"].Filters.CreationOperationIDs, []string{created.OperationID}) ||
		len(history) != 2 || history[0].Run != 1 || history[1].Run != result.card.AttemptsStarted {
		t.Fatal("сводка и фильтры не соответствуют выдаче, публикации или прохождению")
	}
	checkAnalyticsCounts(t, summary.Totals, map[analyticsMetricID]int{"launches": len(history)})
	checkAnalyticsRate(t, summary.Totals, "passed_rate", 1, 1, "100")
	f := requests["results"].Filters
	if !slices.Equal(f.TestVersionIDs, []string{pub.ID}) || f.Score == nil || f.Score.Min == nil || *f.Score.Min != "1.25" ||
		f.Score.Max == nil || *f.Score.Max != "99999999999999.9999" {
		t.Fatal("потеряна публикация или точность баллов")
	}
	q := result.protocol.Items[0]
	details := requests["details"]
	distribution := requests["distribution"].Filters
	if !slices.Equal(distribution.QuestionIDs, []string{q.QuestionID}) || distribution.QuestionRevision != q.QuestionRevision ||
		!reflect.DeepEqual(details.Selection, &analyticsSelection{QuestionID: q.QuestionID, QuestionRevision: q.QuestionRevision}) ||
		!slices.Equal(requests["events"].Filters.ItemIDs, []string{q.ItemID}) ||
		!slices.Equal(requests["sections"].Filters.SectionIDs, []string{q.SectionID}) {
		t.Fatal("раздел, размещение или редакция вопроса отличаются от протокола")
	}
	details.Limit, details.Format, details.IncludePersonalData = 0, "xlsx", true
	checkBuilderJSON(t, details, string(blocks["export"]))
	details.IncludePersonalData = false
	r := httptest.NewRequest("POST", analyticsExportPath, strings.NewReader(string(builderJSON(t, details))))
	_, problem := readAnalyticsRequest(r)
	checkBuilderJSON(t, problem, string(blocks["validation-error"]))
}
