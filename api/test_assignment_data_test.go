package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	assignmentChoiceJSON   = `"test_version_id":"` + answerID2 + `","expected_published_version":2`
	assignmentTestJSON     = `"test_id":"` + answerID1 + `",` + assignmentChoiceJSON
	assignmentCreateJSON   = assignmentTestJSON + `,"collaborator_id":"` + answerID3 + `"`
	assignmentPreviewJSON  = assignmentTestJSON + `,"org_ids":["` + answerID3 + `"]`
	assignmentRevisionJSON = `"preview_revision":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"`
	assignmentPeriodJSON   = `"available_from":null,"due_at":null,"time_limit_seconds":null`
)

// Проверяем разбор за тем же HTTP-фильтром, что и у остальных операций.
// Обработчик здесь только принимает запрос и ничего не записывает.
func assignmentInputHTTP(r *http.Request, input assignmentInput) (*httptest.ResponseRecorder, string) {
	a := authService{config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	w := httptest.NewRecorder()
	var key string
	a.csrf(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var problem *assignmentError
		key, problem = readAssignmentRequest(r, input)
		if problem != nil {
			writeAssignmentError(w, problem)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(w, r)
	return w, key
}

func TestAssignmentInputHTTP(t *testing.T) {
	const card = testAssignmentsPath + "/" + answerID1
	const self = "/portal/tests/" + answerID1 + "/self-assign"
	const period = `"available_from":"2027-01-01T03:00:00.1234567+03:00","due_at":"2027-01-01T00:01:00.123456Z","time_limit_seconds":60`
	const normalized = `"available_from":"2027-01-01T00:00:00.123456Z","due_at":"2027-01-01T00:01:00.123456Z","time_limit_seconds":60`
	const defaults = `"include_descendants":true,"include_reassignments":false`
	const flags = `"include_descendants":false,"include_reassignments":true`
	const confirmation = assignmentRevisionJSON + `,"expected_count":3`
	for _, tc := range []struct {
		path       string
		input      assignmentInput
		body, want string
	}{
		{testAssignmentsPath, &assignmentCreateInput{}, strings.Replace(assignmentCreateJSON, answerID1, strings.ToUpper(answerID1), 1), assignmentCreateJSON + "," + assignmentPeriodJSON},
		{testAssignmentsPath, &assignmentCreateInput{}, assignmentCreateJSON + "," + period, assignmentCreateJSON + "," + normalized},
		{testAssignmentsPath + "/bulk-preview", &assignmentPreviewInput{}, assignmentPreviewJSON, assignmentPreviewJSON + "," + assignmentPeriodJSON + "," + defaults},
		{testAssignmentsPath + "/bulk", &assignmentBulkInput{}, assignmentPreviewJSON + "," + flags + "," + confirmation,
			assignmentPreviewJSON + "," + assignmentPeriodJSON + "," + flags + "," + confirmation},
		{self, &assignmentSelfInput{}, `"expected_published_version":2147483647`, `"expected_published_version":2147483647`},
		{card, &assignmentUpdateInput{}, `"revision":9007199254740993,` + assignmentPeriodJSON, `"revision":9007199254740993,` + assignmentPeriodJSON},
		{card + "/extend", &assignmentExtendInput{}, `"revision":5,"due_at":"2027-01-01T01:00:00-01:30"`, `"revision":5,"due_at":"2027-01-01T02:30:00Z"`},
		{card + "/cancel", &assignmentCancelInput{}, `"revision":5,"reason":"  Ошибка выбора  "`, `"revision":5,"reason":"Ошибка выбора"`},
		{card + "/reassign", &assignmentReassignInput{}, `"revision":7,` + assignmentChoiceJSON, `"revision":7,` + assignmentChoiceJSON + "," + assignmentPeriodJSON},
	} {
		t.Run(tc.path, func(t *testing.T) {
			r := publishRequest(tc.path, "{"+tc.body+"}", strings.ToUpper(answerID3))
			if tc.path == card {
				r.Method = "PUT"
			}
			wantKey := answerID3
			if _, preview := tc.input.(*assignmentPreviewInput); preview {
				r.Header.Del("Idempotency-Key")
				wantKey = ""
			}
			w, key := assignmentInputHTTP(r, tc.input)
			if w.Code != 204 || key != wantKey {
				t.Fatalf("HTTP %d %s, ключ %q", w.Code, w.Body, key)
			}
			checkBuilderJSON(t, tc.input, "{"+tc.want+"}")
		})
	}
}

func TestAssignmentREADME(t *testing.T) {
	examples := readmeTestExamples(t, "test-assignment", "create", "created", "update", "extend",
		"cancel", "reassign", "self", "bulk-preview", "preview", "bulk", "bulk-created", "conflict")
	var created assignmentConfirmation
	var preview assignmentPreview
	var result assignmentBulkResult
	for name, reply := range map[string]any{"created": &created, "preview": &preview, "bulk-created": &result} {
		if err := json.Unmarshal(examples[name], reply); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkBuilderJSON(t, reply, string(examples[name]))
	}
	checkBuilderJSON(t, errAssignmentPreviewChanged, string(examples["conflict"]))

	card := testAssignmentsPath + "/" + created.AssignmentID
	var create assignmentCreateInput
	var update assignmentUpdateInput
	var extend assignmentExtendInput
	var cancel assignmentCancelInput
	var reassign assignmentReassignInput
	var selection assignmentPreviewInput
	var bulk assignmentBulkInput
	for _, tc := range []struct {
		name, path string
		input      assignmentInput
	}{
		{"create", testAssignmentsPath, &create},
		{"update", card, &update},
		{"extend", card + "/extend", &extend},
		{"cancel", card + "/cancel", &cancel},
		{"reassign", card + "/reassign", &reassign},
		{"self", "/portal/tests/10000000-0000-4000-8000-000000000003/self-assign", &assignmentSelfInput{}},
		{"bulk-preview", testAssignmentsPath + "/bulk-preview", &selection},
		{"bulk", testAssignmentsPath + "/bulk", &bulk},
	} {
		r := publishRequest(tc.path, string(examples[tc.name]), answerID1)
		if tc.name == "update" {
			r.Method = http.MethodPut
		}
		if tc.name == "bulk-preview" {
			r.Header.Del("Idempotency-Key")
		}
		w, _ := assignmentInputHTTP(r, tc.input)
		if w.Code != http.StatusNoContent {
			t.Fatalf("%s: HTTP %d %s", tc.name, w.Code, w.Body)
		}
	}
	// Между изменением доступности и продлением произошёл первый запуск.
	if created.Revision != 1 || update.Revision != created.Revision || extend.Revision != update.Revision+2 ||
		cancel.Revision != extend.Revision+1 || reassign.Revision != cancel.Revision+1 ||
		update.DueAt == nil || !extend.DueAt.After(*update.DueAt) {
		t.Fatal("примеры изменения назначения не согласованы с историей карточки")
	}
	checkBuilderJSON(t, selection, string(builderJSON(t, bulk.assignmentPreviewInput)))
	if selection.TestID != create.TestID || selection.assignmentVersion != create.assignmentVersion ||
		bulk.PreviewRevision != preview.PreviewRevision || bulk.ExpectedCount != preview.Counts.Recipients ||
		result.CreatedCount != bulk.ExpectedCount || result.ExcludedCount != preview.Counts.Unique-result.CreatedCount {
		t.Fatal("публикация, расчёт и подтверждение массовой выдачи не согласованы")
	}

	// В примере выбрана одна организация. У второго сотрудника есть
	// закрытое назначение, третьего администратор исключил вручную.
	if len(preview.Items) != 3 || len(selection.CollaboratorIDs) != 1 || len(selection.OrgIDs) != 1 ||
		len(selection.ExcludedCollaboratorIDs) != 1 || selection.CollaboratorIDs[0] != preview.Items[0].CollaboratorID ||
		selection.ExcludedCollaboratorIDs[0] != preview.Items[2].CollaboratorID {
		t.Fatal("в примере изменился состав кандидатов")
	}
	page := assignmentPreview{PreviewRevision: preview.PreviewRevision}
	for i, item := range preview.Items {
		r := assignmentRecipient{assignmentCandidate: item, matches: len(item.MatchedBy)}
		if i == 1 {
			r.eligibility.closedID = answerID2
		}
		r.ExclusionReason = nil
		r.decide(selection.IncludeReassignments, i == 2)
		page.add(r, assignmentPreviewQuery{limit: 25})
	}
	checkBuilderJSON(t, page, string(examples["preview"]))
}

func TestAssignmentBodyHTTP(t *testing.T) {
	const path = testAssignmentsPath + "/bulk"
	body := "{" + assignmentPreviewJSON + "," + assignmentRevisionJSON + `,"expected_count":1}`
	padded := body + strings.Repeat(" ", (1<<20)-len(body))
	for _, tc := range []struct {
		name    string
		request *http.Request
		want    int
	}{
		{"NoKey", publishRequest(path, body), 400},
		{"TwoKeys", publishRequest(path, body, answerID1, answerID1), 400},
		{"BadKey", publishRequest(path, body, "bad"), 400},
		{"AtLimit", publishRequest(path, padded, answerID1), 204},
		{"OverLimit", publishRequest(path, padded+" ", answerID1), 413},
		{"UTF8", publishRequest(path, body+"\xff", answerID1), 400},
		{"Origin", publishRequest(path, body, answerID1), 403},
		{"ContentType", publishRequest(path, body, answerID1), 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			switch tc.name {
			case "Origin":
				tc.request.Header.Del("Origin")
			case "ContentType":
				tc.request.Header.Set("Content-Type", "text/plain")
			}
			w, key := assignmentInputHTTP(tc.request, &assignmentBulkInput{})
			if w.Code != tc.want || tc.want != 204 && key != "" {
				t.Fatalf("HTTP %d %s, ключ %q", w.Code, w.Body, key)
			}
			if tc.want == 400 && tc.name != "UTF8" {
				p := questionResult[assignmentError](t, w, 400)
				if p.Field != "Idempotency-Key" {
					t.Fatal(p)
				}
			}
		})
	}
}

func TestAssignmentErrorsHTTP(t *testing.T) {
	open := assignmentEligibility{openID: answerID2}
	closed := assignmentEligibility{closedID: answerID3}
	for _, tc := range []struct {
		err      error
		status   int
		code, id string
	}{
		{errAssignmentNotFound, 404, "not_found", ""},
		{pgx.ErrNoRows, 404, "not_found", ""},
		{errAssignmentRevision, 409, "revision_conflict", ""},
		{errAssignmentKeyConflict, 409, "request_conflict", ""},
		{open.forAdmin(false), 409, "already_exists", answerID2},
		{closed.forAdmin(false), 409, "reassignment_required", answerID3},
		{errAssignmentPreviewChanged, 409, "preview_changed", ""},
		{errAssignmentEmptySelection, 400, "empty_selection", ""},
		{errAssignmentDismissed, 409, "employee_dismissed", ""},
		{errAssignmentUnavailable, 409, "test_unavailable", ""},
		{errAssignmentVersion, 409, "version_conflict", ""},
		{invalidAssignmentPeriod("due_at", "Неверный срок"), 400, "invalid_period", ""},
		{errAssignmentUpdate, 409, "update_unavailable", ""},
		{errAssignmentExtension, 409, "extension_unavailable", ""},
		{errAssignmentCancellation, 409, "cancellation_unavailable", ""},
		{open.forSelf(), 409, "self_unavailable", ""},
	} {
		w := httptest.NewRecorder()
		writeAssignmentError(w, fmt.Errorf("операция: %w", tc.err))
		p := questionResult[assignmentError](t, w, tc.status)
		if p.Code != "test_assignment_"+tc.code || p.ID != tc.id || p.Field == "" || p.Message == "" {
			t.Errorf("%s: %s", tc.code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	writeAssignmentError(w, errors.New("секретные данные"))
	if w.Code != 500 || strings.Contains(w.Body.String(), "секрет") {
		t.Fatalf("внутренняя ошибка попала в ответ: %d %s", w.Code, w.Body)
	}
}

func TestAssignmentSafeResponses(t *testing.T) {
	progress := "availability attempts_started attempts_limit attempts_remaining can_start can_continue can_start_next_attempt next_attempt_at effective_due_at server_time"
	item := "id collaborator_id collaborator_fullname test_id test_name test_version_id version status source_type assigned_at available_from due_at time_limit_seconds " + progress
	option := "test_id name published_version published_at"
	for _, tc := range []struct {
		value  any
		fields string
	}{
		{assignmentSelfOption{}, option},
		{assignmentTestOption{}, option + " code test_version_id published_by_login"},
		{assignmentConfirmation{}, "operation_id assignment_id revision"},
		{assignmentBulkResult{}, "operation_id created_count excluded_count"},
		{assignmentPreview{}, "items total counts preview_revision"},
		{assignmentCounts{}, "matches unique duplicates dismissed unfinished previous first reassignments recipients"},
		{assignmentCandidate{}, "collaborator_id collaborator_fullname position_name subdivision_name org_name matched_by decision exclusion_reason can_login"},
		{assignmentListItem{}, item},
		{assignmentCard{}, item + " revision creation_method assigned_by assigned_by_login creation_operation_id previous_assignment_id started_at last_activity_at expires_at finished_at created_at updated_at"},
		{assignmentHistoryItem{}, "operation_id action created_at actor_login before after reason previous_assignment_id"},
	} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(builderJSON(t, tc.value), &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range strings.Fields(tc.fields) {
			if _, ok := fields[key]; !ok {
				t.Errorf("%T: отсутствует %s", tc.value, key)
			}
			delete(fields, key)
		}
		if len(fields) != 0 {
			t.Errorf("%T: лишние поля %v", tc.value, fields)
		}
	}
}
