package main

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func changeAccountPassword(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Password  string    `json:"password"`
			UpdatedAt time.Time `json:"updated_at"`
		}
		if decode(r, &in) != nil || in.UpdatedAt.IsZero() || !validPassword(in.Password) {
			fail(w, http.StatusBadRequest)
			return
		}
		hash, err := hashPassword(in.Password)
		if err != nil {
			fail(w, http.StatusServiceUnavailable)
			return
		}

		ctx := r.Context()
		actor := ctx.Value(userKey{}).(user)
		id := r.PathValue("id")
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

		var self bool
		var version time.Time
		err = tx.QueryRow(ctx, `SELECT id=$2, updated_at FROM accounts
			WHERE id=$1 AND role='admin' FOR UPDATE`, id, actor.ID).Scan(&self, &version)
		if err != nil {
			dbFail(w, err)
			return
		}
		if self {
			fail(w, http.StatusForbidden)
			return
		}
		if !version.Equal(in.UpdatedAt) {
			reply(w, http.StatusConflict, map[string]string{"error": "account_changed"})
			return
		}
		err = tx.QueryRow(ctx, "UPDATE accounts SET password_hash=$2 WHERE id=$1 RETURNING updated_at", id, hash).Scan(&version)
		if err == nil {
			_, err = tx.Exec(ctx, "DELETE FROM auth_sessions WHERE account_id=$1", id)
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]time.Time{"updated_at": version})
	}
}
