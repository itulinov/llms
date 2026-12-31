package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
)

type assignmentOperation struct {
	id, action, key, login    string
	accountID, collaboratorID *string
	hash                      [sha256.Size]byte
	reason                    string
	expectedCount             int
}

// Вход уже прошёл readAssignmentRequest. В отпечаток входит и UUID из пути:
// у self_assign это тест, у остальных адресных действий — назначение.
func newAssignmentOperation(actor user, key, targetID string, in assignmentInput) (assignmentOperation, error) {
	var op assignmentOperation
	switch v := in.(type) {
	case *assignmentCreateInput:
		op.action = "create"
	case *assignmentBulkInput:
		op.action, op.expectedCount = "bulk_create", v.ExpectedCount
	case *assignmentReassignInput:
		op.action = "reassign"
	case *assignmentSelfInput:
		op.action = "self_assign"
	case *assignmentUpdateInput:
		op.action = "update"
	case *assignmentExtendInput:
		op.action = "extend"
	case *assignmentCancelInput:
		op.action, op.reason = "cancel", v.Reason
	case *resultInvalidateInput:
		op.action, op.reason = "invalidate", v.Reason
	default:
		return op, errors.New("запрос не является операцией назначения")
	}
	if !questionUUID.MatchString(key) {
		return op, invalidAssignmentField("Idempotency-Key", "Укажите один UUID операции")
	}
	if op.action == "create" || op.action == "bulk_create" {
		if targetID != "" {
			return op, invalidAssignmentField("id", "Лишний идентификатор в пути")
		}
	} else if !questionUUID.MatchString(targetID) {
		return op, invalidAssignmentField("id", "Укажите полный UUID")
	}

	// Даже при совпадении UUID в accounts и collaborators пространства
	// ключей различаются. Логин может измениться между запросами.
	owner := strings.ToLower(actor.ID)
	namespace := "test_assignment_operations:admin"
	switch {
	case actor.Role == "admin" && op.action != "self_assign":
		op.accountID = &owner
	case actor.Role == "" && actor.CollaboratorID != nil && *actor.CollaboratorID == actor.ID && op.action == "self_assign":
		op.collaboratorID = &owner
		namespace = "test_assignment_operations:portal"
	default:
		return op, errors.New("автор не соответствует операции назначения")
	}
	op.key, op.login = strings.ToLower(key), actor.Login
	op.id = creationID(namespace, owner, op.key).String()
	raw, err := json.Marshal(struct {
		Action   string          `json:"action"`
		TargetID string          `json:"target_id"`
		Input    assignmentInput `json:"input"`
	}{op.action, strings.ToLower(targetID), in})
	if err != nil {
		return op, err
	}
	op.hash = sha256.Sum256(raw)
	return op, nil
}

func (op assignmentOperation) assignmentKey(collaboratorID string) string {
	return creationID("test_assignments", op.id, strings.ToLower(collaboratorID)).String()
}

// Подтверждение восстанавливается из колонок журнала и числа исключений.
// Снимки параметров и причина отмены или аннулирования нужны только для истории.
type assignmentAudit struct {
	SchemaVersion int               `json:"schema_version"`
	Before        *assignmentPeriod `json:"before,omitempty"`
	After         *assignmentPeriod `json:"after,omitempty"`
	Reason        string            `json:"reason,omitempty"`
	ExcludedCount *int              `json:"excluded_count,omitempty"`
}

type assignmentChange struct {
	timeAdvanced                bool // Сохранён только переход по таймеру, операция отклонена.
	assignmentID                string
	revision                    int64
	createdCount, excludedCount int
	before, after               *assignmentPeriod
}

type assignmentOperationResult struct {
	confirmation *assignmentConfirmation
	bulk         *assignmentBulkResult
}
