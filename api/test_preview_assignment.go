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
	selection            variantSelection
	settings             testAttempts
	extended, showResult bool
	started              int
	dueAt                *time.Time
	startBefore          time.Time
	finishedAt, nextAt   time.Time
	final                bool

	latest, credited              *testAttemptResult
	latestSummary, creditedResult *playerResult
}

// Между двумя переходами часы идут с одинаковой скоростью. Храним
// точку последнего перехода, поскольку сумма интервалов за несколько
// попыток может не поместиться в time.Duration. Разность внутри одного
// такого отрезка ограничена реальным сроком хранения предпросмотра.
type previewClock struct {
	real, model time.Time
}

func (c previewClock) modelTime(real time.Time) time.Time {
	return c.model.Add(real.Sub(c.real))
}

func (c previewClock) realTime(model time.Time) time.Time {
	return c.real.Add(model.Sub(c.model))
}

// Даже после нескольких переходов advance_wait время server_time и все выдаваемые сроки
// должны помещаться в RFC 3339. Таймеры проверенного снимка заданы
// в секундах и не превышают MaxInt32.
func previewTimeBoundary(s *testSnapshot) time.Time {
	var longest int
	include := func(seconds *int) {
		if seconds != nil {
			longest = max(longest, *seconds)
		}
	}
	include(s.Test.TimeLimitSeconds)
	for i := range s.Sections {
		section := &s.Sections[i]
		include(section.TimeLimitSeconds)
		for j := range section.Items {
			if settings := section.Items[j].Question.Data.Settings.attemptSettings; settings != nil {
				include(settings.TimeLimitSeconds)
			}
		}
	}
	return time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).Add(-previewLifetime - time.Duration(longest)*time.Second)
}

func (a *previewAssignment) setPeriod(start time.Time) *testError {
	test := &a.selection.snapshot.Test
	if start.Year() < 1 || !start.Before(a.startBefore) {
		return invalidTestField("action", "Время предпросмотра выходит за допустимый диапазон дат")
	}
	if test.Data.SchemaVersion == 1 || test.CompletionPeriodDays == nil {
		return nil
	}
	// Считаем полные сутки в UTC без умножения числа дней на 24*time.Hour.
	due := start.UTC().AddDate(0, 0, *test.CompletionPeriodDays)
	if !due.After(start) || due.Year() > 9999 {
		return invalidTestField("completion_period_days", "Срок назначения выходит за допустимый диапазон дат")
	}
	a.dueAt = &due
	before := due
	if test.Data.DeadlinePolicy == "require_full_time" {
		// При точном равенстве остатка и длительности запуск ещё разрешён.
		before = due.Add(-time.Duration(*test.TimeLimitSeconds)*time.Second + time.Nanosecond)
		if !start.Before(before) {
			return invalidTestField("time_limit_seconds", "Длительность теста превышает срок назначения")
		}
	}
	if before.Before(a.startBefore) {
		a.startBefore = before
	}
	return nil
}

// Доступность после ожидания вычисляем по моделируемому времени. Для запуска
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

func (p *previewSession) assignmentForPlayer(now time.Time) *playerAssignment {
	a := &p.assignment
	if !a.extended {
		return nil
	}
	phase := p.phase(now)
	out := &playerAssignment{
		AttemptNumber: a.started, AttemptLimit: a.settings.Limit,
		CanStartNext: phase == previewReady, IsFinal: a.final,
	}
	if !a.final {
		out.AttemptsRemaining = a.settings.Limit - a.started
	}
	if phase == previewWaiting {
		// После снятия блокировки следующий запрос может очистить nextAt.
		next := a.nextAt
		out.NextAttemptAt = &next
	}
	if phase == previewReady && a.dueAt != nil {
		// На этой границе клиент запрашивает итог, даже если кнопка
		// следующей попытки так и не была нажата.
		before := a.startBefore
		out.StartBefore = &before
	}
	return out
}

// При скрытом результате даже номер лучшей попытки позволяет сравнить ответы.
func (a *previewAssignment) creditForPlayer() *playerCreditedResult {
	if !a.showResult {
		return nil
	}
	out := &playerCreditedResult{AttemptNumber: a.credited.number, playerTotals: a.creditedResult.playerTotals}
	if a.final {
		out.Sections = a.creditedResult.Sections
	}
	return out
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
	if due := p.assignment.dueAt; due != nil && v.snapshot.Test.Data.DeadlinePolicy == "hard" &&
		(p.testDeadline == nil || due.Before(*p.testDeadline)) {
		p.testDeadline = due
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
		summary = playerResult{CompletionMessage: full.CompletionMessage, playerTotals: full.playerTotals}
	} else {
		summary = resultSummaryForPlayer(&p.variant.snapshot.Test.Data, result.testScore)
	}
	a.latestSummary = &summary
	p.previewAttempt = previewAttempt{}

	passed := result.passed != nil && *result.passed
	next := a.finishedAt.Add(time.Duration(a.settings.IntervalSeconds) * time.Second)
	if a.started >= a.settings.Limit || passed && !a.settings.AllowAfterPass || !next.Before(a.startBefore) {
		p.finalize(at)
		return
	}
	if a.settings.IntervalSeconds > 0 {
		a.nextAt = next.UTC()
	}
}

func (p *previewSession) finalize(at time.Time) {
	a := &p.assignment
	a.final = true
	a.selection = variantSelection{}
	a.nextAt = time.Time{}
	if end := p.clock.realTime(at).Add(previewResultLifetime); end.Before(p.expiresAt) {
		p.expiresAt = end
	}
}
