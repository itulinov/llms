package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const testResultsPath = "/admin/test-results"

// В Admin показываем сохранённые показатели целиком. У диагностической
// попытки is_passed равен null, у неуспешной — false.
type resultTotals struct {
	Score           testNumber          `json:"score"`
	MaxScore        testNumber          `json:"max_score"`
	ScorePercent    testNumber          `json:"score_percent"`
	IsPassed        *bool               `json:"is_passed"`
	Grade           *string             `json:"grade"`
	FinishReason    attemptFinishReason `json:"finish_reason"`
	DurationSeconds testNumber          `json:"duration_seconds"`
}

// ID и FinishedAt относятся к назначению. Показатели, причина завершения
// и длительность относятся к засчитанной попытке, даже если она не последняя.
type resultListItem struct {
	ID                    string     `json:"id"`
	CollaboratorID        string     `json:"collaborator_id"`
	CollaboratorFullname  string     `json:"collaborator_fullname"`
	TestID                string     `json:"test_id"`
	TestName              string     `json:"test_name"`
	TestVersionID         string     `json:"test_version_id"`
	Version               int        `json:"version"`
	FinishedAt            time.Time  `json:"finished_at"`
	CreditedAttemptID     string     `json:"credited_attempt_id"`
	CreditedAttemptNumber int        `json:"credited_attempt_number"`
	ValidUntil            *time.Time `json:"valid_until"`
	Validity              string     `json:"validity"`
	ServerTime            time.Time  `json:"server_time"`
	resultTotals
}

type resultCard struct {
	resultListItem
	Revision           int64      `json:"revision"`
	TestCode           *string    `json:"test_code"`
	PositionID         *string    `json:"position_id"`
	PositionName       *string    `json:"position_name"`
	SubdivisionID      *string    `json:"subdivision_id"`
	SubdivisionName    *string    `json:"subdivision_name"`
	OrgID              *string    `json:"org_id"`
	OrgName            *string    `json:"org_name"`
	SourceType         string     `json:"source_type"`
	AssignedAt         time.Time  `json:"assigned_at"`
	StartedAt          time.Time  `json:"started_at"`
	ResultPolicy       string     `json:"result_policy"`
	AttemptsStarted    int        `json:"attempts_started"`
	CreditedStartedAt  time.Time  `json:"credited_started_at"`
	CreditedFinishedAt time.Time  `json:"credited_finished_at"`
	InvalidatedAt      *time.Time `json:"invalidated_at"`
	InvalidatedBy      *string    `json:"invalidated_by"`
	InvalidatedByLogin *string    `json:"invalidated_by_login"`
	InvalidationReason *string    `json:"invalidation_reason"`
}

type resultAttempt struct {
	ID             string     `json:"id"`
	AssignmentID   string     `json:"assignment_id"`
	AttemptNumber  int        `json:"attempt_number"`
	IsCredited     bool       `json:"is_credited"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     time.Time  `json:"finished_at"`
	EffectiveDueAt *time.Time `json:"effective_due_at"`
	IssuedCount    int        `json:"issued_count"`
	Legacy         bool       `json:"legacy"`
	resultTotals
}

type resultAttemptDetail struct {
	resultAttempt
	RequireAllSections bool            `json:"require_all_sections"`
	Sections           []resultSection `json:"sections"`
}

// При общем тайм-ауте у неоткрытого раздела есть итог, но нет времени
// прохождения. Отсутствие обоих порогов означает отсутствие условия.
type resultSection struct {
	attemptSectionResult
	SectionNumber   int                  `json:"section_number"`
	Name            string               `json:"name"`
	StartedAt       *time.Time           `json:"started_at"`
	FinishedAt      *time.Time           `json:"finished_at"`
	DurationSeconds *testNumber          `json:"duration_seconds"`
	FinishReason    *attemptFinishReason `json:"finish_reason"`
	IssuedCount     int                  `json:"issued_count"`
	AnsweredCount   int                  `json:"answered_count"`
	PassingPercent  *testNumber          `json:"passing_percent"`
	PassingPoints   *testNumber          `json:"passing_points"`
}

// Вопрос и решение используют формат разбора предпросмотра. Время может
// истечь уже после принятия ответа. Очистку отличаем от простого пропуска.
type resultQuestion struct {
	playerQuestion
	playerSolution
	AttemptID        string      `json:"attempt_id"`
	SectionID        string      `json:"section_id"`
	Position         int         `json:"position"`
	SectionPosition  int         `json:"section_position"`
	QuestionID       string      `json:"question_id"`
	QuestionRevision int64       `json:"question_revision"`
	StartedAt        *time.Time  `json:"started_at"`
	QuestionDeadline *time.Time  `json:"question_deadline"`
	AnsweredAt       *time.Time  `json:"answered_at"`
	AttemptsUsed     int         `json:"attempts_used"`
	Cleared          bool        `json:"cleared"`
	TimeExpired      bool        `json:"time_expired"`
	Score            *testNumber `json:"score"`
	MaxScore         testNumber  `json:"max_score"`
	Feedback         string      `json:"feedback,omitempty"`
}

// AttemptNumber — номер расходуемой отправки, а не запуска теста.
// При единственной отправке, очистке и переносе legacy он отсутствует.
type resultEvent struct {
	SequenceNumber int64       `json:"sequence_number"`
	AttemptNumber  *int        `json:"attempt_number"`
	EventType      string      `json:"event_type"`
	AnsweredAt     *time.Time  `json:"answered_at"`
	Answer         *testAnswer `json:"answer"`
	IsCorrect      *bool       `json:"is_correct"`
	Score          *testNumber `json:"score"`
}

// Ключ и автор поступают отдельно. Ответ операции — assignmentConfirmation.
type resultInvalidateInput struct {
	Revision int64  `json:"revision"`
	Reason   string `json:"reason"`
}

// Для скрытого или аннулированного результата в Portal остаётся только
// сообщение. Разбор не входит ни в сводку, ни в историю попыток.
type portalResult struct {
	CompletionMessage string               `json:"completion_message"`
	Summary           *portalResultSummary `json:"summary,omitempty"`
}

type portalResultSummary struct {
	TestName              string                `json:"test_name"`
	Version               int                   `json:"version"`
	FinishedAt            time.Time             `json:"finished_at"`
	CreditedAttemptNumber int                   `json:"credited_attempt_number"`
	ValidUntil            *time.Time            `json:"valid_until"`
	Validity              string                `json:"validity"`
	Legacy                bool                  `json:"legacy"`
	CanReview             bool                  `json:"can_review"`
	Sections              []portalResultSection `json:"sections"`
	playerTotals
}

type portalResultAttempt struct {
	AttemptNumber int       `json:"attempt_number"`
	IsCredited    bool      `json:"is_credited"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at"`
	playerTotals
}

type portalResultSection struct {
	SectionID string `json:"section_id"`
	Name      string `json:"name,omitempty"`
	playerScore
}

type portalResultReview struct {
	SectionID      string `json:"section_id"`
	QuestionNumber int    `json:"question_number,omitempty"`
	playerReview
}

var (
	errResultMissing = &assignmentError{
		Code: "test_result_not_found", Field: "id", Message: "Результат не найден или недоступен",
	}
	errResultInvalidation = &assignmentError{
		Code: "test_result_invalidation_unavailable", Field: "id", Message: "Аннулировать можно только завершённый результат",
	}
	errResultAlreadyInvalidated = &assignmentError{
		Code: "test_result_already_invalidated", Field: "id", Message: "Результат уже аннулирован",
	}
	errResultData = &assignmentError{
		Code: "test_result_invalid_data", Field: "result", Message: "Не удалось прочитать сохранённые данные результата",
	}
)

// Не выдаём пути внутри публикации, сообщения БД и сведения о чужом
// назначении. Для конфликтов операции сохраняем коды журнала назначений.
func writeResultError(w http.ResponseWriter, err error) {
	var problem *assignmentError
	switch {
	case errors.Is(err, errPortalSession):
		fail(w, http.StatusUnauthorized)
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, errAssignmentNotFound),
		errors.Is(err, errAssignmentMissing), errors.Is(err, errResultMissing):
		reply(w, http.StatusNotFound, errResultMissing)
	case errors.Is(err, errAssignmentRevision), errors.Is(err, errAssignmentChanged):
		reply(w, http.StatusConflict, errAssignmentChanged)
	case errors.Is(err, errAssignmentKeyConflict):
		reply(w, http.StatusConflict, errAssignmentKeyConflict)
	case errors.Is(err, errResultInvalidation):
		reply(w, http.StatusConflict, errResultInvalidation)
	case errors.Is(err, errResultAlreadyInvalidated):
		reply(w, http.StatusConflict, errResultAlreadyInvalidated)
	case errors.As(err, &problem) && (problem.Code == "test_assignment_validation_failed" || problem.Code == "test_assignment_invalid_period"):
		reply(w, http.StatusBadRequest, problem)
	default:
		reply(w, http.StatusInternalServerError, errResultData)
	}
}
