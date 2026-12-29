package main

import (
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/text/cases"
)

func (e *questionError) writeBadRequest(w http.ResponseWriter) {
	reply(w, http.StatusBadRequest, e)
}

// Для записи возвращаем тот же документ, который прошёл проверку.
func validateQuestion(in questionInput) (*questionData, *questionError) {
	switch in.Status {
	case questionDraft, questionArchive:
		return validateQuestionBase(in)
	case questionActive:
		return validateActiveQuestion(in)
	default:
		return nil, &questionError{Code: "question_invalid_status", Field: "status", Message: "Неизвестный статус вопроса"}
	}
}

func validateQuestionBase(in questionInput) (*questionData, *questionError) {
	if strings.TrimSpace(in.Title) == "" {
		return nil, invalidQuestionField("title", "Заполните заголовок вопроса")
	}
	if points, ok := scaledQuestionNumber([]byte(in.DefaultPoints), 12, 4); !ok || points <= 0 {
		return nil, invalidQuestionField("default_points", "Укажите баллы от 0,0001 до 99999999,9999 с точностью до 4 знаков после запятой")
	}
	// Разбор проверяет тип вопроса, структуру, UUID, точность и диапазоны
	// всех заполненных чисел, в том числе в незавершённых вопросах.
	data, problem := parseQuestionData(in.Type, in.Data, in.Status)
	if problem != nil {
		return nil, problem
	}
	if in.Type == questionMultipleResponse && data.Settings.MaxChoices != nil && *data.Settings.MaxChoices <= 0 {
		return nil, invalidQuestionField("data.settings.max_choices", "Укажите положительное целое число вариантов")
	}
	return data, nil
}

func validateAttemptSettings(s *attemptSettings) *questionError {
	if s == nil { // В версии 1 нет индивидуальных настроек прохождения.
		return nil
	}
	if !validTestInteger(s.MaxAttempts) {
		return invalidQuestionField("data.settings.max_attempts", "Укажите количество попыток целым числом от 1 до 2147483647")
	}
	if s.TimeLimitSeconds != nil && !validTestInteger(*s.TimeLimitSeconds) {
		return invalidQuestionField("data.settings.time_limit_seconds", "Укажите длительность от 1 до 2147483647 целых секунд")
	}
	return nil
}

// При публикации теста вызывается напрямую для каждого вопроса из БД.
// Даже полностью заполненный черновик нельзя включить в публикацию.
func validateActiveQuestion(in questionInput) (*questionData, *questionError) {
	if in.Status != questionActive {
		return nil, invalidQuestionField("status", "Вопрос должен быть активным")
	}
	data, problem := validateQuestionBase(in)
	if problem != nil {
		return nil, problem
	}
	if in.Content == nil || strings.TrimSpace(*in.Content) == "" {
		return nil, invalidQuestionField("content", "Заполните формулировку вопроса")
	}
	if problem := validateActiveAnswers(in.Type, data); problem != nil {
		return nil, problem
	}
	return data, nil
}

// Сохранённые активные вопросы версии 2 должны содержать полные ответы
// даже при переводе в черновик. Для версии 1 сохраняем прежние правила чтения.
func readStoredQuestionData(kind questionType, status questionStatus, raw []byte) (*questionData, *questionError) {
	data, problem := parseQuestionData(kind, raw)
	if problem != nil {
		return nil, problem
	}
	if status == questionActive && data.SchemaVersion == 2 {
		if problem := validateActiveAnswers(kind, data); problem != nil {
			return nil, problem
		}
	}
	return data, nil
}

func validateActiveAnswers(kind questionType, data *questionData) *questionError {
	switch kind {
	case questionMultipleChoice, questionMultipleResponse:
		return validateChoiceAnswers(kind, data)
	case questionGapFill:
		return validateGapAnswers(data)
	case questionNumerical:
		return validateNumericalAnswers(data.Answers)
	case questionMatchItem:
		return validateMatchAnswers(data.Answers)
	case questionOrder:
		return validateOrderAnswers(data.Answers)
	}
	return invalidQuestionType()
}

// Нормализуем только ключи сравнения. Тексты в документе остаются исходными.
var questionCaseFold = cases.Fold()

func visualQuestionText(text string) string {
	return questionCaseFold.String(strings.Join(strings.Fields(text), " "))
}

func validateChoiceAnswers(kind questionType, data *questionData) *questionError {
	if len(data.Answers) < 2 {
		return invalidQuestionField("data.answers", "Добавьте хотя бы два варианта ответа")
	}
	seen := make(map[string]bool)
	correct := 0
	for i, answer := range data.Answers {
		a := answer.(*choiceAnswer)
		path := fmt.Sprintf("data.answers[%d]", i)
		key := visualQuestionText(a.Text)
		if key == "" {
			return invalidQuestionField(path+".text", "Заполните текст ответа")
		}
		if seen[key] {
			return invalidQuestionField(path+".text", "Вариант ответа повторяется")
		}
		seen[key] = true
		if a.IsCorrect {
			correct++
			if kind == questionMultipleChoice && correct > 1 {
				return invalidQuestionField(path+".is_correct", "Можно отметить только один правильный ответ")
			}
		}
	}
	if kind == questionMultipleChoice {
		if correct == 0 {
			return invalidQuestionField("data.answers[0].is_correct", "Отметьте один правильный ответ")
		}
		return nil
	}
	if correct == 0 {
		return invalidQuestionField("data.answers[0].is_correct", "Отметьте хотя бы один правильный ответ")
	}
	if limit := data.Settings.MaxChoices; limit != nil && (*limit < correct || *limit > len(data.Answers)) {
		return invalidQuestionField("data.settings.max_choices",
			fmt.Sprintf("Максимальное количество вариантов должно быть от %d до %d", correct, len(data.Answers)))
	}
	return nil
}

func validateGapAnswers(data *questionData) *questionError {
	if len(data.Answers) == 0 {
		return invalidQuestionField("data.answers", "Добавьте хотя бы один допустимый ответ")
	}
	type textKey struct {
		operator textOperator
		text     string
	}
	seen := make(map[textKey]bool)
	for i, answer := range data.Answers {
		a := answer.(*textCondition)
		path := fmt.Sprintf("data.answers[%d].text", i)
		key := textKey{a.Operator, data.Grading.normalizeText(a.Text)}
		if key.text == "" {
			return invalidQuestionField(path, "Заполните текст ответа")
		}
		if seen[key] {
			return invalidQuestionField(path, "Допустимый ответ повторяется")
		}
		seen[key] = true
	}
	return nil
}

func validateNumericalAnswers(answers []questionAnswer) *questionError {
	if len(answers) == 0 {
		return invalidQuestionField("data.answers", "Добавьте хотя бы одно числовое значение")
	}
	type numericKey struct {
		operator      numericalOperator
		value, second questionDecimal
	}
	seen := make(map[numericKey]bool)
	hasSolution := false
	for i, answer := range answers {
		a := answer.(*numericalAnswer)
		path := fmt.Sprintf("data.answers[%d]", i)
		if a.Value == nil {
			return invalidQuestionField(path+".value", "Заполните числовое значение")
		}
		key := numericKey{operator: a.Operator, value: *a.Value}
		// Только строгие неравенства на краях диапазона могут не иметь решения.
		if (a.Operator != numberGreater || key.value < maxQuestionDecimal) &&
			(a.Operator != numberLess || key.value > -maxQuestionDecimal) {
			hasSolution = true
		}
		switch {
		case a.toleranceOperand != nil:
			if a.Tolerance == nil {
				return invalidQuestionField(path+".tolerance", "Заполните допуск")
			}
			key.second = *a.Tolerance
		case a.rangeOperand != nil:
			if a.UpperBound == nil {
				return invalidQuestionField(path+".upper_bound", "Заполните верхнюю границу")
			}
			key.second = *a.UpperBound
		}
		if seen[key] {
			if a.toleranceOperand != nil {
				return invalidQuestionField(path+".value", "Числовое значение с таким допуском уже есть")
			}
			return invalidQuestionField(path+".value", "Числовое условие повторяется")
		}
		seen[key] = true
	}
	if !hasSolution {
		return invalidQuestionField("data.answers[0].value", "Нет выполнимых условий в допустимом диапазоне чисел")
	}
	return nil
}

func validateMatchAnswers(answers []questionAnswer) *questionError {
	if len(answers) < 2 {
		return invalidQuestionField("data.answers", "Добавьте хотя бы две пары")
	}
	left := make(map[string]bool)
	for i, answer := range answers {
		pair := answer.(*matchAnswer)
		path := fmt.Sprintf("data.answers[%d]", i)
		key := visualQuestionText(pair.Left.Text)
		if key == "" {
			return invalidQuestionField(path+".left.text", "Заполните левый элемент пары")
		}
		if left[key] {
			return invalidQuestionField(path+".left.text", "Левый элемент пары повторяется")
		}
		left[key] = true
		if strings.TrimSpace(pair.Right.Text) == "" {
			return invalidQuestionField(path+".right.text", "Заполните правый элемент пары")
		}
	}
	return nil
}

func validateOrderAnswers(answers []questionAnswer) *questionError {
	if len(answers) < 2 {
		return invalidQuestionField("data.answers", "Добавьте хотя бы два элемента")
	}
	seen := make(map[string]bool)
	for i, answer := range answers {
		a := answer.(*orderAnswer)
		path := fmt.Sprintf("data.answers[%d]", i)
		key := visualQuestionText(a.Text)
		if key == "" {
			return invalidQuestionField(path+".text", "Заполните текст ответа")
		}
		if seen[key] {
			return invalidQuestionField(path+".text", "Элемент ранжирования повторяется")
		}
		seen[key] = true
		if a.CorrectOrder != i+1 {
			return invalidQuestionField(path+".correct_order", "Порядок элемента должен совпадать с его позицией")
		}
	}
	return nil
}
