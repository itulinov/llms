package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (a *lockedAssignment) cancel(ctx context.Context, tx pgx.Tx, in *assignmentCancelInput) error {
	if a.revision != in.Revision {
		return errAssignmentChanged
	}
	if a.status != "assigned" && a.status != "in_progress" {
		return errAssignmentCancellation
	}
	// Триггер разрешает закрыть попытку только пока открыто назначение.
	// Сохраняем её исторические сроки, позицию и ответы без расчёта баллов.
	if a.active != nil {
		tag, err := tx.Exec(ctx, `UPDATE test_assignment_attempts
			SET status='cancelled', finished_at=$3, finish_reason='cancelled'
			WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision, a.now)
		if err != nil {
			return err
		}
		if err := checkAttemptWrite(tag); err != nil {
			return err
		}
	}
	return tx.QueryRow(ctx, `UPDATE test_assignments
		SET status='cancelled', finished_at=$3, finish_reason='cancelled',
			expires_at=NULL, next_timeout_at=NULL, next_attempt_at=NULL
		WHERE id=$1 AND revision=$2 AND status IN ('assigned','in_progress') RETURNING revision`,
		a.id, a.revision, a.now).Scan(&a.revision)
}
