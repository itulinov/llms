package main

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAssignmentListDates(t *testing.T) {
	handler := assignmentHandler(nil, &fakeStore{u: user{Role: "admin"}})
	for _, tc := range []struct{ query, field string }{
		{"available_from=2026-12-31", "available_from"},
		{"due_from=2026-12-31T12:30:00", "due_from"},
		{"due_to=2026-12-31T12:30:00%2B24:00", "due_to"},
		{"due_from=2026-12-31T10:00:00Z&due_to=2026-12-31T12:00:00%2B03:00", "due_to"},
	} {
		w := questionRequest(handler, "GET", testAssignmentsPath+"?"+tc.query, "")
		checkQuestionHTTPError(t, w, 400, "test_assignment_invalid_period", tc.field)
	}
	params := url.Values{"test_id": {strings.ToUpper(answerID1)}, "due_from": {"2026-12-31T13:00:00.0000009+03:00"},
		"due_to": {"2026-12-31T10:00:00Z"}, "q": {" 100%_ "}, "limit": {"100"}, "offset": {"51"}}
	q, problem := assignmentListParams(httptest.NewRequest("GET", testAssignmentsPath+"?"+params.Encode(), nil))
	if problem != nil || q.testID != answerID1 || q.dueFrom == nil || !sameAttemptTime(q.dueFrom, q.dueTo) ||
		q.limit != 100 || q.offset != 51 || q.search != `%100\%\_%` {
		t.Fatalf("неверные параметры: %+v, %v", q, problem)
	}
}

func TestAssignmentReadWindow(t *testing.T) {
	now := attemptStartTime
	s := singleQuestionAssignment(t)
	s.Test.Data.DeadlinePolicy = "require_full_time"
	published, individual := 120, 60
	s.Test.TimeLimitSeconds = &published
	due := now.Add(time.Minute)
	for _, tc := range []struct {
		name         string
		at           time.Time
		started      int
		availability string
		start, next  bool
	}{
		{"Before", now.Add(-time.Microsecond), 0, "waiting_start", false, false},
		{"Exact", now, 0, "available", true, false},
		{"Late", now.Add(time.Microsecond), 0, "window_closed", false, false},
		{"Waiting", now.Add(-time.Microsecond), 1, "waiting_next_attempt", false, false},
		{"Ready", now, 1, "next_attempt_available", false, true},
		{"Closed", now.Add(time.Microsecond), 1, "window_closed", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var row assignmentReadRow
			row.DueAt, row.TimeLimitSeconds = &due, &individual
			if tc.started == 0 {
				row.Status, row.AvailableFrom = "assigned", &now
			} else {
				row.Status, row.AttemptsStarted = "in_progress", tc.started
				row.NextAttemptAt, row.EffectiveDueAt = &now, &due
			}
			row.fillProgress(s, tc.at)
			if row.Availability != tc.availability || row.CanStart != tc.start || row.CanContinue ||
				row.CanStartNextAttempt != tc.next || row.AttemptsLimit != 3 || row.AttemptsRemaining != 3-tc.started ||
				!row.ServerTime.Equal(tc.at) {
				t.Fatalf("неверное окно запуска: %+v", row.assignmentProgress)
			}
		})
	}
}

func TestAssignmentReadLegacy(t *testing.T) {
	s := singleQuestionAssignment(t)
	for _, status := range []string{"in_progress", "completed", "expired", "cancelled"} {
		var row assignmentReadRow
		row.Status, row.Legacy, row.AttemptsStarted = status, true, 1
		row.Active = status == "in_progress"
		row.fillProgress(s, attemptStartTime)
		if row.AttemptsLimit != 1 || row.AttemptsRemaining != 0 || row.CanStart || row.CanStartNextAttempt ||
			row.CanContinue != row.Active {
			t.Fatalf("доступность перенесённой попытки: %+v", row)
		}
	}
}

func TestAssignmentReadSectionDeadline(t *testing.T) {
	now := attemptStartTime
	seconds := 30
	const id = "aedc5f3b-5c79-401a-955d-61d7c74839eb"
	row := assignmentReadRow{CurrentSectionID: id, SectionDeadline: &now}
	sections := []snapshotSection{{ID: strings.ToUpper(id)}, {TimeLimitSeconds: &seconds}, {TimeLimitSeconds: &seconds}}
	if !row.canContinue(sections, now) || !row.canContinue(sections, now.Add(time.Minute-time.Microsecond)) ||
		row.canContinue(sections, now.Add(time.Minute)) {
		t.Fatal("неверно определён конец последнего раздела по UUID из публикации")
	}
	sections[2].TimeLimitSeconds = nil
	if !row.canContinue(sections, now.Add(time.Hour)) {
		t.Fatal("раздел без таймера закрылся по сроку предыдущего")
	}
}
