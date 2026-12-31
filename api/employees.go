package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

const adminLock int64 = 2026111301

// Транзакционный параметр виден и вложенным кадровым триггерам.
func lockCardWrite(ctx context.Context, tx pgx.Tx) error {
	actor := ctx.Value(userKey{}).(user)
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1), set_config('lms.actor_login', $2, true)", adminLock, actor.Login)
	return err
}

type employeeInput struct {
	PortalPassword string          `json:"portal_password"`
	Code           *string         `json:"code"`
	Lastname       string          `json:"lastname"`
	Firstname      *string         `json:"firstname"`
	Middlename     *string         `json:"middlename"`
	Email          *string         `json:"email"`
	HireDate       *string         `json:"hire_date"`
	DismissDate    *string         `json:"dismiss_date"`
	IsDismiss      bool            `json:"is_dismiss"`
	UpdatedAt      string          `json:"updated_at"`
	Login          json.RawMessage `json:"login"`
	Sex            json.RawMessage `json:"sex"`
	BirthDate      json.RawMessage `json:"birth_date"`
	login          *string
	sex            *string
	birthDate      *string
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("invalid JSON")
	}
	return nil
}

// Пустое значение очищает колонку. Пропущенное поле при обновлении
// сохраняется отдельно по признаку присутствия RawMessage.
func optionalEmployeeText(raw json.RawMessage) (*string, bool) {
	if raw == nil {
		return nil, true
	}
	var value *string
	if json.Unmarshal(raw, &value) != nil {
		return nil, false
	}
	if value == nil {
		return nil, true
	}
	text := strings.TrimSpace(*value)
	if text == "" {
		return nil, true
	}
	return &text, true
}

func (e *employeeInput) validate() bool {
	var ok bool
	e.login, ok = optionalEmployeeText(e.Login)
	if !ok || (e.login != nil && strings.ContainsRune(*e.login, 0)) {
		return false
	}
	e.sex, ok = optionalEmployeeText(e.Sex)
	if !ok || (e.sex != nil && *e.sex != "male" && *e.sex != "female") {
		return false
	}
	e.birthDate, ok = optionalEmployeeText(e.BirthDate)
	if !ok {
		return false
	}
	e.Lastname = strings.TrimSpace(e.Lastname)
	if e.Lastname == "" || len(e.Lastname) > 512 {
		return false
	}
	for _, p := range []**string{&e.Code, &e.Firstname, &e.Middlename, &e.Email, &e.HireDate, &e.DismissDate} {
		if *p != nil {
			s := strings.TrimSpace(**p)
			if s == "" {
				*p = nil
			} else {
				*p = &s
			}
		}
	}
	if e.Email != nil {
		m, err := mail.ParseAddress(*e.Email)
		if err != nil || m.Address != *e.Email {
			return false
		}
	}
	for _, d := range []*string{e.HireDate, e.DismissDate, e.birthDate} {
		if d != nil {
			if _, err := time.Parse("2006-01-02", *d); err != nil {
				return false
			}
		}
	}
	return e.HireDate == nil || e.DismissDate == nil || *e.HireDate <= *e.DismissDate
}
func dbFail(w http.ResponseWriter, e error) {
	var pg *pgconn.PgError
	switch {
	case errors.Is(e, pgx.ErrNoRows):
		fail(w, 404)
	case errors.As(e, &pg) && (pg.Code == "23505" || pg.Code == "23503"):
		fail(w, 409)
	case errors.As(e, &pg) && pg.Code == "22P02":
		fail(w, 400)
	default:
		fail(w, 503)
	}
}

const workRelationsJSON = `jsonb_build_object(
    'position_id',v.position_id,'position_name',v.position_name,
    'subdivision_id',v.position_parent_id,'subdivision_name',v.position_parent_name,
    'org_id',v.org_id,'org_name',v.org_name)`

const positionDetailsJSON = `jsonb_build_object('has_multiple_positions',
    EXISTS(SELECT 1 FROM positions WHERE collaborator_id=c.id OFFSET 1),
    'subdivision_path', (
        WITH RECURSIVE ancestors AS (
            SELECT id, name, parent_id, 0 AS depth FROM subdivisions WHERE id=v.position_parent_id
            UNION ALL
            SELECT s.id, s.name, s.parent_id, a.depth+1
            FROM subdivisions s JOIN ancestors a ON s.id=a.parent_id
        ) CYCLE id SET is_cycle USING visited
        SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'name',name) ORDER BY depth DESC), '[]'::jsonb)
        FROM ancestors WHERE NOT is_cycle
    ))`

const employeeJSON = `jsonb_build_object('id',c.id,'login',c.login,'code',c.code,'lastname',c.lastname,'firstname',c.firstname,'middlename',c.middlename,'fullname',c.fullname,'email',c.email,'sex',c.sex,'birth_date',c.birth_date,'hire_date',c.hire_date,'dismiss_date',c.dismiss_date,'is_dismiss',c.is_dismiss,'created_at',c.created_at,'created_by',c.created_by,'updated_by',c.updated_by,'updated_at',to_char(c.updated_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'account',(SELECT jsonb_build_object('id',a.id,'login',a.login,'role',a.role,'is_active',a.is_active) FROM accounts a WHERE a.collaborator_id=c.id)) || ` + workRelationsJSON

func registerEmployees(mux *http.ServeMux, a *authService, pool *pgxpool.Pool) {
	handle := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h))) }
	handle("GET /admin/accounts", func(w http.ResponseWriter, r *http.Request) {
		limit, offset, err := pagination(r)
		if err != nil {
			fail(w, http.StatusBadRequest)
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		var result json.RawMessage
		err = pool.QueryRow(r.Context(), `WITH matches AS (
			SELECT a.id, a.login, c.fullname, a.role, a.is_active
			FROM accounts a LEFT JOIN collaborators c ON c.id = a.collaborator_id
			WHERE $1 = '' OR strpos(lower(a.login), lower($1)) > 0
				OR strpos(lower(c.fullname), lower($1)) > 0
				OR strpos(a.role, lower($1)) > 0
				OR strpos(lower('Администратор'), lower($1)) > 0
				OR strpos(lower(CASE WHEN a.is_active THEN 'Активен' ELSE 'Заблокирован' END), lower($1)) > 0
		), page AS (
			SELECT * FROM matches ORDER BY lower(login), id LIMIT $2 OFFSET $3
		)
		SELECT jsonb_build_object('total', (SELECT count(*) FROM matches),
			'items', coalesce(jsonb_agg(page ORDER BY lower(login), id), '[]'::jsonb)) FROM page`,
			q, limit, offset).Scan(&result)
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
	handle("GET /admin/accounts/by-login", func(w http.ResponseWriter, r *http.Request) {
		login, err := normalizeLogin(r.URL.Query().Get("login"))
		if err != nil {
			fail(w, http.StatusBadRequest)
			return
		}
		var account json.RawMessage
		err = pool.QueryRow(r.Context(), accountQuery+" WHERE lower(a.login) = $1", login).Scan(&account)
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, http.StatusOK, account)
	})
	handle("GET /admin/collaborators", func(w http.ResponseWriter, r *http.Request) {
		limit, offset := 25, 0
		var err error
		if s := r.URL.Query().Get("limit"); s != "" {
			limit, err = strconv.Atoi(s)
		}
		if err != nil || limit < 1 || limit > 100 {
			fail(w, 400)
			return
		}
		if s := r.URL.Query().Get("offset"); s != "" {
			offset, err = strconv.Atoi(s)
		}
		if err != nil || offset < 0 {
			fail(w, 400)
			return
		}
		status := r.URL.Query().Get("status")
		if status != "" && status != "all" && status != "active" && status != "dismissed" {
			fail(w, 400)
			return
		}
		q := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(r.URL.Query().Get("q")))
		tx, e := pool.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if e != nil {
			dbFail(w, e)
			return
		}
		defer tx.Rollback(r.Context())
		where := " WHERE ($1='' OR " + cardSearch(employeeSearchDocument, "$1") + ") AND ($2 IN ('','all') OR c.is_dismiss=($2='dismissed'))"
		availableFor := r.URL.Query().Get("available_for")
		where += ` AND ($3::text='' OR (NOT c.is_dismiss AND NOT EXISTS (
            SELECT FROM accounts a WHERE a.collaborator_id=c.id AND a.id IS DISTINCT FROM nullif(nullif($3,''),'new')::uuid)))`
		if q != "" {
			q = "%" + q + "%"
		}
		var total int
		if e = tx.QueryRow(r.Context(), "SELECT count(*) FROM collaborators c"+where, q, status, availableFor).Scan(&total); e != nil {
			dbFail(w, e)
			return
		}
		rows, e := tx.Query(r.Context(), "SELECT "+employeeJSON+" FROM collaborators c LEFT JOIN v_collaborators v ON v.id=c.id"+where+" ORDER BY c.fullname,c.id LIMIT $4 OFFSET $5", q, status, availableFor, limit, offset)
		if e != nil {
			dbFail(w, e)
			return
		}
		items := []json.RawMessage{}
		for rows.Next() {
			var b []byte
			if e = rows.Scan(&b); e != nil {
				break
			}
			items = append(items, json.RawMessage(b))
		}
		rows.Close()
		if e == nil {
			e = rows.Err()
		}
		if e == nil {
			e = tx.Commit(r.Context())
		}
		if e != nil {
			dbFail(w, e)
			return
		}
		reply(w, 200, map[string]any{"items": items, "total": total})
	})
	handle("GET /admin/collaborators/{id}", func(w http.ResponseWriter, r *http.Request) {
		var b []byte
		e := pool.QueryRow(r.Context(), "SELECT "+employeeJSON+" || "+positionDetailsJSON+" FROM collaborators c LEFT JOIN v_collaborators v ON v.id=c.id WHERE c.id=$1", r.PathValue("id")).Scan(&b)
		if e != nil {
			dbFail(w, e)
			return
		}
		reply(w, 200, json.RawMessage(b))
	})
	handle("PUT /admin/collaborators/{id}/password", changeEmployeePassword(pool))
	for _, method := range []string{"POST", "PUT"} {
		handle(method+" /admin/collaborators"+map[bool]string{true: "/{id}"}[method == "PUT"], func(w http.ResponseWriter, r *http.Request) {
			var input employeeInput
			if decode(r, &input) != nil || !input.validate() || (r.Method == http.MethodPost && input.login == nil) {
				fail(w, 400)
				return
			}
			var passwordHash string
			if input.PortalPassword != "" {
				hash, err := hashPassword(input.PortalPassword)
				if err != nil {
					fail(w, 400)
					return
				}
				passwordHash = hash
			}
			ctx := r.Context()
			tx, e := pool.Begin(ctx)
			if e != nil {
				dbFail(w, e)
				return
			}
			defer tx.Rollback(ctx)
			if e = lockCardWrite(ctx, tx); e != nil {
				dbFail(w, e)
				return
			}
			id := r.PathValue("id")
			if r.Method == "POST" {
				e = tx.QueryRow(ctx, `
					INSERT INTO collaborators (
						code, lastname, firstname, middlename, email,
						hire_date, dismiss_date, is_dismiss, sex, birth_date, login
					) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
					RETURNING id::text`,
					input.Code, input.Lastname, input.Firstname, input.Middlename, input.Email,
					input.HireDate, input.DismissDate, input.IsDismiss, input.sex, input.birthDate, input.login,
				).Scan(&id)
			} else {
				if passwordHash != "" && !allowPortalPassword(w, ctx, tx, id) {
					return
				}
				var old bool
				var oldLogin *string
				var updated time.Time
				e = tx.QueryRow(ctx, "SELECT is_dismiss,updated_at,login FROM collaborators WHERE id=$1 FOR UPDATE", id).Scan(&old, &updated, &oldLogin)
				if e != nil {
					dbFail(w, e)
					return
				}
				version, err := time.Parse(time.RFC3339Nano, input.UpdatedAt)
				if err != nil {
					fail(w, 400)
					return
				}
				if !version.Equal(updated) {
					fail(w, 409)
					return
				}
				// При смене пароля setPortalPassword сам отзовёт сессии после
				// записи portal_credentials. Этот же порядок нужен lockPortalSession.
				loginChanged := input.Login != nil && !sameLogin(oldLogin, input.login)
				if passwordHash == "" && (loginChanged || !old && input.IsDismiss) {
					if _, e = tx.Exec(ctx, "DELETE FROM portal_sessions WHERE collaborator_id=$1", id); e != nil {
						dbFail(w, e)
						return
					}
				}
				if old != input.IsDismiss {
					if e = transitionAdminAccess(ctx, tx, id, !input.IsDismiss); e != nil {
						if errors.Is(e, errConflict) {
							reply(w, 409, map[string]string{"error": "last_active_admin"})
						} else {
							dbFail(w, e)
						}
						return
					}
				}
				_, e = tx.Exec(ctx, `
					UPDATE collaborators
					SET code=$2, lastname=$3, firstname=$4, middlename=$5, email=$6,
						hire_date=$7, dismiss_date=$8, is_dismiss=$9,
						sex=CASE WHEN $10 THEN $11 ELSE sex END,
						birth_date=CASE WHEN $12 THEN $13 ELSE birth_date END,
						login=CASE WHEN $14 THEN $15 ELSE login END
					WHERE id=$1`,
					id, input.Code, input.Lastname, input.Firstname, input.Middlename, input.Email,
					input.HireDate, input.DismissDate, input.IsDismiss,
					input.Sex != nil, input.sex, input.BirthDate != nil, input.birthDate,
					input.Login != nil, input.login,
				)
			}
			if e == nil && passwordHash != "" {
				e = setPortalPassword(ctx, tx, id, passwordHash)
				if errors.Is(e, errPortalLoginRequired) {
					fail(w, 400)
					return
				}
			}
			if e == nil {
				e = tx.Commit(ctx)
			}
			if e != nil {
				var pg *pgconn.PgError
				if errors.As(e, &pg) && pg.Code == "23505" &&
					(pg.ConstraintName == "collaborators_login_lower_idx" || pg.ConstraintName == "collaborators_login_key") {
					reply(w, http.StatusConflict, map[string]string{"error": "employee_login_taken"})
					return
				}
				dbFail(w, e)
				return
			}
			reply(w, map[bool]int{true: 201, false: 200}[r.Method == "POST"], map[string]string{"id": id})
		})
	}
	registerAccountWrites(handle, pool)
}

var errConflict = errors.New("conflict")

func sameLogin(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Вызывается под adminLock после блокировки сотрудника.
func transitionAdminAccess(ctx context.Context, tx pgx.Tx, collaborator string, restoring bool) error {
	if restoring {
		_, err := tx.Exec(ctx, "UPDATE accounts SET is_active=true,blocked_by_dismissal=false WHERE collaborator_id=$1 AND blocked_by_dismissal", collaborator)
		return err
	}
	var id string
	var active bool
	err := tx.QueryRow(ctx, "SELECT id::text,is_active FROM accounts WHERE collaborator_id=$1 FOR UPDATE", collaborator).Scan(&id, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := prepareAccountBlock(ctx, tx, id, active); err != nil {
		return err
	}
	if active {
		_, err = tx.Exec(ctx, "UPDATE accounts SET is_active=false,blocked_by_dismissal=true WHERE id=$1", id)
	}
	return err
}

// Под adminLock и блокировкой строки accounts в транзакции смены статуса.
func prepareAccountBlock(ctx context.Context, tx pgx.Tx, id string, active bool) error {
	if active {
		var other bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM accounts WHERE id<>$1 AND is_active AND role='admin')", id).Scan(&other); err != nil {
			return err
		}
		if !other {
			return errConflict
		}
	}
	_, err := tx.Exec(ctx, "DELETE FROM auth_sessions WHERE account_id=$1", id)
	return err
}
