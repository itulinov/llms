package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Как и у фонового обработчика, время читаем после блокировки назначения,
// активной попытки и вопросов. Администратор не выдаёт сотруднику вопрос.
func (s pgAttemptStore) prepareAdminChange(ctx context.Context, tx pgx.Tx, a *lockedAssignment) (bool, error) {
	if err := a.scan(tx.QueryRow(ctx, selectAssignment+"WHERE id=$1 FOR UPDATE", a.id)); err != nil {
		return false, err
	}
	if a.status != "assigned" && a.status != "in_progress" {
		return false, nil
	}
	// До первого запуска истечение due_at не зависит от состояния публикации.
	if a.status == "in_progress" {
		if err := a.load(ctx, tx); err != nil {
			return false, err
		}
	}
	if err := s.readTime(ctx, tx, a); err != nil {
		return false, err
	}
	if a.advance() {
		return true, a.save(ctx, tx)
	}
	return false, nil
}

func (s pgAssignmentStore) applyAdminChange(ctx context.Context, key, id string, input assignmentInput) (*assignmentConfirmation, error) {
	attempts := pgAttemptStore{pool: s.pool}
	result, err := s.transact(ctx, key, id, input, func(tx pgx.Tx, _ assignmentOperation) (assignmentChange, error) {
		a := lockedAssignment{id: id}
		advanced, err := attempts.prepareAdminChange(ctx, tx, &a)
		if err != nil || advanced {
			return assignmentChange{timeAdvanced: advanced}, err
		}

		before := assignmentPeriod{AvailableFrom: a.availableFrom, DueAt: a.dueAt, TimeLimitSeconds: a.timeLimitSeconds}
		change := assignmentChange{assignmentID: a.id, before: &before}
		switch in := input.(type) {
		case *assignmentUpdateInput:
			change.after = &in.assignmentPeriod
			err = a.updatePeriod(ctx, tx, in)
		case *assignmentExtendInput:
			after := before
			after.DueAt = &in.DueAt
			change.after = &after
			err = a.extend(ctx, tx, in)
		case *assignmentCancelInput:
			err = a.cancel(ctx, tx, in)
		default:
			return assignmentChange{}, errors.New("неверная операция изменения назначения")
		}
		change.revision = a.revision
		return change, err
	})
	if err != nil {
		var problem *testError
		if errors.As(err, &problem) && problem.Field == "version" {
			return nil, errAssignmentUnavailable
		}
		return nil, err
	}
	return result.confirmation, nil
}

func (a *lockedAssignment) updatePeriod(ctx context.Context, tx pgx.Tx, in *assignmentUpdateInput) error {
	if a.revision != in.Revision {
		return errAssignmentChanged
	}
	if a.status != "assigned" || a.startedAt != nil {
		return errAssignmentUpdate
	}
	if err := a.load(ctx, tx); err != nil {
		return err
	}
	if problem := in.validate(a.snapshot, a.now); problem != nil {
		return problem
	}
	// До запуска обработчик выбирает due_at напрямую. Фактический срок
	// определяется движком только при первом запуске.
	return tx.QueryRow(ctx, `UPDATE test_assignments
		SET available_from=$3, due_at=$4, time_limit_seconds=$5
		WHERE id=$1 AND revision=$2 AND status='assigned' RETURNING revision`,
		a.id, a.revision, in.AvailableFrom, in.DueAt, in.TimeLimitSeconds).Scan(&a.revision)
}

func (a *lockedAssignment) extend(ctx context.Context, tx pgx.Tx, in *assignmentExtendInput) error {
	if a.revision != in.Revision {
		return errAssignmentChanged
	}
	due, problem := in.effectiveDeadline(a)
	if problem != nil {
		return problem
	}
	var expires *time.Time
	if a.active != nil {
		a.active.setDeadline(a.attemptLimit(), due)
		if err := a.updateDeadlines(); err != nil {
			return err
		}
		if _, err := a.resultValidUntil(a.active.latestFinish(a.before.startedAt)); err != nil {
			return invalidAssignmentPeriod("due_at", "Срок действия результата выходит за допустимый диапазон дат")
		}
		expires = a.active.testDeadline
	} else {
		// next_attempt_at задан завершением предыдущей попытки и интервалом.
		// Меняется только момент закрытия окна повторного запуска.
		before, problem := a.startBefore(due)
		if problem != nil {
			return errAssignmentExtension
		}
		a.nextTimeoutAt = attemptTimestamp(before)
	}
	err := tx.QueryRow(ctx, `UPDATE test_assignments
		SET due_at=$3, effective_due_at=$4, expires_at=$5, next_timeout_at=$6
		WHERE id=$1 AND revision=$2 AND status='in_progress' RETURNING revision`,
		a.id, a.revision, in.DueAt, due, expires, a.nextTimeoutAt).Scan(&a.revision)
	if err != nil || a.active == nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE test_assignment_attempts SET effective_due_at=$3, expires_at=$4
		WHERE id=$1 AND revision=$2 AND status='in_progress'`, a.attemptID, a.attemptRevision, due, expires)
	if err != nil {
		return err
	}
	return checkAttemptWrite(tag)
}
