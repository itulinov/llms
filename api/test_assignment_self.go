package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

func registerSelfAssignments(mux *http.ServeMux, portal *authService, store pgAssignmentStore) {
	mux.Handle("GET /portal/tests/self-options", portal.RequireAuth(http.HandlerFunc(store.selfOptions)))
	mux.Handle("POST /portal/tests/{id}/self-assign", portal.RequireAuth(http.HandlerFunc(store.selfAssign)))
}

// В Portal ищем только по видимому названию последней публикации.
// Закрытые назначения блокируют свою версию, открытые — весь тест.
const assignmentSelfOptionsSQL = assignmentLatestSQL + `
	AND t.access_mode='open' AND p.data #>> '{test,access_mode}'='open'
	AND ($1='' OR p.data #>> '{test,name}' ILIKE $1)
	AND NOT EXISTS (
		SELECT FROM test_assignments a WHERE a.collaborator_id=$2 AND a.test_id=t.id
			AND (a.status IN ('assigned','in_progress') OR a.test_version_id=p.id::uuid)
	)` + assignmentOptionsOrder

func (v testPublication) selfOption(snapshot *testSnapshot) assignmentSelfOption {
	return assignmentSelfOption{
		TestID: v.TestID, Name: snapshot.Test.Name, PublishedVersion: v.Version, PublishedAt: v.PublishedAt,
	}
}

func (s pgAssignmentStore) selfOptions(w http.ResponseWriter, r *http.Request) {
	q, limit, offset, problem := questionListParams(r)
	if problem != nil {
		writeAssignmentError(w, invalidAssignmentField(problem.Field, problem.Message))
		return
	}
	ctx := r.Context()
	actor := ctx.Value(userKey{}).(user)
	rows, err := s.pool.Query(ctx, assignmentSelfOptionsSQL, questionSearchPattern(q), actor.ID)
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	// Сотрудник наследует сроки публикации и не может переопределить
	// лимит времени, чтобы уложиться в окно запуска.
	page, err := readAssignmentOptions(rows, limit, offset, func(v testPublication, snapshot *testSnapshot, now time.Time) (assignmentSelfOption, bool) {
		return v.selfOption(snapshot), (assignmentPeriod{}).validate(snapshot, now) == nil
	})
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

var errSelfSession = errors.New("портальная сессия недействительна")

func (s pgAssignmentStore) selfAssign(w http.ResponseWriter, r *http.Request) {
	id, problem := assignmentUUID("id", r.PathValue("id"))
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	var in assignmentSelfInput
	key, problem := readAssignmentRequest(r, &in)
	if problem != nil {
		writeAssignmentError(w, problem)
		return
	}
	result, err := s.create(r.Context(), key, id, &in)
	if errors.Is(err, errSelfSession) {
		fail(w, http.StatusUnauthorized)
		return
	}
	if err != nil {
		writeAssignmentError(w, err)
		return
	}
	reply(w, http.StatusCreated, result)
}

func (in assignmentSelfInput) assignSelf(ctx context.Context, tx pgx.Tx, op assignmentOperation, testID string) (assignmentChange, error) {
	var p assignmentPublication
	if err := p.readTest(ctx, tx, testID, true); err != nil {
		return assignmentChange{}, err
	}
	next := assignmentCreateInput{TestID: testID, CollaboratorID: *op.collaboratorID}
	e, err := next.lockRecipient(ctx, tx, "", 0)
	if err != nil {
		return assignmentChange{}, err
	}

	// После ожидания блокировок читаем последнюю версию в новом снимке
	// READ COMMITTED. Учитываем выдачи всех источников, в том числе до 014.
	err = tx.QueryRow(ctx, `SELECT `+publicationColumns+`, data,
		EXISTS (SELECT FROM test_assignments WHERE collaborator_id=$2 AND test_version_id=v.id)
		FROM test_versions v WHERE test_id=$1 ORDER BY version DESC LIMIT 1 FOR SHARE OF v`,
		testID, next.CollaboratorID).Scan(append(p.publication.targets(), &p.data, &e.versionAssigned)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return assignmentChange{}, errAssignmentSelf
	}
	if err != nil {
		return assignmentChange{}, err
	}
	p.latest = p.publication.Version
	snapshot, problem := p.forSelf(testID, in)
	if problem != nil {
		return assignmentChange{}, problem
	}
	if problem := e.forSelf(); problem != nil {
		return assignmentChange{}, problem
	}

	// За время ожидания сотруднику могли заблокировать вход или отозвать
	// именно эту сессию. Удерживаем обе строки до фиксации назначения.
	hash, ok := ctx.Value(sessionHashKey{}).([32]byte)
	if !ok {
		return assignmentChange{}, errSelfSession
	}
	session, err := tx.Exec(ctx, "SELECT 1"+activePortalSession+`
		AND c.id=$2 AND c.login=$3 FOR SHARE OF p, s`, hash[:], next.CollaboratorID, op.login)
	if err != nil {
		return assignmentChange{}, err
	}
	if session.RowsAffected() != 1 {
		return assignmentChange{}, errSelfSession
	}
	next.TestVersionID = p.publication.ID
	return next.insert(ctx, tx, op, e.closedID, snapshot)
}
