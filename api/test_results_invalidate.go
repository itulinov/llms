package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Проверяем только состояние назначения. Аннулирование не продвигает
// таймеры открытого прохождения и не зависит от срока действия результата.
func (s pgAssignmentStore) invalidate(ctx context.Context, key, id string, in *resultInvalidateInput) (*assignmentConfirmation, error) {
	result, err := s.transact(ctx, key, id, in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		var status string
		var revision int64
		var invalidated bool
		err := tx.QueryRow(ctx, `SELECT status, revision, invalidated_at IS NOT NULL
			FROM test_assignments WHERE id=$1 FOR UPDATE`, id).Scan(&status, &revision, &invalidated)
		if err != nil {
			return assignmentChange{}, err
		}
		if status != "completed" {
			return assignmentChange{}, errResultInvalidation
		}
		if revision != in.Revision {
			return assignmentChange{}, errAssignmentChanged
		}
		if invalidated {
			return assignmentChange{}, errResultAlreadyInvalidated
		}

		// Часы PostgreSQL читаем после ожидания блокировки. Триггеры
		// назначают новую редакцию и переносят invalidated_at в журнал.
		change := assignmentChange{assignmentID: id}
		err = tx.QueryRow(ctx, `UPDATE test_assignments
			SET invalidated_at=clock_timestamp(), invalidated_by=$2, invalidation_reason=$3
			WHERE id=$1 RETURNING revision`, id, op.accountID, op.reason).Scan(&change.revision)
		return change, err
	})
	if err != nil {
		return nil, err
	}
	return result.confirmation, nil
}
