package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const analyticsDates = `"period":{"basis":"assigned_at","from":"2026-12-01T00:00:00+03:00","to":"2027-01-01T00:00:00+03:00"},"timezone":"Europe/Moscow"`

func analyticsBody(fields string) string {
	if fields != "" {
		fields = "," + fields
	}
	return "{" + analyticsDates + fields + "}"
}

func parseAnalytics(t *testing.T, path, body, field string) analyticsRequest {
	t.Helper()
	r := httptest.NewRequest("POST", "/admin/test-analytics/"+path, strings.NewReader(body))
	in, p := readAnalyticsRequest(r)
	if field == "" {
		if p != nil {
			t.Fatalf("%s, %s: %v", path, body, p)
		}
	} else if p == nil || p.Code != "test_analytics_validation_failed" || p.Field != field || p.Message == "" {
		t.Fatalf("%s, %s: ожидалась ошибка поля %s, получено %+v", path, body, field, p)
	}
	return in
}

func TestAnalyticsRoutes(t *testing.T) {
	s := parseAnalytics(t, "summary", analyticsBody(""), "")
	if s.Report != "summary" || s.Interval != "day" || s.Limit != 0 || s.Period.Basis != "assigned_at" ||
		s.Timezone != "Europe/Moscow" || !s.Period.From.Equal(time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC)) {
		t.Fatal(s)
	}
	o := parseAnalytics(t, "options", `{"report":"employees","q":"  Иванов  ","offset":51}`, "")
	if o.Q != "Иванов" || o.Limit != 50 || o.Offset != 51 {
		t.Fatal(o)
	}
	for _, format := range []string{"xlsx", "csv", "pdf"} {
		e := parseAnalytics(t, "export", analyticsBody(`"report":"summary","format":"`+format+`"`), "")
		if e.Format != format || e.Limit != 0 {
			t.Fatal(e)
		}
	}
	parseAnalytics(t, "export", analyticsBody(`"report":"employees","format":"csv","include_personal_data":true`), "")
	parseAnalytics(t, "export", analyticsBody(`"report":"results","format":"pdf","include_personal_data":true,"metric":"passed","detail_part":"records"`), "")
	for _, tc := range []struct{ path, fields, bad string }{
		{"summary", `"limit":1`, "limit"},
		{"summary", `"report":"results"`, "report"},
		{"summary", `"sort":{}`, "sort"},
		{"report", "", "report"},
		{"report", `"report":"summary"`, "report"},
		{"report", `"report":"anything"`, "report"},
		{"report", `"report":"tests","format":"csv"`, "format"},
		{"report", `"report":"employees","include_personal_data":true`, "include_personal_data"},
		{"report", `"report":"employees","q":"Иванов"`, "q"},
		{"report", `"report":"results","selection":{}`, "selection"},
		{"report", `"report":"results","detail_part":"records"`, "detail_part"},
		{"options", `"report":"events"`, "report"},
		{"options", `"report":"tests","metric":"assigned"`, "metric"},
		{"options", `"report":"tests","q":"\u0000"`, "q"},
		{"options", `"report":"tests","q":"` + strings.Repeat("я", 201) + `"`, "q"},
		{"details", `"report":"questions","detail_part":"records"`, "metric"},
		{"details", `"report":"results","metric":"passed"`, "detail_part"},
		{"export", `"report":"results"`, "format"},
		{"export", `"report":"results","format":"docx"`, "format"},
		{"export", `"report":"results","format":"csv","offset":0`, "offset"},
		{"export", `"report":"results","format":"csv","limit":50`, "limit"},
		{"export", `"report":"employees","format":"pdf"`, "include_personal_data"},
		{"export", `"report":"results","format":"csv","detail_part":"records","metric":"passed","include_personal_data":false`, "include_personal_data"},
	} {
		parseAnalytics(t, tc.path, analyticsBody(tc.fields), tc.bad)
	}
}

func TestAnalyticsStrictJSON(t *testing.T) {
	for _, body := range []string{"", "null", "1", "[]", "{} {}", "{", "{\"q\":\"\xff\"}"} {
		parseAnalytics(t, "summary", body, "body")
	}
	parseAnalytics(t, "report?limit=10", analyticsBody(`"report":"tests"`), "query")
	for _, tc := range []struct{ fields, bad string }{
		{`"Report":"results"`, "Report"},
		{`"report":"results","\u0072eport":"tests"`, "report"},
		{`"limit":10,"limit":50`, "limit"},
		{`"offset":null`, "offset"},
		{`"limit":"10"`, "limit"},
		{`"limit":1.5`, "limit"},
		{`"limit":0`, "limit"},
		{`"limit":101`, "limit"},
		{`"offset":-1`, "offset"},
		{`"filters":null`, "filters"},
		{`"filters":[]`, "filters"},
		{`"filters":{"sql":"a.id"}`, "filters.sql"},
		{`"filters":{"legacy":null}`, "filters.legacy"},
		{`"filters":{"legacy":true,"legacy":false}`, "filters.legacy"},
		{`"filters":{"score":{"min":1,"min":2}}`, "filters.score.min"},
		{`"filters":{"score":{"min":1,"to":2}}`, "filters.score.to"},
		{`"sort":{"field":"passed","direction":"asc","order":"id"}`, "sort.order"},
		{`"sort":{"field":"passed","field":"name","direction":"asc"}`, "sort.field"},
	} {
		prefix := `"report":"results",`
		if tc.bad == "report" {
			prefix = ""
		}
		parseAnalytics(t, "report", analyticsBody(prefix+tc.fields), tc.bad)
	}
}

func TestAnalyticsPeriods(t *testing.T) {
	parseAnalytics(t, "report", `{"report":"tests"}`, "period")
	for _, tc := range []struct{ before, after, bad string }{
		{`"basis":`, `"basis":"event","basis":`, "period.basis"},
		{`"from":`, `"at":0,"from":`, "period.at"},
		{"assigned_at", "server_time", "period.basis"},
		{"2026-12-01", "2027-01-01", "period.to"},
		{"2026-12-01", "2027-02-01", "period.to"},
		{"2026-12-01", "2026-02-29", "period.from"},
		{"00:00:00+03:00", "00:00:00", "period.from"},
		{"00:00:00+03:00", "00:00:00+24:00", "period.from"},
		{"Europe/Moscow", "Local", "timezone"},
		{"Europe/Moscow", "", "timezone"},
		{"Europe/Moscow", "../UTC", "timezone"},
		{"Europe/Moscow", "Mars/City", "timezone"},
	} {
		parseAnalytics(t, "summary", strings.Replace(analyticsBody(""), tc.before, tc.after, 1), tc.bad)
	}
	for _, interval := range []string{"day", "week", "month", "quarter", "year"} {
		parseAnalytics(t, "summary", analyticsBody(`"interval":"`+interval+`"`), "")
	}
	for _, tc := range []struct{ basis, fields, bad string }{
		{"event", `"report":"dynamics","interval":"month","metric":"passed_rate"`, ""},
		{"attempt_started_at", `"report":"attempts"`, ""},
		{"attempt_finished_at", `"report":"attempts"`, ""},
		{"attempt_finished_at", `"report":"results"`, "period.basis"},
		{"finished_at", `"report":"sections"`, ""},
		{"finished_at", `"report":"questions"`, ""},
		{"due_at", `"report":"assignments"`, ""},
		{"due_at", `"report":"assignments","filters":{"has_due":false}`, "filters.has_due"},
		{"due_at", `"report":"questions"`, "period.basis"},
		{"invalidated_at", `"report":"results","filters":{"validity":"invalidated"}`, ""},
		{"invalidated_at", `"report":"results","filters":{"validity":"current"}`, "filters.validity"},
	} {
		parseAnalytics(t, "report", strings.Replace(analyticsBody(tc.fields), "assigned_at", tc.basis, 1), tc.bad)
	}
}

func TestAnalyticsFilters(t *testing.T) {
	ids := `["` + answerID2 + `","` + strings.ToUpper(answerID1) + `","` + answerID1 + `"]`
	q := parseAnalytics(t, "report", analyticsBody(`"report":"results","limit":100,"offset":0,
		"filters":{"test_ids":`+ids+`,"org_ids":`+ids+`,"missing":["org_id","grade"],
		"source_types":["self","manual","self"],"creation_methods":["self"],"issuance":["unknown"],
		"staff_sources":["snapshot"],"outcomes":["failed","diagnostic"],"validity":"expired",
		"legacy":false,"has_retry":true,"grades":["Хорошо"],"result_policies":["last"],
		"attempt_count":{"min":1,"max":2},"percent":{"min":0,"max":100},
		"score":{"min":99999999999999.9998,"max":99999999999999.9999},
		"duration_seconds":{"min":0,"max":1.000001}}`), "")
	f := q.Filters
	if q.Limit != 100 || q.Offset != 0 || !slices.Equal(f.TestIDs, []string{answerID2, answerID1}) ||
		!slices.Equal(f.OrgIDs, f.TestIDs) || !slices.Equal(f.SourceTypes, []string{"manual", "self"}) ||
		f.Legacy == nil || *f.Legacy || f.HasRetry == nil || !*f.HasRetry || *f.Score.Max != "99999999999999.9999" ||
		*f.DurationSeconds.Max != "1.000001" || *f.Percent.Min != "0" {
		t.Fatalf("%+v", q)
	}
	parseAnalytics(t, "report", analyticsBody(`"report":"assignments","filters":{
		"statuses":["in_progress"],"started":true,"active":false,"open":true,"unfinished":true,
		"overdue_unstarted":false,"after_due":false,"availability":["waiting_next_attempt"],
		"has_due":true,"deadline_policies":["soft","hard","require_full_time"],
		"available_from":{"to":"2026-05-01T00:00:00Z"},"due_at":{"from":"2026-05-01T00:00:00.123456Z"}}`), "")
	parseAnalytics(t, "report", analyticsBody(`"report":"attempts","filters":{"attempt_number":{"min":2},"credited":false,"finish_reasons":["timeout"]}`), "")
	parseAnalytics(t, "report", analyticsBody(`"report":"questions","attempt_scope":"all_completed","filters":{
		"question_ids":["`+answerID1+`"],"question_revision":9223372036854775807,
		"question_types":["multiple_choice","multiple_response","gap_fill","numerical_fill_in_blank","match_item","order"],
		"correctness":["ungraded","incorrect"],"skipped":false,"not_opened":false,"cleared":false,"time_expired":true,
		"difficulty":{"min":0.01},"min_sample":10}`), "")
	parseAnalytics(t, "report", analyticsBody(`"report":"events","filters":{"event_types":["submitted","cleared","legacy"]}`), "")
}

func TestAnalyticsFilterErrors(t *testing.T) {
	var ids []string
	for i := 0; i < 101; i++ {
		ids = append(ids, fmt.Sprintf("00000000-0000-0000-0000-%012d", i))
	}
	many, _ := json.Marshal(ids)
	for _, tc := range []struct{ report, filters, bad string }{
		{"tests", `"test_ids":` + string(many), "test_ids"},
		{"tests", `"test_ids":[]`, "test_ids"},
		{"tests", `"test_ids":null`, "test_ids"},
		{"tests", `"test_ids":["` + answerID1 + `",null]`, "test_ids[1]"},
		{"tests", `"creation_operation_ids":["bad"]`, "creation_operation_ids[0]"},
		{"tests", `"missing":["test_id"]`, "missing[0]"},
		{"tests", `"source_types":["self","other"]`, "source_types[1]"},
		{"results", `"grades":[""]`, "grades[0]"},
		{"results", `"grades":[null]`, "grades[0]"},
		{"results", `"outcomes":[]`, "outcomes"},
		{"results", `"validity":"deleted"`, "validity"},
		{"results", `"statuses":["completed"]`, "statuses"},
		{"results", `"difficulty":{"min":1}`, "difficulty"},
		{"sections", `"percent_bounds":[0,50,100]`, "percent_bounds"},
		{"questions", `"min_sample":0`, "min_sample"},
		{"questions", `"question_revision":2`, "question_revision"},
		{"questions", `"question_revision":0`, "question_revision"},
		{"questions", `"question_types":["unknown"]`, "question_types[0]"},
		{"questions", `"event_types":["legacy"]`, "event_types"},
		{"questions", `"difficulty":{"max":101}`, "difficulty.max"},
		{"questions", `"credited":false`, "credited"},
		{"assignments", `"outcomes":["passed"]`, "outcomes"},
		{"assignments", `"has_due":false,"due_at":{"from":"2026-01-01T00:00:00Z"}`, "due_at"},
		{"assignments", `"due_at":{"from":"2026-01-01T00:00:00Z","to":"2026-01-01T00:00:00Z"}`, "due_at.to"},
		{"assignments", `"available_from":{}`, "available_from"},
		{"assignments", `"available_from":{"to":"2026-01-01"}`, "available_from.to"},
		{"assignments", `"due_at":{"from":"2026-01-01T00:00:00Z","from":"2026-01-02T00:00:00Z"}`, "due_at.from"},
		{"results", `"score":{}`, "score"},
		{"results", `"score":{"min":null}`, "score.min"},
		{"results", `"score":{"max":"1"}`, "score.max"},
		{"results", `"score":{"min":-1}`, "score.min"},
		{"results", `"score":{"min":1.00001}`, "score.min"},
		{"results", `"score":{"min":99999999999999.9999,"max":99999999999999.9998}`, "score.max"},
		{"results", `"percent":{"min":100.01}`, "percent.min"},
		{"results", `"percent":{"min":0.001}`, "percent.min"},
		{"results", `"duration_seconds":{"min":0.0000001}`, "duration_seconds.min"},
		{"results", `"attempt_count":{"min":0}`, "attempt_count.min"},
		{"attempts", `"attempt_number":{"max":1.5}`, "attempt_number.max"},
	} {
		parseAnalytics(t, "report", analyticsBody(`"report":"`+tc.report+`","filters":{`+tc.filters+`}`), "filters."+tc.bad)
	}
}

const analyticsDistributionFilter = `"question_ids":["` + answerID1 + `"],"question_revision":2,"question_types":["numerical_fill_in_blank"]`

func TestAnalyticsBounds(t *testing.T) {
	for _, tc := range []struct{ bounds, bad string }{
		{"[0,20,40,60,80,100]", ""},
		{"[]", "percent_bounds"},
		{"[0,1,1.00]", "percent_bounds[2]"},
		{"[0,101]", "percent_bounds[1]"},
		{"[0,0.001]", "percent_bounds[1]"},
		{"[0," + strings.Repeat("1,", 50) + "2]", "percent_bounds"},
	} {
		field := tc.bad
		if field != "" {
			field = "filters." + field
		}
		parseAnalytics(t, "report", analyticsBody(`"report":"results","filters":{"percent_bounds":`+tc.bounds+`}`), field)
	}
	for _, tc := range []struct{ bounds, bad string }{
		{"[-999999999.999999,-0.000001,0,1e-6,999999999.999999]", ""},
		{"[-1,0,-2]", "filters.numeric_bounds[2]"},
		{"[0,1e-7]", "filters.numeric_bounds"},
		{"[0,\"1\"]", "filters.numeric_bounds"},
		{"[null,1]", "filters.numeric_bounds"},
	} {
		q := parseAnalytics(t, "report", analyticsBody(`"report":"distribution","filters":{`+analyticsDistributionFilter+`,"numeric_bounds":`+tc.bounds+`}`), tc.bad)
		if tc.bad == "" && !slices.Equal(q.Filters.NumericBounds, []questionDecimal{-maxQuestionDecimal, -1, 0, 1, maxQuestionDecimal}) {
			t.Fatal(q.Filters)
		}
	}
	parseAnalytics(t, "report", analyticsBody(`"report":"distribution"`), "filters.question_ids")
	parseAnalytics(t, "report", analyticsBody(`"report":"distribution","filters":{"question_ids":["`+answerID1+`"]}`), "filters.question_revision")
	parseAnalytics(t, "report", analyticsBody(`"report":"distribution","filters":{"question_ids":["`+answerID1+`"],"question_revision":1,"question_types":["order"],"numeric_bounds":[0,1]}`), "filters.numeric_bounds")
	parseAnalytics(t, "report", analyticsBody(`"report":"distribution","filters":{"question_ids":["`+answerID1+`"],"question_revision":1,"question_types":["order","gap_fill"]}`), "filters.question_types")
	for _, tc := range []struct {
		bin int
		bad string
	}{{0, ""}, {2, ""}, {3, "selection.bin"}} {
		fields := fmt.Sprintf(`"report":"distribution","filters":{%s,"numeric_bounds":[-1,1]},"metric":"bin_count","detail_part":"records","selection":{"bin":%d}`, analyticsDistributionFilter, tc.bin)
		parseAnalytics(t, "details", analyticsBody(fields), tc.bad)
	}
}

func TestAnalyticsReportMatrix(t *testing.T) {
	for _, tc := range []struct{ report, group, sort string }{
		{"assignments", "availability", "assigned"},
		{"results", "outcome", "passed_rate"},
		{"tests", "tests", "name"},
		{"publications", "publications", "version"},
		{"employees", "employees", "recipients"},
		{"organizations", "organizations", "participants"},
		{"subdivisions", "subdivisions", "completed_rate"},
		{"positions", "positions", "assigned"},
		{"attempts", "attempt_number", "average_change"},
		{"sections", "section", "average_percent"},
		{"questions", "placement", "difficulty"},
		{"distribution", "answer", "average_value"},
		{"events", "event_type", "first_correct_rate"},
		{"dynamics", "interval", "from"},
	} {
		fields := fmt.Sprintf(`"report":%q,"group_by":%q,"sort":{"field":%q,"direction":"desc"}`, tc.report, tc.group, tc.sort)
		switch tc.report {
		case "distribution":
			fields += `,"filters":{` + analyticsDistributionFilter + `}`
		case "dynamics":
			fields += `,"metric":"assigned","interval":"week"`
		}
		q := parseAnalytics(t, "report", analyticsBody(fields), "")
		if string(q.Report) != tc.report || q.GroupBy != tc.group || q.Sort.Field != tc.sort || q.Sort.Direction != "desc" || q.Limit != 50 {
			t.Fatal(q)
		}
	}
	for _, tc := range []struct{ fields, bad string }{
		{`"report":"assignments","attempt_scope":"credited"`, "attempt_scope"},
		{`"report":"questions","attempt_scope":"all"`, "attempt_scope"},
		{`"report":"events","group_by":"position_id"`, "group_by"},
		{`"report":"results","interval":"day"`, "interval"},
		{`"report":"dynamics","metric":"assigned","interval":"hour"`, "interval"},
		{`"report":"dynamics","metric":"missed_deadline"`, "metric"},
		{`"report":"dynamics","metric":"assigned","sort":{"field":"completed","direction":"desc"}`, "sort.field"},
		{`"report":"dynamics","metric":"passed_rate","filters":{"outcomes":["passed"]}`, "metric"},
		{`"report":"results","sort":{"field":"passed","direction":"desc nulls first"}`, "sort.direction"},
		{`"report":"results","sort":{"field":"score::text","direction":"asc"}`, "sort.field"},
		{`"report":"results","sort":{"field":"difficulty","direction":"asc"}`, "sort.field"},
		{`"report":"results","sort":{"field":"grade_rate","direction":"asc"}`, "sort.field"},
		{`"report":"results","group_by":"percent_bin","sort":{"field":"duration_count","direction":"asc"}`, "sort.field"},
		{`"report":"results","group_by":"max_score","sort":{"field":"max_score","direction":"desc"}`, ""},
		{`"report":"results","sort":{"field":"passed_rate","direction":"asc"},"filters":{"outcomes":["failed"]}`, "sort.field"},
		{`"report":"sections","sort":{"field":"percent_rate","direction":"asc"}`, "sort.field"},
		{`"report":"sections","sort":{"field":"answered_rate","direction":"asc"},"filters":{"skipped":false}`, "sort.field"},
	} {
		parseAnalytics(t, "report", analyticsBody(tc.fields), tc.bad)
	}
}

func TestAnalyticsDetailMatrix(t *testing.T) {
	for _, tc := range []struct{ fields, bad string }{
		{`"report":"summary","metric":"assigned","detail_part":"records"`, ""},
		{`"report":"summary","metric":"assigned","detail_part":"records","group_by":"status"`, "selection"},
		{`"report":"summary","metric":"assigned","detail_part":"records","group_by":"status","selection":{"value":"assigned"}`, ""},
		{`"report":"assignments","metric":"completed_rate","detail_part":"denominator","selection":{"value":"completed"}`, ""},
		{`"report":"results","metric":"weighted_percent","detail_part":"numerator","sort":{"field":"score","direction":"asc"}`, ""},
		{`"report":"results","metric":"median_percent","detail_part":"records","group_by":"percent_bin","selection":{"bin":0}`, ""},
		{`"report":"organizations","metric":"participants","detail_part":"records","selection":{"missing":true}`, ""},
		{`"report":"tests","metric":"completed","detail_part":"records","selection":{"id":"` + answerID1 + `"}`, ""},
		{`"report":"questions","metric":"difficulty","detail_part":"denominator","selection":{"question_id":"` + answerID1 + `","question_revision":1}`, ""},
		{`"report":"dynamics","metric":"completed","detail_part":"records","selection":{"from":"2026-12-01T00:00:00Z","to":"2026-12-02T00:00:00Z"}`, ""},
		{`"report":"assignments","metric":"passed_rate","detail_part":"records"`, "metric"},
		{`"report":"questions","metric":"difficulty","detail_part":"all"`, "detail_part"},
		{`"report":"results","metric":"passed","detail_part":"numerator"`, "detail_part"},
		{`"report":"results","metric":"passed_rate","detail_part":"numerator","filters":{"outcomes":["passed"]}`, "metric"},
		{`"report":"questions","metric":"difficulty","detail_part":"records","filters":{"correctness":["incorrect"]}`, "metric"},
		{`"report":"questions","metric":"issued","detail_part":"records","selection":{"question_id":"` + answerID1 + `","question_revision":0}`, "selection.question_revision"},
		{`"report":"results","metric":"passed","detail_part":"records","selection":{"value":"passed","value":"failed"}`, "selection.value"},
		{`"report":"results","metric":"passed","detail_part":"records","selection":{"value":"passed","sql":"id"}`, "selection.sql"},
		{`"report":"results","metric":"passed","detail_part":"records","selection":{"value":"other"}`, "selection.value"},
		{`"report":"results","metric":"passed","detail_part":"records","group_by":"percent_bin","selection":{"bin":5}`, "selection.bin"},
		{`"report":"tests","metric":"assigned","detail_part":"records","selection":{"id":"bad"}`, "selection.id"},
		{`"report":"tests","metric":"assigned","detail_part":"records","selection":{"id":"` + answerID2 + `"},"filters":{"test_ids":["` + answerID1 + `"]}`, "selection.id"},
		{`"report":"dynamics","metric":"assigned","detail_part":"records","selection":{"from":"2020-01-01T00:00:00Z","to":"2020-01-02T00:00:00Z"}`, "selection.from"},
		{`"report":"events","metric":"submitted","detail_part":"records","sort":{"field":"difficulty","direction":"asc"}`, "sort.field"},
	} {
		parseAnalytics(t, "details", analyticsBody(tc.fields), tc.bad)
	}
}

func TestAnalyticsDetailKeys(t *testing.T) {
	const section = `"test_version_id":"` + answerID1 + `","section_id":"` + answerID2 + `"`
	const placement = section + `,"item_id":"` + answerID3 + `"`
	for _, tc := range []struct{ fields, selection, bad string }{
		{`"report":"sections","metric":"sections"`, section, ""},
		{`"report":"questions","group_by":"placement","metric":"issued"`, placement + `,"max_score":0.0001`, ""},
		{`"report":"questions","group_by":"placement","metric":"issued"`, placement + `,"max_score":0`, "selection.max_score"},
		{`"report":"questions","group_by":"placement","metric":"issued"`, placement + `,"max_score":100000000`, "selection.max_score"},
		{`"report":"attempts","metric":"launches"`, `"number":2`, ""},
		{`"report":"attempts","metric":"launches"`, `"number":0`, "selection.number"},
		{`"report":"organizations","metric":"assigned","filters":{"org_ids":["` + answerID1 + `"]}`, `"missing":true`, "selection.missing"},
		{`"report":"results","group_by":"max_score","metric":"results"`, `"max_score":99999999999999.9999`, ""},
		{`"report":"results","group_by":"max_score","metric":"results"`, `"max_score":0`, "selection.max_score"},
		{`"report":"results","group_by":"grade","metric":"results"`, `"value":"А"`, ""},
		{`"report":"results","group_by":"grade","metric":"results"`, `"value":"  "`, "selection.value"},
		{`"report":"results","group_by":"grade","metric":"results"`, `"missing":true`, ""},
		{`"report":"results","group_by":"duration_bin","metric":"duration_count"`, `"bin":5`, ""},
		{`"report":"results","group_by":"percent_bin","metric":"percent_rate","filters":{"percent_bounds":[0,50,100]}`, `"bin":2`, "selection.bin"},
		{`"report":"dynamics","metric":"completed"`, `"from":"2026-12-01T00:00:00Z","to":"2027-01-02T00:00:00Z"`, "selection.to"},
		{`"report":"summary","metric":"assigned"`, `"number":1`, "selection"},
	} {
		parseAnalytics(t, "details", analyticsBody(tc.fields+`,"detail_part":"records","selection":{`+tc.selection+`}`), tc.bad)
	}
}

func TestAnalyticsDistributionKeys(t *testing.T) {
	const option = `"id":"` + answerID1 + `"`
	const pair = `"left_id":"` + answerID1 + `","right_id":"` + answerID2 + `"`
	for _, tc := range []struct{ kind, metric, selection, bad string }{
		{"multiple_choice", "choices", option, ""},
		{"multiple_response", "choice_rate", option, ""},
		{"multiple_response", "average_choices", `"number":2`, ""},
		{"order", "average_position", option + `,"number":1`, ""},
		{"match_item", "choices", pair, ""},
		{"gap_fill", "correct", `"value":"correct"`, ""},
		{"gap_fill", "bin_count", `"bin":3`, ""},
		{"numerical_fill_in_blank", "bin_rate", `"bin":9`, ""},
		{"numerical_fill_in_blank", "choices", option, "metric"},
		{"multiple_choice", "average_position", option, "metric"},
		{"multiple_choice", "choices", pair, "selection.left_id"},
		{"multiple_choice", "choices", `"bin":0`, "selection.bin"},
		{"multiple_choice", "choices", `"value":"correct"`, "selection.value"},
		{"multiple_choice", "choices", `"number":2`, "selection.number"},
		{"numerical_fill_in_blank", "bin_count", option, "selection.id"},
		{"gap_fill", "bin_rate", `"bin":4`, "selection.bin"},
		{"order", "choices", option + `,"number":-1`, "selection.number"},
	} {
		filters := strings.Replace(analyticsDistributionFilter, "numerical_fill_in_blank", tc.kind, 1)
		parseAnalytics(t, "details", analyticsBody(`"report":"distribution","filters":{`+filters+`},"metric":"`+tc.metric+`","detail_part":"records","selection":{`+tc.selection+`}`), tc.bad)
	}
}

func TestAnalyticsDetailSort(t *testing.T) {
	for _, tc := range []struct{ report, metric, field, bad string }{
		{"assignments", "assigned", "due_at", ""},
		{"results", "passed", "due_at", "sort.field"},
		{"results", "invalidated_rate", "assigned_at", ""},
		{"attempts", "launches", "attempt_number", ""},
		{"questions", "issued", "position", ""},
		{"events", "cleared", "sequence_number", ""},
		{"questions", "cleared", "sequence_number", "sort.field"},
	} {
		fields := fmt.Sprintf(`"report":%q,"metric":%q,"detail_part":"records","sort":{"field":%q,"direction":"asc"}`, tc.report, tc.metric, tc.field)
		parseAnalytics(t, "details", analyticsBody(fields), tc.bad)
	}
}

func TestAnalyticsUnavailableRates(t *testing.T) {
	for _, tc := range []struct{ report, metric, filter string }{
		{"results", "diagnostic_rate", `"outcomes":["diagnostic"]`},
		{"results", "grade_rate", `"missing":["grade"]`},
		{"assignments", "completed_rate", `"statuses":["completed"]`},
		{"assignments", "reassigned_rate", `"issuance":["repeat"]`},
		{"assignments", "missed_deadline_rate", `"overdue_unstarted":true`},
		{"attempts", "retried_rate", `"has_retry":true`},
		{"attempts", "finish_reason_rate", `"finish_reasons":["timeout"]`},
		{"questions", "answered_rate", `"skipped":false`},
		{"questions", "not_opened_rate", `"not_opened":true`},
		{"questions", "time_expired_rate", `"time_expired":true`},
		{"events", "corrected_rate", `"correctness":["correct"]`},
	} {
		fields := fmt.Sprintf(`"report":%q,"metric":%q,"detail_part":"denominator"`, tc.report, tc.metric)
		parseAnalytics(t, "details", analyticsBody(fields), "")
		parseAnalytics(t, "details", analyticsBody(fields+`,"filters":{`+tc.filter+`}`), "metric")
	}
}
