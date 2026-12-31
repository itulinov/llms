package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Портал идентифицирует сотрудника напрямую. Связь с accounts не даёт прав.
type portalStore struct{ pool *pgxpool.Pool }

const portalIdentity = `c.id::text,c.login,c.fullname`
const portalJoin = ` FROM collaborators c JOIN portal_credentials p ON p.collaborator_id=c.id `
const activePortalSession = portalJoin + `JOIN portal_sessions s ON s.collaborator_id=c.id
	WHERE s.token_hash=$1 AND s.expires_at>clock_timestamp() AND p.is_active AND NOT c.is_dismiss AND c.login IS NOT NULL`
const portalLoginMatch = `lower(c.login COLLATE pg_catalog.pg_c_utf8)=lower($1::text COLLATE pg_catalog.pg_c_utf8)`

var errPortalSession = errors.New("портальная сессия недействительна")

// Удерживаем доступ и конкретную сессию до фиксации. Проверяем срок ещё
// раз после получения обеих блокировок, если пришлось ждать внутри SELECT.
func lockPortalSession(ctx context.Context, tx pgx.Tx, owner string) error {
	actor, ok := ctx.Value(userKey{}).(user)
	hash, hasHash := ctx.Value(sessionHashKey{}).([32]byte)
	if !ok || !hasHash || actor.ID != owner || actor.Role != "" {
		return errPortalSession
	}
	session, err := tx.Exec(ctx, `WITH locked AS MATERIALIZED (
		SELECT s.expires_at`+activePortalSession+`
		AND c.id=$2 AND c.login=$3 FOR SHARE OF p, s
	) SELECT 1 FROM locked WHERE expires_at>clock_timestamp()`, hash[:], owner, actor.Login)
	if err != nil {
		return err
	}
	if session.RowsAffected() != 1 {
		return errPortalSession
	}
	return nil
}

func (s portalStore) credentials(ctx context.Context, login string) (u user, hash string, active bool, err error) {
	err = s.pool.QueryRow(ctx, "SELECT "+portalIdentity+",p.password_hash,p.is_active AND NOT c.is_dismiss"+portalJoin+"WHERE "+portalLoginMatch, login).Scan(&u.ID, &u.Login, &u.Fullname, &hash, &active)
	u.CollaboratorID = &u.ID
	return
}
func (s portalStore) session(ctx context.Context, token []byte) (u user, err error) {
	h := sha256.Sum256(token)
	err = s.pool.QueryRow(ctx, "SELECT "+portalIdentity+activePortalSession, h[:]).Scan(&u.ID, &u.Login, &u.Fullname)
	u.CollaboratorID = &u.ID
	return
}
func (s portalStore) create(ctx context.Context, id string, token []byte, ttl time.Duration) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Тот же порядок блокировок, что при изменении пароля и увольнении.
	var login, hash string
	if err = tx.QueryRow(ctx, "SELECT login FROM collaborators WHERE id=$1 AND NOT is_dismiss AND login IS NOT NULL FOR UPDATE", id).Scan(&login); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, "SELECT password_hash FROM portal_credentials WHERE collaborator_id=$1 AND is_active FOR UPDATE", id).Scan(&hash); err != nil {
		return err
	}
	if ctx.Value(verifiedHashKey{}) != hash || ctx.Value(verifiedLoginKey{}) != login {
		return pgx.ErrNoRows
	}
	h := sha256.Sum256(token)
	if _, err = tx.Exec(ctx, `INSERT INTO portal_sessions(collaborator_id,token_hash,expires_at) VALUES($1,$2,now()+$3::bigint*interval '1 microsecond')`, id, h[:], ttl.Microseconds()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type verifiedLoginKey struct{}

func (s portalStore) revoke(ctx context.Context, token []byte) error {
	h := sha256.Sum256(token)
	_, err := s.pool.Exec(ctx, "DELETE FROM portal_sessions WHERE token_hash=$1", h[:])
	return err
}
