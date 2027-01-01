package main

import (
	"slices"
	"time"
)

const (
	testAnalyticsPath    = "/admin/test-analytics"
	analyticsSummaryPath = testAnalyticsPath + "/summary"
	analyticsReportPath  = testAnalyticsPath + "/report"
	analyticsDetailsPath = testAnalyticsPath + "/details"
	analyticsOptionsPath = testAnalyticsPath + "/options"
	analyticsExportPath  = testAnalyticsPath + "/export"
)

type analyticsReport string
type analyticsMetricID string

const (
	analyticsSummary       analyticsReport = "summary"
	analyticsAssignments   analyticsReport = "assignments"
	analyticsResults       analyticsReport = "results"
	analyticsTests         analyticsReport = "tests"
	analyticsPublications  analyticsReport = "publications"
	analyticsEmployees     analyticsReport = "employees"
	analyticsOrganizations analyticsReport = "organizations"
	analyticsSubdivisions  analyticsReport = "subdivisions"
	analyticsPositions     analyticsReport = "positions"
	analyticsAttempts      analyticsReport = "attempts"
	analyticsSections      analyticsReport = "sections"
	analyticsQuestions     analyticsReport = "questions"
	analyticsDistribution  analyticsReport = "distribution"
	analyticsEvents        analyticsReport = "events"
	analyticsDynamics      analyticsReport = "dynamics"
)

type analyticsRequest struct {
	detailQuery         *analyticsDetailQuery
	ComparisonSide      string              `json:"comparison_side,omitempty"`
	Report              analyticsReport     `json:"report"`
	Filters             analyticsFilters    `json:"filters"`
	Period              *analyticsPeriod    `json:"period,omitempty"`
	Interval            string              `json:"interval,omitempty"`
	Timezone            string              `json:"timezone,omitempty"`
	GroupBy             string              `json:"group_by,omitempty"`
	AttemptScope        string              `json:"attempt_scope,omitempty"`
	Metric              analyticsMetricID   `json:"metric,omitempty"`
	Selection           *analyticsSelection `json:"selection,omitempty"`
	DetailPart          string              `json:"detail_part,omitempty"`
	Sort                *analyticsSort      `json:"sort,omitempty"`
	Limit               int                 `json:"limit,omitempty"`
	Offset              int                 `json:"offset,omitempty"`
	Q                   string              `json:"q,omitempty"`
	Format              string              `json:"format,omitempty"`
	IncludePersonalData bool                `json:"include_personal_data,omitempty"`
}

type analyticsPeriod struct {
	Basis string    `json:"basis"`
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
}

type analyticsSort struct {
	Field     string `json:"field"`
	Direction string `json:"direction"`
}

// Интервалы дат полуоткрытые. У числовых фильтров обе границы включены.
// Указатель отличает отсутствие границы от нулевой оценки или длительности.
type analyticsDateRange struct {
	From *time.Time `json:"from,omitempty"`
	To   *time.Time `json:"to,omitempty"`
}

type analyticsRange struct {
	Min *testNumber `json:"min,omitempty"`
	Max *testNumber `json:"max,omitempty"`
}

type analyticsFilters struct {
	TestIDs              []string `json:"test_ids,omitempty"`
	TestVersionIDs       []string `json:"test_version_ids,omitempty"`
	CollaboratorIDs      []string `json:"collaborator_ids,omitempty"`
	OrgIDs               []string `json:"org_ids,omitempty"`
	SubdivisionIDs       []string `json:"subdivision_ids,omitempty"`
	PositionIDs          []string `json:"position_ids,omitempty"`
	Missing              []string `json:"missing,omitempty"`
	StaffSources         []string `json:"staff_sources,omitempty"`
	SourceTypes          []string `json:"source_types,omitempty"`
	CreationMethods      []string `json:"creation_methods,omitempty"`
	CreationActions      []string `json:"creation_actions,omitempty"`
	CreationOperationIDs []string `json:"creation_operation_ids,omitempty"`
	Issuance             []string `json:"issuance,omitempty"`

	Statuses         []string            `json:"statuses,omitempty"`
	Started          *bool               `json:"started,omitempty"`
	Active           *bool               `json:"active,omitempty"`
	Availability     []string            `json:"availability,omitempty"`
	AvailableFrom    *analyticsDateRange `json:"available_from,omitempty"`
	DueAt            *analyticsDateRange `json:"due_at,omitempty"`
	HasDue           *bool               `json:"has_due,omitempty"`
	Open             *bool               `json:"open,omitempty"`
	Unfinished       *bool               `json:"unfinished,omitempty"`
	OverdueUnstarted *bool               `json:"overdue_unstarted,omitempty"`
	AfterDue         *bool               `json:"after_due,omitempty"`
	DeadlinePolicies []string            `json:"deadline_policies,omitempty"`

	Outcomes        []string        `json:"outcomes,omitempty"`
	Validity        string          `json:"validity,omitempty"`
	Score           *analyticsRange `json:"score,omitempty"`
	Percent         *analyticsRange `json:"percent,omitempty"`
	Grades          []string        `json:"grades,omitempty"`
	DurationSeconds *analyticsRange `json:"duration_seconds,omitempty"`
	AttemptCount    *analyticsRange `json:"attempt_count,omitempty"`
	AttemptNumber   *analyticsRange `json:"attempt_number,omitempty"`
	Credited        *bool           `json:"credited,omitempty"`
	FinishReasons   []string        `json:"finish_reasons,omitempty"`
	ResultPolicies  []string        `json:"result_policies,omitempty"`
	HasRetry        *bool           `json:"has_retry,omitempty"`
	Legacy          *bool           `json:"legacy,omitempty"`
	PercentBounds   []testNumber    `json:"percent_bounds,omitempty"`

	QuestionIDs      []string          `json:"question_ids,omitempty"`
	QuestionRevision int64             `json:"question_revision,omitempty"`
	QuestionTypes    []string          `json:"question_types,omitempty"`
	SectionIDs       []string          `json:"section_ids,omitempty"`
	ItemIDs          []string          `json:"item_ids,omitempty"`
	Correctness      []string          `json:"correctness,omitempty"`
	Skipped          *bool             `json:"skipped,omitempty"`
	NotOpened        *bool             `json:"not_opened,omitempty"`
	Cleared          *bool             `json:"cleared,omitempty"`
	TimeExpired      *bool             `json:"time_expired,omitempty"`
	Difficulty       *analyticsRange   `json:"difficulty,omitempty"`
	MinSample        int               `json:"min_sample,omitempty"`
	NumericBounds    []questionDecimal `json:"numeric_bounds,omitempty"`
	EventTypes       []string          `json:"event_types,omitempty"`
}

// Ключ строки возвращается в детализацию без передачи формул, названий
// колонок или текстов ответов. Диапазон гистограммы задаётся номером с нуля.
type analyticsSelection struct {
	Other            bool        `json:"other,omitempty"`
	ID               string      `json:"id,omitempty"`
	Missing          bool        `json:"missing,omitempty"`
	Value            string      `json:"value,omitempty"`
	Number           int         `json:"number,omitempty"`
	From             *time.Time  `json:"from,omitempty"`
	To               *time.Time  `json:"to,omitempty"`
	Bin              *int        `json:"bin,omitempty"`
	TestVersionID    string      `json:"test_version_id,omitempty"`
	SectionID        string      `json:"section_id,omitempty"`
	ItemID           string      `json:"item_id,omitempty"`
	MaxScore         *testNumber `json:"max_score,omitempty"`
	QuestionID       string      `json:"question_id,omitempty"`
	QuestionRevision int64       `json:"question_revision,omitempty"`
	LeftID           string      `json:"left_id,omitempty"`
	RightID          string      `json:"right_id,omitempty"`
}

type analyticsComparison struct {
	Previous         *testNumber `json:"previous"`
	Absolute         *testNumber `json:"absolute"`
	Relative         *testNumber `json:"relative"`
	PercentagePoints *testNumber `json:"percentage_points,omitempty"`
}

type analyticsMetric struct {
	Sum         *testNumber          `json:"sum,omitempty"`
	Comparison  *analyticsComparison `json:"comparison,omitempty"`
	Cumulative  *testNumber          `json:"cumulative,omitempty"`
	ID          analyticsMetricID    `json:"id"`
	Unit        string               `json:"unit"`
	Value       *testNumber          `json:"value"`
	SampleSize  int64                `json:"sample_size"`
	Numerator   *testNumber          `json:"numerator,omitempty"`
	Denominator *testNumber          `json:"denominator,omitempty"`
	Excluded    int64                `json:"excluded"`
	Basis       string               `json:"basis"`
	DetailParts []string             `json:"detail_parts"`
}

type analyticsExclusion struct {
	Reason string `json:"reason"`
	Count  int64  `json:"count"`
}

// У кадровой группы staff_source относится к показанному названию.
// Номер предыдущей версии отсутствует только в начале ряда публикаций теста.
type analyticsGroup struct {
	PreviousPeriod       *analyticsPeriod   `json:"previous_period,omitempty"`
	Partial              bool               `json:"partial,omitempty"`
	Future               bool               `json:"future,omitempty"`
	Other                bool               `json:"other,omitempty"`
	StaffSource          string             `json:"staff_source,omitempty"`
	TestID               string             `json:"test_id,omitempty"`
	TestCode             string             `json:"test_code,omitempty"`
	Version              int                `json:"version,omitempty"`
	PublishedAt          *time.Time         `json:"published_at,omitempty"`
	ResultPolicy         string             `json:"result_policy,omitempty"`
	PassingMode          string             `json:"passing_mode,omitempty"`
	MinPossibleScore     testNumber         `json:"min_possible_score,omitempty"`
	MaxPossibleScore     testNumber         `json:"max_possible_score,omitempty"`
	PreviousVersion      int                `json:"previous_version,omitempty"`
	LimitedComparability bool               `json:"limited_comparability,omitempty"`
	QuestionID           string             `json:"question_id,omitempty"`
	QuestionRevision     int64              `json:"question_revision,omitempty"`
	QuestionType         questionType       `json:"question_type,omitempty"`
	QuestionContent      *string            `json:"question_content,omitempty"`
	SectionName          string             `json:"section_name,omitempty"`
	SmallSample          bool               `json:"small_sample,omitempty"`
	Incomplete           bool               `json:"incomplete,omitempty"`
	Selection            analyticsSelection `json:"selection"`
	Label                string             `json:"label"`
	RightLabel           string             `json:"right_label,omitempty"`
	Metrics              []analyticsMetric  `json:"metrics"`
}

type analyticsSeries struct {
	GroupBy string            `json:"group_by"`
	Metric  analyticsMetricID `json:"metric"`
	Points  []analyticsGroup  `json:"points"`
}

type analyticsOption struct {
	StaffSource string     `json:"staff_source,omitempty"`
	TestID      string     `json:"test_id,omitempty"`
	TestCode    string     `json:"test_code,omitempty"`
	Version     int        `json:"version,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Revision    int64      `json:"revision,omitempty"`
}

// Для перехода к протоколу достаточно идентификаторов и позиции.
// Номер отправки ответа и номер запуска относятся к разным сущностям.
type analyticsRecord struct {
	StaffLabel        string      `json:"staff_label,omitempty"`
	StaffSource       string      `json:"staff_source,omitempty"`
	ResultID          string      `json:"result_id,omitempty"`
	TestVersionID     string      `json:"test_version_id,omitempty"`
	OperationID       string      `json:"operation_id,omitempty"`
	ProtocolSectionID string      `json:"protocol_section_id,omitempty"`
	SectionOffset     *int        `json:"section_offset,omitempty"`
	AssignmentID      string      `json:"assignment_id,omitempty"`
	CollaboratorID    string      `json:"collaborator_id,omitempty"`
	TestID            string      `json:"test_id,omitempty"`
	AttemptID         string      `json:"attempt_id,omitempty"`
	AttemptNumber     int         `json:"attempt_number,omitempty"`
	SectionID         string      `json:"section_id,omitempty"`
	ItemID            string      `json:"item_id,omitempty"`
	Position          int         `json:"position,omitempty"`
	SectionPosition   int         `json:"section_position,omitempty"`
	SequenceNumber    int64       `json:"sequence_number,omitempty"`
	AttemptOffset     *int        `json:"attempt_offset,omitempty"`
	QuestionOffset    *int        `json:"question_offset,omitempty"`
	EventOffset       *int        `json:"event_offset,omitempty"`
	Value             *testNumber `json:"value"`
}

type analyticsResponse[T analyticsGroup | analyticsOption | analyticsRecord] struct {
	Selection      *analyticsSelection  `json:"selection,omitempty"`
	DetailPart     string               `json:"detail_part,omitempty"`
	ComparisonSide string               `json:"comparison_side,omitempty"`
	PreviousPeriod *analyticsPeriod     `json:"previous_period,omitempty"`
	ObservedTo     *time.Time           `json:"observed_to,omitempty"`
	Future         bool                 `json:"future,omitempty"`
	ServerTime     time.Time            `json:"server_time"`
	Report         analyticsReport      `json:"report"`
	Filters        analyticsFilters     `json:"filters"`
	Period         *analyticsPeriod     `json:"period,omitempty"`
	Timezone       string               `json:"timezone,omitempty"`
	Interval       string               `json:"interval,omitempty"`
	GroupBy        string               `json:"group_by,omitempty"`
	AttemptScope   string               `json:"attempt_scope,omitempty"`
	Totals         []analyticsMetric    `json:"totals"`
	Items          []T                  `json:"items"`
	Total          int64                `json:"total"`
	Series         []analyticsSeries    `json:"series,omitempty"`
	Excluded       []analyticsExclusion `json:"excluded"`
	Warnings       []string             `json:"warnings"`
	Metric         *analyticsMetric     `json:"metric,omitempty"`
}

const (
	analyticsValidationFailed = "test_analytics_validation_failed"
	analyticsInvalidData      = "test_analytics_invalid_data"
	analyticsExportLimit      = "test_analytics_export_limit"
	analyticsExportBusy       = "test_analytics_export_busy"
	analyticsTimeout          = "test_analytics_timeout"
)

type analyticsError struct {
	Code    string `json:"error"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *analyticsError) Error() string { return e.Field + ": " + e.Message }

// Каждое семейство фильтров читается только в отчётах с соответствующей
// единицей учёта. Общие критерии всегда относятся к назначению.
type analyticsFilterSet uint16

const (
	filterAssignments analyticsFilterSet = 1 << iota
	filterResults
	filterAttempts
	filterQuestions
	filterDifficulty
	filterEvents
	filterPercentBounds
	filterNumericBounds
	filterAttemptDue
)

type analyticsRules struct {
	filters analyticsFilterSet
	bases   []string
	groups  []string
	metrics []analyticsMetricID
}

var (
	assignmentMetrics = []analyticsMetricID{
		"assigned", "recipients", "primary", "reassigned", "unknown_issuance", "self_assigned", "bulk_assigned", "bulk_operations",
		"started", "not_started", "active", "between_attempts", "in_progress", "completed", "cancelled", "expired", "open", "unfinished",
		"started_rate", "completed_rate", "unfinished_rate", "cancelled_rate", "reassigned_rate", "waiting_start", "can_start",
		"can_continue", "waiting_next_attempt", "can_start_next_attempt", "window_closed", "overdue_unstarted", "after_due",
		"soft_continuations", "pending_expiration", "missed_deadline", "missed_deadline_rate", "completed_after_due",
	}
	pointMetrics = []analyticsMetricID{
		"passed", "failed", "diagnostic", "passed_rate", "failed_rate", "diagnostic_rate",
		"average_percent", "min_percent", "max_percent", "median_percent", "average_score", "average_max_score",
		"min_score", "max_score", "weighted_percent",
	}
	durationMetrics = []analyticsMetricID{
		"average_duration", "median_duration", "p90_duration", "min_duration", "max_duration", "total_duration",
	}
	scoreMetrics = slices.Concat(pointMetrics, []analyticsMetricID{"percent_count", "percent_rate"},
		durationMetrics, []analyticsMetricID{"duration_count", "duration_rate"})
	resultMetrics = slices.Concat(scoreMetrics, []analyticsMetricID{
		"results", "participants", "current", "expired_results", "invalidated", "invalidated_rate",
		"graded", "grade_rate", "ungraded", "attempts_duration", "calendar_duration",
	})
	sectionMetrics = slices.Concat(pointMetrics, durationMetrics, []analyticsMetricID{
		"sections", "opened", "not_opened", "issued", "answered", "answered_rate",
	})
	attemptMetrics = []analyticsMetricID{
		"launches", "active_attempts", "completed_attempts", "cancelled_attempts", "retries", "retried_assignments",
		"retried_rate", "average_attempts", "attempt_count", "credited", "uncredited", "first_passed", "first_passed_rate",
		"retry_passed", "retry_passed_rate", "submitted", "timeout", "deadline", "finish_reason_rate",
		"average_change", "improved", "worsened", "unchanged",
	}
	publicationChanges = []analyticsMetricID{"results_change", "passed_rate_change", "average_percent_change", "average_duration_change"}
	participantMetrics = []analyticsMetricID{
		"completed_recipients", "passed_participants", "open_recipients", "overdue_recipients",
		"results_per_participant", "participant_rate",
	}
	groupMetrics    = slices.Concat(assignmentMetrics, resultMetrics, attemptMetrics, participantMetrics)
	questionMetrics = []analyticsMetricID{
		"issued", "opened", "answered", "skipped", "opened_skipped", "not_opened", "correct", "incorrect", "ungraded",
		"answered_rate", "correct_total_rate", "correct_answered_rate", "correct_graded_rate", "difficulty", "sample_size",
		"skipped_rate", "not_opened_rate", "time_expired", "time_expired_rate", "cleared", "average_score",
		"weighted_percent", "average_answer_duration",
	}
	summaryChartMetrics = []analyticsMetricID{"passed", "percent_count", "percent_rate", "duration_count", "duration_rate"}
	dynamicsMetrics     = []analyticsMetricID{
		"assigned", "launches", "completed", "passed_rate", "average_percent", "average_duration", "retries", "expired",
		"invalidated", "participants",
	}
	cohortBases = []string{"assigned_at", "event"}
	resultBases = []string{"assigned_at", "event", "finished_at", "invalidated_at"}
)

// Первая группировка задаёт обычное представление отчёта. Дополнительные
// поля сортировки для исходных записей проверяются отдельно от агрегатов.
func (report analyticsReport) rules() (analyticsRules, bool) {
	const observations = filterResults | filterAttempts | filterQuestions
	switch report {
	case analyticsSummary:
		return analyticsRules{filterAssignments | filterResults | filterPercentBounds, cohortBases, nil,
			slices.Concat(dynamicsMetrics, []analyticsMetricID{"completed_rate", "unfinished", "overdue_unstarted", "results"})}, true
	case analyticsAssignments:
		return analyticsRules{filterAssignments, []string{"assigned_at", "event", "due_at", "finished_at"},
			[]string{"status", "availability", "source_type", "issuance"}, assignmentMetrics}, true
	case analyticsResults:
		return analyticsRules{observations | filterPercentBounds, resultBases,
			[]string{"outcome", "validity", "grade", "max_score", "percent_bin", "duration_bin"}, resultMetrics}, true
	case analyticsTests, analyticsPublications, analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions:
		metrics := groupMetrics
		if report == analyticsPublications {
			metrics = slices.Concat(metrics, publicationChanges)
		}
		return analyticsRules{filterAssignments | observations, cohortBases, []string{string(report)}, metrics}, true
	case analyticsAttempts:
		return analyticsRules{observations | filterPercentBounds | filterAttemptDue, slices.Concat(resultBases, []string{"attempt_started_at", "attempt_finished_at"}),
			[]string{"attempt_number", "attempt_count", "finish_reason", "percent_bin", "duration_bin"}, slices.Concat(attemptMetrics, scoreMetrics)}, true
	case analyticsSections:
		return analyticsRules{observations, resultBases, []string{"section"}, sectionMetrics}, true
	case analyticsQuestions:
		return analyticsRules{observations | filterDifficulty, resultBases, []string{"question", "placement"}, questionMetrics}, true
	case analyticsDistribution:
		return analyticsRules{observations | filterNumericBounds, resultBases, []string{"answer"},
			[]analyticsMetricID{"answered", "skipped", "choices", "choice_rate", "average_choices", "average_position",
				"correct", "incorrect", "ungraded", "bin_count", "bin_rate", "min_value", "max_value", "average_value", "median_value"}}, true
	case analyticsEvents:
		return analyticsRules{observations | filterEvents, resultBases, []string{"question", "placement", "event_type"},
			[]analyticsMetricID{"submitted", "cleared", "legacy", "with_submissions", "with_repeats", "average_submissions",
				"submissions_per_issue", "repeat_rate", "first_correct", "first_correct_rate", "corrected", "corrected_rate"}}, true
	case analyticsDynamics:
		return analyticsRules{filterResults, cohortBases, []string{"interval"}, dynamicsMetrics}, true
	}
	return analyticsRules{}, false
}
