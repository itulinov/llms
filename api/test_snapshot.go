package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const maxSnapshotBytes = 8 << 20

var errSnapshotSize = invalidTestField("sections", "Размер снимка теста превышает 8 МиБ")

// Внутренний документ test_versions.data содержит эталоны. В него не входят
// вычисляемые показатели карточки, авторы правок и сведения о других версиях.
type testSnapshot struct {
	SchemaVersion        int               `json:"schema_version"`
	GradingEngineVersion int               `json:"grading_engine_version"`
	Test                 snapshotTest      `json:"test"`
	Sections             []snapshotSection `json:"sections"`
}

// В полный размер входят настройки теста, разделы и размещения до выборки.
func (s *testSnapshot) marshalWithLimit() (json.RawMessage, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSnapshotBytes {
		return nil, errSnapshotSize
	}
	return raw, nil
}

type snapshotTest struct {
	ID                   string           `json:"id"`
	Revision             int64            `json:"revision"`
	Code                 *string          `json:"code"`
	Name                 string           `json:"name"`
	Status               string           `json:"status"`
	AccessMode           string           `json:"access_mode"`
	PassingPercent       *testNumber      `json:"passing_percent"`
	TimeLimitSeconds     *int             `json:"time_limit_seconds"`
	CompletionPeriodDays *int             `json:"completion_period_days"`
	ResultValidityDays   *int             `json:"result_validity_days"`
	Data                 snapshotTestData `json:"data"`
	*snapshotThreshold
}

type snapshotSection struct {
	ID               string              `json:"id"`
	Code             *string             `json:"code"`
	Name             string              `json:"name"`
	SortOrder        int                 `json:"sort_order"`
	SelectionMode    string              `json:"selection_mode"`
	SelectionCount   *int                `json:"selection_count"`
	OrderMode        string              `json:"order_mode"`
	PassingPercent   *testNumber         `json:"passing_percent"`
	TimeLimitSeconds *int                `json:"time_limit_seconds"`
	Data             snapshotSectionData `json:"data"`
	Items            []snapshotItem      `json:"items"`
	*snapshotThreshold
}

type snapshotItem struct {
	ID               string           `json:"id"`
	QuestionID       string           `json:"question_id"`
	QuestionRevision int64            `json:"question_revision"`
	SortOrder        int              `json:"sort_order"`
	IsRequired       bool             `json:"is_required"`
	Points           *testNumber      `json:"points"`
	EffectivePoints  questionPoints   `json:"effective_points"`
	PointsSource     string           `json:"points_source"`
	Data             testQuestionData `json:"data"`
	Question         snapshotQuestion `json:"question"`
	*snapshotAnswerAttempts
}

// Эти поля есть только в снимках 3/3. Даже при наследовании сохраняем
// явный null, чтобы отличать его от потери поля при чтении публикации.
type snapshotThreshold struct {
	PassingPoints *testNumber `json:"passing_points"`
}

type snapshotAnswerAttempts struct {
	MaxAnswerAttempts          *int `json:"max_answer_attempts"`
	EffectiveMaxAnswerAttempts int  `json:"effective_max_answer_attempts"`
}

// Конструктор может опускать show_question_map. В снимке настройки версии 2
// всегда содержат этот ключ, в том числе для автовыбора и наследования.
type snapshotTestData struct{ testData }
type snapshotSectionData struct{ testSectionData }

func (d snapshotTestData) MarshalJSON() ([]byte, error) {
	if d.SchemaVersion == 1 {
		return json.Marshal(d.testData)
	}
	type navigation struct {
		testNavigation
		ShowQuestionMap *bool `json:"show_question_map"`
	}
	return json.Marshal(struct {
		testData
		Navigation navigation `json:"navigation"`
	}{d.testData, navigation{d.Navigation, d.Navigation.ShowQuestionMap}})
}

func (d snapshotSectionData) MarshalJSON() ([]byte, error) {
	if d.SchemaVersion == 1 {
		return json.Marshal(d.testSectionData)
	}
	type navigation struct {
		testNavigationOverrides
		ShowQuestionMap *bool `json:"show_question_map"`
	}
	return json.Marshal(struct {
		testSectionData
		Navigation navigation `json:"navigation"`
	}{d.testSectionData, navigation{d.Navigation, d.Navigation.ShowQuestionMap}})
}

type snapshotQuestion struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	questionFields
	Data *questionData `json:"data"`
}

func (q snapshotQuestion) defaultMaxAnswerAttempts() int {
	if q.Data.SchemaVersion == 1 {
		return 1
	}
	return q.Data.Settings.MaxAttempts
}

func (q snapshotQuestion) answerAttempts(override *int) snapshotAnswerAttempts {
	limit := q.defaultMaxAnswerAttempts()
	if override != nil {
		limit = *override
	}
	return snapshotAnswerAttempts{MaxAnswerAttempts: override, EffectiveMaxAnswerAttempts: limit}
}

func snapshotPoints(points *testNumber, q snapshotQuestion) (questionPoints, string) {
	if points != nil {
		return questionPoints(*points), "test"
	}
	return q.DefaultPoints, "question"
}

// Источник сведений о вопросах — полные проверенные документы. Краткие
// сведения из карточки могут устареть, когда редакция теста не менялась.
func assembleTestSnapshot(card *testCard, questions map[string]snapshotQuestion) (*testSnapshot, *testError) {
	s := testSnapshot{
		SchemaVersion: 1,
		Test: snapshotTest{
			ID: card.ID, Revision: card.Revision, Code: card.Code, Name: card.Name,
			Status: card.Status, AccessMode: card.AccessMode, PassingPercent: card.PassingPercent,
			TimeLimitSeconds: card.TimeLimitSeconds, CompletionPeriodDays: card.CompletionPeriodDays,
			ResultValidityDays: card.ResultValidityDays, Data: snapshotTestData{card.Data},
		},
		Sections: make([]snapshotSection, len(card.Sections)),
	}
	if card.Data.SchemaVersion == 2 {
		s.SchemaVersion = 3
		s.Test.snapshotThreshold = &snapshotThreshold{PassingPoints: card.PassingPoints}
		attempts := card.Data.attemptSettings()
		s.Test.Data.Attempts = &attempts
	}
	for i, section := range card.Sections {
		dst := snapshotSection{
			ID: section.ID, Code: section.Code, Name: section.Name, SortOrder: section.SortOrder,
			SelectionMode: section.SelectionMode, SelectionCount: section.SelectionCount,
			OrderMode: section.OrderMode, PassingPercent: section.PassingPercent,
			TimeLimitSeconds: section.TimeLimitSeconds, Data: snapshotSectionData{section.Data},
			Items: make([]snapshotItem, len(section.Items)),
		}
		if s.SchemaVersion == 3 {
			dst.snapshotThreshold = &snapshotThreshold{PassingPoints: section.PassingPoints}
		}
		for j, item := range section.Items {
			q, ok := questions[item.QuestionID]
			if !ok || q.ID != item.QuestionID || q.Revision <= 0 || q.Status != questionActive || q.Data == nil {
				return nil, invalidTestField(fmt.Sprintf("sections[%d].items[%d].question_id", i, j),
					"Нет проверенной редакции вопроса")
			}
			if q.Data.SchemaVersion != 1 && q.Data.SchemaVersion != 2 {
				field := fmt.Sprintf("sections[%d].items[%d].question.data.schema_version", i, j)
				return nil, invalidTestField(field, "Версия документа вопроса не поддерживается").forQuestion(q.ID)
			}
			// Учитываем и вопросы, которые могут не попасть в случайную выборку.
			s.SchemaVersion = max(s.SchemaVersion, q.Data.SchemaVersion)
			points, source := snapshotPoints(item.Points, q)
			dst.Items[j] = snapshotItem{
				ID: item.ID, QuestionID: q.ID, QuestionRevision: q.Revision, SortOrder: item.SortOrder,
				IsRequired: item.IsRequired, Points: item.Points, EffectivePoints: points,
				PointsSource: source, Data: item.Data, Question: q,
			}
			if s.SchemaVersion == 3 {
				attempts := q.answerAttempts(item.MaxAnswerAttempts)
				dst.Items[j].snapshotAnswerAttempts = &attempts
			}
		}
		s.Sections[i] = dst
	}
	s.GradingEngineVersion = s.SchemaVersion
	return &s, nil
}

// У снимка обязательны и поля, допускающие null. Отсутствие поля не должно
// менять наследование баллов или навигации после выпуска публикации.
func readSnapshotNumber(o *questionObject, key string, target **testNumber) {
	if string(o.fields[key]) == "null" {
		delete(o.fields, key)
		*target = nil
		return
	}
	o.readRequired(key, target)
}

// questionPoints при ошибке указывает на default_points карточки вопроса.
// В снимке сохраняем полный путь, в том числе для effective_points.
func readSnapshotPoints(o *questionObject, key string) questionPoints {
	var value testNumber
	o.readRequired(key, &value)
	return questionPoints(value)
}

// В банке и конструкторе допустимы сокращённые документы. При выпуске
// значения по умолчанию уже записаны явно. После обычной проверки типов
// и значений убеждаемся, что ни одна настройка снимка не потеряна.
func requireSnapshotFields(o *questionObject, keys ...string) *testError {
	for _, key := range keys {
		if _, ok := o.fields[key]; !ok {
			return invalidTestField(o.field(key), "В снимке отсутствует обязательное поле")
		}
	}
	return nil
}

func checkSnapshotSettings(raw json.RawMessage, path string, version int, section bool) *testError {
	o := readQuestionObject(raw, path)
	if problem := requireSnapshotFields(o, "instructions", "navigation"); problem != nil {
		return problem
	}
	nav := readQuestionObject(o.fields["navigation"], o.field("navigation"))
	if version == 2 {
		if problem := requireSnapshotFields(nav, "show_question_map"); problem != nil {
			return problem
		}
	}
	if problem := requireSnapshotFields(nav, "mode", "allow_back", "allow_skip"); problem != nil || section {
		return problem
	}
	if version == 2 {
		if problem := requireSnapshotFields(o, "attempts"); problem != nil {
			return problem
		}
		attempts := readQuestionObject(o.fields["attempts"], o.field("attempts"))
		if problem := requireSnapshotFields(attempts, "limit", "allow_after_pass", "interval_seconds",
			"result_policy", "reselect_questions"); problem != nil {
			return problem
		}
	}
	if problem := requireSnapshotFields(o, "description", "completion_message", "display", "results",
		"deadline_policy", "require_all_sections", "grading_scale"); problem != nil {
		return problem
	}
	display := readQuestionObject(o.fields["display"], o.field("display"))
	if problem := requireSnapshotFields(display, "show_section_name", "show_question_number", "show_progress", "show_timer"); problem != nil {
		return problem
	}
	results := readQuestionObject(o.fields["results"], o.field("results"))
	if problem := requireSnapshotFields(results, "show_result", "show_points", "show_percent", "show_grade",
		"show_correct_answers", "show_feedback"); problem != nil {
		return problem
	}
	scale := readQuestionObject(o.fields["grading_scale"], o.field("grading_scale"))
	return requireSnapshotFields(scale, "enabled", "boundaries")
}

func checkSnapshotQuestionData(raw json.RawMessage, path string, kind questionType, version int) *testError {
	o := readQuestionObject(raw, path)
	if problem := requireSnapshotFields(o, "settings", "grading", "feedback", "comment"); problem != nil {
		return problem
	}
	feedback := readQuestionObject(o.fields["feedback"], o.field("feedback"))
	if problem := requireSnapshotFields(feedback, "correct", "incorrect"); problem != nil {
		return problem
	}
	settings := readQuestionObject(o.fields["settings"], o.field("settings"))
	if version == 2 {
		if problem := requireSnapshotFields(settings, "max_attempts", "time_limit_seconds"); problem != nil {
			return problem
		}
		if problem := requireSnapshotFields(o, "hint"); problem != nil {
			return problem
		}
		if problem := requireSnapshotFields(feedback, "explanation"); problem != nil {
			return problem
		}
	}
	switch kind {
	case questionMultipleChoice, questionMultipleResponse:
		if problem := requireSnapshotFields(settings, "shuffle_answers"); problem != nil {
			return problem
		}
		if kind == questionMultipleResponse {
			if problem := requireSnapshotFields(settings, "max_choices"); problem != nil {
				return problem
			}
		}
		var answers []json.RawMessage
		o.readRequired("answers", &answers)
		for i, answer := range answers {
			a := readQuestionObject(answer, fmt.Sprintf("%s.answers[%d]", path, i))
			if problem := requireSnapshotFields(a, "is_correct"); problem != nil {
				return problem
			}
		}
	case questionGapFill:
		grading := readQuestionObject(o.fields["grading"], o.field("grading"))
		return requireSnapshotFields(grading, "case_sensitive", "trim_spaces")
	}
	return nil
}

func parseTestSnapshot(raw json.RawMessage) (*testSnapshot, *testError) {
	// PostgreSQL добавляет пробелы при выводе JSONB. Сравниваем с тем же
	// пределом компактного документа, что и при выпуске.
	if len(raw) > maxSnapshotBytes {
		var compact bytes.Buffer
		if json.Compact(&compact, raw) != nil || compact.Len() > maxSnapshotBytes {
			return nil, errSnapshotSize
		}
		raw = compact.Bytes()
	}
	root := readTestRoot(raw)
	var schema, engine int
	root.readRequired("schema_version", &schema)
	root.readRequired("grading_engine_version", &engine)
	if root.problem != nil {
		return nil, invalidTestField(root.problem.Field, root.problem.Message)
	}
	if schema < 1 || schema > 3 {
		return nil, &testError{Code: "test_unsupported_schema_version", Field: "schema_version",
			Message: "Версия снимка теста не поддерживается"}
	}
	if engine != schema {
		return nil, &testError{Code: "test_unsupported_grading_engine_version", Field: "grading_engine_version",
			Message: "Версия алгоритма проверки не поддерживается для этого формата снимка"}
	}
	var test json.RawMessage
	var sections []json.RawMessage
	root.readRequired("test", &test)
	root.readRequired("sections", &sections)
	if problem := finishTestObject(root); problem != nil {
		return nil, problem
	}

	var card testCard
	if problem := readSnapshotTest(test, &card, schema); problem != nil {
		return nil, problem
	}
	questions := make(map[string]snapshotQuestion)
	card.Sections = make([]testSection, len(sections))
	for i, rawSection := range sections {
		path := fmt.Sprintf("sections[%d]", i)
		section := &card.Sections[i]
		if problem := readSnapshotSection(rawSection, path, section, questions, schema); problem != nil {
			return nil, problem
		}
		if i > 0 && section.SortOrder <= card.Sections[i-1].SortOrder {
			return nil, invalidTestField(path+".sort_order", "Нарушен порядок разделов")
		}
	}
	if _, problem := validateParsedTestInput(&card.testInput, false); problem != nil {
		if !strings.HasPrefix(problem.Field, "sections") {
			problem.Field = "test." + problem.Field
		}
		return nil, problem
	}
	if problem := card.validateSnapshotReadiness(questions); problem != nil {
		return nil, problem
	}
	snapshot, problem := assembleTestSnapshot(&card, questions)
	if problem != nil {
		return nil, problem
	}
	if snapshot.SchemaVersion != schema {
		return nil, invalidTestField("schema_version", "Версия снимка не соответствует конструктору или составу вопросов")
	}
	return snapshot, nil
}

func readSnapshotTest(raw json.RawMessage, card *testCard, schema int) *testError {
	o := readQuestionObject(raw, "test")
	var data json.RawMessage
	o.readRequired("id", &card.ID)
	o.readRequired("revision", &card.Revision)
	o.readRequired("code", &card.Code)
	o.readRequired("name", &card.Name)
	o.readRequired("status", &card.Status)
	o.readRequired("access_mode", &card.AccessMode)
	readSnapshotNumber(o, "passing_percent", &card.PassingPercent)
	if schema == 3 {
		readSnapshotNumber(o, "passing_points", &card.PassingPoints)
	}
	o.readRequired("time_limit_seconds", &card.TimeLimitSeconds)
	o.readRequired("completion_period_days", &card.CompletionPeriodDays)
	o.readRequired("result_validity_days", &card.ResultValidityDays)
	o.readRequired("data", &data)
	if problem := finishTestObject(o); problem != nil {
		return problem
	}
	if !questionUUID.MatchString(card.ID) {
		return invalidTestField("test.id", "Некорректный UUID теста")
	}
	if card.Revision <= 0 {
		return invalidTestField("test.revision", "Некорректная редакция теста")
	}
	settings, problem := parseTestData(data)
	if problem != nil {
		problem.Field = o.field(problem.Field)
		return problem
	}
	card.Data = *settings
	return checkSnapshotSettings(data, o.field("data"), settings.SchemaVersion, false)
}

func readSnapshotSection(raw json.RawMessage, path string, s *testSection, questions map[string]snapshotQuestion, schema int) *testError {
	o := readQuestionObject(raw, path)
	var data json.RawMessage
	var items []json.RawMessage
	o.readRequired("id", &s.ID)
	o.readRequired("code", &s.Code)
	o.readRequired("name", &s.Name)
	o.readRequired("sort_order", &s.SortOrder)
	o.readRequired("selection_mode", &s.SelectionMode)
	o.readRequired("selection_count", &s.SelectionCount)
	o.readRequired("order_mode", &s.OrderMode)
	readSnapshotNumber(o, "passing_percent", &s.PassingPercent)
	if schema == 3 {
		readSnapshotNumber(o, "passing_points", &s.PassingPoints)
	}
	o.readRequired("time_limit_seconds", &s.TimeLimitSeconds)
	o.readRequired("data", &data)
	o.readRequired("items", &items)
	if problem := finishTestObject(o); problem != nil {
		return problem
	}
	settings, problem := parseTestSectionData(data, o.field("data"))
	if problem != nil {
		return problem
	}
	if problem := checkSnapshotSettings(data, o.field("data"), settings.SchemaVersion, true); problem != nil {
		return problem
	}
	s.Data = *settings
	s.Items = make([]testItem, len(items))
	for i, rawItem := range items {
		itemPath := fmt.Sprintf("%s.items[%d]", path, i)
		item := &s.Items[i]
		q, problem := readSnapshotItem(rawItem, itemPath, item, schema)
		if problem != nil {
			return problem
		}
		if i > 0 && item.SortOrder <= s.Items[i-1].SortOrder {
			return invalidTestField(itemPath+".sort_order", "Нарушен порядок размещений")
		}
		questions[q.ID] = q
	}
	return nil
}

func readSnapshotItem(raw json.RawMessage, path string, item *testItem, schema int) (snapshotQuestion, *testError) {
	o := readQuestionObject(raw, path)
	var data, question json.RawMessage
	item.TestQuestionInfo = &TestQuestionInfo{}
	o.readRequired("id", &item.ID)
	o.readRequired("question_id", &item.QuestionID)
	o.readRequired("question_revision", &item.QuestionRevision)
	o.readRequired("sort_order", &item.SortOrder)
	o.readRequired("is_required", &item.IsRequired)
	readSnapshotNumber(o, "points", &item.Points)
	item.EffectivePoints = readSnapshotPoints(o, "effective_points")
	o.readRequired("points_source", &item.PointsSource)
	var effectiveAttempts int
	if schema == 3 {
		o.readRequired("max_answer_attempts", &item.MaxAnswerAttempts)
		o.readRequired("effective_max_answer_attempts", &effectiveAttempts)
	}
	o.readRequired("data", &data)
	o.readRequired("question", &question)
	if problem := finishTestObject(o); problem != nil {
		return snapshotQuestion{}, problem
	}
	settings, problem := parseTestQuestionData(data, o.field("data"))
	if problem != nil {
		return snapshotQuestion{}, problem
	}
	item.Data = settings
	q, problem := readSnapshotQuestion(question, o.field("question"))
	if problem != nil {
		return snapshotQuestion{}, problem
	}
	if q.ID != item.QuestionID {
		return snapshotQuestion{}, invalidTestField(o.field("question_id"), "UUID вопроса и размещения не согласованы")
	}
	if q.Revision <= 0 || q.Revision != item.QuestionRevision {
		return snapshotQuestion{}, invalidTestField(o.field("question_revision"), "Неверная редакция вопроса")
	}
	if schema == 3 && effectiveAttempts != q.answerAttempts(item.MaxAnswerAttempts).EffectiveMaxAnswerAttempts {
		return snapshotQuestion{}, invalidTestField(o.field("effective_max_answer_attempts"), "Неверный лимит попыток ответа")
	}
	expected, source := snapshotPoints(item.Points, q)
	if item.PointsSource != source {
		return snapshotQuestion{}, invalidTestField(o.field("points_source"), "Неверный источник баллов")
	}
	want, valid := scaledQuestionNumber([]byte(expected), 12, 4)
	got, ok := scaledQuestionNumber([]byte(item.EffectivePoints), 12, 4)
	if !valid || !ok || got <= 0 || got != want {
		return snapshotQuestion{}, invalidTestField(o.field("effective_points"), "Неверные фактические баллы")
	}
	item.QuestionStatus = q.Status
	return q, nil
}

func readSnapshotQuestion(raw json.RawMessage, path string) (snapshotQuestion, *testError) {
	o := readQuestionObject(raw, path)
	var q snapshotQuestion
	var data json.RawMessage
	o.readRequired("id", &q.ID)
	o.readRequired("revision", &q.Revision)
	o.readRequired("code", &q.Code)
	o.readRequired("title", &q.Title)
	o.readRequired("type", &q.Type)
	o.readRequired("status", &q.Status)
	o.readRequired("content", &q.Content)
	q.DefaultPoints = readSnapshotPoints(o, "default_points")
	o.readRequired("data", &data)
	if problem := finishTestObject(o); problem != nil {
		return snapshotQuestion{}, problem
	}
	checked, problem := validateActiveQuestion(questionInput{questionFields: q.questionFields, Data: data})
	if problem != nil {
		return snapshotQuestion{}, invalidTestField(o.field(problem.Field), problem.Message)
	}
	if problem := checkSnapshotQuestionData(data, o.field("data"), q.Type, checked.SchemaVersion); problem != nil {
		return snapshotQuestion{}, problem
	}
	q.Data = checked
	return q, nil
}
