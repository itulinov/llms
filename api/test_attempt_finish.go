package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Итог вычислен общим движком при закрытии последнего раздела или
// истечении общего срока. В batch уже стоят ответы и события истории.
// После смены статуса попытки триггеры запрещают их изменение.
func (a *lockedAssignment) saveFinishedAttempt(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, r *attemptRecord) error {
	result := a.active.result
	if r.finishedAt == nil || r.finishedAt.Before(r.lastActivityAt) || r.finishedAt.After(a.now) ||
		!result.fitsAttemptColumns() {
		return errAttemptData
	}
	batch.Queue(`UPDATE test_assignment_attempts SET status='completed', finished_at=$3, finish_reason=$4,
		current_section_id=$5, current_position=$6, section_started_at=$7, section_deadline=$8, data=$9,
		score=$10::bigint/10000::numeric, max_score=$11::bigint/10000::numeric, score_percent=$12::bigint/100::numeric,
		is_passed=$13, is_diagnostic=$14, grade=nullif($15,''), last_activity_at=$16
		WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision,
		r.finishedAt, r.finishReason, r.currentSectionID, r.currentPosition, r.sectionStartedAt, r.sectionDeadline, r.data,
		result.score, result.maxScore, result.percent, result.passed, result.passed == nil, result.grade, r.lastActivityAt).
		Exec(checkAttemptWrite)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return a.saveResult(ctx, tx)
}

// numeric(18,4) для баллов и numeric(5,2) для процента в диапазоне 0..100.
func (s testScore) fitsAttemptColumns() bool {
	return s.maxScore > 0 && s.maxScore < 1_000_000_000_000_000_000 &&
		s.score >= 0 && s.score <= s.maxScore && s.percent >= 0 && s.percent <= 10000
}
