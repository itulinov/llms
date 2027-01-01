package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// В обоих отчётах входом служит одна строка на назначение в группе.
// is_passed относится к зачёту, change — к последней и первой попыткам.
const attemptHistorySQL = `count(*) FILTER (WHERE included AND attempts_started>1) AS retried_results,
		trim_scale(avg(attempts_started) FILTER (WHERE included)) AS average_attempts,
		count(*) FILTER (WHERE included AND first_pass) AS first_passed,
		count(first_pass) FILTER (WHERE included) AS first_evaluated,
		count(*) FILTER (WHERE included AND NOT first_pass AND is_passed) AS retry_passed,
		count(is_passed) FILTER (WHERE included AND NOT first_pass AND attempts_started>1) AS retry_evaluated,
		count(change) FILTER (WHERE included AND attempts_started>1) AS changes,
		trim_scale(avg(change) FILTER (WHERE included AND attempts_started>1)) AS average_change,
		count(*) FILTER (WHERE included AND change>0) AS improved,
		count(*) FILTER (WHERE included AND change<0) AS worsened,
		count(*) FILTER (WHERE included AND change=0 AND attempts_started>1) AS unchanged`

const attemptPassRatesSQL = `trim_scale(100.0*first_passed/nullif(first_evaluated,0)) AS first_passed_rate,
		trim_scale(100.0*retry_passed/nullif(retry_evaluated,0)) AS retry_passed_rate`

func (v resultMeasures) attemptIndicators(in analyticsRequest, overall bool) []analyticsMetric {
	basis, results := in.basis(), v.count("results")
	if in.Report == analyticsAttempts {
		results = v.count("attempt_count")
	} else if in.Period.Basis == "event" {
		basis = "finished_at"
	}
	var metrics []analyticsMetric
	for _, id := range attemptMetrics {
		if !in.metricColumn(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: basis, Value: v[id], Unit: "count", DetailParts: []string{"records"}}
		ratio := func(num, den int64) {
			m.Unit, m.SampleSize = "percent", den
			m.Numerator, m.Denominator = analyticsInteger(num), analyticsInteger(den)
			m.DetailParts = []string{"numerator", "denominator"}
			m.Excluded = results - den
		}
		switch id {
		case "launches", "active_attempts", "completed_attempts", "cancelled_attempts", "retries", "retried_assignments":
			if in.Period.Basis == "event" {
				m.Basis = "attempt_started_at"
			}
			m.SampleSize = v.count(id)
		case "average_attempts":
			m.SampleSize = results
		case "retried_rate":
			ratio(v.count("retried_results"), results)
		case "first_passed_rate":
			ratio(v.count("first_passed"), v.count("first_evaluated"))
		case "retry_passed_rate":
			ratio(v.count("retry_passed"), v.count("retry_evaluated"))
		case "average_change":
			m.Unit, m.SampleSize = "percentage_points", v.count("changes")
			m.Excluded = results - m.SampleSize
		case "finish_reason_rate":
			if overall {
				continue
			}
			ratio(v.count("results"), v.count("all_results"))
			m.Excluded = 0
		default:
			m.SampleSize = v.count(id)
		}
		metrics = append(metrics, m)
	}
	return metrics
}

// Оперативная выборка не зависит от наличия результата и его действительности.
// В режиме событий запуск относится к started_at, итог — к finished_at
// назначения. Явные границы попытки ограничивают сами строки run.
func (in analyticsRequest) attemptSource(args pgx.NamedArgs) (string, error) {
	w := analyticsWhere{args: args}
	source, err := w.base(in)
	if err != nil {
		return "", err
	}
	switch in.Period.Basis {
	case "event":
		w.add(`(run.started_at>=@period_from AND run.started_at<@period_to OR
			v.status='completed' AND v.finished_at>=@period_from AND v.finished_at<@period_to)`)
	case "attempt_started_at":
		w.add("run.started_at>=@period_from AND run.started_at<@period_to")
	case "attempt_finished_at":
		w.add("run.finished_at>=@period_from AND run.finished_at<@period_to")
	case "assigned_at":
		w.add("v.assigned_at>=@period_from AND v.assigned_at<@period_to")
	case "finished_at":
		w.add("v.status='completed' AND v.finished_at>=@period_from AND v.finished_at<@period_to")
	case "invalidated_at":
		w.add("v.invalidated_at>=@period_from AND v.invalidated_at<@period_to")
	default:
		return "", unsupportedAnalytics("period.basis")
	}

	// Баллы и оценка в фильтрах принадлежат окончательному зачёту.
	final := analyticsWhere{args: args}
	final.scores(in.Filters)
	final.add("(NOT @event OR v.finished_at>=@period_from AND v.finished_at<@period_to)")
	return `WITH final AS (
		SELECT v.id,p.is_passed,state.validity` + resultSourceAt("@at") + " WHERE " + final.sql() + `
	), runs AS (
		SELECT run.id,run.assignment_id,v.test_version_id,v.attempts_started,run.attempt_number,
			run.status,run.finish_reason,run.is_passed,run.score,run.max_score,run.score_percent,
			extract(epoch FROM run.finished_at-run.started_at) AS duration_seconds,
			run.id=v.credited_attempt_id AS is_credited,
			NOT @event OR run.started_at>=@period_from AND run.started_at<@period_to AS launched,
			f.is_passed AS final_pass,f.validity='invalidated' AS revoked,
			CASE WHEN @validity::text='' THEN f.validity<>'invalidated' ELSE f.validity=@validity END AS included
		` + source + `
		LEFT JOIN final f ON f.id=v.id AND run.status='completed' AND (NOT @credited_only OR run.id=v.credited_attempt_id)
		WHERE ` + w.sql() + ")", nil
}

func (in analyticsRequest) attemptKey(args pgx.NamedArgs) (string, error) {
	switch in.GroupBy {
	case "attempt_number":
		return "p.attempt_number", nil
	case "attempt_count":
		return "p.attempts_started", nil
	case "finish_reason":
		return "CASE WHEN p.status='completed' THEN p.finish_reason END", nil
	}
	key, err := resultGroupSQL(in, args)
	if err != nil {
		return "", err
	}
	// Для исключённых результатов не раскрываем даже диапазон баллов.
	return "CASE WHEN p.included THEN " + key + " END", nil
}

const attemptAggregateSQL = ` AS key, p.assignment_id,p.status,p.attempt_number,p.attempts_started,
			p.launched,p.revoked,p.final_pass,scored.*
		FROM runs p
		CROSS JOIN LATERAL (SELECT p.duration_seconds) state
		LEFT JOIN LATERAL (SELECT p.id,p.is_credited,p.finish_reason,p.is_passed,p.score,p.max_score,
			p.score_percent,p.duration_seconds,p.test_version_id) scored ON p.included
		WHERE p.launched OR p.included OR p.revoked
	), grouped AS (
		SELECT key,grouping(key) AS overall,
			count(*) FILTER (WHERE launched) AS launches,
			count(*) FILTER (WHERE launched AND status='in_progress') AS active_attempts,
			count(*) FILTER (WHERE launched AND status='completed') AS completed_attempts,
			count(*) FILTER (WHERE launched AND status='cancelled') AS cancelled_attempts,
			count(*) FILTER (WHERE launched AND attempt_number>1) AS retries,
			count(DISTINCT assignment_id) FILTER (WHERE launched AND attempt_number>1) AS retried_assignments,
			count(*) FILTER (WHERE revoked) AS invalidated,
			count(id) AS results,
			count(*) FILTER (WHERE is_credited) AS credited,
			count(*) FILTER (WHERE NOT is_credited) AS uncredited,
			count(*) FILTER (WHERE finish_reason='submitted') AS submitted,
			count(*) FILTER (WHERE finish_reason='timeout') AS timeout,
			count(*) FILTER (WHERE finish_reason='deadline') AS deadline,
			` + scoreAggregateSQL + `
		FROM observations `

// Одно назначение может попасть в несколько групп и несколько раз в одну
// группу. Сворачиваем его отдельно для каждой группы и общего итога.
// Историю читаем по уникальным (assignment_id, attempt_number) вне фильтра
// запуска. Триггер БД сверяет attempts_started с последним номером.
const attemptComparisonsSQL = `
		GROUP BY GROUPING SETS ((key),())
		HAVING grouping(key)=1 OR key IS NOT NULL AND (count(id)>0 OR bool_or(launched) OR count(assignment_id)=0)
	), members AS (
		SELECT key,grouping(key) AS overall,assignment_id,attempts_started,final_pass
		FROM observations WHERE id IS NOT NULL
		GROUP BY assignment_id,attempts_started,final_pass,GROUPING SETS ((key),())
	), pairs AS (
		SELECT m.key,m.overall,m.attempts_started,true AS included,m.final_pass AS is_passed,
			first_run.is_passed AS first_pass,last_run.score_percent-first_run.score_percent AS change
		FROM members m
		JOIN test_assignment_attempts first_run ON first_run.assignment_id=m.assignment_id
			AND first_run.attempt_number=1 AND first_run.status='completed'
		LEFT JOIN test_assignment_attempts last_run ON last_run.assignment_id=m.assignment_id
			AND last_run.attempt_number=m.attempts_started AND m.attempts_started>1 AND last_run.status='completed'
	), history AS (
		SELECT g.overall,g.key,count(included) AS attempt_count,` + attemptHistorySQL + `
		FROM grouped g LEFT JOIN pairs p ON p.overall=g.overall AND coalesce(p.key::text,'')=coalesce(g.key::text,'')
		GROUP BY g.overall,g.key
	), metrics AS (
		SELECT g.*,h.attempt_count,h.retried_results,h.average_attempts,h.first_passed,h.first_evaluated,
			h.retry_passed,h.retry_evaluated,h.changes,h.average_change,h.improved,h.worsened,h.unchanged,
			trim_scale(100.0*h.retried_results/nullif(h.attempt_count,0)) AS retried_rate,
			trim_scale(100.0*g.results/nullif(t.results,0)) AS finish_reason_rate,
			` + attemptPassRatesSQL + ", " + scoreRatesSQL + `
		FROM grouped g CROSS JOIN grouped t
		JOIN history h ON h.overall=g.overall AND coalesce(g.key::text,'')=coalesce(h.key::text,'')
		WHERE t.overall=1
	)`

func (s analyticsSnapshot) attemptReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	args := pgx.NamedArgs{
		"at": s.at, "limit": in.Limit, "offset": in.Offset, "validity": in.Filters.Validity,
		"event": in.Period.Basis == "event", "period_from": in.Period.From, "period_to": in.Period.To,
		"credited_only": in.AttemptScope == "credited",
	}
	source, err := in.attemptSource(args)
	if err != nil {
		return err
	}
	key, err := in.attemptKey(args)
	if err != nil {
		return err
	}
	bins := ""
	if _, ok := args["bins"]; ok {
		bins = "FULL JOIN generate_series(0,@bins::int-1) bins(key) USING (key)"
	}
	if in.detailQuery != nil {
		in.detailQuery.source(source+", candidates AS (SELECT p.*, "+key+" AS key FROM runs p CROSS JOIN LATERAL (SELECT p.duration_seconds) state)", args)
	}
	sql := source + ", observations AS (SELECT " + key + attemptAggregateSQL + bins + attemptComparisonsSQL
	sql, args, err = measuresPageSQL(in, sql, args)
	if err != nil {
		return err
	}
	return s.readMeasures(ctx, in, out, sql, args)
}
