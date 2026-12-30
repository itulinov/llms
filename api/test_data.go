package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Входные поля отделены от сведений о сохранённой редакции и публикации.
type testInput struct {
	Code                 *string       `json:"code"`
	Name                 string        `json:"name"`
	Status               string        `json:"status"`
	AccessMode           string        `json:"access_mode"`
	PassingPercent       *testNumber   `json:"passing_percent"`
	PassingPoints        *testNumber   `json:"passing_points,omitempty"`
	TimeLimitSeconds     *int          `json:"time_limit_seconds"`
	CompletionPeriodDays *int          `json:"completion_period_days"`
	ResultValidityDays   *int          `json:"result_validity_days"`
	Data                 testData      `json:"data"`
	Sections             []testSection `json:"sections"`
}

type testCard struct {
	testInput
	ID                     string        `json:"id"`
	Revision               int64         `json:"revision"`
	SectionsCount          int64         `json:"sections_count"`
	QuestionsCount         int64         `json:"questions_count"`
	SelectedQuestionsCount int64         `json:"selected_questions_count"`
	PublishedVersion       *int          `json:"published_version"`
	PublishedAt            *time.Time    `json:"published_at"`
	HasUnpublishedChanges  bool          `json:"has_unpublished_changes"`
	HasChangedQuestions    bool          `json:"has_changed_questions"`
	ChangedQuestionsCount  int64         `json:"changed_questions_count"`
	HasArchivedQuestions   bool          `json:"has_archived_questions"`
	CanPublish             bool          `json:"can_publish"`
	Warnings               []testWarning `json:"warnings,omitempty"`
	CreatedAt              time.Time     `json:"created_at"`
	UpdatedAt              time.Time     `json:"updated_at"`
	CreatedBy              *string       `json:"created_by"`
	UpdatedBy              *string       `json:"updated_by"`
}

type testSection struct {
	ID               string          `json:"id"`
	Code             *string         `json:"code"`
	Name             string          `json:"name"`
	SortOrder        int             `json:"sort_order"`
	SelectionMode    string          `json:"selection_mode"`
	SelectionCount   *int            `json:"selection_count"`
	OrderMode        string          `json:"order_mode"`
	PassingPercent   *testNumber     `json:"passing_percent"`
	PassingPoints    *testNumber     `json:"passing_points,omitempty"`
	TimeLimitSeconds *int            `json:"time_limit_seconds"`
	Data             testSectionData `json:"data"`
	Items            []testItem      `json:"items"`
}

// Как в v_tests, считаем заданный размер выборки вместе с обязательными
// вопросами, даже если состав ещё не позволяет выдать столько вопросов.
func (s testSection) selectedCount() int {
	if s.SelectionCount != nil {
		return *s.SelectionCount
	}
	return len(s.Items)
}

type testItem struct {
	ID                string           `json:"id"`
	QuestionID        string           `json:"question_id"`
	SortOrder         int              `json:"sort_order"`
	Points            *testNumber      `json:"points"`
	MaxAnswerAttempts *int             `json:"max_answer_attempts,omitempty"`
	IsRequired        bool             `json:"is_required"`
	Data              testQuestionData `json:"data"`
	*TestQuestionInfo
}

// TestQuestionInfo заполняется только при чтении из банка вопросов.
type TestQuestionInfo struct {
	QuestionCode             *string        `json:"question_code"`
	QuestionTitle            string         `json:"question_title"`
	QuestionType             questionType   `json:"question_type"`
	QuestionStatus           questionStatus `json:"question_status"`
	QuestionRevision         int64          `json:"question_revision"`
	DefaultPoints            questionPoints `json:"default_points"`
	DefaultMaxAnswerAttempts *int           `json:"default_max_answer_attempts,omitempty"`
	EffectivePoints          questionPoints `json:"effective_points"`
	PointsSource             string         `json:"points_source"`
}

// Десятичную запись проверяем до преобразования в numeric, без float64.
// В отличие от json.Number при чтении не допускаем строки с числами.
type testNumber json.Number

func (n *testNumber) UnmarshalJSON(raw []byte) error {
	value, ok := readQuestionNumber(raw)
	if !ok {
		return errors.New("ожидается число")
	}
	*n = testNumber(value)
	return nil
}

func (n testNumber) MarshalJSON() ([]byte, error) {
	return json.Marshal(json.Number(n))
}

type testData struct {
	SchemaVersion      int              `json:"schema_version"`
	PassingMode        string           `json:"passing_mode,omitempty"`
	Attempts           *testAttempts    `json:"attempts,omitempty"`
	Description        string           `json:"description"`
	Instructions       string           `json:"instructions"`
	CompletionMessage  string           `json:"completion_message"`
	Navigation         testNavigation   `json:"navigation"`
	Display            testDisplay      `json:"display"`
	Results            testResults      `json:"results"`
	DeadlinePolicy     string           `json:"deadline_policy"`
	RequireAllSections bool             `json:"require_all_sections"`
	GradingScale       testGradingScale `json:"grading_scale"`
}

type testAttempts struct {
	Limit             int    `json:"limit"`
	AllowAfterPass    bool   `json:"allow_after_pass"`
	IntervalSeconds   int    `json:"interval_seconds"`
	ResultPolicy      string `json:"result_policy"`
	ReselectQuestions bool   `json:"reselect_questions"`
}

// У версии 1 действуют начальные правила без добавления полей в документ.
func (data testData) attemptSettings() testAttempts {
	if data.Attempts != nil {
		return *data.Attempts
	}
	return testAttempts{Limit: 1, ResultPolicy: "best", ReselectQuestions: true}
}

type testNavigation struct {
	Mode            string `json:"mode"`
	AllowBack       bool   `json:"allow_back"`
	AllowSkip       bool   `json:"allow_skip"`
	ShowQuestionMap *bool  `json:"show_question_map,omitempty"` // nil — автоматически по режиму навигации
}

type testDisplay struct {
	ShowSectionName    bool `json:"show_section_name"`
	ShowQuestionNumber bool `json:"show_question_number"`
	ShowProgress       bool `json:"show_progress"`
	ShowTimer          bool `json:"show_timer"`
}

type testResults struct {
	ShowResult         bool `json:"show_result"`
	ShowPoints         bool `json:"show_points"`
	ShowPercent        bool `json:"show_percent"`
	ShowGrade          bool `json:"show_grade"`
	ShowCorrectAnswers bool `json:"show_correct_answers"`
	ShowFeedback       bool `json:"show_feedback"`
}

type testGradingScale struct {
	Enabled    bool                `json:"enabled"`
	Boundaries []testGradeBoundary `json:"boundaries"`
}

type testGradeBoundary struct {
	Percent testNumber `json:"percent"`
	Grade   string     `json:"grade"`
}

const testBoundariesField = "data.grading_scale.boundaries"

func testBoundaryPath(index int) string {
	return fmt.Sprintf("%s[%d]", testBoundariesField, index)
}

type testSectionData struct {
	SchemaVersion int                     `json:"schema_version"`
	PassingMode   string                  `json:"passing_mode,omitempty"`
	Instructions  string                  `json:"instructions"`
	Navigation    testNavigationOverrides `json:"navigation"`
}

// nil означает наследование. Явный false не заменяем настройкой теста.
type testNavigationOverrides struct {
	Mode            *string `json:"mode"`
	AllowBack       *bool   `json:"allow_back"`
	AllowSkip       *bool   `json:"allow_skip"`
	ShowQuestionMap *bool   `json:"show_question_map,omitempty"`
}

// Дополнительные параметры размещения не интерпретируем. Храним исходные
// значения, включая вложенные объекты и числа произвольной точности.
type testQuestionData map[string]json.RawMessage

func defaultTestData() testData {
	return testData{
		SchemaVersion:  1,
		Navigation:     testNavigation{Mode: "sequential", AllowBack: true, AllowSkip: true},
		Display:        testDisplay{ShowSectionName: true, ShowQuestionNumber: true, ShowProgress: true, ShowTimer: true},
		Results:        testResults{ShowResult: true, ShowPoints: true, ShowPercent: true, ShowGrade: true},
		DeadlinePolicy: "hard",
		GradingScale:   testGradingScale{Boundaries: []testGradeBoundary{}},
	}
}

// Используем тот же строгий разбор полей, что и в банке вопросов. Проверяем
// версию до остальных полей, чтобы не трактовать новый формат как версию 1.
func readTestDocument(raw json.RawMessage, path string, maxVersion int) (*questionObject, int, *testError) {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, 0, invalidTestField(path, "Некорректный документ JSON")
	}
	o := readQuestionObject(raw, path)
	var version int
	o.read("schema_version", &version)
	if o.problem != nil {
		return nil, 0, invalidTestField(o.problem.Field, o.problem.Message)
	}
	if version < 1 || version > maxVersion {
		return nil, 0, &testError{
			Code: "test_unsupported_schema_version", Field: path + ".schema_version",
			Message: "Версия документа конструктора не поддерживается",
		}
	}
	return o, version, nil
}

func finishTestObject(o *questionObject) *testError {
	if o.problem != nil {
		return invalidTestField(o.problem.Field, o.problem.Message)
	}
	for key := range o.fields {
		return invalidTestField(o.field(key), "Неизвестное поле конструктора")
	}
	return nil
}

func (data *testData) readAttempts(raw json.RawMessage) *testError {
	settings := data.attemptSettings()
	a := readQuestionObject(raw, "data.attempts")
	a.read("limit", &settings.Limit)
	a.read("allow_after_pass", &settings.AllowAfterPass)
	a.read("interval_seconds", &settings.IntervalSeconds)
	a.read("result_policy", &settings.ResultPolicy)
	a.read("reselect_questions", &settings.ReselectQuestions)
	if problem := finishTestObject(a); problem != nil {
		return problem
	}
	data.Attempts = &settings
	return nil
}

func parseTestData(raw json.RawMessage) (*testData, *testError) {
	root, version, problem := readTestDocument(raw, "data", 2)
	if problem != nil {
		return nil, problem
	}
	data := defaultTestData()
	data.SchemaVersion = version
	var attempts, navigation, display, results, scale json.RawMessage
	if version == 2 {
		root.readRequired("passing_mode", &data.PassingMode)
		root.read("attempts", &attempts)
	}
	root.read("description", &data.Description)
	root.read("instructions", &data.Instructions)
	root.read("completion_message", &data.CompletionMessage)
	root.read("navigation", &navigation)
	root.read("display", &display)
	root.read("results", &results)
	root.read("deadline_policy", &data.DeadlinePolicy)
	root.read("require_all_sections", &data.RequireAllSections)
	root.read("grading_scale", &scale)
	if problem := finishTestObject(root); problem != nil {
		return nil, problem
	}

	n := readQuestionObject(navigation, "data.navigation")
	n.read("mode", &data.Navigation.Mode)
	n.read("allow_back", &data.Navigation.AllowBack)
	n.read("allow_skip", &data.Navigation.AllowSkip)
	if version == 2 {
		readTestNullable(n, "show_question_map", &data.Navigation.ShowQuestionMap)
		if problem := data.readAttempts(attempts); problem != nil {
			return nil, problem
		}
	}
	d := readQuestionObject(display, "data.display")
	d.read("show_section_name", &data.Display.ShowSectionName)
	d.read("show_question_number", &data.Display.ShowQuestionNumber)
	d.read("show_progress", &data.Display.ShowProgress)
	d.read("show_timer", &data.Display.ShowTimer)
	r := readQuestionObject(results, "data.results")
	r.read("show_result", &data.Results.ShowResult)
	r.read("show_points", &data.Results.ShowPoints)
	r.read("show_percent", &data.Results.ShowPercent)
	r.read("show_grade", &data.Results.ShowGrade)
	r.read("show_correct_answers", &data.Results.ShowCorrectAnswers)
	r.read("show_feedback", &data.Results.ShowFeedback)
	g := readQuestionObject(scale, "data.grading_scale")
	var boundaries []json.RawMessage
	g.read("enabled", &data.GradingScale.Enabled)
	g.read("boundaries", &boundaries)
	for _, o := range []*questionObject{n, d, r, g} {
		if problem := finishTestObject(o); problem != nil {
			return nil, problem
		}
	}
	for i, rawBoundary := range boundaries {
		var boundary testGradeBoundary
		b := readQuestionObject(rawBoundary, testBoundaryPath(i))
		b.readRequired("percent", &boundary.Percent)
		b.readRequired("grade", &boundary.Grade)
		if problem := finishTestObject(b); problem != nil {
			return nil, problem
		}
		data.GradingScale.Boundaries = append(data.GradingScale.Boundaries, boundary)
	}
	if problem := validateTestData(data); problem != nil {
		return nil, problem
	}
	return &data, nil
}

func parseTestSectionData(raw json.RawMessage, path string) (*testSectionData, *testError) {
	root, version, problem := readTestDocument(raw, path, 2)
	if problem != nil {
		return nil, problem
	}
	data := testSectionData{SchemaVersion: version}
	if version == 2 {
		root.readRequired("passing_mode", &data.PassingMode)
	}
	var navigation json.RawMessage
	root.read("instructions", &data.Instructions)
	root.read("navigation", &navigation)
	if problem := finishTestObject(root); problem != nil {
		return nil, problem
	}
	n := readQuestionObject(navigation, path+".navigation")
	readTestNullable(n, "mode", &data.Navigation.Mode)
	readTestNullable(n, "allow_back", &data.Navigation.AllowBack)
	readTestNullable(n, "allow_skip", &data.Navigation.AllowSkip)
	if version == 2 {
		readTestNullable(n, "show_question_map", &data.Navigation.ShowQuestionMap)
	}
	if problem := finishTestObject(n); problem != nil {
		return nil, problem
	}
	if mode := data.Navigation.Mode; mode != nil && !validTestNavigation(*mode) {
		return nil, invalidTestField(n.field("mode"), "Неизвестный режим навигации")
	}
	if version == 2 && !validTestPassingMode(data.PassingMode) {
		return nil, invalidTestField(root.field("passing_mode"), "Неизвестный режим проходного балла")
	}
	return &data, nil
}

func readTestNullable[T any](o *questionObject, key string, target **T) {
	if string(o.fields[key]) == "null" {
		delete(o.fields, key)
		*target = nil
		return
	}
	o.read(key, target)
}

const testParameterNullChar = "Нулевой символ в параметрах размещения недопустим"

func parseTestQuestionData(raw json.RawMessage, path string) (testQuestionData, *testError) {
	root, _, problem := readTestDocument(raw, path, 1)
	if problem != nil {
		return nil, problem
	}
	for key, value := range root.fields {
		if strings.ContainsRune(key, 0) {
			return nil, invalidTestField(path, testParameterNullChar)
		}
		if !bytes.Contains(value, []byte("{")) && !bytes.Contains(value, []byte(`\u0000`)) {
			continue
		}
		d := json.NewDecoder(bytes.NewReader(value))
		d.UseNumber()
		if problem := checkTestParameter(d, path); problem != nil {
			return nil, problem
		}
	}
	root.fields["schema_version"] = json.RawMessage("1")
	return root.fields, nil
}

// JSONB оставляет только последнее значение повторяющегося ключа. Проверяем
// вложенные объекты за один проход, сохраняя исходный RawMessage для записи.
func checkTestParameter(d *json.Decoder, path string) *testError {
	token, err := d.Token()
	if err != nil {
		return invalidTestField(path, "Некорректный параметр размещения")
	}
	switch token {
	case json.Delim('{'), json.Delim('['):
		keys := make(map[string]bool)
		for d.More() {
			if token == json.Delim('{') {
				name, err := d.Token()
				key, ok := name.(string)
				if err != nil || !ok {
					return invalidTestField(path, "Некорректный ключ параметра размещения")
				}
				if strings.ContainsRune(key, 0) {
					return invalidTestField(path, testParameterNullChar)
				}
				if keys[key] {
					return invalidTestField(path, "Ключ параметра размещения указан несколько раз")
				}
				keys[key] = true
			}
			if problem := checkTestParameter(d, path); problem != nil {
				return problem
			}
		}
		_, err = d.Token()
		if err != nil {
			return invalidTestField(path, "Некорректный параметр размещения")
		}
	default:
		if text, ok := token.(string); ok && strings.ContainsRune(text, 0) {
			return invalidTestField(path, testParameterNullChar)
		}
	}
	return nil
}

// В PUT сначала извлекаем revision, а остальные поля разбираем после
// проверки редакции и сохранённых документов под блокировкой теста.
func readTestRoot(raw json.RawMessage) *questionObject {
	if !utf8.Valid(raw) || !json.Valid(raw) || bytes.TrimSpace(raw)[0] != '{' {
		return &questionObject{problem: invalidQuestionField("body", "Ожидается один объект JSON")}
	}
	return readQuestionObject(raw, "")
}

// Разбираем только редактируемые поля. Статус вопроса, вычисляемые баллы
// и сведения о публикации не могут поступить из документа администратора.
func parseTestInput(root *questionObject, creating bool) (*testInput, *testError) {
	var in testInput
	var data json.RawMessage
	var sections []json.RawMessage
	if creating {
		in.Status, in.AccessMode = "draft", "assigned"
		data = json.RawMessage(`{"schema_version":1}`)
	}
	root.read("code", &in.Code)
	root.read("name", &in.Name)
	root.read("status", &in.Status)
	root.read("access_mode", &in.AccessMode)
	readTestNullable(root, "passing_percent", &in.PassingPercent)
	readTestNullable(root, "passing_points", &in.PassingPoints)
	root.read("time_limit_seconds", &in.TimeLimitSeconds)
	root.read("completion_period_days", &in.CompletionPeriodDays)
	root.read("result_validity_days", &in.ResultValidityDays)
	if creating {
		root.read("data", &data)
	} else {
		root.readRequired("data", &data)
	}
	root.read("sections", &sections)
	if problem := finishTestObject(root); problem != nil {
		return nil, problem
	}
	settings, problem := parseTestData(data)
	if problem != nil {
		return nil, problem
	}
	in.Data = *settings
	in.Sections = make([]testSection, len(sections))
	for i, section := range sections {
		if problem := readTestSection(section, fmt.Sprintf("sections[%d]", i), &in.Sections[i]); problem != nil {
			return nil, problem
		}
	}
	return &in, nil
}

func readTestSection(raw json.RawMessage, path string, section *testSection) *testError {
	o := readQuestionObject(raw, path)
	var data json.RawMessage
	var items []json.RawMessage
	o.read("id", &section.ID)
	o.read("code", &section.Code)
	o.read("name", &section.Name)
	o.read("sort_order", &section.SortOrder)
	o.read("selection_mode", &section.SelectionMode)
	o.read("selection_count", &section.SelectionCount)
	o.read("order_mode", &section.OrderMode)
	readTestNullable(o, "passing_percent", &section.PassingPercent)
	readTestNullable(o, "passing_points", &section.PassingPoints)
	o.read("time_limit_seconds", &section.TimeLimitSeconds)
	o.readRequired("data", &data)
	o.read("items", &items)
	if problem := finishTestObject(o); problem != nil {
		return problem
	}
	settings, problem := parseTestSectionData(data, o.field("data"))
	if problem != nil {
		return problem
	}
	section.Data = *settings
	section.Items = make([]testItem, len(items))
	for i, item := range items {
		if problem := readTestItem(item, fmt.Sprintf("%s.items[%d]", path, i), &section.Items[i]); problem != nil {
			return problem
		}
	}
	return nil
}

func readTestItem(raw json.RawMessage, path string, item *testItem) *testError {
	o := readQuestionObject(raw, path)
	var data json.RawMessage
	o.read("id", &item.ID)
	o.read("question_id", &item.QuestionID)
	o.read("sort_order", &item.SortOrder)
	readTestNullable(o, "points", &item.Points)
	o.read("max_answer_attempts", &item.MaxAnswerAttempts)
	o.read("is_required", &item.IsRequired)
	o.readRequired("data", &data)
	if problem := finishTestObject(o); problem != nil {
		return problem
	}
	settings, problem := parseTestQuestionData(data, o.field("data"))
	if problem != nil {
		return problem
	}
	item.Data = settings
	return nil
}
