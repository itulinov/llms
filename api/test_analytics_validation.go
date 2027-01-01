package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // В минимальном образе API нет системной базы IANA.
	"unicode/utf8"
)

const (
	analyticsListLimit   = 100
	analyticsBoundsLimit = 51 // До 50 интервалов между соседними границами.
)

// В отличие от команд записи чтению не нужен Idempotency-Key.
// Поля, не прочитанные для конкретного маршрута и отчёта, запрещены.
func readAnalyticsRequest(r *http.Request) (analyticsRequest, *analyticsError) {
	var raw json.RawMessage
	if !isTestAnalytics(r) || r.URL.RawQuery != "" {
		return analyticsRequest{}, &analyticsError{analyticsValidationFailed, "query", "Параметры аналитики передавайте в теле запроса"}
	}
	if decode(r, &raw) != nil {
		return analyticsRequest{}, &analyticsError{analyticsValidationFailed, "body", "Ожидается один объект JSON"}
	}
	o := analyticsFields{readTestRoot(raw)}
	var in analyticsRequest
	in.read(o, r.URL.EscapedPath())
	if p := o.finish(); p != nil {
		return analyticsRequest{}, &analyticsError{analyticsValidationFailed, p.Field, p.Message}
	}
	return in, nil
}

type analyticsFields struct{ *questionObject }

func (o analyticsFields) reject(key, message string) {
	if o.problem == nil {
		o.problem = invalidQuestionField(o.field(key), message)
	}
}

func (o analyticsFields) finish() *questionError {
	if o.problem == nil {
		for key := range o.fields {
			o.reject(key, "Неизвестное или недоступное поле аналитики")
			break
		}
	}
	return o.problem
}

func (o analyticsFields) object(key string, required bool, read func(analyticsFields)) {
	var raw json.RawMessage
	if required {
		o.readRequired(key, &raw)
	} else {
		o.read(key, &raw)
	}
	if o.problem != nil || raw == nil {
		return
	}
	child := analyticsFields{readQuestionObject(raw, o.field(key))}
	if child.problem == nil {
		read(child)
	}
	o.problem = child.finish()
}

func (o analyticsFields) choice(key, fallback string, allowed ...string) string {
	if _, exists := o.fields[key]; !exists {
		return fallback
	}
	return o.requiredChoice(key, allowed...)
}

func (o analyticsFields) requiredChoice(key string, allowed ...string) string {
	var value string
	o.readRequired(key, &value)
	if !slices.Contains(allowed, value) {
		o.reject(key, "Недопустимое значение для выбранного отчёта")
	}
	return value
}

func (in *analyticsRequest) read(o analyticsFields, path string) {
	options, export := path == analyticsOptionsPath, path == analyticsExportPath
	if path == analyticsSummaryPath {
		in.Report = analyticsSummary
		o.read("report", &in.Report)
		if in.Report != analyticsSummary {
			o.reject("report", "Ожидается сводка")
		}
	} else {
		o.readRequired("report", &in.Report)
	}
	rules, ok := in.Report.rules()
	if !ok || path == analyticsReportPath && in.Report == analyticsSummary {
		o.reject("report", "Неизвестный отчёт")
		return
	}
	if options {
		switch in.Report {
		case analyticsTests, analyticsPublications, analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions, analyticsSections, analyticsQuestions:
		default:
			o.reject("report", "Нет справочника для этого отчёта")
			return
		}
		rules.filters = 0
		o.read("q", &in.Q)
		in.Q = strings.TrimSpace(in.Q)
		if utf8.RuneCountInString(in.Q) > 200 {
			o.reject("q", "Укажите не более 200 символов")
		}
	}
	o.object("period", !options, func(p analyticsFields) {
		in.Period = &analyticsPeriod{Basis: p.requiredChoice("basis", rules.bases...)}
		in.Period.From, in.Period.To = p.interval()
	})
	if in.Period != nil {
		o.readRequired("timezone", &in.Timezone)
		if !validAnalyticsZone(in.Timezone) {
			o.reject("timezone", "Укажите часовой пояс IANA")
		}
	}
	if in.Report == analyticsSummary || in.Report == analyticsDynamics {
		in.Interval = o.choice("interval", "day", "day", "week", "month", "quarter", "year")
	}
	if !options && len(rules.groups) > 0 {
		in.GroupBy = o.choice("group_by", rules.groups[0], rules.groups...)
	}
	if rules.filters&filterQuestions != 0 {
		scope := "credited"
		if in.Report == analyticsAttempts {
			scope = "all_completed"
		}
		in.AttemptScope = o.choice("attempt_scope", scope, "credited", "all_completed")
	}
	o.object("filters", false, func(f analyticsFields) { in.Filters.read(f, rules.filters) })
	if o.problem != nil {
		return
	}
	in.checkFilters(o)
	_, hasPart := o.fields["detail_part"]
	details := path == analyticsDetailsPath || export && hasPart
	if details && in.Report == analyticsSummary {
		in.GroupBy = o.choice("group_by", "", "interval", "status", "outcome", "percent_bin", "duration_bin", "attempt_number", "tests", "publications", "organizations", "subdivisions")
		rules.metrics = slices.Concat(rules.metrics, []analyticsMetricID{"passed", "percent_count", "percent_rate", "duration_count", "duration_rate"})
	}
	if details || in.Report == analyticsDynamics {
		o.readRequired("metric", &in.Metric)
		if !slices.Contains(rules.metrics, in.Metric) || !in.metricAvailable(in.Metric) {
			o.reject("metric", "Показатель недоступен для выбранных условий")
		}
	}
	if details {
		in.DetailPart = o.requiredChoice("detail_part", "records", "numerator", "denominator")
		if in.DetailPart != "records" && !in.Metric.isRatio() {
			o.reject("detail_part", "Для этого показателя доступны только исходные записи")
		}
		o.object("selection", false, in.readSelection)
		if in.Report == analyticsSummary && in.GroupBy != "" && in.Selection == nil {
			o.reject("selection", "Выберите точку диаграммы")
		}
		if in.Report == analyticsDynamics || in.Report == analyticsSummary && (in.GroupBy == "" || in.GroupBy == "interval") ||
			in.Report == analyticsPublications && slices.Contains(publicationChanges, in.Metric) ||
			(in.Report == analyticsAttempts || in.grouped()) && slices.Contains([]analyticsMetricID{"average_change", "improved", "worsened", "unchanged"}, in.Metric) {
			in.ComparisonSide = o.choice("comparison_side", "", "current", "previous")
		}
	}
	if details || !options && in.Report != analyticsSummary {
		o.object("sort", false, func(s analyticsFields) {
			in.Sort = &analyticsSort{}
			s.readRequired("field", &in.Sort.Field)
			if !in.canSort(in.Sort.Field, rules, details) {
				s.reject("field", "Недоступное поле сортировки")
			}
			in.Sort.Direction = s.requiredChoice("direction", "asc", "desc")
		})
	}
	if export {
		in.Format = o.requiredChoice("format", "csv", "xlsx", "pdf")
		o.read("include_personal_data", &in.IncludePersonalData)
		if !in.IncludePersonalData && (in.Report == analyticsEmployees || details) {
			o.reject("include_personal_data", "Подтвердите выгрузку персональных данных")
		}
	} else if path != analyticsSummaryPath {
		in.Limit = 50
		o.read("limit", &in.Limit)
		o.read("offset", &in.Offset)
		if in.Limit < 1 || in.Limit > 100 {
			o.reject("limit", "Укажите размер страницы от 1 до 100")
		}
		if in.Offset < 0 {
			o.reject("offset", "Смещение должно быть неотрицательным")
		}
	}
}

func validAnalyticsZone(zone string) bool {
	if zone == "" || zone == "Local" || len(zone) > 128 || strings.HasPrefix(zone, "posix/") || strings.HasPrefix(zone, "right/") {
		return false
	}
	_, err := time.LoadLocation(zone)
	return err == nil
}

func (o analyticsFields) date(key string, required bool) *time.Time {
	var value string
	if required {
		o.readRequired(key, &value)
	} else if _, ok := o.fields[key]; ok {
		o.read(key, &value)
	} else {
		return nil
	}
	at, p := parseAssignmentDate(key, value)
	if p != nil {
		o.reject(key, p.Message)
	}
	return at
}

func (o analyticsFields) interval() (time.Time, time.Time) {
	from, to := o.date("from", true), o.date("to", true)
	if from == nil || to == nil {
		return time.Time{}, time.Time{}
	}
	if !from.Before(*to) {
		o.reject("to", "Конец периода должен быть позже начала")
	}
	return *from, *to
}

func (o analyticsFields) dateRange(key string) *analyticsDateRange {
	var result *analyticsDateRange
	o.object(key, false, func(d analyticsFields) {
		result = &analyticsDateRange{d.date("from", false), d.date("to", false)}
		if d.problem == nil && result.From == nil && result.To == nil {
			d.problem = invalidQuestionField(d.path, "Укажите хотя бы одну границу")
		} else if result.From != nil && result.To != nil && !result.From.Before(*result.To) {
			d.reject("to", "Конец периода должен быть позже начала")
		}
	})
	return result
}

func (o analyticsFields) ids(key string) []string {
	if _, ok := o.fields[key]; !ok {
		return nil
	}
	fields := assignmentFields{questionObject: o.questionObject}
	values := fields.ids(key)
	if p := fields.invalid; p != nil {
		o.reject(p.Field, p.Message)
	} else if len(values) == 0 || len(values) > analyticsListLimit {
		o.reject(key, "Укажите от 1 до 100 различных UUID")
	}
	return values
}

func (o analyticsFields) list(key string, allowed ...string) []string {
	if _, ok := o.fields[key]; !ok {
		return nil
	}
	var values []string
	o.read(key, &values)
	for i, v := range values {
		if strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) || len(allowed) > 0 && !slices.Contains(allowed, v) {
			o.reject(fmt.Sprintf("%s[%d]", key, i), "Недопустимое значение фильтра")
			return nil
		}
	}
	slices.Sort(values)
	values = slices.Compact(values)
	if len(values) == 0 || len(values) > analyticsListLimit {
		o.reject(key, "Укажите от 1 до 100 различных значений")
	}
	return values
}

func (o analyticsFields) numberRange(key string, scale func(testNumber) (int64, bool)) *analyticsRange {
	var result *analyticsRange
	o.object(key, false, func(d analyticsFields) {
		result = &analyticsRange{}
		d.read("min", &result.Min)
		d.read("max", &result.Max)
		if d.problem != nil {
			return
		}
		if result.Min == nil && result.Max == nil {
			d.problem = invalidQuestionField(d.path, "Укажите хотя бы одну границу")
			return
		}
		var lower int64
		if result.Min != nil {
			n, ok := scale(*result.Min)
			if !ok {
				d.reject("min", "Недопустимое значение или точность нижней границы")
			}
			lower = n
		}
		if result.Max != nil {
			n, ok := scale(*result.Max)
			if !ok || n < lower {
				d.reject("max", "Проверьте значение, точность и порядок границ")
			}
		}
	})
	return result
}

func analyticsSeconds(value testNumber) (int64, bool) {
	n, ok := scaledQuestionNumber([]byte(value), 18, 6)
	return n, ok && n >= 0
}

func analyticsAttemptNumber(value testNumber) (int64, bool) {
	n, ok := scaledQuestionNumber([]byte(value), 10, 0)
	return n, ok && validTestInteger(int(n))
}

// Не сортируем границы и не удаляем повторы, иначе изменятся номера
// интервалов, на которые ссылается детализация.
func readAnalyticsBounds[T any](o analyticsFields, key string, values *[]T, scale func(T) (int64, bool)) {
	if _, ok := o.fields[key]; !ok {
		return
	}
	o.read(key, values)
	if len(*values) < 2 || len(*values) > analyticsBoundsLimit {
		o.reject(key, "Укажите от 2 до 51 границы")
		return
	}
	var previous int64
	for i, v := range *values {
		n, ok := scale(v)
		if !ok || i > 0 && n <= previous {
			o.reject(fmt.Sprintf("%s[%d]", key, i), "Укажите допустимые границы в строго возрастающем порядке")
			return
		}
		previous = n
	}
}

var (
	analyticsStatuses     = []string{"assigned", "in_progress", "completed", "expired", "cancelled"}
	analyticsAvailability = []string{"waiting_start", "available", "in_progress", "waiting_next_attempt", "next_attempt_available", "window_closed", "completed", "cancelled"}
	analyticsSources      = []string{"manual", "self", "adaptation", "course", "learning_program", "assessment", "rule", "schedule", "api"}
	analyticsIssuance     = []string{"primary", "repeat", "unknown"}
	analyticsOutcomes     = []string{"passed", "failed", "diagnostic"}
	analyticsValidity     = []string{"current", "expired", "invalidated"}
	analyticsReasons      = []string{"submitted", "timeout", "deadline"}
	analyticsEventTypes   = []string{"submitted", "cleared", "legacy"}
)

func (f *analyticsFilters) read(o analyticsFields, set analyticsFilterSet) {
	f.TestIDs = o.ids("test_ids")
	f.TestVersionIDs = o.ids("test_version_ids")
	f.CollaboratorIDs = o.ids("collaborator_ids")
	f.OrgIDs = o.ids("org_ids")
	f.SubdivisionIDs = o.ids("subdivision_ids")
	f.PositionIDs = o.ids("position_ids")
	missing := []string{"org_id", "subdivision_id", "position_id"}
	if set&filterResults != 0 {
		missing = append(missing, "grade")
	}
	f.Missing = o.list("missing", missing...)
	f.StaffSources = o.list("staff_sources", "snapshot", "current")
	f.SourceTypes = o.list("source_types", analyticsSources...)
	f.CreationMethods = o.list("creation_methods", "manual", "automatic", "self", "api")
	f.CreationActions = o.list("creation_actions", "create", "bulk_create", "reassign", "self_assign")
	f.CreationOperationIDs = o.ids("creation_operation_ids")
	f.Issuance = o.list("issuance", analyticsIssuance...)
	if set&filterAssignments != 0 {
		f.Statuses = o.list("statuses", analyticsStatuses...)
		o.read("started", &f.Started)
		o.read("active", &f.Active)
		f.Availability = o.list("availability", analyticsAvailability...)
		f.AvailableFrom = o.dateRange("available_from")
		o.read("open", &f.Open)
		o.read("unfinished", &f.Unfinished)
		o.read("overdue_unstarted", &f.OverdueUnstarted)
		o.read("after_due", &f.AfterDue)
		f.DeadlinePolicies = o.list("deadline_policies", "hard", "soft", "require_full_time")
	}
	if set&(filterAssignments|filterAttemptDue) != 0 {
		f.DueAt = o.dateRange("due_at")
		o.read("has_due", &f.HasDue)
		if f.HasDue != nil && !*f.HasDue && f.DueAt != nil {
			o.reject("due_at", "Диапазон срока требует назначения со сроком")
		}
	}
	if set&filterResults != 0 {
		f.Outcomes = o.list("outcomes", analyticsOutcomes...)
		f.Validity = o.choice("validity", "", analyticsValidity...)
		f.Score = o.numberRange("score", testPassingPoints)
		f.Percent = o.numberRange("percent", testPercent)
		f.Grades = o.list("grades")
		f.DurationSeconds = o.numberRange("duration_seconds", analyticsSeconds)
		f.AttemptCount = o.numberRange("attempt_count", analyticsAttemptNumber)
		f.ResultPolicies = o.list("result_policies", "best", "last")
		o.read("has_retry", &f.HasRetry)
		o.read("legacy", &f.Legacy)
	}
	if set&filterAttempts != 0 {
		f.AttemptNumber = o.numberRange("attempt_number", analyticsAttemptNumber)
		o.read("credited", &f.Credited)
		f.FinishReasons = o.list("finish_reasons", analyticsReasons...)
	}
	if set&filterQuestions != 0 {
		f.QuestionIDs = o.ids("question_ids")
		if _, ok := o.fields["question_revision"]; ok {
			o.read("question_revision", &f.QuestionRevision)
			if len(f.QuestionIDs) != 1 || f.QuestionRevision <= 0 {
				o.reject("question_revision", "Укажите один вопрос и положительный номер редакции")
			}
		}
		f.QuestionTypes = o.list("question_types", string(questionMultipleChoice), string(questionMultipleResponse),
			string(questionGapFill), string(questionNumerical), string(questionMatchItem), string(questionOrder))
		f.SectionIDs = o.ids("section_ids")
		f.ItemIDs = o.ids("item_ids")
		f.Correctness = o.list("correctness", "correct", "incorrect", "ungraded")
		o.read("skipped", &f.Skipped)
		o.read("not_opened", &f.NotOpened)
		o.read("cleared", &f.Cleared)
		o.read("time_expired", &f.TimeExpired)
	}
	if set&filterDifficulty != 0 {
		f.Difficulty = o.numberRange("difficulty", testPercent)
		if _, ok := o.fields["min_sample"]; ok {
			o.read("min_sample", &f.MinSample)
			if !validTestInteger(f.MinSample) {
				o.reject("min_sample", "Укажите положительный размер выборки")
			}
		}
	}
	if set&filterEvents != 0 {
		f.EventTypes = o.list("event_types", analyticsEventTypes...)
	}
	if set&filterPercentBounds != 0 {
		readAnalyticsBounds(o, "percent_bounds", &f.PercentBounds, testPercent)
	}
	if set&filterNumericBounds != 0 {
		readAnalyticsBounds(o, "numeric_bounds", &f.NumericBounds, func(v questionDecimal) (int64, bool) { return int64(v), true })
	}
}

func (in *analyticsRequest) checkFilters(o analyticsFields) {
	f := &in.Filters
	if in.Period != nil {
		switch in.Period.Basis {
		case "invalidated_at":
			if f.Validity != "" && f.Validity != "invalidated" {
				o.reject("filters.validity", "Для периода аннулирования выберите аннулированные результаты")
			}
			f.Validity = "invalidated"
		case "due_at":
			if f.HasDue != nil && !*f.HasDue {
				o.reject("filters.has_due", "У назначения без срока нет даты истечения")
			}
		}
	}
	if in.AttemptScope == "credited" && f.Credited != nil && !*f.Credited {
		o.reject("filters.credited", "Для незасчитанных попыток выберите все завершённые попытки")
	}
	if in.Report == analyticsDistribution {
		if len(f.QuestionIDs) != 1 {
			o.reject("filters.question_ids", "Для распределения выберите один вопрос")
		}
		if f.QuestionRevision == 0 {
			o.reject("filters.question_revision", "Для распределения выберите одну редакцию вопроса")
		}
		if len(f.QuestionTypes) > 1 {
			o.reject("filters.question_types", "У редакции может быть только один тип")
		}
		if len(f.NumericBounds) > 0 && !slices.Equal(f.QuestionTypes, []string{string(questionNumerical)}) {
			o.reject("filters.numeric_bounds", "Укажите числовой тип вопроса для границ распределения")
		}
	}
}

func (id analyticsMetricID) isRatio() bool {
	return strings.HasSuffix(string(id), "_rate") || id == "difficulty" || id == "weighted_percent"
}

// Эта проверка общая для выдачи метрик, сортировки и детализации.
// Фильтрация числителя не должна превращать долю в безусловные 100%.
func (in *analyticsRequest) metricAvailable(id analyticsMetricID) bool {
	f := &in.Filters
	if in.grouped() && (id == "attempt_count" || id == "finish_reason_rate") {
		return false
	}
	if in.Report == analyticsDistribution && len(f.QuestionTypes) == 1 {
		kind := questionType(f.QuestionTypes[0])
		switch id {
		case "choices", "choice_rate":
			return kind == questionMultipleChoice || kind == questionMultipleResponse || kind == questionMatchItem || kind == questionOrder
		case "average_choices":
			return kind == questionMultipleResponse
		case "average_position":
			return kind == questionOrder
		case "bin_count", "bin_rate":
			return kind == questionGapFill || kind == questionNumerical || kind == questionMultipleResponse
		case "min_value", "max_value", "average_value", "median_value":
			return kind == questionNumerical
		case "correct", "incorrect", "ungraded":
			return kind == questionGapFill
		}
	}
	switch id {
	case "passed_rate", "failed_rate", "passed_rate_change", "first_passed_rate", "retry_passed_rate":
		return len(f.Outcomes) == 0 || slices.Contains(f.Outcomes, "passed") && slices.Contains(f.Outcomes, "failed")
	case "diagnostic_rate":
		return len(f.Outcomes) == 0 || len(f.Outcomes) == len(analyticsOutcomes)
	case "grade_rate":
		return len(f.Grades) == 0 && !slices.Contains(f.Missing, "grade")
	case "invalidated_rate":
		return in.Period.Basis != "invalidated_at"
	case "completed_rate", "unfinished_rate", "started_rate", "cancelled_rate", "participant_rate", "missed_deadline_rate":
		cohort := in.Period.Basis == "assigned_at" || id == "missed_deadline_rate" && in.Period.Basis == "due_at"
		return cohort && len(f.Statuses) == 0 && len(f.Availability) == 0 &&
			f.Open == nil && f.Unfinished == nil && f.Started == nil && f.Active == nil && f.AfterDue == nil && f.OverdueUnstarted == nil
	case "reassigned_rate":
		return len(f.Issuance) == 0
	case "retried_rate":
		return f.HasRetry == nil && f.AttemptCount == nil
	case "finish_reason_rate":
		return len(f.FinishReasons) == 0
	case "difficulty", "correct_graded_rate", "correct_total_rate", "correct_answered_rate", "corrected_rate":
		return len(f.Correctness) == 0
	case "answered_rate", "skipped_rate":
		return f.Skipped == nil && f.NotOpened == nil && f.Cleared == nil && len(f.Correctness) == 0
	case "not_opened_rate":
		return f.NotOpened == nil
	case "time_expired_rate":
		return f.TimeExpired == nil
	}
	return true
}

// Для распределений числитель определяется ключом строки отчёта.
// Детализация знаменателя может запрашиваться и без выбранного диапазона.
func (in *analyticsRequest) metricColumn(id analyticsMetricID) bool {
	if in.Report == analyticsResults || in.Report == analyticsAttempts || in.grouped() {
		switch id {
		case "percent_count", "percent_rate":
			return in.GroupBy == "percent_bin"
		case "duration_count", "duration_rate":
			return in.GroupBy == "duration_bin"
		case "grade_rate":
			return in.GroupBy == "grade" && in.metricAvailable(id)
		case "finish_reason_rate":
			return in.GroupBy == "finish_reason" && in.metricAvailable(id)
		}
	}
	return in.metricAvailable(id)
}

func (in *analyticsRequest) canSort(field string, rules analyticsRules, details bool) bool {
	if !details {
		switch field {
		case "name":
			return slices.Contains([]analyticsReport{analyticsTests, analyticsPublications, analyticsEmployees, analyticsOrganizations,
				analyticsSubdivisions, analyticsPositions, analyticsQuestions, analyticsSections}, in.Report)
		case "version", "published_at":
			return in.Report == analyticsPublications
		case "from":
			return in.Report == analyticsDynamics
		}
		id := analyticsMetricID(field)
		if in.Report == analyticsDynamics && field != in.GroupBy && id != in.Metric {
			return false
		}
		return field == in.GroupBy || slices.Contains(rules.metrics, id) && in.metricColumn(id)
	}
	switch field {
	case "value", "assigned_at":
		return true
	case "score", "score_percent", "duration_seconds", "finished_at":
		return rules.filters&filterResults != 0
	case "attempt_number", "started_at":
		return rules.filters&filterAttempts != 0
	case "position":
		return in.Report == analyticsQuestions || in.Report == analyticsDistribution || in.Report == analyticsEvents
	case "sequence_number":
		return in.Report == analyticsEvents
	case "due_at":
		return rules.filters&filterAssignments != 0
	}
	return false
}

// Сверяем выбранный ключ с теми же UUID в фильтрах. Принадлежность
// публикации тесту и вложенных UUID публикации проверяется по данным БД.
func (o analyticsFields) selectedID(key string, allowed []string) string {
	var value string
	o.readRequired(key, &value)
	id, p := assignmentUUID(key, value)
	if p != nil || len(allowed) > 0 && !slices.Contains(allowed, id) {
		o.reject(key, "Укажите UUID из выбранной совокупности")
	}
	return id
}

func (in *analyticsRequest) readSelection(o analyticsFields) {
	s := &analyticsSelection{}
	in.Selection = s
	if in.Report == analyticsSummary && slices.Contains([]string{"tests", "publications", "organizations", "subdivisions", "attempt_number"}, in.GroupBy) {
		o.read("other", &s.Other)
		if s.Other {
			return
		}
	}
	f := &in.Filters
	switch in.GroupBy {
	case "tests", "publications", "employees", "organizations", "subdivisions", "positions":
		ids := map[string][]string{"tests": f.TestIDs, "publications": f.TestVersionIDs, "employees": f.CollaboratorIDs,
			"organizations": f.OrgIDs, "subdivisions": f.SubdivisionIDs, "positions": f.PositionIDs}
		missing := map[string]string{"organizations": "org_id", "subdivisions": "subdivision_id", "positions": "position_id"}
		if dimension := missing[in.GroupBy]; dimension != "" {
			o.read("missing", &s.Missing)
			if s.Missing && len(ids[in.GroupBy]) > 0 && !slices.Contains(f.Missing, dimension) {
				o.reject("missing", "Категория отсутствует в фильтре")
			}
		}
		if !s.Missing {
			s.ID = o.selectedID("id", ids[in.GroupBy])
		}
	case "section", "placement":
		s.TestVersionID = o.selectedID("test_version_id", f.TestVersionIDs)
		s.SectionID = o.selectedID("section_id", f.SectionIDs)
		if in.GroupBy == "placement" {
			s.ItemID = o.selectedID("item_id", f.ItemIDs)
			o.readRequired("max_score", &s.MaxScore)
			if s.MaxScore != nil {
				if n, ok := scaledQuestionNumber([]byte(*s.MaxScore), 12, 4); !ok || n <= 0 {
					o.reject("max_score", "Недопустимый максимум размещения")
				}
			}
		}
	case "question":
		s.QuestionID = o.selectedID("question_id", f.QuestionIDs)
		o.readRequired("question_revision", &s.QuestionRevision)
		if s.QuestionRevision <= 0 || f.QuestionRevision != 0 && f.QuestionRevision != s.QuestionRevision {
			o.reject("question_revision", "Недопустимая редакция вопроса")
		}
	case "interval":
		from, to := o.interval()
		if from.Before(in.Period.From) || !from.Before(in.Period.To) {
			o.reject("from", "Начало интервала вне периода")
		}
		if to.After(in.Period.To) {
			o.reject("to", "Конец интервала вне периода")
		}
		s.From, s.To = &from, &to
	case "max_score":
		o.readRequired("max_score", &s.MaxScore)
		if s.MaxScore != nil {
			if n, ok := testPassingPoints(*s.MaxScore); !ok || n <= 0 {
				o.reject("max_score", "Укажите положительный максимальный балл")
			}
		}
	case "percent_bin", "duration_bin":
		count := 6
		if in.GroupBy == "percent_bin" {
			count = 5
			if len(f.PercentBounds) > 0 {
				count = len(f.PercentBounds) - 1
			}
		}
		s.Bin = o.bin(count)
	case "answer":
		s.readAnswer(o, f)
	case "attempt_number", "attempt_count":
		s.Number = o.positiveNumber()
	case "grade":
		o.read("missing", &s.Missing)
		if !s.Missing {
			o.readRequired("value", &s.Value)
			if strings.TrimSpace(s.Value) == "" {
				o.reject("value", "Укажите оценку")
			}
		}
	case "status", "availability", "source_type", "issuance", "outcome", "validity", "finish_reason", "event_type":
		values := map[string][]string{"status": analyticsStatuses, "availability": analyticsAvailability, "source_type": analyticsSources,
			"issuance": analyticsIssuance, "outcome": analyticsOutcomes, "validity": analyticsValidity,
			"finish_reason": analyticsReasons, "event_type": analyticsEventTypes}
		s.Value = o.requiredChoice("value", values[in.GroupBy]...)
	default:
		o.problem = invalidQuestionField(o.path, "Показатель не имеет группировки")
	}
}

func (s *analyticsSelection) readAnswer(o analyticsFields, f *analyticsFilters) {
	// Без фильтра типа принадлежность ключа проверяется по публикации.
	var kind questionType
	if len(f.QuestionTypes) == 1 {
		kind = questionType(f.QuestionTypes[0])
	}
	switch {
	case o.fields["bin"] != nil:
		count := 10
		if kind == questionGapFill {
			count = 4
		} else if kind != "" && kind != questionNumerical {
			o.reject("bin", "Для этого типа вопроса нет диапазонов")
		} else if len(f.NumericBounds) > 0 {
			count = len(f.NumericBounds) + 1 // Включая значения вне заданных границ.
		}
		s.Bin = o.bin(count)
	case o.fields["left_id"] != nil:
		if kind != "" && kind != questionMatchItem {
			o.reject("left_id", "Пара элементов доступна только для соответствия")
		}
		s.LeftID = o.selectedID("left_id", nil)
		s.RightID = o.selectedID("right_id", nil)
	case o.fields["value"] != nil:
		if kind != "" && kind != questionGapFill {
			o.reject("value", "Категория доступна только для текстового ответа")
		}
		s.Value = o.requiredChoice("value", "correct", "incorrect", "ungraded", "skipped")
	case o.fields["number"] != nil && o.fields["id"] == nil:
		if kind != "" && kind != questionMultipleResponse {
			o.reject("number", "Количество вариантов доступно только для множественного выбора")
		}
		s.Number = o.positiveNumber()
	default:
		if kind == questionNumerical || kind == questionGapFill || kind == questionMatchItem {
			o.reject("id", "Укажите ключ распределения выбранного типа вопроса")
		}
		s.ID = o.selectedID("id", nil)
		if o.fields["number"] != nil && (kind == "" || kind == questionOrder) {
			s.Number = o.positiveNumber()
		}
	}
}

func (o analyticsFields) positiveNumber() int {
	var n int
	o.readRequired("number", &n)
	if !validTestInteger(n) {
		o.reject("number", "Укажите положительный номер")
	}
	return n
}

func (o analyticsFields) bin(count int) *int {
	var n int
	o.readRequired("bin", &n)
	if n < 0 || n >= count {
		o.reject("bin", "Диапазон отсутствует в гистограмме")
	}
	return &n
}
