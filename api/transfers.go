package main

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// rootParam — номер SQL-параметра. UNION ограничивает обход при цикле в старых данных.
func branchSQL(rootParam string) string {
	return `WITH RECURSIVE branch(id) AS (
        SELECT id FROM subdivisions WHERE id=` + rootParam + `::uuid
        UNION SELECT s.id FROM subdivisions s JOIN branch b ON s.parent_id=b.id
    )`
}

type transferRequest struct {
	Org       string  `json:"org_id"`
	Parent    *string `json:"parent_id"`
	UpdatedAt string  `json:"updated_at"`
	Revision  string  `json:"revision"`
}

type transferPreview struct {
	Subdivisions int     `json:"subdivisions"`
	Positions    int     `json:"positions"`
	Employees    int     `json:"employees"`
	Revision     string  `json:"revision"`
	Destination  string  `json:"org_name"`
	Parent       *string `json:"parent_name"`
}

// При подтверждении сверяем и состав ветки, и версии записей, даже если итоговые числа совпали.
const previewSQL = `, units AS (
    SELECT s.id,s.updated_at,s.org_id FROM subdivisions s JOIN branch b USING(id)
), jobs AS (
    SELECT p.id,p.updated_at,p.collaborator_id FROM positions p JOIN branch b ON b.id=p.subdivision_id
)
SELECT root.updated_at, dest.name, parent.name,
    (SELECT count(*) FROM units), (SELECT count(*) FROM jobs),
    (SELECT count(DISTINCT collaborator_id) FROM jobs),
    encode(sha256(convert_to(jsonb_build_array(
        root.id,src.id,src.updated_at,dest.id,dest.updated_at,parent.id,parent.updated_at,
        (SELECT jsonb_agg(ROW(id,updated_at) ORDER BY id) FROM units),
        (SELECT jsonb_agg(ROW(id,updated_at) ORDER BY id) FROM jobs)
    )::text,'UTF8')), 'hex')
FROM subdivisions root JOIN orgs src ON src.id=root.org_id
JOIN orgs dest ON dest.id=$2 AND dest.id<>root.org_id
LEFT JOIN subdivisions parent ON parent.id=$3 AND parent.org_id=dest.id
WHERE root.id=$1 AND ($3::uuid IS NULL OR parent.id IS NOT NULL)
AND NOT EXISTS (SELECT FROM units WHERE org_id<>root.org_id)`

const moveSQL = `, moved AS (
    UPDATE subdivisions s SET org_id=$2,
        parent_id=CASE WHEN s.id=$1 THEN $3::uuid ELSE s.parent_id END
    FROM branch b WHERE s.id=b.id
    RETURNING s.id,s.org_id,s.parent_id
)
INSERT INTO subdivision_transfer_history
    (subdivision_id,old_org_id,old_org_name,new_org_id,new_org_name,
     old_parent_id,old_parent_name,new_parent_id,new_parent_name,actor_login)
SELECT m.id,src.id,src.name,dest.id,dest.name,op.id,op.name,np.id,np.name,current_setting('lms.actor_login')
FROM moved m JOIN subdivisions original ON original.id=m.id
JOIN orgs src ON src.id=original.org_id JOIN orgs dest ON dest.id=m.org_id
LEFT JOIN subdivisions op ON op.id=original.parent_id
LEFT JOIN subdivisions np ON np.id=m.parent_id`

func registerTransfers(handle func(string, http.HandlerFunc), pool *pgxpool.Pool) {
	const base = " /admin/subdivisions/{id}/"
	handle("POST"+base+"transfer-preview", transferHandler(pool, false))
	handle("POST"+base+"transfer", transferHandler(pool, true))
	handle("GET"+base+"transfer-history", func(w http.ResponseWriter, r *http.Request) {
		limit, offset, err := pagination(r)
		if err != nil {
			fail(w, 400)
			return
		}
		var out json.RawMessage
		err = pool.QueryRow(r.Context(), `SELECT jsonb_build_object(
            'items',COALESCE((SELECT jsonb_agg(h ORDER BY h.id DESC) FROM
              (SELECT * FROM subdivision_transfer_history WHERE subdivision_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3) h),'[]'),
            'total',(SELECT count(*) FROM subdivision_transfer_history WHERE subdivision_id=$1)
        ) FROM subdivisions WHERE id=$1`, r.PathValue("id"), limit, offset).Scan(&out)
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, 200, out)
	})
}

func transferHandler(pool *pgxpool.Pool, commit bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in transferRequest
		if decode(r, &in) != nil || in.Org == "" || (commit && in.Revision == "") {
			fail(w, 400)
			return
		}
		ctx, id := r.Context(), r.PathValue("id")
		tx, err := pool.Begin(ctx)
		if err != nil {
			dbFail(w, err)
			return
		}
		defer tx.Rollback(ctx)
		if commit {
			if err = lockCardWrite(ctx, tx); err != nil {
				dbFail(w, err)
				return
			}
		}
		var preview transferPreview
		var version time.Time
		err = tx.QueryRow(ctx, branchSQL("$1")+previewSQL, id, in.Org, in.Parent).Scan(
			&version, &preview.Destination, &preview.Parent, &preview.Subdivisions, &preview.Positions, &preview.Employees, &preview.Revision)
		if err != nil {
			dbFail(w, err)
			return
		}
		if !checkVersion(in.UpdatedAt, version) {
			fail(w, 409)
			return
		}
		if !commit {
			reply(w, 200, preview)
			return
		}
		if in.Revision != preview.Revision {
			reply(w, 409, map[string]string{"error": "transfer_changed"})
			return
		}
		tag, err := tx.Exec(ctx, branchSQL("$1")+moveSQL, id, in.Org, in.Parent)
		if err != nil {
			dbFail(w, err)
			return
		}
		if tag.RowsAffected() != int64(preview.Subdivisions) {
			fail(w, 409)
			return
		}
		card, err := structureRead(ctx, tx, "subdivisions", id)
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			dbFail(w, err)
			return
		}
		reply(w, 200, card)
	}
}
