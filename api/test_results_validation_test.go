package main

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestResultListParams(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  resultListQuery
	}{
		{"", resultListQuery{limit: 25}},
		{"q=+&outcome=diagnostic&validity=current", resultListQuery{limit: 25, outcome: "diagnostic", validity: "current"}},
		{"limit=1&outcome=failed&validity=expired", resultListQuery{limit: 1, outcome: "failed", validity: "expired"}},
		{"outcome=passed&validity=invalidated&offset=50", resultListQuery{limit: 25, offset: 50, outcome: "passed", validity: "invalidated"}},
	} {
		q, problem := resultListParams(httptest.NewRequest("GET", testResultsPath+"?"+tc.query, nil))
		if problem != nil || q != tc.want {
			t.Errorf("%q: параметры %+v, ошибка %v", tc.query, q, problem)
		}
	}

	params := url.Values{
		"q": {` 100%_\ `}, "limit": {"100"}, "offset": {"51"},
		"collaborator_id": {strings.ToUpper(answerID1)}, "test_id": {answerID2}, "test_version_id": {answerID3},
		"org_id": {strings.ToUpper(answerID2)}, "subdivision_id": {answerID1},
		"finished_from": {"2026-12-31T23:30:00.1234569-01:30"}, "finished_to": {"2027-01-01T04:00:00.123456+03:00"},
	}
	q, problem := resultListParams(httptest.NewRequest("GET", testResultsPath+"?"+params.Encode(), nil))
	boundary := time.Date(2027, 1, 1, 1, 0, 0, 123456000, time.UTC)
	if problem != nil || q.search != `%100\%\_\\%` || q.limit != 100 || q.offset != 51 ||
		q.collaboratorID != answerID1 || q.testID != answerID2 || q.versionID != answerID3 ||
		q.orgID != answerID2 || q.subdivisionID != answerID1 ||
		q.finishedFrom == nil || *q.finishedFrom != boundary || !sameAttemptTime(q.finishedFrom, q.finishedTo) {
		t.Fatalf("параметры %+v, ошибка %v", q, problem)
	}
}

func TestResultInvalidListParams(t *testing.T) {
	for _, tc := range []struct{ query, field string }{
		{"q=%00", "q"}, {"q=%FF", "q"}, {"org_id=%GG", "query"},
		{"status=completed", "status"}, {"q=x&q=y", "q"}, {"test_id=" + answerID1 + "&test_id=", "test_id"},
		{"limit=0", "pagination"}, {"limit=101", "pagination"}, {"offset=-1", "pagination"},
		{"offset=9223372036854775808", "pagination"}, {"limit=3.5", "pagination"},
		{"outcome=PASSED", "outcome"}, {"outcome=expired", "outcome"}, {"validity=failed", "validity"},
		{"collaborator_id=7", "collaborator_id"}, {"test_id=+" + answerID2, "test_id"},
		{"test_version_id=" + strings.ReplaceAll(answerID1, "-", ""), "test_version_id"},
		{"org_id=" + answerID3 + "x", "org_id"}, {"subdivision_id=null", "subdivision_id"},
		{"finished_from=2026-12-31", "finished_from"}, {"finished_to=2027-01-01T00:00:00", "finished_to"},
		{"finished_from=2026-02-29T00:00:00Z", "finished_from"}, {"finished_to=2027-01-01T01:00:00%2B24:00", "finished_to"},
		{"finished_from=2027-01-01T00:00:00.000001Z&finished_to=2027-01-01T03:00:00%2B03:00", "finished_to"},
	} {
		_, p := resultListParams(httptest.NewRequest("GET", testResultsPath+"?"+tc.query, nil))
		if p == nil || p.Field != tc.field || p.Message == "" {
			t.Errorf("%q: ожидалась ошибка поля %s, получено %v", tc.query, tc.field, p)
		}
	}
}

func TestResultPathParams(t *testing.T) {
	for _, tc := range []struct {
		id, attempt, item, field string
	}{
		{answerID1, "", "", ""}, {answerID1, answerID2, "", ""}, {answerID1, answerID2, answerID3, ""},
		{"", "", "", "id"}, {"bad", answerID2, answerID3, "id"},
		{answerID1, "", answerID3, "attempt_id"}, {answerID1, answerID2 + " ", "", "attempt_id"},
		{answerID1, answerID2, "bad", "item_id"},
	} {
		r := httptest.NewRequest("GET", testResultsPath, nil)
		r.SetPathValue("id", strings.ToUpper(tc.id))
		r.SetPathValue("attempt_id", strings.ToUpper(tc.attempt))
		r.SetPathValue("item_id", strings.ToUpper(tc.item))
		path, p := resultPathParams(r)
		if tc.field != "" {
			if p == nil || p.Field != tc.field {
				t.Errorf("%+v: ожидалась ошибка поля %s, получено %v", tc, tc.field, p)
			}
		} else if p != nil || path != (resultPath{tc.id, tc.attempt, tc.item}) {
			t.Errorf("%+v: путь %+v, ошибка %v", tc, path, p)
		}
	}
}

func TestResultPageParams(t *testing.T) {
	for _, tc := range []struct {
		query        string
		allowSection bool
		want         resultPageQuery
		field        string
	}{
		{"", false, resultPageQuery{limit: 25}, ""},
		{"limit=1&offset=0", true, resultPageQuery{limit: 1}, ""},
		{"limit=100&offset=100&section_id=" + strings.ToUpper(answerID2), true, resultPageQuery{100, 100, answerID2}, ""},
		{"section_id=" + answerID1, false, resultPageQuery{}, "section_id"},
		{"section_id=123", true, resultPageQuery{}, "section_id"},
		{"attempt_id=" + answerID1, true, resultPageQuery{}, "attempt_id"},
		{"collaborator_id=" + answerID1, true, resultPageQuery{}, "collaborator_id"},
		{"limit=101", false, resultPageQuery{}, "pagination"},
		{"offset=-2", true, resultPageQuery{}, "pagination"},
		{"offset=0&offset=10", false, resultPageQuery{}, "offset"},
	} {
		r := httptest.NewRequest("GET", testResultsPath+"?"+tc.query, nil)
		q, p := resultPageParams(r, tc.allowSection)
		if tc.field != "" {
			if p == nil || p.Field != tc.field {
				t.Errorf("%q: ожидалась ошибка поля %s, получено %v", tc.query, tc.field, p)
			}
		} else if p != nil || q != tc.want {
			t.Errorf("%q: страница %+v, ошибка %v", tc.query, q, p)
		}
	}
}

const invalidatePath = testResultsPath + "/" + answerID1 + "/invalidate"

func TestResultInvalidateInput(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"revision":1,"reason":"  Ошибка  назначения \n"}`, `{"revision":1,"reason":"Ошибка  назначения"}`},
		{`{"reason":"\u00a0Раздел 1\nРаздел 2\t","revision":9223372036854775807}`,
			`{"revision":9223372036854775807,"reason":"Раздел 1\nРаздел 2"}`},
	} {
		var in resultInvalidateInput
		w, key := assignmentInputHTTP(publishRequest(invalidatePath, tc.body, strings.ToUpper(answerID2)), &in)
		if w.Code != 204 || key != answerID2 {
			t.Fatalf("HTTP %d %s, ключ %q", w.Code, w.Body, key)
		}
		checkBuilderJSON(t, in, tc.want)
	}
	const body = `{"revision":1,"reason":"Ошибка"}`
	for _, keys := range [][]string{nil, {""}, {"bad"}, {answerID2, answerID2}} {
		w, key := assignmentInputHTTP(publishRequest(invalidatePath, body, keys...), &resultInvalidateInput{})
		if p := questionResult[assignmentError](t, w, 400); p.Field != "Idempotency-Key" || key != "" {
			t.Errorf("приняты ключи %v: %s", keys, w.Body)
		}
	}
	for _, size := range []int{8192, 8193} {
		w, _ := assignmentInputHTTP(publishRequest(invalidatePath, body+strings.Repeat(" ", size-len(body)), answerID2), &resultInvalidateInput{})
		if size == 8192 && w.Code != 204 || size == 8193 && w.Code != 413 {
			t.Errorf("%d байт: HTTP %d", size, w.Code)
		}
	}
}

func TestResultRejectInvalidation(t *testing.T) {
	for _, tc := range []struct{ body, field string }{
		{"", "body"}, {"null", "body"}, {"[]", "body"}, {`{"revision":1,"reason":"x"}{}`, "body"},
		{`{"reason":"x"}`, "revision"}, {`{"revision":null,"reason":"x"}`, "revision"},
		{`{"revision":"1","reason":"x"}`, "revision"}, {`{"revision":1.5,"reason":"x"}`, "revision"},
		{`{"revision":0,"reason":"x"}`, "revision"}, {`{"revision":-1,"reason":"x"}`, "revision"},
		{`{"revision":9223372036854775808,"reason":"x"}`, "revision"},
		{`{"revision":1,"revision":2,"reason":"x"}`, "revision"},
		{`{"revision":1}`, "reason"}, {`{"revision":1,"reason":null}`, "reason"},
		{`{"revision":1,"reason":false}`, "reason"}, {`{"revision":1,"reason":42}`, "reason"},
		{`{"revision":1,"reason":""}`, "reason"}, {`{"revision":1,"reason":" \n\t\u00a0"}`, "reason"},
		{`{"revision":1,"reason":"x\u0000"}`, "reason"}, {`{"revision":1,"reason":"x","reason":"y"}`, "reason"},
	} {
		_, p := readAssignmentRequest(publishRequest(invalidatePath, tc.body, answerID2), &resultInvalidateInput{})
		if p == nil || p.Field != tc.field || p.Message == "" {
			t.Errorf("%s: ожидалась ошибка поля %s, получено %v", tc.body, tc.field, p)
		}
	}
	for _, field := range strings.Fields("REASON operation_id assignment_id invalidated_by invalidated_at status score data") {
		body := `{"revision":1,"reason":"x","` + field + `":null}`
		_, p := readAssignmentRequest(publishRequest(invalidatePath, body, answerID2), &resultInvalidateInput{})
		if p == nil || p.Field != field {
			t.Errorf("не отклонено лишнее поле %s: %v", field, p)
		}
	}
}
