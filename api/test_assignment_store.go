package main

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pgAssignmentStore struct {
	pool    *pgxpool.Pool
	options *assignmentOptionCache
}

func newAssignmentStore(pool *pgxpool.Pool) pgAssignmentStore {
	return pgAssignmentStore{pool: pool, options: &assignmentOptionCache{loading: make(chan struct{}, 1)}}
}

const assignmentOperationColumns = `id::text, action, request_hash, coalesce(assignment_id::text,''),
	coalesce(accepted_revision,0), created_count, (data->>'excluded_count')::integer`

// Блокировка охватывает все действия одного автора с одним ключом. SELECT
// выполняется отдельной командой READ COMMITTED, чтобы увидеть результат
// транзакции, которую пришлось ждать. Состояние назначения здесь не читаем.
func (op assignmentOperation) previous(ctx context.Context, tx pgx.Tx) (*assignmentOperationResult, error) {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", op.id); err != nil {
		return nil, err
	}
	result, err := op.scanResult(tx.QueryRow(ctx, `SELECT `+assignmentOperationColumns+`
		FROM test_assignment_operations
		WHERE idempotency_key=$1 AND ((actor_account_id=$2 AND actor_collaborator_id IS NULL)
			OR (actor_account_id IS NULL AND actor_collaborator_id=$3))`,
		op.key, op.accountID, op.collaboratorID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return result, err
}

// Первое подтверждение и все повторы собираем из одних и тех же полей БД.
func (op assignmentOperation) scanResult(row pgx.Row) (*assignmentOperationResult, error) {
	var confirmation assignmentConfirmation
	var action string
	var hash []byte
	var created int
	var excluded *int
	if err := row.Scan(&confirmation.OperationID, &action, &hash, &confirmation.AssignmentID,
		&confirmation.Revision, &created, &excluded); err != nil {
		return nil, err
	}
	if action != op.action || !bytes.Equal(hash, op.hash[:]) {
		return nil, errAssignmentKeyConflict
	}
	if action != "bulk_create" {
		return &assignmentOperationResult{confirmation: &confirmation}, nil
	}
	if excluded == nil || *excluded < 0 || created != op.expectedCount {
		return nil, errors.New("повреждено подтверждение массового назначения")
	}
	return &assignmentOperationResult{bulk: &assignmentBulkResult{
		OperationID: confirmation.OperationID, CreatedCount: created, ExcludedCount: *excluded,
	}}, nil
}

func (op assignmentOperation) creates() bool {
	return op.action == "create" || op.action == "reassign" || op.action == "self_assign" || op.action == "bulk_create"
}

func (op assignmentOperation) record(ctx context.Context, tx pgx.Tx, c assignmentChange) (*assignmentOperationResult, error) {
	audit := assignmentAudit{SchemaVersion: 1, Before: c.before, After: c.after}
	switch {
	case op.action == "cancel" || op.action == "invalidate":
		audit.Reason = op.reason
	case op.action == "bulk_create":
		if c.createdCount != op.expectedCount || c.excludedCount < 0 {
			return nil, errAssignmentPreviewChanged
		}
		audit.ExcludedCount = &c.excludedCount
	case op.creates():
		c.createdCount = 1
	case op.action == "update" || op.action == "extend":
		if c.before == nil || c.after == nil {
			return nil, errors.New("неполная история изменения сроков назначения")
		}
	}
	return op.scanResult(tx.QueryRow(ctx, `INSERT INTO test_assignment_operations
		(id, action, actor_account_id, actor_collaborator_id, actor_login, idempotency_key,
		 request_hash, assignment_id, accepted_revision, created_count, data)
		VALUES ($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::uuid,nullif($9::bigint,0),$10,$11)
		RETURNING `+assignmentOperationColumns,
		op.id, op.action, op.accountID, op.collaboratorID, op.login, op.key,
		op.hash[:], c.assignmentID, c.revision, c.createdCount, audit))
}

// apply проверяет изменяемые условия и записывает изменения только при
// первом выполнении. Отложенная ссылка creation_operation_id разрешается
// при записи подтверждения. До успешного COMMIT результат не выдаём.
func (s pgAssignmentStore) transact(ctx context.Context, key, targetID string, in assignmentInput,
	apply func(pgx.Tx, assignmentOperation) (assignmentChange, error)) (*assignmentOperationResult, error) {
	actor, _ := ctx.Value(userKey{}).(user)
	op, err := newAssignmentOperation(actor, key, targetID, in)
	if err != nil {
		return nil, err
	}
	var result *assignmentOperationResult
	var change assignmentChange
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		previous, err := op.previous(ctx, tx)
		if err != nil || previous != nil {
			result = previous
			return err
		}
		if op.creates() {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1)", adminLock); err != nil {
				return err
			}
		}
		change, err = apply(tx, op)
		if err != nil || change.timeAdvanced {
			return err
		}
		if !op.creates() && !strings.EqualFold(change.assignmentID, targetID) {
			return errors.New("изменённое назначение не соответствует запросу")
		}
		result, err = op.record(ctx, tx, change)
		return err
	})
	if err != nil {
		return nil, err
	}
	if change.timeAdvanced {
		// Переход уже зафиксирован. Ключ отклонённой правки остаётся свободным.
		return nil, errAssignmentChanged
	}
	return result, nil
}
