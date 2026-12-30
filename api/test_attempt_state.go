package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (s pgAttemptStore) state(ctx context.Context, owner, id string) (*assignmentReceipt, error) {
	cmd := assignmentCommand{assignmentID: id, attemptCommand: attemptCommand{action: readAttempt}}
	return s.transact(ctx, owner, cmd)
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
	if _, issued := active.currentQuestion(); issued {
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
	series := attemptSeries{settings: a.settings(), started: a.attemptsStarted}
	out.assignment = series.forPlayer(true, a.now)
	part := active.currentSection()
	out.testDeadline, out.sectionDeadline = active.testDeadline, part.deadline
	// Подтверждение само по себе не открывает новый вопрос после смены раздела.
	if q, issued := active.currentQuestion(); issued {
		state := stateForPlayer(active.variant, active.answers, active.section, active.position)
		state.setQuestionTimers(part.questions)
		out.state, out.questionDeadline = &state, q.deadline
	}
}

// Учитываем также вопросы, с которых сотрудник уже ушёл. Срок soft
// ограничивает запуск, но не прерывает начатое вовремя прохождение.
func (a *lockedAssignment) updateDeadlines() error {
	active := a.active
	if active.result != nil {
		a.nextTimeoutAt = nil
		return nil
	}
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
		if !q.expired && q.expiresBefore(next) {
			next = q.deadline
		}
	}
	a.nextTimeoutAt = next
	return nil
}

// Как в предпросмотре, у версии 1 разбор находится прямо в result.
// У версии 2 result описывает последний запуск, а разбор относится
// исключительно к засчитанному варианту окончательного результата.
func (a *lockedAssignment) fillResults(ctx context.Context, tx pgx.Tx, out *assignmentReceipt) error {
	s := &a.series
	if s.latest == nil || a.active != nil && a.active.result == nil {
		return nil
	}
	out.assignment = s.forPlayer(false, a.now)
	data := &a.snapshot.Test.Data
	latest := resultSummaryForPlayer(data, s.latest.testScore)
	out.result = &latest
	if !data.Results.ShowResult {
		return nil
	}
	credit := resultSummaryForPlayer(data, s.credited.testScore)
	if s.final && !a.legacySummaryOnly {
		attempt := a.active
		if attempt == nil || a.attemptID != a.creditedAttemptID {
			r, err := a.readAttempt(ctx, tx, true)
			if err != nil {
				return err
			}
			attempt, err = r.restore(a.snapshot, a.timeLimitSeconds, a.effectiveDueAt)
			if err != nil {
				return err
			}
		}
		credit = resultForPlayer(attempt.variant, attempt.answers, *attempt.result)
	}
	if data.SchemaVersion == 1 {
		out.result = &credit
	} else {
		out.creditedResult = s.creditForPlayer(&credit, data.Results.ShowResult)
	}
	return nil
}
