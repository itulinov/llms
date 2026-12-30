package main

import (
	"bytes"
	"time"
)

type previewAttempt struct {
	variant                       *testVariant
	answers                       testAnswers
	extraTextBytes                int
	section, position             int
	testDeadline, sectionDeadline *time.Time
	questionTimers                map[int]previewQuestionTimer
}

func (item *variantItem) maxAttempts() int {
	if attempts := item.source.snapshotAnswerAttempts; attempts != nil {
		return attempts.EffectiveMaxAnswerAttempts
	}
	return item.source.Question.defaultMaxAnswerAttempts()
}

func (p *previewAttempt) attempt(item *variantItem, in previewRequest) *testError {
	if p.questionTimers[p.position].expired {
		return invalidTestField("answer", "Время ответа истекло")
	}
	limit := item.maxAttempts()
	if limit == 1 {
		return invalidTestField("action", "Для этого вопроса ответ сохраняется при переходе")
	}
	previous := p.answers[item.source.ID]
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
	return p.saveAnswer(item, grade)
}

// После истечения времени или при нескольких попытках null означает
// переход с текущим результатом. В остальных случаях это пропуск.
func (p *previewAttempt) answerBeforeMove(section *variantSection, item *variantItem, in previewRequest) *testError {
	expired := p.questionTimers[p.position].expired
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
		return p.checkMove(section, in, !expired && p.answers[item.source.ID].answer == nil)
	}
	grade, problem := gradeTestAnswer(item, in.itemID, in.answer)
	if problem != nil {
		return problem
	}
	if problem := p.checkMove(section, in, grade.answer == nil); problem != nil {
		return problem
	}
	return p.saveAnswer(item, grade)
}

// Для каждого вопроса оставляем место под самый длинный эталон, даже
// если предыдущие ответы уже исчерпали общий запас. Сумма таких резервов
// не больше размера снимка. Место занимаем только при приёме ответа.
func previewExtraTextBytes(item *variantItem, answer *testAnswer) int {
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
func (p *previewAttempt) saveAnswer(item *variantItem, grade *gradedAnswer) *testError {
	previous := p.answers[item.source.ID].answer
	extra := p.extraTextBytes - previewExtraTextBytes(item, previous) + previewExtraTextBytes(item, grade.answer)
	if extra > maxPreviewExtraTextBytes {
		return invalidTestField("answer.text", "Превышен лимит дополнительного текста на прохождение (4 МиБ). Сократите ответ")
	}
	p.extraTextBytes = extra
	p.answers[item.source.ID] = *grade
	return nil
}
