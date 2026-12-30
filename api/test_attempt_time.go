package main

import "time"

func attemptTimeLimit(start time.Time, seconds *int) *time.Time {
	if seconds == nil {
		return nil
	}
	end := start.Add(time.Duration(*seconds) * time.Second)
	return &end
}

// При продлении отсчёт по-прежнему идёт от запуска этой попытки.
// Таймеры открытых разделов и вопросов сохраняют свои границы.
func (a *testAttempt) setDeadline(limit *int, dueAt *time.Time) {
	a.effectiveDueAt = dueAt
	a.testDeadline, a.deadlineReason = attemptTimeLimit(a.sections[0].startedAt, limit), attemptTimeout
	if dueAt != nil && a.variant.snapshot.Test.Data.DeadlinePolicy == "hard" &&
		(a.testDeadline == nil || !dueAt.After(*a.testDeadline)) {
		a.testDeadline, a.deadlineReason = dueAt, attemptDeadline
	}
}

func (item *variantItem) questionDeadline(start time.Time) *time.Time {
	if settings := item.source.Question.Data.Settings.attemptSettings; settings != nil {
		return attemptTimeLimit(start, settings.TimeLimitSeconds)
	}
	return nil
}

// Вопрос открывается при первой выдаче, в том числе без таймера. Фоновый
// переход в следующий раздел сам по себе не открывает первый вопрос.
func (a *testAttempt) issueQuestion(now time.Time) *time.Time {
	if q, issued := a.currentQuestion(); issued {
		return q.deadline
	}
	item := &a.variant.sections[a.section].items[a.position]
	q := attemptQuestion{startedAt: now, deadline: item.questionDeadline(now)}
	a.currentSection().questions[a.position] = q
	return q.deadline
}

// Равенство отдаёт приоритет таймеру раздела или всей попытки.
func (q attemptQuestion) expiresBefore(end *time.Time) bool {
	return q.deadline != nil && (end == nil || q.deadline.Before(*end))
}

// Считаем каждое истечение один раз, даже если за время отсутствия
// пользователя одновременно закрылись несколько открытых вопросов.
func (a *testAttempt) expireQuestions(now time.Time, end *time.Time) int64 {
	var changes int64
	questions := a.currentSection().questions
	for position, q := range questions {
		if q.expired || !q.expiresBefore(end) || now.Before(*q.deadline) {
			continue
		}
		q.expired = true
		questions[position] = q
		id := a.variant.sections[a.section].items[position].source.ID
		grade := a.answers[id]
		grade.answerLocked = true
		a.answers[id] = grade
		changes++
	}
	return changes
}

// При совпадении границ приоритет у теста, затем у раздела.
func (a *testAttempt) sectionBoundary() (end *time.Time, reason attemptFinishReason, endTest bool) {
	end = a.currentSection().deadline
	if a.testDeadline != nil && (end == nil || !a.testDeadline.After(*end)) {
		return a.testDeadline, a.deadlineReason, true
	}
	return end, attemptTimeout, false
}

// Открытые вопросы продолжают отсчёт и после смены позиции. Для soft
// срок назначения ограничивает только запуск и не входит в testDeadline.
func (a *testAttempt) nextTimeout() (*time.Time, error) {
	if a.result != nil {
		return nil, nil
	}
	next, _, _ := a.sectionBoundary()
	part := a.currentSection()
	if a.testDeadline != nil && a.testDeadline.Year() > 9999 ||
		part.deadline != nil && part.deadline.Year() > 9999 {
		return nil, errAttemptData
	}
	for _, q := range part.questions {
		if q.deadline != nil && q.deadline.Year() > 9999 {
			return nil, errAttemptData
		}
		if !q.expired && q.expiresBefore(next) {
			next = q.deadline
		}
	}
	return next, nil
}

// Сначала истекают вопросы строго до границы раздела или теста.
// Новый раздел начинается в момент фактического окончания предыдущего.
func (a *testAttempt) advance(now time.Time) int64 {
	var changes int64
	for a.result == nil {
		end, reason, endTest := a.sectionBoundary()
		changes += a.expireQuestions(now, end)
		if end == nil || now.Before(*end) {
			break
		}
		a.endSection(*end, reason, endTest)
		changes++
	}
	return changes
}

// Полные сутки в UTC. Число дней может не помещаться в time.Duration.
func completionPeriodEnd(start time.Time, days int) (time.Time, *testError) {
	due := start.UTC().AddDate(0, 0, days)
	if !due.After(start) || due.Year() > 9999 {
		return time.Time{}, invalidTestField("completion_period_days", "Срок назначения выходит за допустимый диапазон дат")
	}
	return due, nil
}

// Исключающая граница запуска. Равенство остатка и лимита ещё допускает
// запуск, поэтому берём следующий представимый момент после равенства.
func attemptStartBefore(due time.Time, policy string, limit *int) (time.Time, *testError) {
	if policy == "hard" {
		return due, nil
	}
	if limit == nil {
		return time.Time{}, invalidTestField("time_limit_seconds", "Укажите длительность теста")
	}
	if policy == "require_full_time" {
		return due.Add(-time.Duration(*limit)*time.Second + time.Nanosecond), nil
	}
	return due, nil
}
