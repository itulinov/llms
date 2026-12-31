package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const testAssignmentsPath = "/admin/test-assignments"

// Административное ограничение хранится отдельно от фактического срока,
// который станет известен при первом запуске.
type assignmentPeriod struct {
	AvailableFrom    *time.Time `json:"available_from"`
	DueAt            *time.Time `json:"due_at"`
	TimeLimitSeconds *int       `json:"time_limit_seconds"`
}

type assignmentVersion struct {
	TestVersionID            string `json:"test_version_id"`
	ExpectedPublishedVersion int    `json:"expected_published_version"`
}

type assignmentCreateInput struct {
	CollaboratorID string `json:"collaborator_id"`
	TestID         string `json:"test_id"`
	assignmentVersion
	assignmentPeriod
}

// Сотрудник и тест берутся из предыдущего назначения.
type assignmentReassignInput struct {
	Revision int64 `json:"revision"`
	assignmentVersion
	assignmentPeriod
}

type assignmentSelfInput struct {
	ExpectedPublishedVersion int `json:"expected_published_version"`
}

type assignmentCriteria struct {
	CollaboratorIDs         []string `json:"collaborator_ids,omitempty"`
	OrgIDs                  []string `json:"org_ids,omitempty"`
	SubdivisionIDs          []string `json:"subdivision_ids,omitempty"`
	PositionIDs             []string `json:"position_ids,omitempty"`
	PositionCommonIDs       []string `json:"position_common_ids,omitempty"`
	IncludeDescendants      bool     `json:"include_descendants"`
	ExcludedCollaboratorIDs []string `json:"excluded_collaborator_ids,omitempty"`
	IncludeReassignments    bool     `json:"include_reassignments"`
}

type assignmentPreviewInput struct {
	TestID string `json:"test_id"`
	assignmentVersion
	assignmentPeriod
	assignmentCriteria
}

type assignmentBulkInput struct {
	assignmentPreviewInput
	PreviewRevision string `json:"preview_revision"`
	ExpectedCount   int    `json:"expected_count"`
}

type assignmentUpdateInput struct {
	Revision int64 `json:"revision"`
	assignmentPeriod
}

type assignmentExtendInput struct {
	Revision int64     `json:"revision"`
	DueAt    time.Time `json:"due_at"`
}

type assignmentCancelInput struct {
	Revision int64  `json:"revision"`
	Reason   string `json:"reason"`
}

// Порталу нужны только открытые сведения о тесте и подтверждение выдачи.
// Снимок, параметры операции и данные администратора остаются на сервере.
type assignmentSelfOption struct {
	TestID           string    `json:"test_id"`
	Name             string    `json:"name"`
	PublishedVersion int       `json:"published_version"`
	PublishedAt      time.Time `json:"published_at"`
}

type assignmentTestOption struct {
	assignmentSelfOption
	Code             *string `json:"code"`
	TestVersionID    string  `json:"test_version_id"`
	PublishedByLogin string  `json:"published_by_login"`
}

type assignmentConfirmation struct {
	OperationID  string `json:"operation_id"`
	AssignmentID string `json:"assignment_id"`
	Revision     int64  `json:"revision"`
}

type assignmentBulkResult struct {
	OperationID   string `json:"operation_id"`
	CreatedCount  int    `json:"created_count"`
	ExcludedCount int    `json:"excluded_count"`
}

type assignmentCandidate struct {
	CollaboratorID       string   `json:"collaborator_id"`
	CollaboratorFullname string   `json:"collaborator_fullname"`
	PositionName         *string  `json:"position_name"`
	SubdivisionName      *string  `json:"subdivision_name"`
	OrgName              *string  `json:"org_name"`
	MatchedBy            []string `json:"matched_by"`
	Decision             string   `json:"decision"`
	ExclusionReason      *string  `json:"exclusion_reason"`
	CanLogin             bool     `json:"can_login"`
}

type assignmentCounts struct {
	Matches       int `json:"matches"`
	Unique        int `json:"unique"`
	Duplicates    int `json:"duplicates"`
	Dismissed     int `json:"dismissed"`
	Unfinished    int `json:"unfinished"`
	Previous      int `json:"previous"`
	First         int `json:"first"`
	Reassignments int `json:"reassignments"`
	Recipients    int `json:"recipients"`
}

type assignmentPreview struct {
	testPage[assignmentCandidate]
	Counts          assignmentCounts `json:"counts"`
	PreviewRevision string           `json:"preview_revision"`
}

// Показатели доступности не содержат
// вопросов, ответов и результатов даже после завершения назначения.
type assignmentProgress struct {
	Availability        string     `json:"availability"`
	AttemptsStarted     int        `json:"attempts_started"`
	AttemptsLimit       int        `json:"attempts_limit"`
	AttemptsRemaining   int        `json:"attempts_remaining"`
	CanStart            bool       `json:"can_start"`
	CanContinue         bool       `json:"can_continue"`
	CanStartNextAttempt bool       `json:"can_start_next_attempt"`
	NextAttemptAt       *time.Time `json:"next_attempt_at"`
	EffectiveDueAt      *time.Time `json:"effective_due_at"`
	ServerTime          time.Time  `json:"server_time"`
}

type assignmentListItem struct {
	ID                   string    `json:"id"`
	CollaboratorID       string    `json:"collaborator_id"`
	CollaboratorFullname string    `json:"collaborator_fullname"`
	TestID               string    `json:"test_id"`
	TestName             string    `json:"test_name"`
	TestVersionID        string    `json:"test_version_id"`
	Version              int       `json:"version"`
	Status               string    `json:"status"`
	SourceType           string    `json:"source_type"`
	AssignedAt           time.Time `json:"assigned_at"`
	assignmentPeriod
	assignmentProgress
}

type assignmentCard struct {
	assignmentListItem
	Revision             int64      `json:"revision"`
	CreationMethod       string     `json:"creation_method"`
	AssignedBy           *string    `json:"assigned_by"`
	AssignedByLogin      *string    `json:"assigned_by_login"`
	CreationOperationID  *string    `json:"creation_operation_id"`
	PreviousAssignmentID *string    `json:"previous_assignment_id"`
	StartedAt            *time.Time `json:"started_at"`
	LastActivityAt       *time.Time `json:"last_activity_at"`
	ExpiresAt            *time.Time `json:"expires_at"`
	FinishedAt           *time.Time `json:"finished_at"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type assignmentHistoryItem struct {
	OperationID          string            `json:"operation_id"`
	Action               string            `json:"action"`
	CreatedAt            time.Time         `json:"created_at"`
	ActorLogin           string            `json:"actor_login"`
	AcceptedRevision     *int64            `json:"accepted_revision,omitempty"`
	Before               *assignmentPeriod `json:"before"`
	After                *assignmentPeriod `json:"after"`
	Reason               *string           `json:"reason"`
	PreviousAssignmentID *string           `json:"previous_assignment_id"`
}

type assignmentHistoryPage struct {
	testPage[assignmentHistoryItem]
	LegacyInvalidation *assignmentLegacyInvalidation `json:"legacy_invalidation,omitempty"`
}

// До миграции 015 у аннулирования нет UUID операции и снимка логина.
type assignmentLegacyInvalidation struct {
	InvalidatedAt      time.Time `json:"invalidated_at"`
	InvalidatedBy      string    `json:"invalidated_by"`
	InvalidatedByLogin string    `json:"invalidated_by_login"`
	InvalidationReason string    `json:"invalidation_reason"`
	Revision           int64     `json:"revision"`
}

type assignmentError struct {
	Code    string `json:"error"`
	Field   string `json:"field"`
	Message string `json:"message"`
	ID      string `json:"id,omitempty"`
}

func (e *assignmentError) Error() string { return e.Field + ": " + e.Message }

func invalidAssignmentField(field, message string) *assignmentError {
	return &assignmentError{Code: "test_assignment_validation_failed", Field: field, Message: message}
}

func invalidAssignmentPeriod(field, message string) *assignmentError {
	return &assignmentError{Code: "test_assignment_invalid_period", Field: field, Message: message}
}

var (
	errAssignmentMissing = &assignmentError{
		Code: "test_assignment_not_found", Field: "id",
		Message: "Назначение не найдено",
	}
	errAssignmentChanged = &assignmentError{
		Code: "test_assignment_revision_conflict", Field: "revision",
		Message: "Состояние назначения изменилось. Загрузите актуальную карточку",
	}
	errAssignmentKeyConflict = &assignmentError{
		Code: "test_assignment_request_conflict", Field: "Idempotency-Key",
		Message: "Ключ уже использован для другой операции",
	}
	errAssignmentPreviewChanged = &assignmentError{
		Code: "test_assignment_preview_changed", Field: "preview_revision",
		Message: "Условия назначения изменились. Повторите расчёт получателей",
	}
	errAssignmentEmptySelection = &assignmentError{
		Code: "test_assignment_empty_selection", Field: "collaborator_ids",
		Message: "Выберите получателей назначения",
	}
	errAssignmentDismissed = &assignmentError{
		Code: "test_assignment_employee_dismissed", Field: "collaborator_id",
		Message: "Сотрудник уволен",
	}
	errAssignmentUnavailable = &assignmentError{
		Code: "test_assignment_test_unavailable", Field: "test_id",
		Message: "Тест или выбранная публикация недоступны для назначения",
	}
	errAssignmentVersion = &assignmentError{
		Code: "test_assignment_version_conflict", Field: "expected_published_version",
		Message: "Публикация изменилась. Проверьте выбор версии",
	}
	errAssignmentUpdate = &assignmentError{
		Code: "test_assignment_update_unavailable", Field: "id",
		Message: "Изменить доступность можно только до первого запуска открытого назначения",
	}
	errAssignmentExtension = &assignmentError{
		Code: "test_assignment_extension_unavailable", Field: "due_at",
		Message: "Срок уже истёк или новая дата не увеличивает время на прохождение",
	}
	errAssignmentCancellation = &assignmentError{
		Code: "test_assignment_cancellation_unavailable", Field: "id",
		Message: "Закрытое назначение нельзя отменить",
	}
	errAssignmentSelf = &assignmentError{
		Code: "test_assignment_self_unavailable", Field: "test_id",
		Message: "Самостоятельное назначение этого теста недоступно",
	}
)

func writeAssignmentError(w http.ResponseWriter, err error) {
	var problem *assignmentError
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errAssignmentNotFound):
		problem = errAssignmentMissing
	case errors.Is(err, errAssignmentRevision):
		problem = errAssignmentChanged
	case !errors.As(err, &problem):
		fail(w, http.StatusInternalServerError)
		return
	}
	status := http.StatusConflict
	switch problem.Code {
	case "test_assignment_not_found":
		status = http.StatusNotFound
	case "test_assignment_validation_failed", "test_assignment_invalid_period", "test_assignment_empty_selection":
		status = http.StatusBadRequest
	}
	reply(w, status, problem)
}
