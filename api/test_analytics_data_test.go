package main

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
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
