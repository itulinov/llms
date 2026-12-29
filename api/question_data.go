package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type questionType string
type questionStatus string

const (
	questionMultipleChoice   questionType = "multiple_choice"
	questionMultipleResponse questionType = "multiple_response"
	questionGapFill          questionType = "gap_fill"
	questionNumerical        questionType = "numerical_fill_in_blank"
	questionMatchItem        questionType = "match_item"
	questionOrder            questionType = "order"

	questionDraft   questionStatus = "draft"
	questionActive  questionStatus = "active"
	questionArchive questionStatus = "archive"
)

type questionFields struct {
	Code          *string        `json:"code"`
	Title         string         `json:"title"`
	Type          questionType   `json:"type"`
	Status        questionStatus `json:"status"`
	Content       *string        `json:"content"`
	DefaultPoints questionPoints `json:"default_points"`
}

// json.Number сам по себе принимает и строки с числом. Сохраняем точную
// запись баллов до проверки numeric(12,4), но требуем числовой тип JSON.
type questionPoints json.Number

func (p *questionPoints) UnmarshalJSON(raw []byte) error {
	n, ok := readQuestionNumber(raw)
	if !ok {
		return invalidQuestionField("default_points", "Укажите баллы числом")
	}
	*p = questionPoints(n)
	return nil
}

func (p questionPoints) MarshalJSON() ([]byte, error) {
	return json.Marshal(json.Number(p))
}

// Тип элементов data определяется соседним полем type. До его чтения
// сохраняем исходный JSON, в том числе точную запись всех чисел.
type questionInput struct {
	questionFields
	Data json.RawMessage `json:"data"`
}

type questionUpdateInput struct {
	questionInput
	Revision     int64                 `json:"revision"`
	Confirmation *questionConfirmation `json:"confirmation,omitempty"`
}

type questionConfirmation struct {
	TestsCount int64 `json:"tests_count"`
}

type questionCard struct {
	questionFields
	ID           string        `json:"id"`
	Revision     int64         `json:"revision"`
	AnswersCount int           `json:"answers_count"`
	TestsCount   int64         `json:"tests_count"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
	CreatedBy    *string       `json:"created_by"`
	UpdatedBy    *string       `json:"updated_by"`
	Data         *questionData `json:"data"`
}

type questionListItem struct {
	ID     string         `json:"id"`
	Title  string         `json:"title"`
	Type   questionType   `json:"type"`
	Status questionStatus `json:"status"`
}

type questionData struct {
	SchemaVersion int              `json:"schema_version"`
	Answers       []questionAnswer `json:"answers"`
	Settings      questionSettings `json:"settings"`
	Grading       questionGrading  `json:"grading"`
	Hint          *string          `json:"hint,omitempty"`
	Feedback      questionFeedback `json:"feedback"`
	Comment       string           `json:"comment"`
}

type questionSettings struct {
	ShuffleAnswers *bool `json:"shuffle_answers,omitempty"`
	*responseLimit
	*attemptSettings
}

// Только у multiple_response есть ключ max_choices, в том числе при значении null.
type responseLimit struct {
	MaxChoices *int `json:"max_choices"`
}

// В версии 2 оба поля присутствуют даже без индивидуального таймера.
type attemptSettings struct {
	MaxAttempts      int  `json:"max_attempts"`
	TimeLimitSeconds *int `json:"time_limit_seconds"`
}

type questionGrading struct {
	CaseSensitive *bool `json:"case_sensitive,omitempty"`
	TrimSpaces    *bool `json:"trim_spaces,omitempty"`
}

type questionFeedback struct {
	Correct     string  `json:"correct"`
	Incorrect   string  `json:"incorrect"`
	Explanation *string `json:"explanation,omitempty"`
}

type questionAnswer interface {
	answerID() string
}

type questionElement struct {
	ID string `json:"id"`
}

func (e questionElement) answerID() string { return e.ID }

// Только открытые поля вариантов, элементов ранжирования и сторон соответствия.
type textAnswer struct {
	questionElement
	Text string `json:"text"`
}

type choiceAnswer struct {
	textAnswer
	IsCorrect bool `json:"is_correct"`
}

type matchAnswer struct {
	questionElement
	Left  textAnswer `json:"left"`
	Right textAnswer `json:"right"`
}

type orderAnswer struct {
	textAnswer
	CorrectOrder int `json:"correct_order"`
}

// Миллионные доли. Максимум 9 цифр до точки и 6 после неё.
type questionDecimal int64

const (
	questionScale      = 1_000_000
	maxQuestionDecimal = 999_999_999_999_999
)

var errQuestionDecimal = errors.New("Укажите число от -999999999.999999 до 999999999.999999 с точностью до 6 знаков после запятой")

func (v *questionDecimal) UnmarshalJSON(raw []byte) error {
	units, ok := scaledQuestionNumber(raw, 15, 6)
	if !ok {
		return errQuestionDecimal
	}
	*v = questionDecimal(units)
	return nil
}

func readQuestionNumber(raw []byte) (json.Number, bool) {
	var number json.Number
	if len(raw) == 0 || raw[0] == '"' || json.Unmarshal(raw, &number) != nil || number == "" {
		return "", false
	}
	return number, true
}

// Разбирает JSON-число для numeric(precision, scale) без округления.
// Баллы и числовые ответы занимают до 15 цифр и помещаются в int64.
func scaledQuestionNumber(raw []byte, precision, scale int64) (int64, bool) {
	number, ok := readQuestionNumber(raw)
	if !ok {
		return 0, false
	}
	mantissa, negative := strings.CutPrefix(number.String(), "-")
	var exponent int64
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		n, err := strconv.ParseInt(mantissa[i+1:], 10, 32)
		if err != nil {
			return 0, false
		}
		exponent = n
		mantissa = mantissa[:i]
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	// Проверяем масштаб до умножения. Даже большая экспонента не требует
	// выделять память под нули или округлять дробную часть.
	shift := scale + exponent - int64(len(fraction))
	if shift < 0 || (digits != "" && int64(len(digits))+shift > precision) {
		return 0, false
	}
	if digits == "" {
		return 0, true
	}
	units, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	for ; shift > 0; shift-- {
		units *= 10
	}
	if negative {
		units = -units
	}
	return units, true
}

func (v questionDecimal) MarshalJSON() ([]byte, error) {
	if v < -maxQuestionDecimal || v > maxQuestionDecimal {
		return nil, errQuestionDecimal
	}
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%s%d.%06d", sign, v/questionScale, v%questionScale)
	return []byte(strings.TrimRight(strings.TrimRight(s, "0"), ".")), nil
}

type questionError struct {
	Code    string `json:"error"`
	Message string `json:"message"`
	Field   string `json:"field"`
}

func (e *questionError) Error() string { return e.Field + ": " + e.Message }

func invalidQuestionField(field, message string) *questionError {
	return &questionError{Code: "question_validation_failed", Message: message, Field: field}
}

func invalidQuestionType() *questionError {
	return &questionError{Code: "question_invalid_type", Message: "Неизвестный тип вопроса", Field: "type"}
}

// encoding/json при разборе структуры не различает регистр ключей, принимает
// повторные поля и игнорирует null для строк и bool. Проверяем имена до
// декодирования значений и отклоняем все непрочитанные поля.
type questionObject struct {
	path    string
	fields  map[string]json.RawMessage
	problem *questionError
}

func (o *questionObject) field(name string) string {
	if o.path == "" {
		return name
	}
	return o.path + "." + name
}

func readQuestionObject(raw json.RawMessage, path string) *questionObject {
	o := &questionObject{path: path, fields: make(map[string]json.RawMessage)}
	if raw == nil {
		return o
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		o.problem = invalidQuestionField(path, "Ожидается объект JSON")
		return o
	}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || decoder.Decode(&value) != nil {
			o.problem = invalidQuestionField(path, "Некорректный объект JSON")
			return o
		}
		if _, exists := o.fields[key]; exists {
			o.problem = invalidQuestionField(o.field(key), "Поле указано несколько раз")
			return o
		}
		o.fields[key] = value
	}
	return o
}

func (o *questionObject) read(key string, target any) {
	raw, ok := o.fields[key]
	if o.problem != nil || !ok {
		return
	}
	delete(o.fields, key)
	field := o.field(key)
	if bytes.Equal(raw, []byte("null")) {
		switch target.(type) {
		case **int, **questionDecimal, **string:
		default:
			o.problem = invalidQuestionField(field, "Значение null недопустимо")
			return
		}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		if problem, ok := err.(*questionError); ok {
			o.problem = problem
			return
		}
		message := "Неверный тип значения"
		if errors.Is(err, errQuestionDecimal) {
			message = errQuestionDecimal.Error()
			if key == "tolerance" {
				message = "Укажите допуск от 0 до 999999999.999999 с точностью до 6 знаков после запятой"
			}
		}
		o.problem = invalidQuestionField(field, message)
		return
	}
	// PostgreSQL не принимает нулевой символ ни в text, ни в строках JSONB.
	var text *string
	switch value := target.(type) {
	case *string:
		text = value
	case **string:
		text = *value
	}
	if text != nil && strings.ContainsRune(*text, 0) {
		o.problem = invalidQuestionField(field, "Нулевой символ недопустим")
	}
}

func (o *questionObject) finish() *questionError {
	if o.problem != nil {
		return o.problem
	}
	for name := range o.fields {
		return invalidQuestionField(o.field(name), "Поле не поддерживается для этого типа вопроса")
	}
	return nil
}

// При чтении JSONB без проверки статуса восстанавливаем начальные значения.
// При записи и публикации учитываем обязательные поля активного вопроса.
func parseQuestionData(kind questionType, raw json.RawMessage, status ...questionStatus) (*questionData, *questionError) {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, invalidQuestionField("data", "Некорректный JSON вопроса")
	}
	var data questionData
	root := readQuestionObject(raw, "data")
	root.read("schema_version", &data.SchemaVersion)
	if root.problem != nil {
		return nil, root.problem
	}
	if data.SchemaVersion != 1 && data.SchemaVersion != 2 {
		return nil, &questionError{
			Code:    "question_unsupported_schema_version",
			Message: "Поддерживаются только версии 1 и 2 документа вопроса",
			Field:   "data.schema_version",
		}
	}

	var answers []json.RawMessage
	var settings, grading, feedback json.RawMessage
	root.read("answers", &answers)
	root.read("settings", &settings)
	root.read("grading", &grading)
	root.read("feedback", &feedback)
	root.read("comment", &data.Comment)
	if data.SchemaVersion == 2 {
		data.Hint = new(string)
		root.read("hint", data.Hint)
	}
	if problem := root.finish(); problem != nil {
		return nil, problem
	}
	s := readQuestionObject(settings, "data.settings")
	g := readQuestionObject(grading, "data.grading")
	switch kind {
	case questionMultipleChoice, questionMultipleResponse:
		data.Settings.ShuffleAnswers = new(bool)
		s.read("shuffle_answers", data.Settings.ShuffleAnswers)
		if kind == questionMultipleResponse {
			data.Settings.responseLimit = &responseLimit{}
			s.read("max_choices", &data.Settings.MaxChoices)
		}
	case questionGapFill:
		trim := true
		data.Grading = questionGrading{CaseSensitive: new(bool), TrimSpaces: &trim}
		g.read("case_sensitive", data.Grading.CaseSensitive)
		g.read("trim_spaces", data.Grading.TrimSpaces)
	case questionNumerical, questionMatchItem, questionOrder:
	default:
		return nil, invalidQuestionType()
	}
	f := readQuestionObject(feedback, "data.feedback")
	f.read("correct", &data.Feedback.Correct)
	f.read("incorrect", &data.Feedback.Incorrect)
	if data.SchemaVersion == 2 {
		data.Settings.attemptSettings = &attemptSettings{MaxAttempts: 1}
		s.read("max_attempts", &data.Settings.MaxAttempts)
		s.read("time_limit_seconds", &data.Settings.TimeLimitSeconds)
		data.Feedback.Explanation = new(string)
		f.read("explanation", data.Feedback.Explanation)
	}
	for _, obj := range []*questionObject{s, g, f} {
		if problem := obj.finish(); problem != nil {
			return nil, problem
		}
	}
	if problem := validateAttemptSettings(data.Settings.attemptSettings); problem != nil {
		return nil, problem
	}

	ids := make(questionIDs)
	active := len(status) > 0 && status[0] == questionActive
	data.Answers = make([]questionAnswer, len(answers))
	for i, rawAnswer := range answers {
		path := fmt.Sprintf("data.answers[%d]", i)
		answer, problem := parseQuestionAnswer(kind, data.SchemaVersion, rawAnswer, path, ids, active)
		if problem != nil {
			return nil, problem
		}
		data.Answers[i] = answer
	}
	return &data, nil
}

var questionUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type questionIDs map[string]bool

func (ids questionIDs) add(id, path string) *questionError {
	if !questionUUID.MatchString(id) {
		return invalidQuestionField(path+".id", "Требуется полный UUID элемента")
	}
	key := strings.ToLower(id)
	if ids[key] {
		return invalidQuestionField(path+".id", "UUID элемента повторяется в вопросе")
	}
	ids[key] = true
	return nil
}

func parseQuestionAnswer(kind questionType, version int, raw json.RawMessage, path string, ids questionIDs, active bool) (questionAnswer, *questionError) {
	o := readQuestionObject(raw, path)
	var element questionElement
	o.read("id", &element.ID)

	var answer questionAnswer
	var left, right json.RawMessage
	switch kind {
	case questionMultipleChoice, questionMultipleResponse:
		a := &choiceAnswer{textAnswer: textAnswer{questionElement: element}}
		o.read("text", &a.Text)
		o.read("is_correct", &a.IsCorrect)
		answer = a
	case questionGapFill:
		answer = readTextCondition(o, element, version)
	case questionNumerical:
		answer = readNumericalCondition(o, element, version, active)
	case questionMatchItem:
		o.read("left", &left)
		o.read("right", &right)
		answer = &matchAnswer{questionElement: element}
	case questionOrder:
		a := &orderAnswer{textAnswer: textAnswer{questionElement: element}}
		o.read("text", &a.Text)
		o.read("correct_order", &a.CorrectOrder)
		answer = a
	default:
		return nil, invalidQuestionType()
	}
	if problem := o.finish(); problem != nil {
		return nil, problem
	}
	if problem := ids.add(answer.answerID(), path); problem != nil {
		return nil, problem
	}
	if pair, ok := answer.(*matchAnswer); ok {
		if problem := readMatchSide(left, path+".left", ids, &pair.Left); problem != nil {
			return nil, problem
		}
		if problem := readMatchSide(right, path+".right", ids, &pair.Right); problem != nil {
			return nil, problem
		}
	}
	return answer, nil
}

func readMatchSide(raw json.RawMessage, path string, ids questionIDs, side *textAnswer) *questionError {
	o := readQuestionObject(raw, path)
	o.read("id", &side.ID)
	o.read("text", &side.Text)
	if problem := o.finish(); problem != nil {
		return problem
	}
	return ids.add(side.ID, path)
}
