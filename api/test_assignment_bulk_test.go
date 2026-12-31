package main

import (
	"strconv"
	"strings"
	"testing"
)

func TestAssignmentBulkQuery(t *testing.T) {
	handler := assignmentHandler(nil, &fakeStore{u: user{Role: "admin"}})
	for _, tc := range []struct{ query, field string }{
		{"limit=101", "pagination"},
		{"offset=-1", "pagination"},
		{"decision=unknown", "decision"},
		{"offset=1", "preview_revision"},
		{"preview_revision=" + strings.Repeat("f", 63), "preview_revision"},
	} {
		w := questionRequest(handler, "POST", testAssignmentsPath+"/bulk-preview?"+tc.query, "{"+assignmentPreviewJSON+"}")
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
	w := questionRequest(handler, "POST", testAssignmentsPath+"/bulk-preview", "{"+assignmentTestJSON+"}")
	checkQuestionHTTPError(t, w, 400, "test_assignment_empty_selection", "collaborator_ids")
}

func TestAssignmentBulkCounts(t *testing.T) {
	people := []assignmentRecipient{
		{matches: 3},
		{matches: 2, eligibility: assignmentEligibility{dismissed: true}},
		{matches: 1, eligibility: assignmentEligibility{closedID: answerID1}},
		{matches: 1, eligibility: assignmentEligibility{openID: answerID2, closedID: answerID3}},
		{matches: 1},
	}
	for i := range people {
		people[i].CollaboratorID = strconv.Itoa(i)
		people[i].decide(true, i == len(people)-1)
	}
	for _, tc := range []struct {
		decision string
		total    int64
		second   string
	}{
		{"all", 5, "1"}, {"recipients", 2, "2"}, {"excluded", 3, "3"},
	} {
		var page assignmentPreview
		q := assignmentPreviewQuery{decision: tc.decision, limit: 1, offset: 1}
		for _, r := range people {
			page.add(r, q)
		}
		want := assignmentCounts{Matches: 8, Unique: 5, Duplicates: 3, Dismissed: 1, Unfinished: 1,
			Previous: 2, First: 1, Reassignments: 1, Recipients: 2}
		if page.Counts != want || page.Total != tc.total || len(page.Items) != 1 ||
			page.Items[0].CollaboratorID != tc.second {
			t.Errorf("неверный итог при фильтре %q: %s", tc.decision, builderJSON(t, page))
		}
	}
}
