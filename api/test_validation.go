package main

import (
	"fmt"
	"math"
	"strings"
)

type testError struct {
	Code       string `json:"error"`
	Message    string `json:"message"`
	Field      string `json:"field"`
	QuestionID string `json:"question_id,omitempty"`
}

func (e *testError) Error() string { return e.Field + ": " + e.Message }

func invalidTestField(field, message string) *testError {
	return &testError{Code: "test_validation_failed", Field: field, Message: message}
}

func (e *testError) forQuestion(id string) *testError {
	if questionUUID.MatchString(id) {
		e.QuestionID = strings.ToLower(id)
	}
	return e
}

func validTestNavigation(mode string) bool {
	return mode == "sequential" || mode == "free"
}

func validTestPassingMode(mode string) bool {
	return mode == "none" || mode == "percent" || mode == "points"
}

// В версии 1 пустой процент у теста означает незавершённый порог,
// а у раздела — отсутствие условия успешности.
func (in *testInput) passingMode() string {
	if in.Data.SchemaVersion == 1 {
		return "percent"
	}
	return in.Data.PassingMode
}

func (s *testSection) passingMode() string {
	if s.Data.SchemaVersion == 1 {
		if s.PassingPercent == nil {
			return "none"
		}
		return "percent"
	}
	return s.Data.PassingMode
}

func testPercent(value testNumber) (int64, bool) {
	units, ok := scaledQuestionNumber([]byte(value), 5, 2)
	return units, ok && units >= 0 && units <= 10000
}

func testPassingPoints(value testNumber) (int64, bool) {
	units, ok := scaledQuestionNumber([]byte(value), 18, 4)
	return units, ok && units >= 0
}

const testPercentMessage = "Укажите процент от 0 до 100 с точностью до двух знаков после запятой"

func validateTestData(data testData) *testError {
	if data.SchemaVersion == 2 && !validTestPassingMode(data.PassingMode) {
		return invalidTestField("data.passing_mode", "Неизвестный режим проходного балла")
	}
	if a := data.Attempts; a != nil {
		if !validTestInteger(a.Limit) {
			return invalidTestField("data.attempts.limit", "Укажите число попыток от 1 до 2147483647")
		}
		if a.IntervalSeconds < 0 || a.IntervalSeconds > math.MaxInt32 {
			return invalidTestField("data.attempts.interval_seconds", "Укажите интервал от 0 до 2147483647 целых секунд")
		}
		if a.ResultPolicy != "best" && a.ResultPolicy != "last" {
			return invalidTestField("data.attempts.result_policy", "Неизвестное правило выбора результата")
		}
	}
	if !validTestNavigation(data.Navigation.Mode) {
		return invalidTestField("data.navigation.mode", "Неизвестный режим навигации")
	}
	switch data.DeadlinePolicy {
	case "hard", "soft", "require_full_time":
	default:
		return invalidTestField("data.deadline_policy", "Неизвестная политика времени")
	}
	return validateTestGradingScale(data.GradingScale)
}

// Отключение шкалы сохраняет её границы. Проценты по-прежнему должны
// помещаться в сотые без округления, как и проходные баллы.
func validateTestGradingScale(scale testGradingScale) *testError {
	if scale.Enabled && len(scale.Boundaries) == 0 {
		return invalidTestField(testBoundariesField, "Добавьте хотя бы одну границу шкалы")
	}
	var previous int64
	for i, boundary := range scale.Boundaries {
		path := testBoundaryPath(i)
		percent, ok := testPercent(boundary.Percent)
		if !ok {
			return invalidTestField(path+".percent", testPercentMessage)
		}
		if !scale.Enabled {
			continue
		}
		if i == 0 && percent != 0 {
			return invalidTestField(path+".percent", "Первая граница шкалы должна быть равна 0%")
		}
		if i > 0 && percent <= previous {
			return invalidTestField(path+".percent", "Границы шкалы должны строго возрастать")
		}
		if strings.TrimSpace(boundary.Grade) == "" {
			return invalidTestField(path+".grade", "Заполните название оценки")
		}
		previous = percent
	}
	return nil
}

func validTestInteger(n int) bool {
	return n > 0 && n <= math.MaxInt32
}

// Числовой порог может остаться незаполненным до публикации.
func checkTestLimits(mode string, percent, points *testNumber, seconds *int, prefix string) *testError {
	if percent != nil {
		if mode != "percent" {
			return invalidTestField(prefix+"passing_percent", "Процентный порог допустим только в режиме «В процентах»")
		}
		if _, ok := testPercent(*percent); !ok {
			return invalidTestField(prefix+"passing_percent", testPercentMessage)
		}
	}
	if points != nil {
		if mode != "points" {
			return invalidTestField(prefix+"passing_points", "Абсолютный порог допустим только в режиме «В баллах»")
		}
		if _, ok := testPassingPoints(*points); !ok {
			return invalidTestField(prefix+"passing_points", "Укажите от 0 до 99999999999999,9999 балла с точностью до 4 знаков после запятой")
		}
	}
	if seconds != nil && !validTestInteger(*seconds) {
		return invalidTestField(prefix+"time_limit_seconds", "Укажите длительность от 1 до 2147483647 целых секунд")
	}
	return nil
}

// Сохранить можно и незавершённый активный тест. Проверка не требует
// опубликованной версии и не зависит от предварительной оценки v_tests.
func validateTestInput(root *questionObject, creating bool) (*testInput, *testError) {
	in, problem := parseTestInput(root, creating)
	if problem != nil {
		return nil, problem
	}
	return validateParsedTestInput(in, creating)
}

// Проверки общие для конструктора, сохранённой карточки и снимка.
func validateParsedTestInput(in *testInput, allowEmptySections bool) (*testInput, *testError) {
	if strings.TrimSpace(in.Name) == "" {
		return nil, invalidTestField("name", "Заполните название теста")
	}
	switch in.Status {
	case "draft", "active", "closed", "archive":
	default:
		return nil, invalidTestField("status", "Неизвестный статус теста")
	}
	if in.AccessMode != "assigned" && in.AccessMode != "open" {
		return nil, invalidTestField("access_mode", "Неизвестный режим доступа")
	}
	if problem := checkTestLimits(in.passingMode(), in.PassingPercent, in.PassingPoints, in.TimeLimitSeconds, ""); problem != nil {
		return nil, problem
	}
	if days := in.CompletionPeriodDays; days != nil {
		if !validTestInteger(*days) {
			return nil, invalidTestField("completion_period_days", "Укажите срок прохождения от 1 до 2147483647 целых дней")
		}
		if in.Data.DeadlinePolicy != "hard" && in.TimeLimitSeconds == nil {
			return nil, invalidTestField("time_limit_seconds",
				"Для выбранной политики времени укажите длительность теста или уберите срок прохождения")
		}
	}
	if days := in.ResultValidityDays; days != nil && !validTestInteger(*days) {
		return nil, invalidTestField("result_validity_days", "Укажите срок действия результата от 1 до 2147483647 целых дней")
	}
	// При создании пустой состав получит раздел «Основной» с UUID от UUID теста.
	if !allowEmptySections && len(in.Sections) == 0 {
		return nil, invalidTestField("sections", "Добавьте хотя бы один раздел")
	}
	ids := make(testIDs)
	questions := make(testIDs)
	orders := make(testOrders)
	for i := range in.Sections {
		section := &in.Sections[i]
		path := fmt.Sprintf("sections[%d]", i)
		if problem := ids.add(&section.ID, path+".id", duplicateTestID); problem != nil {
			return nil, problem
		}
		if problem := orders.add(section.SortOrder, path+".sort_order"); problem != nil {
			return nil, problem
		}
		if problem := validateTestSection(section, in.Data.SchemaVersion, path, ids, questions); problem != nil {
			return nil, problem
		}
	}
	return in, nil
}

type testIDs map[string]bool

const duplicateTestID = "UUID элемента повторяется в тесте"

func (ids testIDs) add(id *string, field, duplicateMessage string) *testError {
	if !questionUUID.MatchString(*id) {
		return invalidTestField(field, "Укажите полный UUID")
	}
	*id = strings.ToLower(*id)
	if ids[*id] {
		return invalidTestField(field, duplicateMessage)
	}
	ids[*id] = true
	return nil
}

type testOrders map[int]bool

func (orders testOrders) add(order int, field string) *testError {
	if !validTestInteger(order) {
		return invalidTestField(field, "Укажите целый порядковый номер от 1 до 2147483647")
	}
	if orders[order] {
		return invalidTestField(field, "Порядковый номер повторяется")
	}
	orders[order] = true
	return nil
}

func validateTestSelection(section *testSection, path string) *testError {
	switch section.SelectionMode {
	case "all":
		if section.SelectionCount != nil {
			return invalidTestField(path+".selection_count", "Для выдачи всех вопросов оставьте размер выборки пустым")
		}
	case "random":
		if section.SelectionCount == nil || !validTestInteger(*section.SelectionCount) {
			return invalidTestField(path+".selection_count", "Укажите целый размер выборки от 1 до 2147483647")
		}
	default:
		return invalidTestField(path+".selection_mode", "Неизвестный режим выборки")
	}
	return nil
}

func validateTestSection(section *testSection, testVersion int, path string, ids, questions testIDs) *testError {
	if section.Data.SchemaVersion == 2 && testVersion != 2 {
		return invalidTestField(path+".data.schema_version", "Для настроек раздела версии 2 требуется тест версии 2")
	}
	if strings.TrimSpace(section.Name) == "" {
		return invalidTestField(path+".name", "Заполните название раздела")
	}
	if problem := validateTestSelection(section, path); problem != nil {
		return problem
	}
	if section.OrderMode != "sequential" && section.OrderMode != "random" {
		return invalidTestField(path+".order_mode", "Неизвестный порядок выдачи вопросов")
	}
	if problem := checkTestLimits(section.passingMode(), section.PassingPercent, section.PassingPoints, section.TimeLimitSeconds, path+"."); problem != nil {
		return problem
	}
	orders := make(testOrders)
	for i := range section.Items {
		item := &section.Items[i]
		itemPath := fmt.Sprintf("%s.items[%d]", path, i)
		if problem := validateTestItem(item, testVersion, itemPath, ids, questions, orders); problem != nil {
			return problem.forQuestion(item.QuestionID)
		}
	}
	return nil
}

func validateTestItem(item *testItem, testVersion int, path string, ids, questions testIDs, orders testOrders) *testError {
	if problem := ids.add(&item.ID, path+".id", duplicateTestID); problem != nil {
		return problem
	}
	if problem := questions.add(&item.QuestionID, path+".question_id", "Вопрос уже используется в тесте"); problem != nil {
		return problem
	}
	if problem := orders.add(item.SortOrder, path+".sort_order"); problem != nil {
		return problem
	}
	if limit := item.MaxAnswerAttempts; limit != nil {
		if testVersion != 2 {
			return invalidTestField(path+".max_answer_attempts", "Для индивидуального лимита попыток ответа требуется тест версии 2")
		}
		if !validTestInteger(*limit) {
			return invalidTestField(path+".max_answer_attempts", "Укажите число попыток ответа от 1 до 2147483647")
		}
	}
	if item.Points != nil {
		if units, ok := scaledQuestionNumber([]byte(*item.Points), 12, 4); !ok || units <= 0 {
			return invalidTestField(path+".points", "Укажите баллы от 0,0001 до 99999999,9999 с точностью до 4 знаков после запятой")
		}
	}
	return nil
}

type testWarning struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Как и v_tests.can_publish, предварительная оценка использует текущие
// сведения банка и не зависит от статуса теста и его публикаций.
func (card *testCard) publicationWarnings() []testWarning {
	return card.readinessWarnings(cardQuestionPoints)
}

func (in *testInput) readinessWarnings(lookup testQuestionLookup) []testWarning {
	total, sections, warnings := in.pointRanges(lookup)
	if warning := thresholdWarning(in.passingMode(), in.PassingPercent, in.PassingPoints, total.minimum, ""); warning != nil {
		if in.Data.SchemaVersion == 1 {
			// Сохраняем порядок предупреждений для незавершённых старых тестов.
			warnings = append([]testWarning{*warning}, warnings...)
		} else {
			warnings = append(warnings, *warning)
		}
	}
	for i := range in.Sections {
		s := &in.Sections[i]
		prefix := fmt.Sprintf("sections[%d].", i)
		if warning := thresholdWarning(s.passingMode(), s.PassingPercent, s.PassingPoints, sections[i].minimum, prefix); warning != nil {
			warnings = append(warnings, *warning)
		}
	}
	return warnings
}

func thresholdWarning(mode string, percent, points *testNumber, minimum int64, prefix string) *testWarning {
	if problem := checkTestLimits(mode, percent, points, nil, prefix); problem != nil {
		return &testWarning{problem.Field, problem.Message}
	}
	if mode == "percent" && percent == nil || mode == "points" && points == nil {
		message := "Не задан проходной балл теста"
		if prefix != "" {
			message = "Не задан проходной балл раздела"
		}
		return &testWarning{prefix + "passing_" + mode, message}
	}
	if points != nil && minimum > 0 {
		threshold, _ := testPassingPoints(*points)
		if threshold > minimum {
			return &testWarning{prefix + "passing_points", "Проходной балл превышает минимальную сумму баллов варианта"}
		}
	}
	return nil
}
