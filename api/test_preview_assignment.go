package main

import "time"

type previewPhase int

const (
	previewActive previewPhase = iota
	previewWaiting
	previewReady
	previewFinal
)

// Назначение переживает смену вариантов. selection хранит исходный
// снимок и, при необходимости, состав первой выборки без порядка выдачи.
type previewAssignment struct {
	selection          variantSelection
	settings           testAttempts
	started            int
	finishedAt, nextAt time.Time
	final              bool

	latest, credited              *testAttemptResult
	latestSummary, creditedResult *playerResult
}

// Доступность после ожидания вычисляем по часам сервера. Для запуска
// на самой границе не нужен дополнительный запрос состояния.
func (p *previewSession) phase(now time.Time) previewPhase {
	switch {
	case p.variant != nil:
		return previewActive
	case p.assignment.final:
		return previewFinal
	case now.Before(p.assignment.nextAt):
		return previewWaiting
	default:
		return previewReady
	}
}

// Решение о продолжении принимает complete по результату предыдущей
// попытки. До успешной сборки не меняем ни номер, ни результат.
func (p *previewSession) nextVariant(now time.Time, shuffle variantShuffle) (*testVariant, *testError) {
	switch p.phase(now) {
	case previewReady:
		return p.assignment.selection.buildVariant(shuffle)
	case previewWaiting:
		return nil, invalidTestField("action", "Интервал между попытками ещё не истёк")
	case previewActive:
		return nil, invalidTestField("action", "Сначала завершите текущую попытку")
	default:
		return nil, invalidTestField("action", "Назначение уже завершено")
	}
}

// Вызывается только после успешной подготовки варианта. В том числе
// при повторении UUID размещения весь прогресс вопроса начинается с нуля.
func (p *previewSession) beginAttempt(v *testVariant, now time.Time) {
	p.assignment.started++
	p.assignment.nextAt = time.Time{}
	p.previewAttempt = previewAttempt{
		variant: v, answers: make(testAnswers),
		testDeadline: previewDeadline(now, v.snapshot.Test.TimeLimitSeconds),
	}
	p.beginSection(0, now)
}

// Общая точка завершения для finish и таймеров. Под блокировкой сессии
// активная попытка целиком заменяется результатами до следующего запроса.
func (p *previewSession) complete(at time.Time) {
	a := &p.assignment
	result := calculateTestResult(p.variant, p.answers)
	a.finishedAt = at
	a.latest = &testAttemptResult{number: a.started, testResult: result}
	a.credited = a.settings.creditedResult(a.credited, a.latest)

	// Подробности сохраняем только для засчитанной попытки и только
	// в пределах настроек показа. Полные варианты и карты ответов не нужны.
	var summary playerResult
	if a.credited == a.latest {
		full := resultForPlayer(p.variant, p.answers, result)
		a.creditedResult = &full
		summary = full
		summary.Sections = nil
	} else {
		summary = resultSummaryForPlayer(&p.variant.snapshot.Test.Data, result.testScore)
	}
	a.latestSummary = &summary
	p.previewAttempt = previewAttempt{}

	passed := result.passed != nil && *result.passed
	if a.started >= a.settings.Limit || passed && !a.settings.AllowAfterPass {
		p.finalize(at)
		return
	}
	if a.settings.IntervalSeconds > 0 {
		a.nextAt = a.finishedAt.Add(time.Duration(a.settings.IntervalSeconds) * time.Second)
	}
}

func (p *previewSession) finalize(at time.Time) {
	a := &p.assignment
	a.final = true
	a.selection = variantSelection{}
	a.nextAt = time.Time{}
	if end := at.Add(previewResultLifetime); end.Before(p.expiresAt) {
		p.expiresAt = end
	}
}
