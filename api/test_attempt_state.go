package main

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s pgAttemptStore) state(ctx context.Context, owner, id string) (*assignmentReceipt, error) {
	cmd := assignmentCommand{assignmentID: id, attemptCommand: attemptCommand{action: readAttempt}}
	return s.transact(ctx, owner, cmd, nil)
}

// advance уже обработал все пропущенные границы разделов. Открываем
// только вопрос, который действительно увидит вернувшийся сотрудник.
func (a *lockedAssignment) resume() bool {
	if a.status == "assigned" && a.dueAt != nil && !a.now.Before(*a.dueAt) {
		a.status = "expired"
		return true
	}
	active := a.active
	if active == nil || active.result != nil {
		return false
	}
	if _, issued := active.currentSection().questions[active.position]; issued {
		return false
	}
	active.issueQuestion(a.now)
	a.lastActivityAt = &a.now
	return true
}

func (a *lockedAssignment) settings() testAttempts {
	settings := a.snapshot.Test.Data.attemptSettings()
	if a.before != nil && a.before.data.Legacy {
		settings.Limit = 1
	}
	return settings
}

func (a *lockedAssignment) fillReceipt(out *assignmentReceipt) {
	out.revision, out.status, out.serverTime = a.revision, a.status, a.now
	active := a.active
	if active == nil || active.result != nil {
		return
	}
	out.attemptID = a.attemptID
	limit := a.settings().Limit
	out.assignment = &playerAssignment{AttemptNumber: a.attemptsStarted, AttemptLimit: limit,
		AttemptsRemaining: limit - a.attemptsStarted}
	part := active.currentSection()
	out.testDeadline, out.sectionDeadline = active.testDeadline, part.deadline
	// Подтверждение само по себе не открывает новый вопрос после смены раздела.
	if q, issued := part.questions[active.position]; issued {
		state := stateForPlayer(active.variant, active.answers, active.section, active.position)
		state.setQuestionTimers(part.questions)
		out.state, out.questionDeadline = &state, q.deadline
	}
}

// Учитываем также вопросы, с которых сотрудник уже ушёл. Срок soft
// ограничивает запуск, но не прерывает начатое вовремя прохождение.
func (a *lockedAssignment) updateDeadlines() error {
	active := a.active
	next, _, _ := active.sectionBoundary()
	part := active.currentSection()
	if active.testDeadline != nil && active.testDeadline.Year() > 9999 ||
		part.deadline != nil && part.deadline.Year() > 9999 {
		return errAttemptData
	}
	for _, q := range part.questions {
		if q.deadline != nil && q.deadline.Year() > 9999 {
			return errAttemptData
		}
		if !q.expired && q.deadline != nil && (next == nil || q.deadline.Before(*next)) {
			next = q.deadline
		}
	}
	a.nextTimeoutAt = next
	return nil
}

// Если при восстановлении истекла вся первая попытка, новый state уже
// не должен застать её активной. Итог и время границы вычислил advance.
func (a *lockedAssignment) saveTimeout(ctx context.Context, tx pgx.Tx, batch *pgx.Batch, r *attemptRecord) error {
	if a.attemptsStarted != 1 || r.finishedAt == nil || r.finishReason == attemptSubmitted {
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
	result := a.active.result
	series.recordResult(*result, *r.finishedAt)
	batch.Queue(`UPDATE test_assignment_attempts SET status='completed', finished_at=$3, finish_reason=$4,
		current_section_id=$5, current_position=$6, section_started_at=$7, section_deadline=$8, data=$9,
		score=$10::bigint/10000::numeric, max_score=$11::bigint/10000::numeric, score_percent=$12::bigint/100::numeric,
		is_passed=$13, is_diagnostic=$14, grade=nullif($15,'')
		WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision,
		r.finishedAt, r.finishReason, r.currentSectionID, r.currentPosition, r.sectionStartedAt, r.sectionDeadline, r.data,
		result.score, result.maxScore, result.percent, result.passed, result.passed == nil, result.grade).Exec(checkAttemptWrite)
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	if !series.final && !series.startWindowClosed(a.now) {
		return tx.QueryRow(ctx, `UPDATE test_assignments SET credited_attempt_id=$3, expires_at=NULL,
			next_attempt_at=$4, next_timeout_at=$5 WHERE id=$1 AND revision=$2 RETURNING revision`,
			a.id, a.revision, a.attemptID, attemptTimestamp(series.nextAt), attemptTimestamp(series.startBefore)).Scan(&a.revision)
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
		grade=p.grade, valid_until=$5 FROM test_assignment_attempts p
		WHERE a.id=$1 AND a.revision=$2 AND p.assignment_id=a.id AND p.id=$3
		RETURNING a.revision, a.status`, a.id, a.revision, a.attemptID, finished, validUntil).Scan(&a.revision, &a.status)
}
