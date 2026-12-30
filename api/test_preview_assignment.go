package main

import "time"

// Назначение переживает смену вариантов. selection хранит исходный
// снимок и, при необходимости, состав первой выборки без порядка выдачи.
type previewAssignment struct {
	attemptSeries
	selection                     variantSelection
	extended, showResult          bool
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
	due, problem := completionPeriodEnd(start, *test.CompletionPeriodDays)
	if problem != nil {
		return problem
	}
	before, problem := attemptStartBefore(due, test.Data.DeadlinePolicy, test.TimeLimitSeconds)
	if problem != nil {
		return problem
	}
	if !start.Before(before) {
		return invalidTestField("time_limit_seconds", "Длительность теста превышает срок назначения")
	}
	a.dueAt = &due
	if before.Before(a.startBefore) {
		a.startBefore = before
	}
	return nil
}

// Доступность после ожидания вычисляем по моделируемому времени. Для запуска
// на самой границе не нужен дополнительный запрос состояния.
func (p *previewSession) phase(now time.Time) assignmentPhase {
	return p.assignment.phase(p.active != nil, now)
}

func (p *previewSession) assignmentForPlayer(now time.Time) *playerAssignment {
	a := &p.assignment
	if !a.extended {
		return nil
	}
	phase := p.phase(now)
	out := &playerAssignment{
		AttemptNumber: a.started, AttemptLimit: a.settings.Limit,
		CanStartNext: phase == assignmentReady, IsFinal: a.final,
	}
	if !a.final {
		out.AttemptsRemaining = a.settings.Limit - a.started
	}
	if phase == assignmentWaiting {
		// После снятия блокировки следующий запрос может очистить nextAt.
		next := a.nextAt
		out.NextAttemptAt = &next
	}
	if phase == assignmentReady && a.dueAt != nil {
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
	case assignmentReady:
		return p.assignment.selection.buildVariant(shuffle)
	case assignmentWaiting:
		return nil, invalidTestField("action", "Интервал между попытками ещё не истёк")
	case assignmentActive:
		return nil, invalidTestField("action", "Сначала завершите текущую попытку")
	default:
		return nil, invalidTestField("action", "Назначение уже завершено")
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
