package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAssignmentInvalidInput(t *testing.T) {
	const bulk = assignmentPreviewJSON + "," + assignmentRevisionJSON
	for _, tc := range []struct {
		input         assignmentInput
		fields, field string
	}{
		{&assignmentCreateInput{}, assignmentTestJSON, "collaborator_id"},
		{&assignmentCreateInput{}, assignmentTestJSON + `,"collaborator_id":null`, "collaborator_id"},
		{&assignmentCreateInput{}, assignmentTestJSON + `,"collaborator_id":"bad"`, "collaborator_id"},
		{&assignmentCreateInput{}, strings.Replace(assignmentCreateJSON, answerID1, strings.ReplaceAll(answerID1, "-", ""), 1), "test_id"},
		{&assignmentCreateInput{}, strings.Replace(assignmentCreateJSON, answerID2, " "+answerID2, 1), "test_version_id"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"test_id":"` + answerID2 + `"`, "test_id"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"TEST_ID":null`, "TEST_ID"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"time_limit_seconds":0`, "time_limit_seconds"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"time_limit_seconds":2147483648`, "time_limit_seconds"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"time_limit_seconds":"1"`, "time_limit_seconds"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"time_limit_seconds":1.5`, "time_limit_seconds"},
		{&assignmentCreateInput{}, assignmentCreateJSON + `,"available_from":"2027-01-01T03:00:00+03:00","due_at":"2027-01-01T00:00:00.0000009Z"`, "due_at"},
		{&assignmentPreviewInput{}, assignmentTestJSON + `,"excluded_collaborator_ids":["` + answerID2 + `"]`, "collaborator_ids"},
		{&assignmentPreviewInput{}, assignmentPreviewJSON + `,"position_ids":null`, "position_ids"},
		{&assignmentPreviewInput{}, assignmentPreviewJSON + `,"include_descendants":"false"`, "include_descendants"},
		{&assignmentPreviewInput{}, assignmentPreviewJSON + `,"include_reassignments":null`, "include_reassignments"},
		{&assignmentPreviewInput{}, assignmentPreviewJSON + `,"expected_count":1`, "expected_count"},
		{&assignmentBulkInput{}, assignmentPreviewJSON + `,"expected_count":1`, "preview_revision"},
		{&assignmentBulkInput{}, assignmentPreviewJSON + `,"preview_revision":"123","expected_count":1`, "preview_revision"},
		{&assignmentBulkInput{}, assignmentPreviewJSON + `,"preview_revision":"` + strings.Repeat("g", 64) + `","expected_count":1`, "preview_revision"},
		{&assignmentBulkInput{}, bulk, "expected_count"},
		{&assignmentBulkInput{}, bulk + `,"expected_count":0`, "expected_count"},
		{&assignmentBulkInput{}, bulk + `,"expected_count":2147483648`, "expected_count"},
		{&assignmentSelfInput{}, "", "expected_published_version"},
		{&assignmentSelfInput{}, `"expected_published_version":0`, "expected_published_version"},
		{&assignmentSelfInput{}, `"expected_published_version":2147483648`, "expected_published_version"},
		{&assignmentSelfInput{}, `"expected_published_version":"1"`, "expected_published_version"},
		{&assignmentSelfInput{}, `"expected_published_version":null`, "expected_published_version"},
		{&assignmentUpdateInput{}, assignmentPeriodJSON, "revision"},
		{&assignmentUpdateInput{}, `"revision":1`, "available_from"},
		{&assignmentUpdateInput{}, `"revision":1,"available_from":null`, "due_at"},
		{&assignmentUpdateInput{}, `"revision":1,"available_from":null,"due_at":null`, "time_limit_seconds"},
		{&assignmentExtendInput{}, `"revision":1,"due_at":null`, "due_at"},
		{&assignmentExtendInput{}, `"revision":1,"due_at":"2027-01-01T00:00:00Z","time_limit_seconds":30`, "time_limit_seconds"},
		{&assignmentReassignInput{}, `"revision":1,` + assignmentTestJSON, "test_id"},
		{&assignmentReassignInput{}, `"revision":0,` + assignmentChoiceJSON, "revision"},
		{&assignmentCancelInput{}, `"revision":9223372036854775808,"reason":"x"`, "revision"},
		{&assignmentCancelInput{}, `"revision":-1,"reason":"x"`, "revision"},
		{&assignmentCancelInput{}, `"revision":1`, "reason"},
		{&assignmentCancelInput{}, `"revision":1,"reason":" \t\n\u00a0"`, "reason"},
		{&assignmentCancelInput{}, `"revision":1,"reason":"x\u0000"`, "reason"},
	} {
		t.Run(fmt.Sprintf("%T/%s", tc.input, tc.field), func(t *testing.T) {
			r := publishRequest(testAssignmentsPath, "{"+tc.fields+"}", answerID1)
			w, key := assignmentInputHTTP(r, tc.input)
			p := questionResult[assignmentError](t, w, 400)
			if key != "" || p.Field != tc.field || p.Message == "" || !strings.HasPrefix(p.Code, "test_assignment_") {
				t.Errorf("поле %s: получено %s", tc.field, w.Body)
			}
		})
	}
	for _, body := range []string{"", "null", "[]", "1", "{", `{"expected_published_version":1}{}`} {
		r := publishRequest(testAssignmentsPath, body, answerID1)
		if _, p := readAssignmentRequest(r, &assignmentSelfInput{}); p == nil || p.Field != "body" {
			t.Errorf("принят неверный документ %q: %v", body, p)
		}
	}
}

func TestAssignmentProtectedFields(t *testing.T) {
	const private = "status assigned_by source_type creation_method assignment_key previous_assignment_id creation_operation_id data answers score result attempts_started attempts_limit effective_due_at collaborator_fullname"
	for _, tc := range []struct {
		in                assignmentInput
		fields, forbidden string
	}{
		{&assignmentCreateInput{}, assignmentCreateJSON, private},
		{&assignmentSelfInput{}, `"expected_published_version":1`, private + " collaborator_id test_id test_version_id time_limit_seconds available_from due_at"},
		{&assignmentUpdateInput{}, `"revision":1,` + assignmentPeriodJSON, private + " collaborator_id test_id test_version_id"},
	} {
		for _, field := range strings.Fields(tc.forbidden) {
			r := publishRequest(testAssignmentsPath, "{"+tc.fields+`,"`+field+`":null}`, answerID1)
			if _, p := readAssignmentRequest(r, tc.in); p == nil || p.Field != field {
				t.Errorf("%T: принято недоступное поле %s: %v", tc.in, field, p)
			}
		}
	}
}

func TestAssignmentCriteria(t *testing.T) {
	const defaults = `"include_descendants":true,"include_reassignments":false`
	for _, field := range []string{"collaborator_ids", "org_ids", "subdivision_ids", "position_ids", "position_common_ids", "excluded_collaborator_ids"} {
		base := assignmentTestJSON
		if field == "excluded_collaborator_ids" {
			base = assignmentPreviewJSON
		}
		for _, last := range []string{`"` + strings.ToUpper(answerID2) + `"`, "null", `"123"`} {
			body := "{" + base + `,"` + field + `":["` + answerID2 + `",` + last + "]}"
			var in assignmentPreviewInput
			_, p := readAssignmentRequest(publishRequest(testAssignmentsPath+"/bulk-preview", body), &in)
			if last == "null" || last == `"123"` {
				if p == nil || p.Field != field+"[1]" {
					t.Errorf("принят неверный UUID %s: %v", field, p)
				}
				continue
			}
			if p != nil {
				t.Fatalf("не принят повтор UUID %s: %v", field, p)
			}
			want := "{" + base + "," + assignmentPeriodJSON + "," + defaults + `,"` + field + `":["` + answerID2 + `"]}`
			checkBuilderJSON(t, in, want)
		}
	}
}

func TestAssignmentInvalidDates(t *testing.T) {
	for _, date := range []string{
		"", "2027-01-01", "2027-01-01T12:00:00", "2027-02-29T12:00:00Z", "2027-01-01T1:00:00Z",
		"2027-01-01T00:00:00,2Z", "2027-01-01T00:00:00+24:00", "2027-01-01T00:00:00-01:60",
		"0000-01-01T00:00:00Z", "0001-01-01T00:00:00Z", "0001-01-01T00:00:00+01:00", "9999-12-31T23:59:59-01:00",
	} {
		body := `{"revision":1,"due_at":"` + date + `"}`
		_, p := readAssignmentRequest(publishRequest(testAssignmentsPath, body, answerID1), &assignmentExtendInput{})
		if p == nil || p.Field != "due_at" || p.Code != "test_assignment_invalid_period" {
			t.Errorf("некорректная дата %q: %v", date, p)
		}
	}
}

func TestAssignmentPublicationAccess(t *testing.T) {
	for _, schema := range []int{1, 2, 3} {
		s := storedSnapshot(t, schema)
		s.Test.AccessMode = "open"
		p := assignmentPublication{status: "active", accessMode: "open", latest: 2, data: builderJSON(t, s),
			publication: testPublication{ID: answerID1, TestID: s.Test.ID, SourceRevision: s.Test.Revision, Version: 2}}
		choice := assignmentVersion{TestVersionID: answerID1, ExpectedPublishedVersion: 2}
		self := assignmentSelfInput{ExpectedPublishedVersion: 2}
		check := func(t *testing.T, current assignmentPublication, adminErr, selfErr *assignmentError) {
			t.Helper()
			admin, problem := current.forAdmin(s.Test.ID, choice)
			if problem != adminErr || (admin == nil) != (adminErr != nil) {
				t.Errorf("Admin: %v вместо %v", problem, adminErr)
			}
			portal, problem := current.forSelf(s.Test.ID, self)
			if problem != selfErr || (portal == nil) != (selfErr != nil) {
				t.Errorf("Portal: %v вместо %v", problem, selfErr)
			}
		}
		t.Run(fmt.Sprintf("Schema%d", schema), func(t *testing.T) {
			check(t, p, nil, nil)
			for _, status := range []string{"draft", "closed", "archive"} {
				current := p
				current.status = status
				check(t, current, errAssignmentUnavailable, errAssignmentSelf)
			}
			current := p
			current.latest = 0
			check(t, current, errAssignmentUnavailable, errAssignmentSelf)
			current = p
			current.publication.Version = 1
			check(t, current, nil, errAssignmentSelf)
			current.latest, current.publication.Version = 3, 3
			check(t, current, errAssignmentVersion, errAssignmentVersion)
			current = p
			current.accessMode = "assigned"
			check(t, current, nil, errAssignmentSelf)
			current = p
			current.publication.TestID = answerID3
			check(t, current, errAssignmentUnavailable, errAssignmentSelf)
			current = p
			current.publication.SourceRevision++
			check(t, current, errAssignmentUnavailable, errAssignmentSelf)
			current = p
			current.data = []byte(`{"schema_version":99,"secret":"данные публикации"}`)
			check(t, current, errAssignmentUnavailable, errAssignmentSelf)
			current = p
			current.publication.ID = answerID2
			check(t, current, errAssignmentUnavailable, nil)
			s.Test.AccessMode = "assigned"
			p.data = builderJSON(t, s)
			check(t, p, nil, errAssignmentSelf)
		})
	}
}

func TestAssignmentEligibility(t *testing.T) {
	for _, tc := range []struct {
		state                  assignmentEligibility
		create, reassign, self bool
	}{
		{assignmentEligibility{}, true, false, true},
		{assignmentEligibility{dismissed: true}, false, false, false},
		{assignmentEligibility{openID: answerID1, closedID: answerID2}, false, false, false},
		{assignmentEligibility{closedID: answerID1}, false, true, true},
		{assignmentEligibility{closedID: answerID1, versionAssigned: true}, false, true, false},
	} {
		if (tc.state.forAdmin(false) == nil) != tc.create || (tc.state.forAdmin(true) == nil) != tc.reassign ||
			(tc.state.forSelf() == nil) != tc.self {
			t.Errorf("неверная доступность назначения для %+v", tc.state)
		}
	}
}

func TestAssignmentPeriod(t *testing.T) {
	now := attemptStartTime
	start := now.Add(time.Hour)
	exact := start.Add(time.Minute)
	short := exact.Add(-time.Microsecond)
	before := now.Add(-time.Hour)
	tooLate := time.Date(9999, 12, 31, 23, 59, 55, 0, time.UTC)
	limit, override, days, long := 60, 30, 1, 86401
	s := singleQuestionAssignment(t)
	for _, tc := range []struct {
		name, policy  string
		version       int
		timer, period *int
		input         assignmentPeriod
		want          string
	}{
		{"Hard", "hard", 2, nil, nil, assignmentPeriod{DueAt: &short}, ""},
		{"Soft", "soft", 2, &limit, nil, assignmentPeriod{AvailableFrom: &start, DueAt: &short}, ""},
		{"SoftNeedsLimit", "soft", 2, nil, nil, assignmentPeriod{DueAt: &short}, "time_limit_seconds"},
		{"SoftUnlimited", "soft", 1, nil, nil, assignmentPeriod{}, ""},
		{"Closed", "hard", 2, nil, nil, assignmentPeriod{AvailableFrom: &before, DueAt: &now}, "due_at"},
		{"Full", "require_full_time", 2, &limit, nil, assignmentPeriod{AvailableFrom: &start, DueAt: &exact}, ""},
		{"TooShort", "require_full_time", 2, &limit, nil, assignmentPeriod{AvailableFrom: &start, DueAt: &short}, "due_at"},
		{"Override", "require_full_time", 2, &limit, nil, assignmentPeriod{AvailableFrom: &start, DueAt: &short, TimeLimitSeconds: &override}, ""},
		{"LimitExceedsPeriod", "require_full_time", 2, &limit, &days, assignmentPeriod{TimeLimitSeconds: &long}, "due_at"},
		{"OldVersion", "require_full_time", 1, &limit, &days, assignmentPeriod{TimeLimitSeconds: &long}, ""},
		{"PeriodOverflow", "hard", 2, nil, &days, assignmentPeriod{AvailableFrom: &tooLate}, "due_at"},
		{"TimerOverflow", "soft", 2, &limit, nil, assignmentPeriod{AvailableFrom: &tooLate}, "available_from"},
		{"ValidityOverflow", "hard", 2, nil, nil, assignmentPeriod{AvailableFrom: &tooLate}, "available_from"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.Test.Data.SchemaVersion, s.Test.Data.DeadlinePolicy = tc.version, tc.policy
			s.Test.TimeLimitSeconds, s.Test.CompletionPeriodDays, s.Test.ResultValidityDays = tc.timer, tc.period, &days
			s.Sections[0].TimeLimitSeconds = nil
			p := tc.input.validate(s, now)
			if tc.want == "" && p != nil || tc.want != "" && (p == nil || p.Field != tc.want || p.Code != "test_assignment_invalid_period") {
				t.Fatalf("ошибка %v, ожидалось поле %q", p, tc.want)
			}
		})
	}
	if (assignmentPeriod{}).validate(nil, now) != errAssignmentUnavailable {
		t.Fatal("принят отсутствующий снимок")
	}
}

func TestAssignmentExtensionDeadline(t *testing.T) {
	first := attemptStartTime
	old := first.Add(time.Hour)
	later := first.Add(48 * time.Hour)
	capAt := first.Add(24 * time.Hour)
	days := 1
	s := singleQuestionAssignment(t)
	s.Test.CompletionPeriodDays = &days
	in := assignmentExtendInput{Revision: 4, DueAt: later}
	a := lockedAssignment{status: "in_progress", snapshot: s, startedAt: &first, now: first.Add(time.Minute), dueAt: &old, effectiveDueAt: &old}
	for _, version := range []int{1, 2} {
		s.Test.Data.SchemaVersion = version
		due, p := in.effectiveDeadline(&a)
		want := later
		if version == 2 {
			want = capAt
		}
		if p != nil || due == nil || !due.Equal(want) || !a.effectiveDueAt.Equal(old) {
			t.Fatalf("версия %d: срок %v, отказ %v", version, due, p)
		}
	}
	for _, status := range []string{"completed", "expired", "cancelled"} {
		a.status = status
		if _, p := in.effectiveDeadline(&a); p != errAssignmentExtension {
			t.Errorf("разрешено продление из %s", status)
		}
	}
	a.status = "in_progress"
	for _, tc := range []struct {
		current, requested, now time.Time
	}{
		{old, old, first}, {old, first, first}, {old, later, old}, {capAt, later, first},
	} {
		a.now, a.dueAt, a.effectiveDueAt = tc.now, &tc.current, &tc.current
		in.DueAt = tc.requested
		if _, p := in.effectiveDeadline(&a); p != errAssignmentExtension {
			t.Errorf("принято недопустимое продление %+v", tc)
		}
	}
}
