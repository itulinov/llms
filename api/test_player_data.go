package main

import (
	"fmt"
	"strings"
	"time"
)

// Счётчики прохождений независимы от попыток ответа в playerState.
type playerAssignment struct {
	AttemptNumber     int        `json:"attempt_number"`
	AttemptLimit      int        `json:"attempt_limit"`
	AttemptsRemaining int        `json:"attempts_remaining"`
	CanStartNext      bool       `json:"can_start_next"`
	NextAttemptAt     *time.Time `json:"next_attempt_at,omitempty"`
	StartBefore       *time.Time `json:"start_before,omitempty"`
	IsFinal           bool       `json:"is_final"`
}

func (a *attemptSeries) forPlayer(active bool, now time.Time) *playerAssignment {
	phase := a.phase(active, now)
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
func (a *attemptSeries) creditForPlayer(result *playerResult, showResult bool) *playerCreditedResult {
	if !showResult {
		return nil
	}
	out := &playerCreditedResult{AttemptNumber: a.credited.number, playerTotals: result.playerTotals}
	if a.final {
		out.Sections = result.Sections
	}
	return out
}

// У textAnswer есть только id и text. Подсказку и лимит попыток
// добавляем только при выдаче текущего вопроса, вне разбора.
type playerQuestion struct {
	ItemID      string       `json:"item_id"`
	Type        questionType `json:"type"`
	Content     string       `json:"content"`
	Options     []textAnswer `json:"options,omitempty"`
	Left        []textAnswer `json:"left,omitempty"`
	Right       []textAnswer `json:"right,omitempty"`
	MaxChoices  *int         `json:"max_choices,omitempty"`
	MaxAttempts int          `json:"max_attempts,omitempty"`
	Hint        string       `json:"hint,omitempty"`
}

// Пустой текст не требует отдельной кнопки или блока в проигрывателе.
// В непустом сохраняем исходные пробелы и переносы строк.
func playerText(value *string) string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return ""
	}
	return *value
}

func questionForPlayer(item *variantItem) playerQuestion {
	q := &item.source.Question
	out := playerQuestion{
		ItemID: item.source.ID, Type: q.Type, Content: *q.Content,
		Options: item.options, Left: item.left, Right: item.right,
	}
	if q.Type == questionMultipleResponse {
		out.MaxChoices = q.Data.Settings.MaxChoices
	}
	return out
}

// Позиции для навигации относятся к текущему разделу, номер вопроса —
// ко всему тесту. В JSON нумерация начинается с единицы.
type playerState struct {
	Name                string         `json:"name"`
	Display             testDisplay    `json:"display"`
	Navigation          testNavigation `json:"navigation"`
	SectionNumber       int            `json:"section_number"`
	SectionsCount       int            `json:"sections_count"`
	SectionName         string         `json:"section_name,omitempty"`
	SectionInstructions string         `json:"section_instructions"`
	Position            int            `json:"position"`
	SectionAnswered     []bool         `json:"section_answered"`
	SectionExpired      []bool         `json:"section_expired,omitempty"`
	QuestionNumber      int            `json:"question_number"`
	QuestionsCount      int            `json:"questions_count"`
	AnsweredCount       int            `json:"answered_count"`
	Question            playerQuestion `json:"question"`
	Answer              *testAnswer    `json:"answer"`
	AttemptsUsed        *int           `json:"attempts_used,omitempty"`
	AttemptsRemaining   *int           `json:"attempts_remaining,omitempty"`
	AnswerLocked        *bool          `json:"answer_locked,omitempty"`
	TimeExpired         *bool          `json:"time_expired,omitempty"`
}

// Только фактическая выдача открывает вопрос. Возвращаем игроку
// разрешённые поля состояния и срок текущего вопроса.
func (a *testAttempt) issueState(now time.Time) (*playerState, *time.Time) {
	deadline := a.issueQuestion(now)
	state := stateForPlayer(a.variant, a.answers, a.section, a.position)
	state.setQuestionTimers(a.currentSection().questions)
	return &state, deadline
}

// Истёкший вопрос может иметь принятый ответ. Для навигации нужны
// оба признака, но в прогресс засчитываются только ответы.
func (s *playerState) setQuestionTimers(questions map[int]attemptQuestion) {
	for position, q := range questions {
		if q.deadline == nil {
			continue
		}
		if s.SectionExpired == nil {
			s.SectionExpired = make([]bool, len(s.SectionAnswered))
		}
		s.SectionExpired[position] = q.expired
	}
	if current := questions[s.Position-1]; current.deadline != nil {
		s.TimeExpired = &current.expired
		locked := current.expired || (s.AnswerLocked != nil && *s.AnswerLocked)
		s.AnswerLocked = &locked
	}
}

func stateForPlayer(v *testVariant, answers testAnswers, sectionIndex, itemIndex int) playerState {
	test := &v.snapshot.Test
	section := &v.sections[sectionIndex]
	item := &section.items[itemIndex]
	grade := answers[item.source.ID]
	state := playerState{
		Name:                test.Name,
		Display:             test.Data.Display,
		Navigation:          section.navigation,
		SectionNumber:       sectionIndex + 1,
		SectionsCount:       len(v.sections),
		SectionInstructions: section.source.Data.Instructions,
		Position:            itemIndex + 1,
		SectionAnswered:     make([]bool, len(section.items)),
		QuestionNumber:      itemIndex + 1,
		Question:            questionForPlayer(item),
		Answer:              grade.answer,
	}
	// В снимках 1/1 и 2/2 клиент определяет видимость карты по mode.
	if v.snapshot.SchemaVersion < 3 {
		state.Navigation.ShowQuestionMap = nil
	}
	state.Question.Hint = playerText(item.source.Question.Data.Hint)
	if limit := item.maxAttempts(); limit > 1 {
		remaining := limit - grade.attemptsUsed
		state.Question.MaxAttempts = limit
		state.AttemptsUsed = &grade.attemptsUsed
		state.AttemptsRemaining = &remaining
		state.AnswerLocked = &grade.answerLocked
	}
	if state.Display.ShowSectionName {
		state.SectionName = section.source.Name
	}
	for i, part := range v.sections {
		state.QuestionsCount += len(part.items)
		if i < sectionIndex {
			state.QuestionNumber += len(part.items)
		}
		for j, issued := range part.items {
			if answers[issued.source.ID].answer == nil {
				continue
			}
			state.AnsweredCount++
			if i == sectionIndex {
				state.SectionAnswered[j] = true
			}
		}
	}
	return state
}

// testNumber сохраняет точную десятичную запись. Пустое значение
// скрывает поле, а явный ноль остаётся в JSON. У диагностического теста
// и раздела без порога is_passed отсутствует даже при показе баллов.
type playerScore struct {
	Score        testNumber `json:"score,omitempty"`
	MaxScore     testNumber `json:"max_score,omitempty"`
	ScorePercent testNumber `json:"score_percent,omitempty"`
	IsPassed     *bool      `json:"is_passed,omitempty"`
}

type playerTotals struct {
	playerScore
	Grade string `json:"grade,omitempty"`
}

type playerResult struct {
	CompletionMessage string `json:"completion_message"`
	playerTotals
	Sections []playerSectionResult `json:"sections,omitempty"`
}

type playerCreditedResult struct {
	AttemptNumber int `json:"attempt_number"`
	playerTotals
	Sections []playerSectionResult `json:"sections,omitempty"`
}

type playerSectionResult struct {
	Name string `json:"name,omitempty"`
	playerScore
	Review []playerReview `json:"review,omitempty"`
}

type playerReview struct {
	playerQuestion
	*playerSolution
	Feedback string `json:"feedback,omitempty"`
}

type playerSolution struct {
	Answer            *testAnswer       `json:"answer"`
	IsCorrect         *bool             `json:"is_correct"`
	CorrectAnswers    []testAnswer      `json:"correct_answers,omitempty"`
	CorrectConditions []playerCondition `json:"correct_conditions,omitempty"`
	Explanation       string            `json:"explanation,omitempty"`
}

// В разбор попадают только оператор и его операнды, без UUID эталона
// и внутренних настроек проверки. Указатели сохраняют явный ноль.
type playerCondition struct {
	Operator   string           `json:"operator"`
	Text       string           `json:"text,omitempty"`
	Value      *questionDecimal `json:"value,omitempty"`
	UpperBound *questionDecimal `json:"upper_bound,omitempty"`
	Tolerance  *questionDecimal `json:"tolerance,omitempty"`
}

func pointsForPlayer(points int64) testNumber {
	return testNumber(fmt.Sprintf("%d.%04d", points/10000, points%10000))
}

func scorePercentNumber(percent int64) testNumber {
	return testNumber(fmt.Sprintf("%d.%02d", percent/100, percent%100))
}

func scoreForPlayer(score testScore, settings testResults) playerScore {
	out := playerScore{IsPassed: score.passed}
	if settings.ShowPoints {
		out.Score = pointsForPlayer(score.score)
		out.MaxScore = pointsForPlayer(score.maxScore)
	}
	if settings.ShowPercent {
		out.ScorePercent = scorePercentNumber(score.percent)
	}
	return out
}

func resultSummaryForPlayer(data *snapshotTestData, score testScore) playerResult {
	out := playerResult{CompletionMessage: data.CompletionMessage}
	settings := data.Results
	if !settings.ShowResult {
		if strings.TrimSpace(out.CompletionMessage) == "" {
			out.CompletionMessage = "Тест завершён."
		}
		return out
	}
	out.playerScore = scoreForPlayer(score, settings)
	if settings.ShowGrade {
		out.Grade = score.grade
	}
	return out
}

func resultForPlayer(v *testVariant, answers testAnswers, result testResult) playerResult {
	data := &v.snapshot.Test.Data
	out := resultSummaryForPlayer(data, result.testScore)
	settings := data.Results
	if !settings.ShowResult {
		return out
	}
	out.Sections = make([]playerSectionResult, len(result.sections))
	for i, score := range result.sections {
		section := &v.sections[i]
		part := &out.Sections[i]
		part.playerScore = scoreForPlayer(score, settings)
		if data.Display.ShowSectionName {
			part.Name = section.source.Name
		}
		if settings.ShowCorrectAnswers || settings.ShowFeedback {
			for j := range section.items {
				item := &section.items[j]
				part.Review = append(part.Review, reviewForPlayer(item, answers[item.source.ID], settings))
			}
		}
	}
	return out
}

func reviewForPlayer(item *variantItem, grade gradedAnswer, settings testResults) playerReview {
	q := &item.source.Question
	review := playerReview{playerQuestion: questionForPlayer(item)}
	if settings.ShowCorrectAnswers {
		review.playerSolution = &playerSolution{Answer: grade.answer, IsCorrect: grade.correct}
		if q.Data.SchemaVersion == 2 && (q.Type == questionGapFill || q.Type == questionNumerical) {
			review.CorrectConditions = conditionsForPlayer(q.Data.Answers)
		} else {
			review.CorrectAnswers = correctTestAnswers(q)
		}
		if settings.ShowFeedback {
			review.Explanation = playerText(q.Data.Feedback.Explanation)
		}
	}
	if settings.ShowFeedback {
		switch {
		case grade.correct == nil:
			review.Feedback = "Пропущено"
		case *grade.correct:
			review.Feedback = q.Data.Feedback.Correct
		default:
			review.Feedback = q.Data.Feedback.Incorrect
		}
	}
	return review
}

// Граница строгого неравенства сама по себе не является верным ответом.
func conditionsForPlayer(answers []questionAnswer) []playerCondition {
	conditions := make([]playerCondition, len(answers))
	for i, answer := range answers {
		switch a := answer.(type) {
		case *textCondition:
			conditions[i] = playerCondition{Operator: string(a.Operator), Text: a.Text}
		case *numericalAnswer:
			conditions[i] = playerCondition{Operator: string(a.Operator), Value: a.Value}
			switch a.Operator {
			case numberRange:
				conditions[i].UpperBound = a.UpperBound
			case numberTolerance:
				conditions[i].Tolerance = a.Tolerance
			}
		}
	}
	return conditions
}

// Каждый элемент — полный допустимый ответ в формате ввода. Для текста
// и числа версии 1 возвращаем все эталоны без правил сравнения и допусков.
func correctTestAnswers(q *snapshotQuestion) []testAnswer {
	answers := q.Data.Answers
	var solution testAnswer
	var alternatives []testAnswer
	switch q.Type {
	case questionMultipleChoice, questionMultipleResponse:
		for _, answer := range answers {
			option := answer.(*choiceAnswer)
			if !option.IsCorrect {
				continue
			}
			if q.Type == questionMultipleChoice {
				solution.OptionID = option.ID
			} else {
				solution.OptionIDs = append(solution.OptionIDs, option.ID)
			}
		}
	case questionGapFill:
		for _, answer := range answers {
			alternatives = append(alternatives, testAnswer{Text: answer.(*textCondition).Text})
		}
		return alternatives
	case questionNumerical:
		for _, answer := range answers {
			alternatives = append(alternatives, testAnswer{Value: answer.(*numericalAnswer).Value})
		}
		return alternatives
	case questionMatchItem:
		for _, answer := range answers {
			pair := answer.(*matchAnswer)
			solution.Pairs = append(solution.Pairs, testAnswerPair{LeftID: pair.Left.ID, RightID: pair.Right.ID})
		}
	case questionOrder:
		solution.OrderedIDs = make([]string, len(answers))
		for _, answer := range answers {
			element := answer.(*orderAnswer)
			solution.OrderedIDs[element.CorrectOrder-1] = element.ID
		}
	}
	return []testAnswer{solution}
}
