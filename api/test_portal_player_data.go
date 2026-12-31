package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const invalidatedResultMessage = "Результат аннулирован"

type portalPlayerList = testPage[portalPlayerListItem]

// Из карточки назначения сотруднику нужны только сведения о публикации,
// сроки и доступные действия. Данные получателя и автора остаются в Admin.
type portalPlayerListItem struct {
	ID            string     `json:"id"`
	TestName      string     `json:"test_name"`
	Version       int        `json:"version"`
	AssignedAt    time.Time  `json:"assigned_at"`
	Status        string     `json:"status"`
	AvailableFrom *time.Time `json:"available_from"`
	DueAt         *time.Time `json:"due_at"`
	assignmentProgress
	CanFinalize bool `json:"can_finalize"`
}

type portalPlayerDetail struct {
	portalPlayerListItem
	Revision    int64                    `json:"revision"`
	Instruction *portalPlayerInstruction `json:"instruction,omitempty"`
}

// Число вопросов учитывает выборку, а длительность — индивидуальный лимит.
// Для условий успешности достаточно порога теста и требования пройти разделы.
type portalPlayerInstruction struct {
	Description          string       `json:"description"`
	Instructions         string       `json:"instructions"`
	SectionsCount        int          `json:"sections_count"`
	QuestionsCount       int          `json:"questions_count"`
	TimeLimitSeconds     *int         `json:"time_limit_seconds"`
	CompletionPeriodDays *int         `json:"completion_period_days"`
	DeadlinePolicy       string       `json:"deadline_policy"`
	Attempts             testAttempts `json:"attempts"`
	PassingMode          string       `json:"passing_mode"`
	PassingPercent       *testNumber  `json:"passing_percent"`
	PassingPoints        *testNumber  `json:"passing_points"`
	RequireAllSections   bool         `json:"require_all_sections"`
}

// Для state подтверждения нет. При повторе принятая редакция и попытка
// могут отличаться от текущих, а при первой записи replayed явно равен false.
type PortalPlayerConfirmation struct {
	RequestID         string `json:"request_id"`
	AcceptedRevision  int64  `json:"accepted_revision"`
	AcceptedAttemptID string `json:"accepted_attempt_id,omitempty"`
	Replayed          bool   `json:"replayed"`
}

type portalPlayerReceipt struct {
	*PortalPlayerConfirmation
	AssignmentID     string                      `json:"assignment_id"`
	Revision         int64                       `json:"revision"`
	Status           string                      `json:"status"`
	ServerTime       time.Time                   `json:"server_time"`
	AttemptID        string                      `json:"attempt_id,omitempty"`
	Assignment       *playerAssignment           `json:"assignment,omitempty"`
	State            *playerState                `json:"state,omitempty"`
	TestDeadline     *time.Time                  `json:"test_deadline,omitempty"`
	SectionDeadline  *time.Time                  `json:"section_deadline,omitempty"`
	QuestionDeadline *time.Time                  `json:"question_deadline,omitempty"`
	Result           *portalPlayerResult         `json:"result,omitempty"`
	CreditedResult   *portalPlayerCreditedResult `json:"credited_result,omitempty"`
}

// playerTotals уже учитывает настройки показа. Разделы и разбор из
// внутренних playerResult и playerCreditedResult в контракт не входят.
type portalPlayerResult struct {
	CompletionMessage string `json:"completion_message"`
	playerTotals
}

type portalPlayerCreditedResult struct {
	AttemptNumber int `json:"attempt_number"`
	playerTotals
}

func portalPlayerResponse(cmd assignmentCommand, r *assignmentReceipt) portalPlayerReceipt {
	out := portalPlayerReceipt{
		AssignmentID: cmd.assignmentID, Revision: r.revision, Status: r.status, ServerTime: r.serverTime,
	}
	if r.acceptedRevision > 0 {
		out.PortalPlayerConfirmation = &PortalPlayerConfirmation{
			RequestID: cmd.requestID, AcceptedRevision: r.acceptedRevision,
			AcceptedAttemptID: r.acceptedAttemptID, Replayed: r.replayed,
		}
	}
	if r.status != "in_progress" && r.status != "completed" {
		return out
	}
	out.Assignment = r.assignment
	if r.status == "in_progress" && r.attemptID != "" {
		out.AttemptID, out.State = r.attemptID, r.state
		out.TestDeadline, out.SectionDeadline, out.QuestionDeadline = r.testDeadline, r.sectionDeadline, r.questionDeadline
		return out
	}
	if last := r.result; last != nil {
		out.Result = &portalPlayerResult{CompletionMessage: last.CompletionMessage, playerTotals: last.playerTotals}
	}
	if credit := r.creditedResult; credit != nil {
		out.CreditedResult = &portalPlayerCreditedResult{AttemptNumber: credit.AttemptNumber, playerTotals: credit.playerTotals}
	}
	return out
}

// UUID назначения берём из пути. Читаем только поля конкретного действия,
// чтобы даже null, false и 0 не могли скрыть несовместимый параметр.
func parsePortalPlayerCommand(assignmentID string, raw json.RawMessage) (assignmentCommand, *testError) {
	cmd := assignmentCommand{assignmentID: assignmentID}
	root := readTestRoot(raw)
	root.readRequired("action", &cmd.action)
	if root.problem != nil {
		return assignmentCommand{}, finishTestObject(root)
	}
	switch cmd.action {
	case readAttempt:
	case startAttempt, nextAttempt, finalizeAssignment, submitAnswer, moveQuestion, finishAttempt:
		root.readRequired("request_id", &cmd.requestID)
		root.readRequired("expected_revision", &cmd.expectedRevision)
	default:
		return assignmentCommand{}, invalidTestField("action", "Неизвестная команда прохождения")
	}
	switch cmd.action {
	case submitAnswer, moveQuestion, finishAttempt:
		root.readRequired("attempt_id", &cmd.attemptID)
		root.readRequired("item_id", &cmd.itemID)
		// Сохраняем явный null для перехода и завершения. Для attempt
		// его отклоняет общая проверка перед вычислением отпечатка.
		cmd.answer = root.fields["answer"]
		delete(root.fields, "answer")
		if root.problem == nil && cmd.answer == nil {
			return assignmentCommand{}, invalidTestField("answer", "Обязательное поле отсутствует")
		}
	}
	if cmd.action == moveQuestion {
		if _, ok := root.fields["next_section"]; ok {
			root.readRequired("next_section", &cmd.nextSection)
			if root.problem == nil && !cmd.nextSection {
				return assignmentCommand{}, invalidTestField("next_section", "Для перехода в следующий раздел укажите true")
			}
		} else {
			root.readRequired("position", &cmd.position)
		}
	}
	if p := root.problem; p != nil {
		return assignmentCommand{}, invalidTestField(p.Field, p.Message)
	}
	for key := range root.fields {
		return assignmentCommand{}, invalidTestField(key, "Поле недопустимо для этой команды")
	}
	answer, problem := cmd.validatedAnswer()
	if problem != nil {
		return assignmentCommand{}, problem
	}
	if answer != nil {
		if problem := validatePortalPlayerAnswer(answer); problem != nil {
			return assignmentCommand{}, problem
		}
	}
	return cmd, nil
}

// На входе проверяем UUID независимо от варианта, в том числе элементы
// null, которые encoding/json читает в []string как пустые строки.
// Выданный состав, лимиты и допустимость пропуска проверит движок.
func validatePortalPlayerAnswer(a *testAnswer) *testError {
	ids := make(questionIDs)
	check := func(id, field string) *testError {
		if p := ids.add(id, field); p != nil {
			return invalidTestField(field, p.Message)
		}
		return nil
	}
	switch {
	case a.Value != nil, strings.TrimSpace(a.Text) != "":
		return nil
	case a.OptionID != "":
		return check(a.OptionID, "answer.option_id")
	case len(a.Pairs) > 0:
		for i, pair := range a.Pairs {
			path := fmt.Sprintf("answer.pairs[%d]", i)
			if p := check(pair.LeftID, path+".left_id"); p != nil {
				return p
			}
			if p := check(pair.RightID, path+".right_id"); p != nil {
				return p
			}
		}
	case len(a.OptionIDs) > 0, len(a.OrderedIDs) > 0:
		values, path := a.OptionIDs, "answer.option_ids"
		if a.OrderedIDs != nil {
			values, path = a.OrderedIDs, "answer.ordered_ids"
		}
		for i, id := range values {
			if p := check(id, fmt.Sprintf("%s[%d]", path, i)); p != nil {
				return p
			}
		}
	default:
		return invalidTestField("answer", "Укажите непустой ответ")
	}
	return nil
}
