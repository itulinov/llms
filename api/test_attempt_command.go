package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	startAttempt       attemptAction = "start"
	readAttempt        attemptAction = "state"
	nextAttempt        attemptAction = "next_attempt"
	finalizeAssignment attemptAction = "finalize"
)

var (
	errAssignmentNotFound = &testError{Code: "test_assignment_not_found", Field: "assignment_id",
		Message: "Назначение не найдено"}
	errAssignmentRevision = &testConflict{testError: testError{Code: "test_assignment_revision_conflict",
		Field: "expected_revision", Message: "Состояние назначения изменилось"}}
	errAssignmentRequest = &testConflict{testError: testError{Code: "test_assignment_request_conflict",
		Field: "request_id", Message: "Ключ уже использован для другой команды"}}
	errAttemptClosed = &testError{Code: "test_attempt_closed", Field: "attempt_id",
		Message: "Попытка закрыта или недоступна"}
	errNextAttemptUnavailable = &testError{Code: "test_next_attempt_unavailable", Field: "action",
		Message: "Повторное прохождение недоступно"}
)

// Идентификатор сотрудника поступает отдельно из доверенного контекста.
type assignmentCommand struct {
	assignmentID, requestID, attemptID string
	expectedRevision                   int64
	attemptCommand
}

// Повтор может относиться к уже закрытой попытке. Для отпечатка разбираем
// форму ответа независимо от текущего вопроса. Проверка по варианту нужна
// только при первом выполнении и остаётся в общем движке.
func commandAnswer(raw json.RawMessage) (*testAnswer, *testError) {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, invalidTestField("answer", "Некорректный JSON ответа")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	o := readQuestionObject(raw, "answer")
	if len(o.fields) != 1 {
		return nil, invalidTestField("answer", "Ожидается одно поле ответа")
	}
	kinds := map[string]questionType{
		"option_id": questionMultipleChoice, "option_ids": questionMultipleResponse,
		"text": questionGapFill, "value": questionNumerical, "pairs": questionMatchItem, "ordered_ids": questionOrder,
	}
	for field, kind := range kinds {
		if _, ok := o.fields[field]; ok {
			return readTestAnswer(kind, o)
		}
	}
	return nil, invalidTestField("answer", "Неизвестный формат ответа")
}

type commandHash [sha256.Size]byte

// Разбор команды для отпечатка общий с Portal. До чтения назначения
// можно проверить форму ответа, но не принадлежность выданному варианту.
func (c assignmentCommand) validatedAnswer() (*testAnswer, *testError) {
	if !questionUUID.MatchString(c.assignmentID) {
		return nil, invalidTestField("assignment_id", "Укажите UUID назначения")
	}
	if c.action == readAttempt {
		if c.requestID != "" || c.expectedRevision != 0 || c.attemptID != "" || c.itemID != "" ||
			c.answer != nil || c.position != 0 || c.nextSection {
			return nil, invalidTestField("action", "Для чтения состояния достаточно UUID назначения")
		}
		return nil, nil
	}
	if !questionUUID.MatchString(c.requestID) {
		return nil, invalidTestField("request_id", "Укажите UUID команды")
	}
	if c.expectedRevision < 1 {
		return nil, invalidTestField("expected_revision", "Укажите положительную редакцию назначения")
	}
	var answer *testAnswer
	switch c.action {
	case submitAnswer, moveQuestion, finishAttempt:
		if !questionUUID.MatchString(c.attemptID) {
			return nil, invalidTestField("attempt_id", "Укажите UUID попытки")
		}
		if !questionUUID.MatchString(c.itemID) {
			return nil, invalidTestField("item_id", "Укажите UUID размещения")
		}
		var problem *testError
		answer, problem = commandAnswer(c.answer)
		if problem != nil {
			return nil, problem
		}
		if c.action == submitAnswer && answer == nil {
			return nil, invalidTestField("answer", "Для попытки нужен ответ")
		}
	case startAttempt, nextAttempt, finalizeAssignment:
		if c.attemptID != "" || c.itemID != "" || c.answer != nil {
			return nil, invalidTestField("action", "Лишние параметры команды назначения")
		}
	default:
		return nil, invalidTestField("action", "Неизвестная команда назначения")
	}
	if c.action == moveQuestion && !c.nextSection {
		if !validTestInteger(c.position) {
			return nil, invalidTestField("position", "Укажите позицию вопроса")
		}
	} else if c.position != 0 || c.nextSection && c.action != moveQuestion {
		return nil, invalidTestField("position", "Лишние параметры перехода")
	}
	return answer, nil
}

func (c assignmentCommand) fingerprint() (commandHash, error) {
	answer, problem := c.validatedAnswer()
	if problem != nil {
		return commandHash{}, problem
	}
	if c.action == readAttempt {
		return commandHash{}, nil
	}
	// Все поля фиксированы, UUID ключа уже входит в первичный ключ журнала.
	// testAnswer сохраняет исходный текст, порядок элементов и точные числа.
	raw, err := json.Marshal(struct {
		Action                          attemptAction
		AssignmentID, AttemptID, ItemID string
		ExpectedRevision                int64
		Position                        int
		NextSection                     bool
		Answer                          *testAnswer
	}{c.action, strings.ToLower(c.assignmentID), strings.ToLower(c.attemptID), strings.ToLower(c.itemID),
		c.expectedRevision, c.position, c.nextSection, answer})
	if err != nil {
		return commandHash{}, err
	}
	return sha256.Sum256(raw), nil
}

// При повторе подтверждение относится к исходной команде, а состояние
// и его редакция — к моменту текущего запроса.
type assignmentReceipt struct {
	acceptedRevision  int64
	acceptedAttemptID string
	replayed          bool
	revision          int64
	status, attemptID string
	serverTime        time.Time
	testDeadline      *time.Time
	sectionDeadline   *time.Time
	questionDeadline  *time.Time
	assignment        *playerAssignment
	state             *playerState
	result            *playerResult
	creditedResult    *playerCreditedResult
}

func (c assignmentCommand) previous(ctx context.Context, tx pgx.Tx, hash commandHash) (assignmentReceipt, error) {
	var out assignmentReceipt
	if c.action == readAttempt {
		return out, nil
	}
	var saved []byte
	var action string
	err := tx.QueryRow(ctx, `SELECT action, request_hash, accepted_revision, coalesce(attempt_id::text,'')
		FROM test_assignment_commands WHERE assignment_id=$1 AND request_id=$2`, c.assignmentID, c.requestID).
		Scan(&action, &saved, &out.acceptedRevision, &out.acceptedAttemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if action != string(c.action) || !bytes.Equal(saved, hash[:]) {
		return assignmentReceipt{}, errAssignmentRequest
	}
	out.replayed = true
	return out, nil
}

func (c assignmentCommand) remember(ctx context.Context, tx pgx.Tx, hash commandHash, a *lockedAssignment) error {
	tag, err := tx.Exec(ctx, `INSERT INTO test_assignment_commands
		(assignment_id, request_id, action, request_hash, attempt_id, accepted_revision)
		VALUES ($1, $2, $3, $4, nullif($5,'')::uuid, $6)`,
		c.assignmentID, c.requestID, c.action, hash[:], a.attemptID, a.revision)
	if err != nil {
		return err
	}
	return checkAttemptWrite(tag)
}
