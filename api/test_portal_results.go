package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type portalResultView string

const (
	resultOverview portalResultView = ""
	resultHistory  portalResultView = "/attempts"
	resultReview   portalResultView = "/review"
)

func registerPortalResults(mux *http.ServeMux, portal *authService, store pgAssignmentStore) {
	for _, view := range []portalResultView{resultOverview, resultHistory, resultReview} {
		pattern := "GET " + portalPlayerPath + "/{id}/result" + string(view)
		mux.Handle(pattern, portal.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path, problem := resultPathParams(r)
			if problem != nil {
				writeResultError(w, problem)
				return
			}
			var page resultPageQuery
			if view == resultOverview {
				_, problem = resultQueryParams(r)
			} else {
				page, problem = resultPageParams(r, view == resultReview)
			}
			if problem != nil {
				writeResultError(w, problem)
				return
			}
			out, err := store.portalResult(r.Context(), path.id, view, page)
			if err != nil {
				writeResultError(w, err)
				return
			}
			reply(w, http.StatusOK, out)
		})))
	}
}

// Сначала блокируем собственное завершённое назначение, затем проверяем
// портальную сессию. Пока читаем страницы, аннулирование ждёт FOR SHARE.
const portalResultSQL = `SELECT v.credited_attempt_id::text, v.finished_at, v.valid_until, ` + resultValiditySQL + `,
	pub.version, pub.test_id::text, pub.source_revision, CASE WHEN v.invalidated_at IS NULL THEN pub.data END
FROM test_assignments v
JOIN test_versions pub ON pub.id=v.test_version_id AND pub.test_id=v.test_id
WHERE v.id=$1 AND v.collaborator_id=$2 AND v.status='completed'
FOR SHARE OF v`

func (s pgAssignmentStore) portalResult(ctx context.Context, id string, view portalResultView, q resultPageQuery) (any, error) {
	owner := ctx.Value(userKey{}).(user).ID
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead}
	// Если за время ожидания аннулировали результат или отозвали сессию,
	// PostgreSQL отклоняет прежний снимок. Повторяем чтение с проверки прав.
	for retry := 0; ; retry++ {
		var out any
		err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
			var err error
			out, err = readPortalResult(ctx, tx, owner, id, view, q)
			return err
		})
		var dbErr *pgconn.PgError
		if retry >= 2 || !errors.As(err, &dbErr) || dbErr.Code != "40001" {
			return out, err
		}
	}
}

func readPortalResult(ctx context.Context, tx pgx.Tx, owner, id string, view portalResultView, q resultPageQuery) (any, error) {
	path := resultPath{id: id}
	var summary portalResultSummary
	var pub testPublication
	var raw json.RawMessage
	err := tx.QueryRow(ctx, portalResultSQL, id, owner).Scan(&path.attemptID, &summary.FinishedAt,
		&summary.ValidUntil, &summary.Validity, &summary.Version, &pub.TestID, &pub.SourceRevision, &raw)
	if err != nil {
		return nil, err
	}
	if err := lockPortalSession(ctx, tx, owner); err != nil {
		return nil, err
	}
	if summary.Validity == "invalidated" {
		if view != resultOverview {
			return nil, errResultMissing
		}
		return portalResult{CompletionMessage: invalidatedResultMessage}, nil
	}
	snapshot, problem := pub.readSnapshot(raw)
	if problem != nil {
		return nil, errResultData
	}
	data := &snapshot.Test.Data
	if !data.Results.ShowResult {
		if view != resultOverview {
			return nil, errResultMissing
		}
		message := resultSummaryForPlayer(data, testScore{}).CompletionMessage
		return portalResult{CompletionMessage: message}, nil
	}
	switch view {
	case resultOverview:
		return readPortalSummary(ctx, tx, path, snapshot, summary)
	case resultHistory:
		return readPortalAttempts(ctx, tx, id, data, q)
	case resultReview:
		if !data.Results.ShowCorrectAnswers && !data.Results.ShowFeedback {
			return nil, errResultMissing
		}
		protocol, err := readResultProtocol(ctx, tx, path, snapshot)
		if err != nil {
			return nil, err
		}
		if len(protocol.items) == 0 {
			return nil, errResultMissing
		}
		return readResultQuestions(ctx, tx, path, q, protocol, false, func(row *attemptQuestionRecord, _ bool) (portalResultReview, error) {
			return protocol.portalReview(row, data)
		})
	}
	return nil, errResultMissing
}

func readPortalSummary(ctx context.Context, tx pgx.Tx, path resultPath, snapshot *testSnapshot, summary portalResultSummary) (portalResult, error) {
	const query = `SELECT to_jsonb(summary), p.data,` + resultSectionDataSQL + resultAttemptFrom
	var a resultAttempt
	var data attemptData
	var counts map[string]resultSectionCounts
	var noPosition bool
	if err := tx.QueryRow(ctx, query, path.id, path.attemptID).Scan(&a, &data, &noPosition, &counts); err != nil {
		return portalResult{}, err
	}
	sections, err := a.sections(snapshot.Sections, data, counts, noPosition)
	if err != nil {
		return portalResult{}, err
	}
	return summary.forPortal(snapshot, a, sections)
}

func readPortalAttempts(ctx context.Context, tx pgx.Tx, id string, data *snapshotTestData, q resultPageQuery) (testPage[portalResultAttempt], error) {
	var page testPage[portalResultAttempt]
	var attempts []resultAttempt
	err := tx.QueryRow(ctx, resultAttemptPageSQL, id, q.limit, q.offset).Scan(&attempts, &page.Total)
	if err != nil {
		return page, err
	}
	page.Items = make([]portalResultAttempt, len(attempts))
	for i, a := range attempts {
		result, err := a.portalSummary(data)
		if err != nil {
			return page, err
		}
		page.Items[i] = portalResultAttempt{
			AttemptNumber: a.AttemptNumber, IsCredited: a.IsCredited,
			StartedAt: a.StartedAt.UTC(), FinishedAt: a.FinishedAt.UTC(),
			playerTotals: result.playerTotals,
		}
	}
	return page, nil
}
