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

func registerAccountWrites(handle func(string, http.HandlerFunc), pool *pgxpool.Pool) {
	write := func(w http.ResponseWriter, r *http.Request) {
		creating := r.Method == http.MethodPost
		var target *string
		var login, hash string
		var updatedAt time.Time
		var active *bool
		if creating {
			var in struct {
				Active       *bool   `json:"is_active"`
				Login        string  `json:"login"`
				Password     string  `json:"password"`
				Collaborator *string `json:"collaborator_id"`
			}
			if decode(r, &in) != nil || (in.Collaborator != nil && *in.Collaborator == "") {
				fail(w, 400)
				return
			}
			var err error
			login, err = normalizeLogin(in.Login)
			if err != nil || !validPassword(in.Password) {
				fail(w, 400)
				return
			}
			hash, err = hashPassword(in.Password)
			if err != nil {
				fail(w, 503)
				return
			}
			target = in.Collaborator
			active = in.Active
		} else {
			var in struct {
				Active       *bool           `json:"is_active"`
				Collaborator json.RawMessage `json:"collaborator_id"`
				UpdatedAt    time.Time       `json:"updated_at"`
			}
			if decode(r, &in) != nil || in.UpdatedAt.IsZero() || json.Unmarshal(in.Collaborator, &target) != nil || (target != nil && *target == "") {
				fail(w, 400)
				return
			}
			updatedAt = in.UpdatedAt
			active = in.Active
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
		status := http.StatusOK
		if creating {
			status = http.StatusCreated
			err = tx.QueryRow(ctx, `INSERT INTO accounts(login,password_hash,role,collaborator_id,is_active)
                VALUES($1,$2,'admin',$3,COALESCE($4,true)) RETURNING id::text`, login, hash, target, active).Scan(&id)
		} else {
			var version time.Time
			var wasActive bool
			if err = tx.QueryRow(ctx, "SELECT updated_at,is_active FROM accounts WHERE id=$1 FOR UPDATE", id).Scan(&version, &wasActive); err != nil {
				dbFail(w, err)
				return
			}
			if !version.Equal(updatedAt) {
				reply(w, 409, map[string]string{"error": "account_changed"})
				return
			}
			if active == nil {
				active = &wasActive
			}
			if wasActive && !*active {
				err = prepareAccountBlock(ctx, tx, id, wasActive)
				if errors.Is(err, errConflict) {
					reply(w, 409, map[string]string{"error": "last_active_admin"})
					return
				}
				if err != nil {
					dbFail(w, err)
					return
				}
			}
			_, err = tx.Exec(ctx, `UPDATE accounts SET collaborator_id=$2,is_active=$3,blocked_by_dismissal=false
				WHERE id=$1 AND (collaborator_id IS DISTINCT FROM $2 OR is_active <> $3)`, id, target, *active)
		}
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
				code := "employee_linked"
				if pg.ConstraintName == "accounts_login_lower_idx" {
					code = "account_login_taken"
				}
				reply(w, 409, map[string]string{"error": code})
				return
			}
			dbFail(w, err)
			return
		}
		reply(w, status, account)
	}
	handle("PUT /admin/accounts/{id}/password", changeAccountPassword(pool))
	handle("POST /admin/accounts", write)
	handle("PUT /admin/accounts/{id}", write)
	handle("PUT /admin/accounts/{id}/collaborator", write)
}
