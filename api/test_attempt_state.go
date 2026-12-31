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
	if _, issued := active.currentQuestion(); issued {
		out.state, out.questionDeadline = active.issueState(a.now)
	}
}

func (a *lockedAssignment) updateDeadlines() error {
	var err error
	a.nextTimeoutAt, err = a.active.nextTimeout()
	return err
}

// Как в предпросмотре, у версии 1 разбор находится прямо в result.
// У версии 2 result описывает последний запуск, а разбор относится
// исключительно к засчитанному варианту окончательного результата.
func (a *lockedAssignment) fillResults(ctx context.Context, tx pgx.Tx, out *assignmentReceipt, includeReview bool) error {
	s := &a.series
	if s.latest == nil || a.active != nil && a.active.result == nil {
		return nil
	}
	out.assignment = s.forPlayer(false, a.now)
	// Подтверждение команды остаётся исходным, доступ к результату
	// определяет текущее состояние заблокированного назначения.
	if a.invalidated {
		out.result = &playerResult{CompletionMessage: invalidatedResultMessage}
		return nil
	}
	data := &a.snapshot.Test.Data
	latest := resultSummaryForPlayer(data, s.latest.testScore)
	out.result = &latest
	if !data.Results.ShowResult {
		return nil
	}
	credit := resultSummaryForPlayer(data, s.credited.testScore)
	if includeReview && s.final && !a.legacySummaryOnly {
		attempt := a.active
		if attempt == nil || a.attemptID != a.creditedAttemptID {
			r, err := a.readAttempt(ctx, tx, true)
			if err != nil {
				return err
			}
			attempt, err = r.restore(a.snapshot, a.timeLimitSeconds)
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
