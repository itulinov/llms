package main

import (
	"bytes"
	"encoding/json"
	"time"
)

const maxAttemptExtraTextBytes = 4 << 20

type attemptAction string

const (
	submitAnswer  attemptAction = "attempt"
	moveQuestion  attemptAction = "move"
	finishAttempt attemptAction = "finish"
)

// При переходе внутри раздела позиции нумеруются с единицы.
// Владельца, редакцию и идентификатор прохождения проверяет вызывающая сторона.
type attemptCommand struct {
	action      attemptAction
	itemID      string
	answer      json.RawMessage
	position    int
	nextSection bool
}

// Состояние одного прохождения не зависит от способа хранения и настроек
// показа. После завершения доступны и результат, и исходные данные для записи.
type testAttempt struct {
	variant           *testVariant
	answers           testAnswers
	extraTextBytes    int
	section, position int
	sections          []attemptSection
	testDeadline      *time.Time
	deadlineReason    attemptFinishReason
	result            *testResult
}

type attemptFinishReason string

const (
	attemptSubmitted attemptFinishReason = "submitted"
	attemptTimeout   attemptFinishReason = "timeout"
	attemptDeadline  attemptFinishReason = "deadline"
)

// Индексы совпадают с вариантом. У ещё не начатых разделов и не выданных
// вопросов нет времени начала. Завершённые разделы сохраняют все сроки.
type attemptSection struct {
	startedAt, finishedAt time.Time
	deadline              *time.Time
	reason                attemptFinishReason
	questions             map[int]attemptQuestion
}

type attemptQuestion struct {
	startedAt, answeredAt time.Time
	deadline              *time.Time
	expired               bool
}

func newTestAttempt(v *testVariant, now time.Time, limit *int, dueAt *time.Time) *testAttempt {
	a := &testAttempt{
		variant: v, answers: make(testAnswers), sections: make([]attemptSection, len(v.sections)),
		testDeadline: attemptTimeLimit(now, limit), deadlineReason: attemptTimeout,
	}
	if dueAt != nil && v.snapshot.Test.Data.DeadlinePolicy == "hard" &&
		(a.testDeadline == nil || !dueAt.After(*a.testDeadline)) {
		a.testDeadline, a.deadlineReason = dueAt, attemptDeadline
	}
	a.beginSection(0, now)
	return a
}

func (a *testAttempt) currentSection() *attemptSection {
	return &a.sections[a.section]
}

func (a *testAttempt) currentQuestion() (attemptQuestion, bool) {
	q, issued := a.currentSection().questions[a.position]
	return q, issued
}

func (a *testAttempt) beginSection(index int, start time.Time) {
	a.section, a.position = index, 0
	a.sections[index] = attemptSection{
		startedAt: start, deadline: attemptTimeLimit(start, a.variant.sections[index].source.TimeLimitSeconds),
		questions: make(map[int]attemptQuestion),
	}
}

// В момент общего тайм-аута оставшиеся разделы не открываются. Расчёт
// учитывает все выданные размещения, включая ещё не открытые вопросы.
func (a *testAttempt) endSection(at time.Time, reason attemptFinishReason, endTest bool) {
	part := a.currentSection()
	part.finishedAt, part.reason = at, reason
	if !endTest && a.section+1 < len(a.sections) {
		a.beginSection(a.section+1, at)
		return
	}
	result := calculateTestResult(a.variant, a.answers)
	a.result = &result
}

// Перед командой вызывающая сторона обрабатывает сроки через advance
// и сверяет редакцию. Ошибка ввода не меняет ни ответ, ни позицию.
func (a *testAttempt) submit(in attemptCommand, now time.Time) *testError {
	if a.result != nil {
		return invalidTestField("action", "Попытка уже завершена")
	}
	if _, issued := a.currentQuestion(); !issued {
		return invalidTestField("item_id", "Сначала получите текущий вопрос")
	}
	section := &a.variant.sections[a.section]
	item := &section.items[a.position]
	switch in.action {
	case submitAnswer:
		return a.attempt(item, in, now)
	case moveQuestion, finishAttempt:
		if problem := a.answerBeforeMove(section, item, in, now); problem != nil {
			return problem
		}
	default:
		return invalidTestField("action", "Неизвестное действие попытки")
	}
	if in.action == finishAttempt || in.nextSection {
		a.endSection(now, attemptSubmitted, in.action == finishAttempt)
	} else {
		a.position = in.position - 1
	}
	return nil
}

func (a *testAttempt) attempt(item *variantItem, in attemptCommand, now time.Time) *testError {
	if a.currentSection().questions[a.position].expired {
		return invalidTestField("answer", "Время ответа истекло")
	}
	limit := item.maxAttempts()
	if limit == 1 {
		return invalidTestField("action", "Для этого вопроса ответ сохраняется при переходе")
	}
	previous := a.answers[item.source.ID]
	if previous.answerLocked {
		return invalidTestField("answer", "Ответ на этот вопрос уже заблокирован")
	}
	grade, problem := gradeTestAnswer(item, in.itemID, in.answer)
	if problem != nil {
		return problem
	}
	if grade.answer == nil {
		return invalidTestField("answer", "Для попытки нужен ответ")
	}
	grade.attemptsUsed = previous.attemptsUsed + 1
	grade.answerLocked = *grade.correct || grade.attemptsUsed >= limit
	return a.saveAnswer(item, grade, now)
}

// После истечения времени или при нескольких попытках null означает
// переход с текущим результатом. В остальных случаях это пропуск.
func (a *testAttempt) answerBeforeMove(section *variantSection, item *variantItem, in attemptCommand, now time.Time) *testError {
	expired := a.currentSection().questions[a.position].expired
	if expired || item.maxAttempts() > 1 {
		if problem := item.checkItemID(in.itemID); problem != nil {
			return problem
		}
		if !bytes.Equal(bytes.TrimSpace(in.answer), []byte("null")) {
			if expired {
				return invalidTestField("answer", "Время ответа истекло. При переходе передайте null")
			}
			return invalidTestField("answer", "Отправьте ответ через attempt, при переходе передайте null")
		}
		return a.checkMove(section, in, !expired && a.answers[item.source.ID].answer == nil)
	}
	grade, problem := gradeTestAnswer(item, in.itemID, in.answer)
	if problem != nil {
		return problem
	}
	if problem := a.checkMove(section, in, grade.answer == nil); problem != nil {
		return problem
	}
	return a.saveAnswer(item, grade, now)
}

// Для каждого вопроса оставляем место под самый длинный эталон, даже
// если предыдущие ответы уже исчерпали общий запас. Сумма таких резервов
// не больше размера снимка. Место занимаем только при приёме ответа.
func attemptExtraTextBytes(item *variantItem, answer *testAnswer) int {
	if answer == nil || item.source.Question.Type != questionGapFill {
		return 0
	}
	reserved := 0
	for _, option := range item.source.Question.Data.Answers {
		reserved = max(reserved, len(option.(*textCondition).Text))
	}
	return max(0, len(answer.Text)-reserved)
}

// Заменяем ответ вместе со счётчиком только после всех проверок.
func (a *testAttempt) saveAnswer(item *variantItem, grade *gradedAnswer, now time.Time) *testError {
	previous := a.answers[item.source.ID].answer
	extra := a.extraTextBytes - attemptExtraTextBytes(item, previous) + attemptExtraTextBytes(item, grade.answer)
	if extra > maxAttemptExtraTextBytes {
		return invalidTestField("answer.text", "Превышен лимит дополнительного текста на прохождение (4 МиБ). Сократите ответ")
	}
	a.extraTextBytes = extra
	a.answers[item.source.ID] = *grade
	questions := a.currentSection().questions
	q := questions[a.position]
	q.answeredAt = now
	if grade.answer == nil {
		q.answeredAt = time.Time{}
	}
	questions[a.position] = q
	return nil
}

func (a *testAttempt) checkMove(section *variantSection, in attemptCommand, skip bool) *testError {
	nav := section.navigation
	target := in.position - 1
	if in.action == finishAttempt || in.nextSection {
		last := a.section+1 == len(a.variant.sections)
		if last != (in.action == finishAttempt) {
			return invalidTestField("action", "Завершайте разделы по порядку, затем завершите тест")
		}
		target = len(section.items)
	} else {
		if target < 0 || target >= len(section.items) || target == a.position {
			return invalidTestField("position", "Выберите другую позицию в текущем разделе")
		}
		if !nav.AllowBack && target < a.position {
			return invalidTestField("position", "Возврат к предыдущим вопросам запрещён")
		}
		if nav.Mode == "sequential" && target != a.position+1 && target != a.position-1 {
			return invalidTestField("position", "Доступен только последовательный переход")
		}
	}
	if !nav.AllowSkip {
		if skip {
			return invalidTestField("answer", "Ответьте на текущий вопрос")
		}
		for i, item := range section.items[:target] {
			if i != a.position && !a.currentSection().questions[i].expired && a.answers[item.source.ID].answer == nil {
				return invalidTestField("position", "Сначала ответьте на предыдущие вопросы")
			}
		}
	}
	return nil
}

// Между запусками достаточно результатов последней и засчитанной попыток.
// Нулевые nextAt и startBefore означают отсутствие ожидания и срока запуска.
type attemptSeries struct {
	settings           testAttempts
	started            int
	dueAt              *time.Time
	startBefore        time.Time
	finishedAt, nextAt time.Time
	final              bool
	latest, credited   *testAttemptResult
}

type assignmentPhase int

const (
	assignmentActive assignmentPhase = iota
	assignmentWaiting
	assignmentReady
	assignmentFinal
)

func (s *attemptSeries) phase(active bool, now time.Time) assignmentPhase {
	switch {
	case active:
		return assignmentActive
	case s.final || s.startWindowClosed(now):
		return assignmentFinal
	case now.Before(s.nextAt):
		return assignmentWaiting
	default:
		return assignmentReady
	}
}

func (s *attemptSeries) startWindowClosed(at time.Time) bool {
	return !s.startBefore.IsZero() && !at.Before(s.startBefore)
}

// Интервал отсчитывается от фактического завершения, даже если тайм-аут
// обработан позднее. У диагностического результата нет запрета на улучшение.
func (s *attemptSeries) recordResult(result testResult, at time.Time) {
	s.finishedAt = at
	s.latest = &testAttemptResult{number: s.started, testResult: result}
	s.credited = s.settings.creditedResult(s.credited, s.latest)
	s.updateAvailability()
}

// При восстановлении между попытками зачёт уже записан. Доступность
// определяет именно последний запуск, в том числе при выборе best.
func (s *attemptSeries) updateAvailability() {
	s.nextAt = time.Time{}
	next := s.finishedAt.Add(time.Duration(s.settings.IntervalSeconds) * time.Second).UTC()
	passed := s.latest.passed != nil && *s.latest.passed
	s.final = s.started >= s.settings.Limit || passed && !s.settings.AllowAfterPass ||
		next.Year() > 9999 || s.startWindowClosed(next)
	if !s.final && s.settings.IntervalSeconds > 0 {
		s.nextAt = next
	}
}
