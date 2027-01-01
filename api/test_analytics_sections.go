package main

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
)

// Обе выборки используют одни и те же запуски в одном снимке. Баллы
// фильтра относятся к зачёту p, а номер и вопросы — к выбранному run.
const sectionRunsSQL = `WITH runs AS (
	SELECT v.id, v.credited_attempt_id, v.test_version_id, run.id AS attempt_id,
		state.validity='invalidated' AS invalidated,
		CASE WHEN @validity::text='' THEN v.invalidated_at IS NULL ELSE state.validity=@validity END AS included`

// Держим только одну разобранную публикацию. Документ приходит с первым
// запуском версии. Для сверки сумм нужны все разделы попытки, даже если
// в отчёте выбран один вопрос или запрошена страница за пределами списка.
const sectionCheckSQL = `), numbered AS (
	SELECT *, row_number() OVER (PARTITION BY test_version_id ORDER BY attempt_id) AS seq
	FROM runs WHERE included
)
SELECT a.test_version_id::text, pub.test_id::text, pub.source_revision,
	CASE WHEN a.seq=1 THEN pub.data END, to_jsonb(summary), p.data, ` +
	resultSectionDataSQL + `FROM numbered a
JOIN test_assignment_attempts p ON p.id=a.attempt_id AND p.assignment_id=a.id
JOIN test_versions pub ON pub.id=a.test_version_id
CROSS JOIN LATERAL (SELECT ` + resultAttemptColumns + `) summary
ORDER BY a.test_version_id,a.attempt_id`

// Ключ "" соответствует итогу. Единица исключения — попытка до 013,
// поскольку число отсутствующих результатов разделов неизвестно.
func (s analyticsSnapshot) checkSections(ctx context.Context, runs string, args pgx.NamedArgs) (map[string]int64, error) {
	rows, err := s.tx.Query(ctx, runs+sectionCheckSQL, args)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	missing := make(map[string]int64)
	var published []snapshotSection
	for rows.Next() {
		var version string
		var pub testPublication
		var raw json.RawMessage
		var attempt resultAttempt
		var data attemptData
		var counts map[string]resultSectionCounts
		var noPosition bool
		if err := rows.Scan(&version, &pub.TestID, &pub.SourceRevision, &raw, &attempt, &data, &noPosition, &counts); err != nil {
			return nil, err
		}
		if raw != nil {
			snapshot, problem := pub.readSnapshot(raw)
			if problem != nil {
				return nil, errResultData
			}
			published = snapshot.Sections
		}
		sections, err := attempt.sections(published, data, counts, noPosition)
		if err != nil {
			return nil, err
		}
		if len(sections) == 0 {
			missing[version]++
			missing[""]++
		}
	}
	return missing, rows.Err()
}

// Вопрос отбирает раздел по наличию совпавшей строки. Для числителя
// и знаменателя учитываем всю выдачу отобранного раздела, включая пропуски.
func sectionCountsSQL(f analyticsFilters, args pgx.NamedArgs) string {
	answers := analyticsWhere{args: args}
	answers.questions(f)
	query := `), counts AS (
		SELECT r.attempt_id, r.test_version_id, b.section_id, count(*) AS issued, count(b.answer) AS answered
		FROM runs r JOIN test_assignment_answers b ON b.attempt_id=r.attempt_id AND b.assignment_id=r.id`
	if len(f.QuestionTypes) > 0 {
		query += " JOIN test_versions pub ON pub.id=r.test_version_id"
	}
	query += ` WHERE r.included GROUP BY r.attempt_id,r.test_version_id,b.section_id`
	if len(answers.terms) > 0 {
		query += " HAVING bool_or(" + answers.sql() + ")"
	}
	return query
}

// current_position IS NULL допускается только для проверенных closedBefore013.
// Порядок results не определяет порядок открытия. Длительность отсутствует
// только у разделов без пары отметок, нулевой интервал остаётся в выборке.
const sectionObservationsSQL = `), observations AS (
	SELECT ARRAY[c.test_version_id,c.section_id] AS key, c.test_version_id, p.id,
		c.issued, c.answered, part.is_passed, part.score, part.max_score, part.score_percent,
		extract(epoch FROM times.finished_at-times.started_at) AS duration_seconds
	FROM counts c JOIN test_assignment_attempts p ON p.id=c.attempt_id
	JOIN LATERAL jsonb_to_recordset(p.data->'results') AS part(
		section_id uuid, score numeric, max_score numeric, score_percent numeric, is_passed boolean
	) ON part.section_id=c.section_id
	LEFT JOIN LATERAL jsonb_to_recordset(p.data->'sections') AS times(
		section_id uuid, started_at timestamptz, finished_at timestamptz
	) ON times.section_id=c.section_id
	WHERE p.current_position IS NOT NULL
)`

const sectionMeasuresSQL = `, grouped AS (
	SELECT key, grouping(key) AS overall, count(*) AS results,
		count(duration_seconds) AS opened, count(*)-count(duration_seconds) AS not_opened,
		coalesce(sum(issued),0) AS issued, coalesce(sum(answered),0) AS answered,
		` + scoreAggregateSQL + `
	FROM observations GROUP BY GROUPING SETS ((key),())
), labels AS (
	SELECT pub.id, pub.test_id, pub.version, (part->>'id')::uuid AS section_id, part->>'name' AS name
	FROM test_versions pub CROSS JOIN LATERAL jsonb_array_elements(pub.data->'sections') part
	WHERE pub.id IN (SELECT key[1] FROM grouped)
), metrics AS (
	SELECT g.*, g.results AS sections, l.name, l.test_id, l.version,
		(SELECT count(*) FROM runs WHERE invalidated) AS invalidated,
		trim_scale(100.0*g.answered/nullif(g.issued,0)) AS answered_rate,
		` + scoreRatesSQL + `
	FROM grouped g CROSS JOIN grouped t
	LEFT JOIN labels l ON l.id=g.key[1] AND l.section_id=g.key[2]
	WHERE t.overall=1
)`

func (s analyticsSnapshot) sectionReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	args := pgx.NamedArgs{"at": s.at, "validity": in.Filters.Validity, "limit": in.Limit, "offset": in.Offset}
	w := analyticsWhere{args: args}
	source, err := w.source(in, in.basis())
	if err != nil {
		return err
	}
	runs := sectionRunsSQL + source
	missing, err := s.checkSections(ctx, runs, args)
	if err != nil {
		return err
	}
	fields := measureFields(in)
	fields["name"] = "lower(name)"
	order, err := analyticsOrder(in.Sort, "key", fields)
	if err != nil {
		return err
	}
	observations := runs + sectionCountsSQL(in.Filters, args) + sectionObservationsSQL
	in.detailQuery.source(observations, args)
	query := observations + sectionMeasuresSQL + in.metricPageSQL("metrics", args) + order + ` LIMIT @limit OFFSET @offset)
	)
	SELECT overall=1, coalesce(key[1]::text,''), coalesce(key[2]::text,''), coalesce(name,''),
		coalesce(test_id::text,''), coalesce(version,0), (SELECT count(*) FROM metrics WHERE overall=0),
		to_jsonb(page)-ARRAY['key','overall','name','test_id','version']
	FROM page ORDER BY overall DESC, ` + order
	return s.groupPages(ctx, query, args, out, func(rows pgx.Rows) error {
		for rows.Next() {
			var overall bool
			var g analyticsGroup
			var values resultMeasures
			if err := rows.Scan(&overall, &g.Selection.TestVersionID, &g.Selection.SectionID, &g.Label,
				&g.TestID, &g.Version, &out.Total, &values); err != nil {
				return err
			}
			g.Metrics = values.indicators(in, overall)
			for i := range g.Metrics {
				g.Metrics[i].Excluded += missing[g.Selection.TestVersionID]
			}
			if overall {
				out.Totals = g.Metrics
				values.explain(in, out)
				if n := missing[""]; n > 0 {
					out.Excluded = append(out.Excluded, analyticsExclusion{"legacy_missing_sections", n})
				}
				continue
			}
			out.Items = append(out.Items, g)
		}
		return rows.Err()
	})
}
