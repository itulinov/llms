package main

import "time"

// Подготовка варианта завершилась успешно. Даже при повторении UUID
// размещения весь прогресс вопроса начинается с нуля.
func (p *previewSession) beginAttempt(v *testVariant, now time.Time) {
	p.assignment.started++
	p.assignment.nextAt = time.Time{}
	p.active = newTestAttempt(v, now, v.snapshot.Test.TimeLimitSeconds, p.assignment.dueAt)
	p.lastActivity = p.clock.realTime(now)
}

func (p *previewSession) submit(in previewRequest, now time.Time) *testError {
	cmd := attemptCommand{
		action: attemptAction(in.action), itemID: in.itemID, answer: in.answer,
		position: in.position, nextSection: in.nextSection,
	}
	if problem := p.active.submit(cmd, now); problem != nil {
		return problem
	}
	if p.active.result != nil {
		p.complete()
	}
	return nil
}

// И при finish, и при тайм-ауте общая логика уже сохранила полный итог.
// Предпросмотру нужны только разрешённые для показа данные и две оценки.
func (p *previewSession) complete() {
	a := &p.assignment
	a.recordResult(*p.active.result, p.active.currentSection().finishedAt)
	var summary playerResult
	if a.credited == a.latest {
		full := resultForPlayer(p.active.variant, p.active.answers, *p.active.result)
		a.creditedResult = &full
		summary = playerResult{CompletionMessage: full.CompletionMessage, playerTotals: full.playerTotals}
	} else {
		summary = resultSummaryForPlayer(&p.active.variant.snapshot.Test.Data, p.active.result.testScore)
	}
	a.latestSummary = &summary
	p.active = nil
	if a.final {
		p.finalize(a.finishedAt)
	}
}
