package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// В принятом ответе заполнено только поле, соответствующее типу вопроса.
// Указатель сохраняет числовой ответ 0 при повторной выдаче.
type testAnswer struct {
	OptionID   string           `json:"option_id,omitempty"`
	OptionIDs  []string         `json:"option_ids,omitempty"`
	Text       string           `json:"text,omitempty"`
	Value      *questionDecimal `json:"value,omitempty"`
	Pairs      []testAnswerPair `json:"pairs,omitempty"`
	OrderedIDs []string         `json:"ordered_ids,omitempty"`
}

type testAnswerPair struct {
	LeftID  string `json:"left_id"`
	RightID string `json:"right_id"`
}

// Нулевое значение означает пропуск. Баллы в десятитысячных долях,
// как у variantItem. Правильность и баллы остаются на сервере.
type gradedAnswer struct {
	answer  *testAnswer
	correct *bool
	score   int64
	// Заполняются при приёме явной попытки вместе с последней оценкой.
	attemptsUsed int
	answerLocked bool
}

func (item *variantItem) checkItemID(itemID string) *testError {
	if !questionUUID.MatchString(itemID) || !strings.EqualFold(itemID, item.source.ID) {
		return invalidTestField("item_id", "Укажите UUID текущего размещения")
	}
	return nil
}

// Текущее размещение выбирает сервер. Даже для пропуска проверяем item_id.
// При ошибке вызывающий код не получает нового состояния ответа.
func gradeTestAnswer(item *variantItem, itemID string, raw json.RawMessage) (*gradedAnswer, *testError) {
	if problem := item.checkItemID(itemID); problem != nil {
		return nil, problem
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, invalidTestField("answer", "Некорректный JSON ответа")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return &gradedAnswer{}, nil
	}
	answer, problem := readTestAnswer(item.source.Question.Type, readQuestionObject(raw, "answer"))
	if problem != nil {
		return nil, problem
	}
	return item.gradeAnswer(answer)
}

func (item *variantItem) gradeAnswer(answer *testAnswer) (*gradedAnswer, *testError) {
	correct, problem := answer.check(item)
	if problem != nil {
		return nil, problem
	}
	grade := &gradedAnswer{answer: answer, correct: &correct}
	if correct {
		grade.score = item.maxPoints
	}
	return grade, nil
}

func readTestAnswer(kind questionType, o *questionObject) (*testAnswer, *testError) {
	var a testAnswer
	var pairs []json.RawMessage
	switch kind {
	case questionMultipleChoice:
		o.readRequired("option_id", &a.OptionID)
	case questionMultipleResponse:
		o.readRequired("option_ids", &a.OptionIDs)
	case questionGapFill:
		o.readRequired("text", &a.Text)
	case questionNumerical:
		a.Value = new(questionDecimal)
		o.readRequired("value", a.Value)
	case questionMatchItem:
		o.readRequired("pairs", &pairs)
	case questionOrder:
		o.readRequired("ordered_ids", &a.OrderedIDs)
	default:
		return nil, invalidTestField("answer", "Неизвестный тип вопроса")
	}
	if problem := o.finish(); problem != nil {
		return nil, invalidTestField(problem.Field, problem.Message)
	}
	for i, rawPair := range pairs {
		p := readQuestionObject(rawPair, fmt.Sprintf("answer.pairs[%d]", i))
		var pair testAnswerPair
		p.readRequired("left_id", &pair.LeftID)
		p.readRequired("right_id", &pair.RightID)
		if problem := p.finish(); problem != nil {
			return nil, invalidTestField(problem.Field, problem.Message)
		}
		a.Pairs = append(a.Pairs, pair)
	}
	return &a, nil
}

// Локальная копия набора выданных элементов. Удаление после выбора
// исключает повторы, в том числе при разном регистре одного UUID.
type issuedAnswers map[string]textAnswer

func indexIssuedAnswers(options []textAnswer) issuedAnswers {
	issued := make(issuedAnswers, len(options))
	for _, option := range options {
		issued[strings.ToLower(option.ID)] = option
	}
	return issued
}

func (issued issuedAnswers) take(id *string, field string) (textAnswer, *testError) {
	if !questionUUID.MatchString(*id) {
		return textAnswer{}, invalidTestField(field, "Укажите полный UUID элемента")
	}
	key := strings.ToLower(*id)
	option, ok := issued[key]
	if !ok {
		return textAnswer{}, invalidTestField(field, "Элемент не выдан или уже выбран")
	}
	delete(issued, key)
	*id = option.ID
	return option, nil
}

func (issued issuedAnswers) takeList(ids []string, field string) *testError {
	for i := range ids {
		if _, problem := issued.take(&ids[i], fmt.Sprintf("%s[%d]", field, i)); problem != nil {
			return problem
		}
	}
	return nil
}

func (a *testAnswer) check(item *variantItem) (bool, *testError) {
	q := item.source.Question
	data := q.Data
	switch q.Type {
	case questionMultipleChoice, questionMultipleResponse:
		return a.checkChoice(item)
	case questionGapFill:
		actual := data.Grading.normalizeText(a.Text)
		if actual == "" {
			return false, invalidTestField("answer.text", "Введите текст ответа")
		}
		for _, answer := range data.Answers {
			condition := answer.(*textCondition)
			expected := data.Grading.normalizeText(condition.Text)
			if condition.Operator.matches(actual, expected) {
				return true, nil
			}
		}
	case questionNumerical:
		for _, answer := range data.Answers {
			if answer.(*numericalAnswer).matches(*a.Value) {
				return true, nil
			}
		}
	case questionMatchItem:
		return a.checkPairs(item)
	case questionOrder:
		if len(a.OrderedIDs) != len(item.options) {
			return false, invalidTestField("answer.ordered_ids", "Укажите порядок всех элементов")
		}
		if problem := indexIssuedAnswers(item.options).takeList(a.OrderedIDs, "answer.ordered_ids"); problem != nil {
			return false, problem
		}
		for _, answer := range data.Answers {
			element := answer.(*orderAnswer)
			if !strings.EqualFold(a.OrderedIDs[element.CorrectOrder-1], element.ID) {
				return false, nil
			}
		}
		return true, nil
	}
	return false, nil
}

func (a *testAnswer) checkChoice(item *variantItem) (bool, *testError) {
	q := item.source.Question
	data := q.Data
	issued := indexIssuedAnswers(item.options)
	if q.Type == questionMultipleChoice {
		if _, problem := issued.take(&a.OptionID, "answer.option_id"); problem != nil {
			return false, problem
		}
	} else {
		if len(a.OptionIDs) == 0 {
			return false, invalidTestField("answer.option_ids", "Выберите хотя бы один вариант")
		}
		if limit := data.Settings.MaxChoices; limit != nil && len(a.OptionIDs) > *limit {
			return false, invalidTestField("answer.option_ids", "Превышено допустимое количество вариантов")
		}
		if problem := issued.takeList(a.OptionIDs, "answer.option_ids"); problem != nil {
			return false, problem
		}
	}
	// В наборе остались только невыбранные варианты.
	for _, answer := range data.Answers {
		option := answer.(*choiceAnswer)
		_, unselected := issued[strings.ToLower(option.ID)]
		selected := !unselected
		if selected != option.IsCorrect {
			return false, nil
		}
	}
	return true, nil
}

func (a *testAnswer) checkPairs(item *variantItem) (bool, *testError) {
	if len(a.Pairs) != len(item.left) {
		return false, invalidTestField("answer.pairs", "Составьте все пары")
	}
	left, right := indexIssuedAnswers(item.left), indexIssuedAnswers(item.right)
	actual := make(map[string]string, len(a.Pairs))
	for i := range a.Pairs {
		pair := &a.Pairs[i]
		path := fmt.Sprintf("answer.pairs[%d]", i)
		if _, problem := left.take(&pair.LeftID, path+".left_id"); problem != nil {
			return false, problem
		}
		option, problem := right.take(&pair.RightID, path+".right_id")
		if problem != nil {
			return false, problem
		}
		actual[strings.ToLower(pair.LeftID)] = visualQuestionText(option.Text)
	}
	for _, answer := range item.source.Question.Data.Answers {
		pair := answer.(*matchAnswer)
		if actual[strings.ToLower(pair.Left.ID)] != visualQuestionText(pair.Right.Text) {
			return false, nil
		}
	}
	return true, nil
}
