package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Под adminLock проверяем текущую связь в БД, включая изменения после входа.
func allowPortalPassword(w http.ResponseWriter, ctx context.Context, tx pgx.Tx, id string) bool {
	actor := ctx.Value(userKey{}).(user)
	var self bool
	err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM accounts WHERE id=$1 AND collaborator_id=$2)", actor.ID, id).Scan(&self)
	if err != nil {
		dbFail(w, err)
		return false
	}
	if self {
		fail(w, http.StatusForbidden)
		return false
	}
	return true
}

var errPortalLoginRequired = errors.New("portal login required")

func setPortalPassword(ctx context.Context, tx pgx.Tx, id, hash string) error {
	result, err := tx.Exec(ctx, `INSERT INTO portal_credentials(collaborator_id,password_hash)
		SELECT id,$2 FROM collaborators WHERE id=$1 AND nullif(btrim(login),'') IS NOT NULL
		ON CONFLICT(collaborator_id) DO UPDATE SET password_hash=excluded.password_hash`, id, hash)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return errPortalLoginRequired
	}
	_, err = tx.Exec(ctx, "DELETE FROM portal_sessions WHERE collaborator_id=$1", id)
	return err
}

func changeEmployeePassword(pool *pgxpool.Pool) http.HandlerFunc {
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
		if !allowPortalPassword(w, ctx, tx, id) {
			return
		}
		var version time.Time
		if err = tx.QueryRow(ctx, "SELECT updated_at FROM collaborators WHERE id=$1 FOR UPDATE", id).Scan(&version); err != nil {
			dbFail(w, err)
			return
		}
		if !version.Equal(in.UpdatedAt) {
			reply(w, http.StatusConflict, map[string]string{"error": "employee_changed"})
			return
		}
		err = setPortalPassword(ctx, tx, id, hash)
		if errors.Is(err, errPortalLoginRequired) {
			reply(w, http.StatusConflict, map[string]string{"error": "portal_login_required"})
			return
		}
		var author string
		if err == nil {
			err = tx.QueryRow(ctx, "UPDATE collaborators SET updated_at=now() WHERE id=$1 RETURNING updated_at,updated_by", id).Scan(&version, &author)
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]any{"updated_at": version, "updated_by": author})
	}
}
