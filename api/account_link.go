package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const accountQuery = `SELECT jsonb_build_object(
			'id', a.id, 'login', a.login, 'role', a.role, 'is_active', a.is_active,
			'created_at', a.created_at, 'updated_at', a.updated_at,
			'collaborator_id', a.collaborator_id, 'fullname', c.fullname)
			FROM accounts a LEFT JOIN collaborators c ON c.id = a.collaborator_id`

func registerAccountLink(handle func(string, http.HandlerFunc), pool *pgxpool.Pool) {
	handle("PUT /admin/accounts/{id}/collaborator", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Collaborator json.RawMessage `json:"collaborator_id"`
			UpdatedAt    time.Time       `json:"updated_at"`
		}
		var target *string
		if decode(r, &in) != nil || in.UpdatedAt.IsZero() || json.Unmarshal(in.Collaborator, &target) != nil || (target != nil && *target == "") {
			fail(w, 400)
			return
		}
		ctx := r.Context()
		tx, err := pool.Begin(ctx)
		if err != nil {
			dbFail(w, err)
			return
		}
		defer tx.Rollback(ctx)
		if err = lockCardWrite(ctx, tx); err != nil {
			dbFail(w, err)
			return
		}
		if target != nil {
			var dismissed bool
			if err = tx.QueryRow(ctx, "SELECT is_dismiss FROM collaborators WHERE id=$1 FOR UPDATE", *target).Scan(&dismissed); err != nil {
				dbFail(w, err)
				return
			}
			if dismissed {
				reply(w, 409, map[string]string{"error": "employee_dismissed"})
				return
			}
		}
		id := r.PathValue("id")
		var version time.Time
		if err = tx.QueryRow(ctx, "SELECT updated_at FROM accounts WHERE id=$1 FOR UPDATE", id).Scan(&version); err != nil {
			dbFail(w, err)
			return
		}
		if !version.Equal(in.UpdatedAt) {
			reply(w, 409, map[string]string{"error": "account_changed"})
			return
		}
		// Отвязка не восстанавливает доступ и не переносит причину блокировки.
		_, err = tx.Exec(ctx, "UPDATE accounts SET collaborator_id=$2,blocked_by_dismissal=false WHERE id=$1 AND collaborator_id IS DISTINCT FROM $2", id, target)
		var account json.RawMessage
		if err == nil {
			err = tx.QueryRow(ctx, accountQuery+" WHERE a.id=$1", id).Scan(&account)
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				reply(w, 409, map[string]string{"error": "employee_linked"})
				return
			}
			dbFail(w, err)
			return
		}
		reply(w, 200, account)
	})
}
