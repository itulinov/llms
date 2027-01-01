package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Связь с историей, как в resultEventsSQL, задаёт UUID самой выдачи.
// Агрегат без GROUP BY оставляет ровно одну строку и при отсутствии событий.
// По guard_answer_event нумерация непрерывна с 1, очистка не может быть
// первым событием. У первой современной отправки номер попытки необязателен.
const eventIssuesSQL = questionLabelsSQL + `, issues AS (
	SELECT b.id, v.test_version_id, b.section_id, b.item_id, b.question_id, b.question_revision,
		b.max_score, b.is_correct, run.current_position IS NULL AS historical`

// Наличие legacy проверяем по всей истории до ограничения типов. После
// возобновления попытки на одной выдаче возможны и legacy, и submitted.
const eventObservationsSQL = " AND " + questionIncludedSQL + `
), observations AS (
	SELECT i.id AS answer_id,i.max_score AS issued_max,question_id, question_revision, n, ` + questionPlacementSQL + `,
		i.is_correct, i.historical OR h.legacy>0 AS incomplete,
		CASE WHEN 'submitted'=ANY(@event_types::text[]) THEN h.submitted ELSE 0 END AS submitted,
		CASE WHEN 'cleared'=ANY(@event_types::text[]) THEN h.cleared ELSE 0 END AS cleared,
		CASE WHEN 'legacy'=ANY(@event_types::text[]) THEN h.legacy ELSE 0 END AS legacy,
		CASE WHEN 'submitted'=ANY(@event_types::text[]) THEN h.first_correct END AS first_correct
	FROM issues i JOIN labels l ON l.version_id=i.test_version_id AND l.item_id=i.item_id
	CROSS JOIN LATERAL (
		SELECT count(*) FILTER (WHERE event_type='submitted') AS submitted,
			count(*) FILTER (WHERE event_type='cleared') AS cleared,
			count(*) FILTER (WHERE event_type='legacy') AS legacy,
			bool_or(is_correct) FILTER (WHERE sequence_number=1 AND event_type='submitted') AS first_correct
		FROM test_answer_attempts WHERE assignment_answer_id=i.id
	) h
)`

// Для исправления нужна правильная текущая оценка. Правильная отправка
// перед последней очисткой оставляет вопрос только в знаменателе.
const eventCountsSQL = `count(*) AS issued, count(*) FILTER (WHERE NOT incomplete) AS complete,
	coalesce(sum(submitted),0) AS submitted, coalesce(sum(cleared),0) AS cleared,
	coalesce(sum(legacy),0) AS legacy,
	coalesce(sum(submitted) FILTER (WHERE NOT incomplete),0) AS complete_submissions,
	count(*) FILTER (WHERE submitted>0) AS with_submissions,
	count(*) FILTER (WHERE submitted>1) AS with_repeats,
	count(first_correct) FILTER (WHERE NOT incomplete) AS first_graded,
	count(*) FILTER (WHERE NOT incomplete AND first_correct) AS first_correct,
	count(*) FILTER (WHERE NOT incomplete AND NOT first_correct AND submitted>1) AS retried_wrong,
	count(*) FILTER (WHERE NOT incomplete AND NOT first_correct AND submitted>1 AND is_correct) AS corrected`

const eventQuestionGroupsSQL = `, grouped AS (
	SELECT ` + questionKeySQL + `, ROW(` + questionKeySQL + `) AS key,
		grouping(question_id) AS overall, max(n) AS label_index, ` + eventCountsSQL + `
	FROM observations GROUP BY GROUPING SETS ((` + questionKeySQL + `), ())
)`

// Одна выдача может входить в несколько типов. Итог считаем до разделения,
// чтобы не потерять вопросы без событий и не удвоить вопросы с очисткой.
const eventRowsSQL = `, event_rows AS (
		SELECT i.answer_id,i.issued_max,e.*, i.is_correct, i.incomplete
		FROM observations i CROSS JOIN LATERAL (VALUES
			('submitted', i.submitted, 0, 0, i.first_correct),
			('cleared', 0, i.cleared, 0, NULL),
			('legacy', 0, 0, i.legacy, NULL)
		) e(key, submitted, cleared, legacy, first_correct)
		WHERE e.submitted>0 OR e.cleared>0 OR e.legacy>0
)`

const eventTypeGroupsSQL = eventRowsSQL + `, grouped AS (
	SELECT NULL::text AS key, 1 AS overall, ` + eventCountsSQL + `
	FROM observations
	UNION ALL
	SELECT key, 0 AS overall, ` + eventCountsSQL + `
	FROM event_rows GROUP BY key
)`

const eventMetricsSQL = `, metrics AS (
	SELECT g.*,
		trim_scale(submitted/nullif(with_submissions,0)) AS average_submissions,
		trim_scale(complete_submissions/nullif(complete,0)) AS submissions_per_issue,
		trim_scale(100.0*with_repeats/nullif(with_submissions,0)) AS repeat_rate,
		trim_scale(100.0*first_correct/nullif(first_graded,0)) AS first_correct_rate,
		trim_scale(100.0*corrected/nullif(retried_wrong,0)) AS corrected_rate
	FROM grouped g
)`

func eventPageSQL(in analyticsRequest, source string, args pgx.NamedArgs) (string, error) {
	order, err := analyticsOrder(in.Sort, "key", measureFields(in))
	if err != nil {
		return "", err
	}
	if len(in.Filters.EventTypes) == 0 {
		args["event_types"] = analyticsEventTypes
	}
	args["placement"] = in.GroupBy == "placement"
	args["limit"], args["offset"] = in.Limit, in.Offset
	groups := eventQuestionGroupsSQL
	fields := `'', coalesce(label_index,0), coalesce(question_id::text,''), coalesce(question_revision,0),
		coalesce(section_id::text,''), trim_scale(possible)::text`
	if in.GroupBy == "event_type" {
		groups = eventTypeGroupsSQL
		fields = `coalesce(key,''), 0, '', 0, '', NULL::text`
	}
	observations := eventIssuesSQL + source + eventObservationsSQL
	in.detailQuery.source(observations, args)
	return observations + groups + eventMetricsSQL +
		in.metricPageSQL("metrics", args) + order + ` LIMIT @limit OFFSET @offset)
	)
	SELECT overall=1, ` + fields + `, (SELECT count(*) FROM metrics WHERE overall=0),
		to_jsonb(page)-ARRAY['key','overall','label_index','question_id','question_revision',
			'version_id','section_id','item_id','possible']
	FROM page ORDER BY overall DESC, ` + order, nil
}

var eventRatios = map[analyticsMetricID]struct{ numerator, denominator analyticsMetricID }{
	"average_submissions":   {"submitted", "with_submissions"},
	"submissions_per_issue": {"complete_submissions", "complete"},
	"repeat_rate":           {"with_repeats", "with_submissions"},
	"first_correct_rate":    {"first_correct", "first_graded"},
	"corrected_rate":        {"corrected", "retried_wrong"},
}

func (v resultMeasures) eventIndicators(in analyticsRequest) []analyticsMetric {
	rules, _ := in.Report.rules()
	metrics := make([]analyticsMetric, 0, len(rules.metrics))
	for _, id := range rules.metrics {
		if !in.metricColumn(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: in.basis(), Value: v[id], Unit: "count", DetailParts: []string{"records"}}
		if r, ok := eventRatios[id]; ok {
			m.Numerator, m.Denominator = v[r.numerator], v[r.denominator]
			m.SampleSize = v.count(r.denominator)
			m.Excluded = v.count("issued") - m.SampleSize
			if id.isRatio() {
				m.Unit, m.DetailParts = "percent", []string{"numerator", "denominator"}
			}
		} else {
			m.SampleSize = v.count(id)
			if id == "first_correct" || id == "corrected" {
				m.Excluded = v.count("issued") - v.count("complete")
			}
		}
		metrics = append(metrics, m)
	}
	return metrics
}

func (s analyticsSnapshot) eventReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	w := analyticsWhere{args: pgx.NamedArgs{"at": s.at, "validity": in.Filters.Validity}}
	source, err := w.source(in, in.basis())
	if err != nil {
		return err
	}
	catalog, err := s.questionLabels(ctx, source, w.args, in)
	if err != nil {
		return err
	}
	w.args["labels"] = catalog.labels
	query, err := eventPageSQL(in, source, w.args)
	if err != nil {
		return err
	}
	return s.groupPages(ctx, query, w.args, out, func(rows pgx.Rows) error {
		var indices []int
		for rows.Next() {
			var overall bool
			var idx int
			var g analyticsGroup
			var values resultMeasures
			if err := rows.Scan(&overall, &g.Selection.Value, &idx, &g.QuestionID, &g.QuestionRevision,
				&g.Selection.SectionID, &g.Selection.MaxScore, &out.Total, &values); err != nil {
				return err
			}
			g.Metrics = values.eventIndicators(in)
			incomplete := values.count("issued") - values.count("complete")
			if overall {
				out.Totals = g.Metrics
				if catalog.invalidated > 0 && in.Filters.Validity != "invalidated" {
					out.Excluded = append(out.Excluded, analyticsExclusion{"invalidated", catalog.invalidated})
				}
				if incomplete > 0 {
					out.Excluded = append(out.Excluded, analyticsExclusion{"legacy_incomplete_history", incomplete})
					out.Warnings = append(out.Warnings, "Выдачи с неполной историей исключены из расчёта первой отправки, исправлений и среднего числа отправок на выдачу.")
				}
				if !in.metricAvailable("corrected_rate") {
					out.Warnings = append(out.Warnings, "Доля исправлений скрыта из-за отбора по правильности итогового ответа.")
				}
				continue
			}
			g.Incomplete = incomplete > 0
			if in.GroupBy == "event_type" {
				g.Label = g.Selection.Value
			} else {
				indices = append(indices, idx)
			}
			out.Items = append(out.Items, g)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return catalog.labelPage(ctx, s.tx, in.GroupBy, indices, out.Items)
	})
}
