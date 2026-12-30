package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s pgAssignmentStore) create(ctx context.Context, key, targetID string, input assignmentInput) (*assignmentConfirmation, error) {
	result, err := s.transact(ctx, key, targetID, input, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		switch in := input.(type) {
		case *assignmentCreateInput:
			return in.assign(ctx, tx, op, "", 0)
		case *assignmentSelfInput:
			return in.assignSelf(ctx, tx, op, targetID)
		case *assignmentReassignInput:
			// Здесь читаем только неизменяемую пару. Редакцию и статус
			// проверяем под блокировкой после теста и сотрудника.
			next := assignmentCreateInput{assignmentVersion: in.assignmentVersion, assignmentPeriod: in.assignmentPeriod}
			err := tx.QueryRow(ctx, `SELECT test_id::text, collaborator_id::text
				FROM test_assignments WHERE id=$1`, targetID).Scan(&next.TestID, &next.CollaboratorID)
			if err != nil {
				return assignmentChange{}, err
			}
			return next.assign(ctx, tx, op, targetID, in.Revision)
		default:
			return assignmentChange{}, errors.New("неверный запрос создания назначения")
		}
	})
	if err != nil {
		return nil, err
	}
	return result.confirmation, nil
}

func (p *assignmentPublication) readTest(ctx context.Context, tx pgx.Tx, testID string, lock bool) error {
	query := "SELECT status, access_mode FROM tests WHERE id=$1"
	if lock {
		query += " FOR SHARE"
	}
	err := tx.QueryRow(ctx, query, testID).Scan(&p.status, &p.accessMode)
	if errors.Is(err, pgx.ErrNoRows) {
		return &assignmentError{Code: "test_assignment_not_found", Field: "test_id", Message: "Тест не найден"}
	}
	return err
}

// Отдельный запрос после FOR SHARE видит и публикацию, фиксацию
// которой пришлось ждать при блокировке теста в READ COMMITTED.
func (p *assignmentPublication) readVersion(ctx context.Context, tx pgx.Tx, testID string, selected assignmentVersion, lock bool) (*testSnapshot, error) {
	query := `SELECT ` + publicationColumns + `, data,
		(SELECT max(version) FROM test_versions WHERE test_id=$1)
		FROM test_versions WHERE test_id=$1 AND id=$2`
	if lock {
		query += " FOR SHARE"
	}
	err := tx.QueryRow(ctx, query, testID, selected.TestVersionID).
		Scan(append(p.publication.targets(), &p.data, &p.latest)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errAssignmentUnavailable
	}
	if err != nil {
		return nil, err
	}
	snapshot, problem := p.forAdmin(testID, selected)
	if problem != nil {
		return nil, problem
	}
	return snapshot, nil
}

func (p assignmentPeriod) assignmentTime(ctx context.Context, tx pgx.Tx, snapshot *testSnapshot) (time.Time, error) {
	var now time.Time
	if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return now, err
	}
	if problem := p.validate(snapshot, now); problem != nil {
		return now, problem
	}
	return now, nil
}

func (in assignmentCreateInput) assign(ctx context.Context, tx pgx.Tx, op assignmentOperation, previousID string, revision int64) (assignmentChange, error) {
	var change assignmentChange
	var p assignmentPublication
	if err := p.readTest(ctx, tx, in.TestID, true); err != nil {
		return change, err
	}
	e, err := in.lockRecipient(ctx, tx, previousID, revision)
	if err != nil {
		return change, err
	}
	if problem := e.forAdmin(previousID != ""); problem != nil {
		return change, problem
	}
	snapshot, err := p.readVersion(ctx, tx, in.TestID, in.assignmentVersion, true)
	if err != nil {
		return change, err
	}
	return in.insert(ctx, tx, op, previousID, snapshot)
}

func (in assignmentCreateInput) insert(ctx context.Context, tx pgx.Tx, op assignmentOperation, previousID string, snapshot *testSnapshot) (assignmentChange, error) {
	var change assignmentChange
	now, err := in.assignmentTime(ctx, tx, snapshot)
	if err != nil {
		if _, invalidPeriod := err.(*assignmentError); invalidPeriod && op.action == "self_assign" {
			return change, errAssignmentSelf
		}
		return change, err
	}

	source := "manual"
	if op.action == "self_assign" {
		source = "self"
	}
	change.after = &in.assignmentPeriod
	err = tx.QueryRow(ctx, `INSERT INTO test_assignments
		(test_id, test_version_id, collaborator_id, source_type, creation_method, assigned_by,
		 creation_operation_id, assignment_key, previous_assignment_id, available_from, due_at,
		 time_limit_seconds, assigned_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$4,$5,$6,$7,nullif($8,'')::uuid,$9,$10,$11,$12,$12,$12)
		RETURNING id::text, revision`,
		in.TestID, in.TestVersionID, in.CollaboratorID, source, op.accountID, op.id, op.assignmentKey(in.CollaboratorID),
		previousID, in.AvailableFrom, in.DueAt, in.TimeLimitSeconds, now).Scan(&change.assignmentID, &change.revision)
	return change, err
}

// Блокировка сотрудника сериализует выдачи с разными ключами даже при
// пустой истории. Прежние строки без операции создания тоже участвуют.
func (in assignmentCreateInput) lockRecipient(ctx context.Context, tx pgx.Tx, previousID string, revision int64) (assignmentEligibility, error) {
	var e assignmentEligibility
	err := tx.QueryRow(ctx, "SELECT is_dismiss FROM collaborators WHERE id=$1 FOR NO KEY UPDATE", in.CollaboratorID).
		Scan(&e.dismissed)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, &assignmentError{Code: "test_assignment_not_found", Field: "collaborator_id", Message: "Сотрудник не найден"}
	}
	if err != nil {
		return e, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text, status, revision FROM test_assignments
		WHERE collaborator_id=$1 AND test_id=$2 ORDER BY assigned_at DESC, id DESC FOR SHARE`,
		in.CollaboratorID, in.TestID)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	var previousRevision int64
	for rows.Next() {
		var id, status string
		var current int64
		if err := rows.Scan(&id, &status, &current); err != nil {
			return e, err
		}
		if id == previousID {
			previousRevision = current
		}
		if status == "assigned" || status == "in_progress" {
			if e.openID == "" {
				e.openID = id
			}
		} else if e.closedID == "" {
			e.closedID = id
		}
	}
	if err := rows.Err(); err != nil {
		return e, err
	}
	if previousID != "" && previousRevision == 0 {
		return e, errAssignmentMissing
	}
	if previousRevision != revision {
		return e, errAssignmentChanged
	}
	return e, nil
}
