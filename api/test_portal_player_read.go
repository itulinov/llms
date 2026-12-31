package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
)

const portalPlayerPath = "/portal/test-assignments"

func registerPortalPlayerRead(mux *http.ServeMux, portal *authService, store pgAssignmentStore) {
	mux.Handle("GET "+portalPlayerPath, portal.RequireAuth(http.HandlerFunc(store.listPortalAssignments)))
	mux.Handle("GET "+portalPlayerPath+"/{id}", portal.RequireAuth(http.HandlerFunc(store.readPortalAssignment)))
}

// Ограничиваем и страницу, и total владельцем из сессии. Фильтры Admin,
// кадровые данные и сведения об авторе для этих запросов не нужны.
const portalAssignmentReadSQL = `WITH matches AS NOT MATERIALIZED (
	SELECT ` + assignmentProgressColumns + `
	FROM v_test_assignments v
	WHERE v.collaborator_id=@owner AND (@id='' OR v.id=nullif(@id,'')::uuid)
), ` + assignmentPageSQL

func (s pgAssignmentStore) portalAssignments(ctx context.Context, id string, limit, offset int) ([]assignmentCard, int64, error) {
	owner := ctx.Value(userKey{}).(user).ID
	return scanAssignmentPage(s.pool.QueryRow(ctx, portalAssignmentReadSQL, pgx.NamedArgs{
		"owner": owner, "id": id, "limit": limit, "offset": offset,
	}))
}

func (card *assignmentCard) portalItem() portalPlayerListItem {
	return portalPlayerListItem{
		ID: card.ID, TestName: card.TestName, Version: card.Version, AssignedAt: card.AssignedAt,
		Status: card.Status, AvailableFrom: card.AvailableFrom, DueAt: card.DueAt,
		assignmentProgress: card.assignmentProgress,
		CanFinalize:        card.Availability == "waiting_next_attempt" || card.CanStartNextAttempt,
	}
}

func (s pgAssignmentStore) listPortalAssignments(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := pagination(r)
	if err != nil {
		writeAssignmentError(w, invalidAssignmentField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset"))
		return
	}
	cards, total, err := s.portalAssignments(r.Context(), "", limit, offset)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	page := portalPlayerList{Items: make([]portalPlayerListItem, len(cards)), Total: total}
	for i := range cards {
		page.Items[i] = cards[i].portalItem()
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) readPortalAssignment(w http.ResponseWriter, r *http.Request) {
	id, problem := assignmentUUID("id", r.PathValue("id"))
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	ctx := r.Context()
	cards, _, err := s.portalAssignments(ctx, id, 1, 0)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	if len(cards) == 0 {
		writeAssignmentError(w, errAssignmentMissing)
		return
	}
	card := &cards[0]
	out := portalPlayerDetail{portalPlayerListItem: card.portalItem(), Revision: card.Revision}
	if card.Status == "assigned" || card.Status == "in_progress" {
		// test_versions неизменяемы. Только для открытого личного назначения
		// дочитываем документ по точному UUID из того же снимка, что и сроки.
		p := testPublication{TestID: card.TestID}
		var raw json.RawMessage
		err := s.pool.QueryRow(ctx, `SELECT source_revision, data FROM test_versions
			WHERE id=$1 AND test_id=$2`, card.TestVersionID, card.TestID).Scan(&p.SourceRevision, &raw)
		if err != nil {
			writeAssignmentError(w, err)
			return
		}
		snapshot, problem := p.readSnapshot(raw)
		if problem != nil {
			reply(w, http.StatusInternalServerError, errAttemptData)
			return
		}
		out.Instruction = card.portalInstruction(snapshot)
	}
	reply(w, http.StatusOK, out)
}

func (card *assignmentCard) portalInstruction(snapshot *testSnapshot) *portalPlayerInstruction {
	test := &snapshot.Test
	data := &test.Data
	a := lockedAssignment{snapshot: snapshot, timeLimitSeconds: card.TimeLimitSeconds}
	out := &portalPlayerInstruction{
		Description: data.Description, Instructions: data.Instructions, SectionsCount: len(snapshot.Sections),
		TimeLimitSeconds: a.attemptLimit(), DeadlinePolicy: data.DeadlinePolicy,
		Attempts: data.attemptSettings(), PassingMode: data.PassingMode,
		PassingPercent: test.PassingPercent, PassingPoints: test.passingPoints(),
	}
	// У перенесённого прохождения допускается только одна попытка.
	out.Attempts.Limit = card.AttemptsLimit
	if data.SchemaVersion == 1 {
		out.PassingMode = "percent"
	} else {
		out.CompletionPeriodDays = test.CompletionPeriodDays
	}
	for _, section := range snapshot.Sections {
		if section.SelectionCount != nil {
			out.QuestionsCount += *section.SelectionCount
		} else {
			out.QuestionsCount += len(section.Items)
		}
		if data.RequireAllSections && (section.PassingPercent != nil || section.passingPoints() != nil) {
			out.RequireAllSections = true
		}
	}
	return out
}
