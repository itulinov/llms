package main

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
)

// Имена колонок принадлежат v_test_assignments. До первого запуска
// представление подставляет актуальную основную должность сотрудника.
var analyticsStaff = map[analyticsReport]struct{ id, name string }{
	analyticsEmployees:     {"v.collaborator_id", "v.collaborator_fullname"},
	analyticsOrganizations: {"v.org_id", "v.org_name"},
	analyticsSubdivisions:  {"v.subdivision_id", "v.subdivision_name"},
	analyticsPositions:     {"v.position_id", "v.position_name"},
}

const staffSourceSQL = "CASE WHEN v.started_at IS NULL THEN 'current' ELSE 'snapshot' END"

func (r analyticsReader) options(w http.ResponseWriter, req *http.Request) {
	in, problem := readAnalyticsRequest(req)
	if problem != nil {
		writeAnalyticsError(w, problem)
		return
	}
	out := analyticsResponse[analyticsOption]{
		Report: in.Report, Filters: in.Filters, Period: in.Period, Timezone: in.Timezone,
		Totals: []analyticsMetric{}, Warnings: []string{}, Excluded: []analyticsExclusion{},
	}
	err := r.read(req.Context(), func(ctx context.Context, s analyticsSnapshot) error {
		if err := s.validateLinks(ctx, in.Filters); err != nil {
			return err
		}
		out.ServerTime = s.at
		sql, args := analyticsOptionsSQL(in)
		if err := s.tx.QueryRow(ctx, sql, args).Scan(&out.Items, &out.Total); err != nil {
			return err
		}
		for _, item := range out.Items {
			if item.ID == "" || item.Name == "" || in.Report == analyticsQuestions && item.Revision <= 0 {
				return errResultData
			}
		}
		return nil
	})
	if err != nil {
		writeAnalyticsError(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func analyticsOptionsSQL(in analyticsRequest) (string, pgx.NamedArgs) {
	w := analyticsWhere{args: pgx.NamedArgs{"q": in.Q, "limit": in.Limit, "offset": in.Offset}}
	// Без ограничений по назначениям доступны и публикации без выдачи.
	f := in.Filters
	f.TestIDs, f.TestVersionIDs = nil, nil
	w.common(f)
	if p := in.Period; p != nil {
		date := "v.assigned_at"
		if p.Basis == "event" && in.grouped() {
			w.add(groupEventSQL)
			w.args["period_from"], w.args["period_to"] = p.From, p.To
		} else {
			switch p.Basis {
			case "event":
				if in.Report == analyticsQuestions || in.Report == analyticsSections {
					date = "v.finished_at"
					w.add("v.status='completed'")
				}
			case "finished_at":
				date = "v.finished_at"
				w.add("v.status='completed'")
			case "invalidated_at":
				date = "v.invalidated_at"
			}
			w.dates("period", date, &analyticsDateRange{&p.From, &p.To})
		}
	}
	byAssignment := len(w.terms) > 0
	w.ids("tests", "v.test_id", in.Filters.TestIDs, false)
	w.ids("versions", "v.test_version_id", in.Filters.TestVersionIDs, false)
	w.add("true")
	source := ` FROM v_test_assignments v JOIN test_assignments a ON a.id=v.id
		LEFT JOIN test_assignment_operations op ON op.id=a.creation_operation_id WHERE ` + w.sql()
	var candidates string
	if dim, staff := analyticsStaff[in.Report]; staff {
		candidates = `SELECT ` + dim.id + ` AS id, ` + dim.name + ` AS name, ` + staffSourceSQL + ` AS staff_source,
			v.started_at AS stamp, v.id AS tie, NULL::bigint AS revision, NULL::text AS search_code
			` + source + ` AND ` + dim.id + ` IS NOT NULL`
	} else {
		versions := `SELECT pub.* FROM test_versions pub WHERE `
		if byAssignment {
			versions += "pub.id IN (SELECT v.test_version_id" + source + ")"
		} else {
			versions += `(@tests::text[] IS NULL OR pub.test_id=ANY(@tests::text[]::uuid[]))
				AND (@versions::text[] IS NULL OR pub.id=ANY(@versions::text[]::uuid[]))`
		}
		candidates = versionOptionsSQL(in.Report, versions)
	}
	// Ищем до DISTINCT ON, чтобы можно было найти прежнее название.
	// Текущие сведения (stamp IS NULL) имеют приоритет среди совпадений.
	return `WITH candidates AS (` + candidates + `), matches AS (
		SELECT DISTINCT ON (id,revision) * FROM candidates
		WHERE @q='' OR strpos(lower(name),lower(@q))>0 OR strpos(lower(search_code),lower(@q))>0 OR id::text=lower(@q)
		ORDER BY id,revision,stamp DESC NULLS FIRST,tie DESC
	), page AS (
		SELECT * FROM matches ORDER BY lower(name),id,revision DESC LIMIT @limit OFFSET @offset
	)
	SELECT coalesce(jsonb_agg(to_jsonb(page)-'stamp'-'tie'-'search_code' ORDER BY lower(name),id,revision DESC),'[]'::jsonb),
		(SELECT count(*) FROM matches) FROM page`, w.args
}

// Из снимков читаем лишь публичные подписи. Редакции одного вопроса
// различаются, даже если название в банке при этом не менялось.
func versionOptionsSQL(report analyticsReport, versions string) string {
	const label = `data #>> '{test,name}' AS name, data #>> '{test,code}' AS test_code, data #>> '{test,code}' AS search_code, NULL::bigint AS revision`
	const section = " CROSS JOIN LATERAL jsonb_array_elements(data->'sections') part"
	from := " FROM (" + versions + ") versions"
	switch report {
	case analyticsTests:
		return "SELECT test_id AS id, version AS stamp, id AS tie, " + label + from
	case analyticsPublications:
		return "SELECT id, test_id, version, published_at, version AS stamp, id AS tie, " + label + from
	case analyticsSections:
		return `SELECT (part->>'id')::uuid AS id, part->>'name' AS name, published_at AS stamp, id AS tie,
			NULL::bigint AS revision, part->>'code' AS search_code` + from + section
	default:
		return `SELECT (item->>'question_id')::uuid AS id, item #>> '{question,title}' AS name,
			published_at AS stamp,id AS tie,(item->>'question_revision')::bigint AS revision,
			item #>> '{question,code}' AS search_code` + from + section + ` CROSS JOIN LATERAL jsonb_array_elements(part->'items') item`
	}
}
