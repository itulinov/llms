package main

import (
	"context"
	"time"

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
	return a.saveFirstResult(ctx, tx, *r.finishedAt)
}

// numeric(18,4) для баллов и numeric(5,2) для процента в диапазоне 0..100.
func (s testScore) fitsAttemptColumns() bool {
	return s.maxScore > 0 && s.maxScore < 1_000_000_000_000_000_000 &&
		s.score >= 0 && s.score <= s.maxScore && s.percent >= 0 && s.percent <= 10000
}

// У первой попытки ещё нет предыдущего засчитанного результата.
func (a *lockedAssignment) saveFirstResult(ctx context.Context, tx pgx.Tx, at time.Time) error {
	if a.attemptsStarted != 1 || a.creditedAttemptID != "" {
		return errAttemptData
	}
	series := attemptSeries{settings: a.settings(), started: a.attemptsStarted}
	test := &a.snapshot.Test
	if a.effectiveDueAt != nil {
		before, problem := attemptStartBefore(*a.effectiveDueAt, test.Data.DeadlinePolicy, a.attemptLimit())
		if problem != nil {
			return problem
		}
		// Первая недопустимая микросекунда, включая случай точного равенства лимиту.
		series.startBefore = attemptInstant(before.Add(time.Microsecond - time.Nanosecond))
	}
	series.recordResult(*a.active.result, at)
	if !series.final && !series.startWindowClosed(a.now) {
		return tx.QueryRow(ctx, `UPDATE test_assignments SET credited_attempt_id=$3, expires_at=NULL,
			next_attempt_at=$4, next_timeout_at=$5, last_activity_at=$6
			WHERE id=$1 AND revision=$2 AND status='in_progress' RETURNING revision`,
			a.id, a.revision, a.attemptID, attemptTimestamp(series.nextAt), attemptTimestamp(series.startBefore), a.lastActivityAt).Scan(&a.revision)
	}
	finished := series.finishedAt
	if !series.final {
		finished = series.startBefore
	}
	var validUntil *time.Time
	if test.ResultValidityDays != nil {
		end, problem := completionPeriodEnd(series.finishedAt, *test.ResultValidityDays)
		if problem != nil {
			return invalidTestField("result_validity_days", "Срок действия результата выходит за допустимый диапазон дат")
		}
		validUntil = &end
	}
	return tx.QueryRow(ctx, `UPDATE test_assignments a SET status='completed', credited_attempt_id=p.id,
		expires_at=NULL, next_timeout_at=NULL, finished_at=$4, finish_reason=p.finish_reason,
		score=p.score, max_score=p.max_score, score_percent=p.score_percent, is_passed=p.is_passed,
		grade=p.grade, valid_until=$5, last_activity_at=p.last_activity_at FROM test_assignment_attempts p
		WHERE a.id=$1 AND a.revision=$2 AND a.status='in_progress' AND p.assignment_id=a.id AND p.id=$3 AND p.status='completed'
		RETURNING a.revision, a.status`, a.id, a.revision, a.attemptID, finished, validUntil).Scan(&a.revision, &a.status)
}
