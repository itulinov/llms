package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func summaryBins(in analyticsRequest, args pgx.NamedArgs) string {
	in.GroupBy = "duration_bin"
	duration, _ := resultGroupSQL(in, args)
	in.GroupBy = "percent_bin"
	percent, _ := resultGroupSQL(in, args)
	return ", state.outcome, " + duration + " AS duration_bin, " + percent + " AS percent_bin"
}

// Ряд статусов описывает выдачи, ряд номеров — завершённые попытки,
// остальные ряды — учтённые результаты. После первых десяти запусков
// пересчитываем общую успешность по оставшимся попыткам. Для рангов
// и подписей сначала сворачиваем одинаковые кадровые группы публикации.
// Последний снимок среди них остаётся кандидатом на название группы.
const summaryMembersSQL = `, included AS (
	SELECT f.*,r.is_passed,r.outcome,r.percent_bin,r.duration_bin
	FROM filtered f JOIN scores r USING(id)
	WHERE r.included AND (NOT @event OR f.finished_at>=@period_from AND f.finished_at<@period_to)
), cohorts AS (
	SELECT DISTINCT ON (test_version_id,org_id,subdivision_id)
		id,started_at,test_id,test_version_id,version,org_id,org_name,subdivision_id,subdivision_name,
		count(*) OVER (PARTITION BY test_version_id,org_id,subdivision_id) AS size
	FROM included ORDER BY test_version_id,org_id,subdivision_id,started_at DESC,id DESC
), names AS (
	SELECT dim,key,id,started_at,size,name,publication,release
	FROM cohorts CROSS JOIN LATERAL (VALUES
		('tests',test_id::text,NULL,test_version_id,version),
		('publications',test_version_id::text,NULL,test_version_id,NULL),
		('organizations',org_id::text,org_name,NULL,NULL),
		('subdivisions',subdivision_id::text,subdivision_name,NULL,NULL)
	) dims(dim,key,name,publication,release) WHERE key IS NOT NULL
), categories AS (
	SELECT 'status' AS dim,status AS key,id,collaborator_id,NULL::boolean AS is_passed,NULL::uuid AS pid
	FROM filtered WHERE assigned_at>=@period_from AND assigned_at<@period_to
	UNION ALL
	SELECT dim,key,i.id,i.collaborator_id,i.is_passed,NULL FROM included i
	CROSS JOIN LATERAL (VALUES
		('outcome',outcome),('percent_bin',percent_bin::text),('duration_bin',duration_bin::text),
		('tests',test_id::text),('publications',test_version_id::text),
		('organizations',coalesce(org_id::text,'')),('subdivisions',coalesce(subdivision_id::text,''))
	) dims(dim,key)
	UNION ALL
	SELECT 'attempt_number',CASE WHEN p.attempt_number>@top THEN 'other' ELSE p.attempt_number::text END,
		i.id,i.collaborator_id,p.is_passed,p.id
	FROM included i JOIN test_assignment_attempts p ON p.assignment_id=i.id AND p.status='completed'
), ranks AS (
	SELECT dim,key,row_number() OVER (PARTITION BY dim ORDER BY sum(size) DESC,key) AS rank
	FROM names GROUP BY dim,key
), members AS (
	SELECT dim,CASE WHEN rank>@top THEN 'other' ELSE key END AS key,id,collaborator_id,is_passed,pid
	FROM categories LEFT JOIN ranks USING(dim,key)
	UNION ALL
	SELECT 'percent_bin',n::text,NULL,NULL,NULL,NULL FROM generate_series(0,@bins::int-1) n
	UNION ALL
	SELECT 'duration_bin',n::text,NULL,NULL,NULL,NULL FROM generate_series(0,@durations::int-1) n
)`

const summaryChartsSQL = summaryMembersSQL + `, groups AS (
	SELECT dim,key,count(id) AS n,count(DISTINCT collaborator_id) AS participants,
		count(*) FILTER (WHERE is_passed) AS passed,count(is_passed) AS evaluated,
		sum(count(id)) OVER (PARTITION BY dim) AS total
	FROM members GROUP BY dim,key
), labels AS (
	SELECT DISTINCT ON (dim,key) dim,key,name,publication
	FROM names ORDER BY dim,key,release DESC,started_at DESC,id DESC
)
SELECT dim,key,coalesce(l.name,pub.data #>> '{test,name}',''),coalesce(pub.test_id::text,''),coalesce(pub.version,0),
	n,participants,passed,evaluated,total,
	trim_scale(100.0*passed/nullif(evaluated,0))::text,
	trim_scale(100.0*n/nullif(total,0))::text
FROM groups LEFT JOIN labels l USING(dim,key)
LEFT JOIN test_versions pub ON pub.id=l.publication
ORDER BY dim,key='other',CASE WHEN dim IN ('duration_bin','percent_bin','attempt_number') THEN nullif(key,'other')::int END,
	CASE WHEN dim IN ('tests','publications','organizations','subdivisions') THEN n END DESC,key`

func (s analyticsSnapshot) summaryCharts(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup], source string, args pgx.NamedArgs) error {
	args["period_from"], args["top"], args["durations"] = in.Period.From, 10, len(durationLabels)
	rows, err := s.tx.Query(ctx, source+summaryChartsSQL, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var dim string
		var key *string
		var g analyticsGroup
		var n, participants, passed, evaluated, total int64
		var rate, share *testNumber
		if err := rows.Scan(&dim, &key, &g.Label, &g.TestID, &g.Version, &n, &participants, &passed, &evaluated, &total, &rate, &share); err != nil {
			return err
		}
		if key == nil {
			out.Excluded = append(out.Excluded, analyticsExclusion{"outside_percent_bounds", n})
			continue
		}
		basis := "assigned_at"
		if in.Period.Basis == "event" && dim != "status" {
			basis = "finished_at"
		}
		count := func(id analyticsMetricID, value int64) analyticsMetric {
			return analyticsMetric{ID: id, Unit: "count", Basis: basis, Value: analyticsInteger(value), SampleSize: value, DetailParts: []string{"records"}}
		}
		ratio := func(id analyticsMetricID, value *testNumber, num, den, excluded int64) analyticsMetric {
			return analyticsMetric{ID: id, Unit: "percent", Basis: basis, Value: value, SampleSize: den, Excluded: excluded,
				Numerator: analyticsInteger(num), Denominator: analyticsInteger(den), DetailParts: []string{"numerator", "denominator"}}
		}
		switch dim {
		case "attempt_number":
			if !in.metricAvailable("passed_rate") {
				continue
			}
			if *key == "other" {
				g.Label, g.Other, g.Selection.Other = "Остальные", true, true
			} else {
				in.GroupBy = dim
				g, err = resultGroup(in, key)
				if err != nil {
					return err
				}
			}
			g.Metrics = []analyticsMetric{ratio("passed_rate", rate, passed, evaluated, n-evaluated)}
		case "status", "outcome":
			g.Label, g.Selection.Value = *key, *key
			id := analyticsMetricID("results")
			if dim == "status" {
				id = "assigned"
			}
			g.Metrics = []analyticsMetric{count(id, n)}
		case "percent_bin", "duration_bin":
			in.GroupBy = dim
			g, err = resultGroup(in, key)
			if err != nil {
				return err
			}
			id := analyticsMetricID("percent")
			if dim == "duration_bin" {
				id = "duration"
			}
			g.Metrics = []analyticsMetric{count(id+"_count", n), ratio(id+"_rate", share, n, total, 0)}
		default:
			switch *key {
			case "other":
				g.Label, g.Other, g.Selection.Other = "Остальные", true, true
			case "":
				g.Label, g.Selection.Missing = "Нет данных", true
			default:
				if g.Label == "" {
					return errResultData
				}
				g.Selection.ID = *key
				if dim == "organizations" || dim == "subdivisions" {
					g.StaffSource = "snapshot"
				}
				if dim == "tests" {
					g.Version = 0
				}
			}
			if in.metricAvailable("passed_rate") {
				g.Metrics = append(g.Metrics, ratio("passed_rate", rate, passed, evaluated, n-evaluated))
			}
			g.Metrics = append(g.Metrics, count("results", n), count("participants", participants), count("passed", passed))
		}
		if out.Series[len(out.Series)-1].GroupBy != dim {
			out.Series = append(out.Series, analyticsSeries{GroupBy: dim, Metric: g.Metrics[0].ID})
		}
		series := &out.Series[len(out.Series)-1]
		series.Points = append(series.Points, g)
	}
	return rows.Err()
}

func (v resultMeasures) explainSummary(in analyticsRequest, out *analyticsResponse[analyticsGroup]) {
	add := func(reason string, n int64) {
		if n > 0 {
			out.Excluded = append(out.Excluded, analyticsExclusion{reason, n})
		}
	}
	if in.metricAvailable("completed_rate") {
		add("cancelled", v.count("cancelled"))
	} else {
		out.Warnings = append(out.Warnings, "Доля завершения доступна по дате выдачи без отбора по состоянию назначения.")
	}
	if in.metricAvailable("passed_rate") {
		add("diagnostic", v.count("results")-v.count("evaluated"))
	} else {
		out.Warnings = append(out.Warnings, "Из-за отбора по исходу скрыта общая успешность.")
	}
	if in.Filters.Validity != "invalidated" {
		add("invalidated", v.count("revoked"))
	}
}
