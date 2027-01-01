package main

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

func (in analyticsRequest) percentBounds() []testNumber {
	if len(in.Filters.PercentBounds) != 0 {
		return in.Filters.PercentBounds
	}
	return []testNumber{"0", "20", "40", "60", "80", "100"}
}

var durationLabels = []string{"Менее 1 мин", "[1, 5) мин", "[5, 15) мин", "[15, 30) мин", "[30, 60) мин", "60 мин и более"}

// width_bucket возвращает номер начиная с единицы. Верхний предел последнего
// процентного интервала включён. Значения за пользовательскими границами
// остаются в общем итоге и в знаменателе долей.
func resultGroupSQL(in analyticsRequest, args pgx.NamedArgs) (string, error) {
	switch in.GroupBy {
	case "outcome":
		return "state.outcome", nil
	case "validity":
		return "state.validity", nil
	case "grade":
		return "p.grade", nil
	case "max_score":
		return "trim_scale(p.max_score)", nil
	case "duration_bin":
		args["bins"] = len(durationLabels)
		return "width_bucket(state.duration_seconds, ARRAY[0,60,300,900,1800,3600]::numeric[])-1", nil
	case "percent_bin":
		bounds := in.percentBounds()
		left := make([]string, len(bounds)-1)
		for i := range left {
			left[i] = string(bounds[i])
		}
		args["bins"], args["left"], args["upper"] = len(left), left, string(bounds[len(left)])
		return `CASE WHEN p.score_percent BETWEEN (@left::text[])[1]::numeric AND @upper::text::numeric
			THEN width_bucket(p.score_percent, @left::text[]::numeric[])-1 END`, nil
	}
	return "", unsupportedAnalytics("group_by")
}

// Завершения и аннулирования считаем до фильтра действительности. Для
// остальных показателей у исключённых строк все поля наблюдения равны NULL.
// Учитываем все завершённые запуски выбранных назначений независимо от того,
// какой запуск удовлетворил EXISTS по вопросу или номеру попытки.
const resultObservationsSQL = `
	), retries AS (
		SELECT p.assignment_id, sum(extract(epoch FROM p.finished_at-p.started_at)) AS seconds
		FROM cohort c JOIN test_assignment_attempts p ON p.assignment_id=c.id
		WHERE c.included AND c.attempts_started>1 AND p.status='completed'
		GROUP BY p.assignment_id
	)`

// И результаты, и завершённые попытки используют сохранённые оценки.
// В observations id и поля оценки заполнены только для учтённых строк.
const scoreAggregateSQL = `count(is_passed) AS evaluated, count(*) FILTER (WHERE is_passed) AS passed,
			count(*) FILTER (WHERE NOT is_passed) AS failed, count(id)-count(is_passed) AS diagnostic,
			count(score_percent) AS percent_count, count(duration_seconds) AS duration_count,
			count(DISTINCT max_score) AS maxima, count(DISTINCT test_version_id) AS versions,
			count(id) FILTER (WHERE key IS NULL) AS missing_key,
			trim_scale(avg(score_percent)) AS average_percent,
			trim_scale(min(score_percent)) AS min_percent, trim_scale(max(score_percent)) AS max_percent,
			trim_scale(percentile_disc(0.5) WITHIN GROUP (ORDER BY score_percent)) AS median_percent,
			trim_scale(avg(score)) AS average_score, trim_scale(avg(max_score)) AS average_max_score,
			trim_scale(min(score)) AS min_score, trim_scale(max(score)) AS max_score,
			trim_scale(sum(score)) AS sum_score, trim_scale(sum(max_score)) AS sum_max_score,
			trim_scale(avg(duration_seconds)) AS average_duration,
			trim_scale(percentile_disc(0.5) WITHIN GROUP (ORDER BY duration_seconds)) AS median_duration,
			trim_scale(percentile_disc(0.9) WITHIN GROUP (ORDER BY duration_seconds)) AS p90_duration,
			trim_scale(min(duration_seconds)) AS min_duration, trim_scale(max(duration_seconds)) AS max_duration,
			trim_scale(sum(duration_seconds)) AS total_duration`

const resultAggregateSQL = `, observations AS (
		SELECT c.key, c.validity='invalidated' AS revoked, selected.*
		FROM cohort c LEFT JOIN retries r ON r.assignment_id=c.id
		LEFT JOIN LATERAL (
			SELECT c.id, c.collaborator_id, c.test_version_id, c.validity, c.is_passed, c.grade,
				c.score, c.max_score, c.score_percent, c.duration_seconds, c.calendar_seconds,
				CASE WHEN c.attempts_started=1 THEN c.duration_seconds ELSE r.seconds END AS attempts_seconds
		) selected ON c.included
	), grouped AS (
		SELECT key, grouping(key) AS overall,
			count(revoked) AS completed, count(*) FILTER (WHERE revoked) AS invalidated,
			count(id) AS results, count(DISTINCT collaborator_id) AS participants,
			count(*) FILTER (WHERE validity='current') AS current,
			count(*) FILTER (WHERE validity='expired') AS expired_results,
			` + scoreAggregateSQL + `,
			count(attempts_seconds) AS attempts_count, count(calendar_seconds) AS calendar_count,
			count(grade) AS graded, count(id)-count(grade) AS ungraded,
			trim_scale(sum(attempts_seconds)) AS attempts_duration,
			trim_scale(sum(calendar_seconds)) AS calendar_duration
		FROM observations `

// Знаменатели распределений берём из общего итога, до сортировки и LIMIT.
// GROUPING(key)=1 отличает общий итог от группы без оценки.
const scoreRatesSQL = `t.percent_count AS all_percents, t.duration_count AS all_durations,
			t.results AS all_results,
			trim_scale(100.0*g.passed/nullif(g.evaluated,0)) AS passed_rate,
			trim_scale(100.0*g.failed/nullif(g.evaluated,0)) AS failed_rate,
			trim_scale(100.0*g.diagnostic/nullif(g.results,0)) AS diagnostic_rate,
			trim_scale(100.0*g.sum_score/nullif(g.sum_max_score,0)) AS weighted_percent,
			trim_scale(100.0*g.percent_count/nullif(t.percent_count,0)) AS percent_rate,
			trim_scale(100.0*g.duration_count/nullif(t.duration_count,0)) AS duration_rate`

// Выделяем единственную строку итогов один раз. Иначе при вложенном цикле
// PostgreSQL может заново отбирать её среди всех групп для каждого сотрудника.
const resultRatesSQL = `
	), totals AS MATERIALIZED (
		SELECT graded, percent_count, duration_count, results FROM grouped WHERE overall=1
	), metrics AS (
		SELECT g.*, t.graded AS all_graded,
			trim_scale(100.0*g.invalidated/nullif(g.completed,0)) AS invalidated_rate,
			CASE WHEN g.key IS NOT NULL THEN trim_scale(100.0*g.graded/nullif(t.graded,0)) END AS grade_rate,
			` + scoreRatesSQL + `
		FROM grouped g CROSS JOIN totals t
	)`

const resultCohortColumns = `v.id, v.collaborator_id, v.test_version_id, v.attempts_started,
			p.is_passed, p.grade, p.score, p.max_score, p.score_percent, state.validity, state.duration_seconds,
			extract(epoch FROM v.finished_at-v.started_at) AS calendar_seconds,
			CASE WHEN @validity::text='' THEN v.invalidated_at IS NULL ELSE state.validity=@validity END AS included`

func resultReportSQL(in analyticsRequest, at time.Time) (string, pgx.NamedArgs, error) {
	w := analyticsWhere{args: pgx.NamedArgs{
		"at": at, "validity": in.Filters.Validity, "limit": in.Limit, "offset": in.Offset,
	}}
	key, err := resultGroupSQL(in, w.args)
	if err != nil {
		return "", nil, err
	}
	source, err := w.source(in, in.basis())
	if err != nil {
		return "", nil, err
	}
	group := "GROUP BY GROUPING SETS ((key), ()) HAVING grouping(key)=1 OR count(id)>0"
	if _, bins := w.args["bins"]; bins {
		// Добавляем пустые интервалы без подстановки нулевого наблюдения.
		group = `FULL JOIN generate_series(0,@bins::int-1) bins(key) USING (key)
			GROUP BY GROUPING SETS ((key), ()) HAVING grouping(key)=1 OR key IS NOT NULL`
	}
	sql := `WITH cohort AS (
		SELECT ` + key + ` AS key, ` + resultCohortColumns +
		source + resultObservationsSQL
	in.detailQuery.source(sql, w.args)
	sql += resultAggregateSQL + group + resultRatesSQL
	return measuresPageSQL(in, sql, w.args)
}

func measureFields(in analyticsRequest) map[string]string {
	rules, _ := in.Report.rules()
	fields := map[string]string{}
	for _, id := range rules.metrics {
		if in.metricColumn(id) {
			fields[string(id)] = pgx.Identifier{string(id)}.Sanitize()
		}
	}
	// В группировке по максимуму вариант сортируется по возможному
	// максимуму, а не по наибольшему набранному баллу внутри группы.
	fields[in.GroupBy] = "key"
	return fields
}

func measuresPageSQL(in analyticsRequest, sql string, args pgx.NamedArgs) (string, pgx.NamedArgs, error) {
	order, err := analyticsOrder(in.Sort, "key", measureFields(in))
	if err != nil {
		return "", nil, err
	}
	sql += in.metricPageSQL("metrics", args) + order + ` LIMIT @limit OFFSET @offset)
	)
	SELECT overall=1, key::text AS label, (SELECT count(*) FROM metrics WHERE overall=0),
		to_jsonb(page)-'key'-'overall'
	FROM page ORDER BY overall DESC, ` + order
	return sql, args, nil
}

type resultMeasures map[analyticsMetricID]*testNumber

// Размер наблюдаемой совокупности у взвешенного процента измеряется
// результатами, хотя его знаменатель измеряется баллами.
var resultRatios = map[analyticsMetricID]struct{ numerator, denominator analyticsMetricID }{
	"passed_rate":      {"passed", "evaluated"},
	"failed_rate":      {"failed", "evaluated"},
	"diagnostic_rate":  {"diagnostic", "results"},
	"invalidated_rate": {"invalidated", "completed"},
	"grade_rate":       {"graded", "all_graded"},
	"percent_rate":     {"percent_count", "all_percents"},
	"duration_rate":    {"duration_count", "all_durations"},
	"weighted_percent": {"sum_score", "sum_max_score"},
	"answered_rate":    {"answered", "issued"},
}

func (v resultMeasures) count(id analyticsMetricID) int64 {
	// Все эти поля получены через count() или разность двух count().
	n, _ := strconv.ParseInt(string(*v[id]), 10, 64)
	return n
}

func (v resultMeasures) indicators(in analyticsRequest, overall bool) []analyticsMetric {
	ids := resultMetrics
	if in.Report == analyticsAttempts {
		ids = scoreMetrics
	} else if in.Report == analyticsSections {
		ids = sectionMetrics
	}
	metrics := make([]analyticsMetric, 0, len(ids))
	for _, id := range ids {
		if !in.metricColumn(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: in.basis(), Value: v[id], DetailParts: []string{"records"}}
		total := v.count("results")
		switch id {
		case "average_percent", "min_percent", "max_percent", "median_percent":
			m.Unit, m.SampleSize = "percent", v.count("percent_count")
		case "average_score", "average_max_score", "min_score", "max_score":
			m.Unit, m.SampleSize = "points", total
		case "average_duration", "min_duration", "max_duration", "median_duration", "p90_duration", "total_duration":
			m.Unit, m.SampleSize = "seconds", v.count("duration_count")
		case "attempts_duration":
			m.Unit, m.SampleSize = "seconds", v.count("attempts_count")
		case "calendar_duration":
			m.Unit, m.SampleSize = "seconds", v.count("calendar_count")
		default:
			r, ratio := resultRatios[id]
			if !ratio {
				m.Unit, m.SampleSize = "count", v.count(id)
				metrics = append(metrics, m)
				continue
			}
			m.Unit, m.DetailParts = "percent", []string{"numerator", "denominator"}
			m.Numerator, m.Denominator = v[r.numerator], v[r.denominator]
			switch id {
			case "weighted_percent":
				m.SampleSize = total
			case "answered_rate":
				total = v.count("issued")
				m.SampleSize = total
			case "invalidated_rate":
				total = v.count("completed")
				m.SampleSize = total
			case "grade_rate", "percent_rate", "duration_rate":
				if overall || id == "grade_rate" && v.count("graded") == 0 {
					continue
				}
				total, m.SampleSize = v.count("all_results"), v.count(r.denominator)
			default:
				m.SampleSize = v.count(r.denominator)
			}
		}
		m.Excluded = total - m.SampleSize
		metrics = append(metrics, m)
	}
	return metrics
}

func (v resultMeasures) explain(in analyticsRequest, out *analyticsResponse[analyticsGroup]) {
	if v.count("maxima") > 1 {
		out.Warnings = append(out.Warnings, "Максимальные баллы различаются. Для сравнения используйте проценты или группировку по максимуму в одной публикации.")
	} else if v.count("versions") > 1 {
		out.Warnings = append(out.Warnings, "В выборке несколько публикаций. Сравнивайте абсолютные баллы в пределах одной публикации.")
	}
	if !in.metricAvailable("passed_rate") || !in.metricAvailable("diagnostic_rate") {
		out.Warnings = append(out.Warnings, "Из-за отбора по исходу скрыты доли, для расчёта которых нужны исключённые результаты.")
	}
	if in.GroupBy == "grade" && !in.metricAvailable("grade_rate") {
		out.Warnings = append(out.Warnings, "Доли оценок скрыты из-за отбора по оценке.")
	}
	if in.Report != analyticsSections && !in.metricAvailable("invalidated_rate") {
		out.Warnings = append(out.Warnings, "Доля аннулирований недоступна при отборе по дате аннулирования.")
	}
	if in.Report == analyticsAttempts {
		if !in.metricAvailable("retried_rate") {
			out.Warnings = append(out.Warnings, "Доля повторных прохождений скрыта из-за отбора по числу запусков.")
		}
		if in.GroupBy == "finish_reason" && !in.metricAvailable("finish_reason_rate") {
			out.Warnings = append(out.Warnings, "Доли причин завершения скрыты из-за отбора по причине.")
		}
	}
	add := func(reason string, n int64) {
		if n > 0 {
			out.Excluded = append(out.Excluded, analyticsExclusion{Reason: reason, Count: n})
		}
	}
	if in.metricAvailable("passed_rate") {
		add("diagnostic", v.count("diagnostic"))
	}
	if in.Report == analyticsSections {
		add("not_opened", v.count("not_opened"))
		if !in.metricAvailable("answered_rate") {
			out.Warnings = append(out.Warnings, "Доля ответов скрыта из-за отбора по состоянию ответа.")
		}
	}
	if in.GroupBy == "grade" && in.metricAvailable("grade_rate") {
		add("ungraded", v.count("ungraded"))
	}
	if in.GroupBy == "percent_bin" {
		add("outside_percent_bounds", v.count("missing_key"))
	}
	if in.Filters.Validity != "invalidated" {
		add("invalidated", v.count("invalidated"))
	}
}

func resultGroup(in analyticsRequest, key *string) (analyticsGroup, error) {
	var g analyticsGroup
	if key == nil {
		g.Selection.Missing, g.Label = true, "Нет данных"
		return g, nil
	}
	switch in.GroupBy {
	case "percent_bin", "duration_bin":
		i, err := strconv.Atoi(*key)
		if err != nil || i < 0 {
			return g, errResultData
		}
		g.Selection.Bin = &i
		if in.GroupBy == "duration_bin" {
			if i >= len(durationLabels) {
				return g, errResultData
			}
			g.Label = durationLabels[i]
			break
		}
		b := in.percentBounds()
		if i >= len(b)-1 {
			return g, errResultData
		}
		end := ") %"
		if i == len(b)-2 {
			end = "] %"
		}
		g.Label = "[" + string(b[i]) + ", " + string(b[i+1]) + end
	case "attempt_number", "attempt_count":
		n, err := strconv.Atoi(*key)
		if err != nil || n < 1 {
			return g, errResultData
		}
		g.Selection.Number, g.Label = n, *key
	case "max_score":
		n := testNumber(*key)
		g.Selection.MaxScore, g.Label = &n, *key
	default:
		g.Selection.Value, g.Label = *key, *key
	}
	return g, nil
}

func (s analyticsSnapshot) resultReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	sql, args, err := resultReportSQL(in, s.at)
	if err != nil {
		return err
	}
	return s.readMeasures(ctx, in, out, sql, args)
}

func (s analyticsSnapshot) readMeasures(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup], sql string, args pgx.NamedArgs) error {
	return s.groupPages(ctx, sql, args, out, func(rows pgx.Rows) error {
		for rows.Next() {
			var overall bool
			var key *string
			var values resultMeasures
			if err := rows.Scan(&overall, &key, &out.Total, &values); err != nil {
				return err
			}
			metrics := values.indicators(in, overall)
			if in.Report == analyticsAttempts {
				metrics = append(metrics, values.attemptIndicators(in, overall)...)
			}
			if overall {
				out.Totals = metrics
				values.explain(in, out)
				continue
			}
			g, err := resultGroup(in, key)
			if err != nil {
				return err
			}
			g.Metrics = metrics
			out.Items = append(out.Items, g)
		}
		return rows.Err()
	})
}
