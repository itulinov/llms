package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// В PostgreSQL первая недопустимая граница запуска представима с
// точностью до микросекунды. Для require_full_time равенство ещё допустимо.
func storedAttemptStartBefore(due *time.Time, policy string, limit *int) (time.Time, *testError) {
	if due == nil {
		return time.Time{}, nil
	}
	before, problem := attemptStartBefore(*due, policy, limit)
	if problem != nil {
		return time.Time{}, problem
	}
	return attemptInstant(before.Add(time.Microsecond - time.Nanosecond)), nil
}

func (a *lockedAssignment) startBefore(due *time.Time) (time.Time, *testError) {
	return storedAttemptStartBefore(due, a.snapshot.Test.Data.DeadlinePolicy, a.attemptLimit())
}

// До приёма команды обрабатываем и таймеры активной попытки, и закрытие
// окна повторного запуска. Окончание интервала само по себе записи не требует.
func (a *lockedAssignment) advance() bool {
	if a.status == "assigned" && a.dueAt != nil && !a.now.Before(*a.dueAt) {
		a.status = "expired"
		return true
	}
	if a.active != nil {
		return a.active.advance(a.now) > 0
	}
	return a.status == "in_progress" && a.series.startWindowClosed(a.now)
}

// Читаем только показатели двух неизменяемых попыток. При новом завершении
// последняя попытка уже есть в памяти, достаточно прежнего зачёта.
func (a *lockedAssignment) loadSeries(ctx context.Context, tx pgx.Tx) error {
	s := &a.series
	*s = attemptSeries{settings: a.settings(), started: a.attemptsStarted, dueAt: a.effectiveDueAt,
		final: a.status == "completed"}
	if a.creditedAttemptID != "" {
		if err := a.readScores(ctx, tx); err != nil {
			return err
		}
	} else if a.active == nil || s.started != 1 {
		return errAttemptData
	}
	if s.final {
		return nil
	}
	before, problem := a.startBefore(s.dueAt)
	if problem != nil {
		return problem
	}
	s.startBefore = before
	if a.active != nil {
		s.recordResult(*a.active.result, a.active.currentSection().finishedAt)
		if s.credited == s.latest {
			a.creditedAttemptID, a.creditedFinishedAt = a.attemptID, s.finishedAt
		}
	} else {
		// Восстанавливаем доступность по публикации и фактическому завершению.
		// Несогласованный интервал не должен разрешить досрочный запуск.
		s.updateAvailability()
		if s.final || !sameAttemptTime(a.nextAttemptAt, attemptTimestamp(s.nextAt)) {
			return errAttemptData
		}
	}
	return nil
}

func (a *lockedAssignment) readScores(ctx context.Context, tx pgx.Tx) error {
	readLatest := a.active == nil
	rows, err := tx.Query(ctx, `SELECT id::text, attempt_number, finished_at,
		(score*10000)::bigint, (max_score*10000)::bigint, (score_percent*100)::bigint,
		is_passed, coalesce(grade,''), data ? 'legacy', data ? 'results'
		FROM test_assignment_attempts WHERE assignment_id=$1 AND status='completed'
		AND (id=$2 OR ($3 AND attempt_number=$4)) ORDER BY attempt_number`,
		a.id, a.creditedAttemptID, readLatest, a.attemptsStarted)
	if err != nil {
		return err
	}
	defer rows.Close()
	s := &a.series
	for rows.Next() {
		var id string
		var at time.Time
		var result testAttemptResult
		var legacy, detailed bool
		if err := rows.Scan(&id, &result.number, &at, &result.score, &result.maxScore,
			&result.percent, &result.passed, &result.grade, &legacy, &detailed); err != nil {
			return err
		}
		if legacy {
			s.settings.Limit = 1
			a.legacySummaryOnly = !detailed
		}
		if result.number == a.attemptsStarted {
			s.latest, s.finishedAt = &result, at.UTC()
		}
		if id == a.creditedAttemptID {
			s.credited, a.creditedFinishedAt = &result, at.UTC()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if s.credited == nil || readLatest && s.latest == nil || !readLatest && s.credited.number >= s.started {
		return errAttemptData
	}
	return nil
}

func (a *lockedAssignment) saveResult(ctx context.Context, tx pgx.Tx) error {
	if err := a.loadSeries(ctx, tx); err != nil {
		return err
	}
	s := &a.series
	if s.final || s.startWindowClosed(a.now) {
		return a.finalize(ctx, tx)
	}
	return tx.QueryRow(ctx, `UPDATE test_assignments SET credited_attempt_id=$3, expires_at=NULL,
		next_attempt_at=$4, next_timeout_at=$5, last_activity_at=$6
		WHERE id=$1 AND revision=$2 AND status='in_progress' RETURNING revision`,
		a.id, a.revision, a.creditedAttemptID, attemptTimestamp(s.nextAt), attemptTimestamp(s.startBefore), a.lastActivityAt).Scan(&a.revision)
}

func (a *lockedAssignment) resultValidUntil(finished time.Time) (*time.Time, error) {
	days := a.snapshot.Test.ResultValidityDays
	if days == nil {
		return nil, nil
	}
	end, problem := completionPeriodEnd(finished, *days)
	if problem != nil {
		return nil, invalidTestField("result_validity_days", "Срок действия результата выходит за допустимый диапазон дат")
	}
	return &end, nil
}

func (a *lockedAssignment) finalize(ctx context.Context, tx pgx.Tx) error {
	s := &a.series
	finished := a.now // Явный отказ от оставшихся попыток.
	if s.final {
		finished = s.finishedAt
	} else if s.startWindowClosed(a.now) {
		finished = s.startBefore
	}
	validUntil, err := a.resultValidUntil(a.creditedFinishedAt)
	if err != nil {
		return err
	}
	s.final = true
	return tx.QueryRow(ctx, `UPDATE test_assignments a SET status='completed', credited_attempt_id=p.id,
		expires_at=NULL, next_timeout_at=NULL, next_attempt_at=NULL, finished_at=$4, finish_reason=p.finish_reason,
		score=p.score, max_score=p.max_score, score_percent=p.score_percent, is_passed=p.is_passed,
		grade=p.grade, valid_until=$5, last_activity_at=$6 FROM test_assignment_attempts p
		WHERE a.id=$1 AND a.revision=$2 AND a.status='in_progress' AND p.assignment_id=a.id AND p.id=$3 AND p.status='completed'
		RETURNING a.revision, a.status`, a.id, a.revision, a.creditedAttemptID, finished, validUntil, a.lastActivityAt).Scan(&a.revision, &a.status)
}
