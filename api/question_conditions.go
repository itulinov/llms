package main

type textOperator string
type numericalOperator string

const (
	textEqual    textOperator = "eq"
	textContains textOperator = "contains"

	numberEqual        numericalOperator = "eq"
	numberGreater      numericalOperator = "gt"
	numberLess         numericalOperator = "lt"
	numberGreaterEqual numericalOperator = "gte"
	numberLessEqual    numericalOperator = "lte"
	numberRange        numericalOperator = "range"
	numberTolerance    numericalOperator = "tolerance"
)

// Пустой Operator сохраняет формат версии 1 с неявным сравнением
// текста на равенство и чисел по абсолютному допуску.
type textCondition struct {
	questionElement
	Text     string       `json:"text"`
	Operator textOperator `json:"operator,omitempty"`
}

type numericalAnswer struct {
	questionElement
	Operator numericalOperator `json:"operator,omitempty"`
	Value    *questionDecimal  `json:"value"`
	*rangeOperand
	*toleranceOperand
}

// У применимого, но незаполненного операнда сохраняем явный null.
// Неприменимый ключ должен отсутствовать даже в черновике.
type rangeOperand struct {
	UpperBound *questionDecimal `json:"upper_bound"`
}

type toleranceOperand struct {
	Tolerance *questionDecimal `json:"tolerance"`
}

func readTextCondition(o *questionObject, element questionElement, version int) *textCondition {
	a := &textCondition{questionElement: element}
	if version == 2 {
		o.readRequired("operator", &a.Operator)
		if o.problem == nil && a.Operator != textEqual && a.Operator != textContains {
			o.problem = invalidQuestionField(o.field("operator"), "Неизвестный оператор сравнения текста")
		}
	}
	o.read("text", &a.Text)
	return a
}

func readNumericalCondition(o *questionObject, element questionElement, version int, active bool) *numericalAnswer {
	a := &numericalAnswer{questionElement: element}
	if version == 1 {
		a.toleranceOperand = &toleranceOperand{}
		// Только в версии 1 при обычном чтении и записи неактивного
		// вопроса пропущенный допуск означает ноль.
		if !active {
			a.Tolerance = new(questionDecimal)
		}
	} else {
		o.readRequired("operator", &a.Operator)
		if o.problem != nil {
			return a
		}
		switch a.Operator {
		case numberEqual, numberGreater, numberLess, numberGreaterEqual, numberLessEqual:
		case numberRange:
			a.rangeOperand = &rangeOperand{}
		case numberTolerance:
			a.toleranceOperand = &toleranceOperand{}
		default:
			o.problem = invalidQuestionField(o.field("operator"), "Неизвестный оператор сравнения чисел")
			return a
		}
	}
	o.read("value", &a.Value)
	if a.rangeOperand != nil {
		o.read("upper_bound", &a.UpperBound)
		if o.problem == nil && a.Value != nil && a.UpperBound != nil && *a.UpperBound < *a.Value {
			o.problem = invalidQuestionField(o.field("upper_bound"), "Верхняя граница не может быть меньше нижней")
		}
	}
	if a.toleranceOperand != nil {
		o.read("tolerance", &a.Tolerance)
		if o.problem == nil && a.Tolerance != nil && *a.Tolerance < 0 {
			o.problem = invalidQuestionField(o.field("tolerance"), "Допуск не может быть отрицательным")
		}
	}
	return a
}
