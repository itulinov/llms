package main

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/jackc/pgx/v5"
)

const questionIncludedSQL = `CASE WHEN @validity::text='' THEN v.invalidated_at IS NULL ELSE state.validity=@validity END`

// Считаем исключённые выдачи до отбора по действительности. Для них
// публикация нужна только при фильтрации по историческому типу вопроса.
// Закрытые до 013 и продолженные попытки могут содержать одно размещение.
// CASE исключает документы новых попыток из ключа сортировки DISTINCT,
// а FILTER не даёт NULL попасть в массив исторических документов.
const questionPlacementsSQL = `WITH placements AS (
	SELECT v.test_version_id, b.section_id, b.item_id, b.question_id,
		b.question_revision, (b.max_score*10000)::bigint AS points,
		count(*) FILTER (WHERE v.invalidated_at IS NOT NULL) AS invalidated,
		bool_or(` + questionIncludedSQL + `) AS included,
		jsonb_agg(DISTINCT CASE WHEN run.current_position IS NULL THEN run.data END) FILTER (WHERE run.current_position IS NULL AND
			` + questionIncludedSQL + `) AS historical`

const questionPublicationsSQL = `
	GROUP BY v.test_version_id,b.section_id,b.item_id,b.question_id,b.question_revision,b.max_score
), versions AS (
	SELECT test_version_id, sum(invalidated) AS invalidated,
		jsonb_agg(to_jsonb(placements)-'test_version_id') FILTER (WHERE included OR @typed AND invalidated>0) AS items
	FROM placements GROUP BY test_version_id
)
SELECT v.id::text, v.test_id::text, v.version, v.source_revision,
	CASE WHEN p.items IS NOT NULL THEN v.data END, p.items, p.invalidated
FROM versions p JOIN test_versions v ON v.id=p.test_version_id
ORDER BY v.published_at, v.id`

type issuedPlacement struct {
	SectionID   string        `json:"section_id"`
	ItemID      string        `json:"item_id"`
	Question    string        `json:"question_id"`
	Revision    int64         `json:"question_revision"`
	Points      int64         `json:"points"`
	Invalidated int64         `json:"invalidated"`
	Included    bool          `json:"included"`
	Historical  []attemptData `json:"historical"`
}

// До выбора страницы храним только ключи размещений. Для распределения
// дополнительно нужны общие варианты редакции и параметры размещения.
type questionLabel struct {
	VersionID string `json:"version_id"`
	ItemID    string `json:"item_id"`
	item      *variantItem
}

type questionCatalog struct {
	labels      []questionLabel
	invalidated int64
}

func (s analyticsSnapshot) questionLabels(ctx context.Context, source string, args pgx.NamedArgs, in analyticsRequest) (questionCatalog, error) {
	catalog := questionCatalog{labels: []questionLabel{}}
	types := in.Filters.QuestionTypes
	args["typed"] = len(types) > 0
	rows, err := s.tx.Query(ctx, questionPlacementsSQL+source+questionPublicationsSQL, args)
	if err != nil {
		return catalog, err
	}
	defer rows.Close()
	for rows.Next() {
		var pub testPublication
		var raw json.RawMessage
		var placements []issuedPlacement
		var invalidated int64
		if err := rows.Scan(&pub.ID, &pub.TestID, &pub.Version, &pub.SourceRevision, &raw, &placements, &invalidated); err != nil {
			return catalog, err
		}
		if len(types) == 0 {
			catalog.invalidated += invalidated
		}
		if len(placements) == 0 {
			continue
		}
		snapshot, problem := pub.readSnapshot(raw)
		if problem != nil {
			return catalog, errResultData
		}
		// Как и для неполного протокола до 013, сверяем только реально
		// встреченные UUID. Отбор по вопросу тоже оставляет часть варианта.
		ids := make([][2]string, len(placements))
		for i, p := range placements {
			for _, data := range p.Historical {
				if !data.closedBefore013() {
					return catalog, errResultData
				}
			}
			ids[i] = [2]string{p.SectionID, p.ItemID}
		}
		items, err := legacyProtocolItems(snapshot, ids)
		if err != nil {
			return catalog, err
		}
		for _, p := range placements {
			key := attemptPlacement{p.SectionID, p.ItemID}
			item := items[key].item
			if item == nil || !item.matchesQuestion(&attemptQuestionRecord{
				questionID: p.Question, questionRevision: p.Revision, maxScore: p.Points,
			}) {
				return catalog, errResultData
			}
			q := item.source.Question
			if len(types) > 0 {
				if !slices.Contains(types, string(q.Type)) {
					continue
				}
				catalog.invalidated += p.Invalidated
			}
			if !p.Included {
				continue
			}
			label := questionLabel{VersionID: pub.ID, ItemID: p.ItemID}
			if in.Report == analyticsDistribution {
				// У одной редакции могут различаться баллы и лимиты размещений.
				// Сам набор ответов храним один раз, не удерживая массивы разделов.
				if len(catalog.labels) > 0 {
					first := catalog.labels[0].item.source.Question
					if first.Type != q.Type || !reflect.DeepEqual(first.Data, q.Data) {
						return catalog, errResultData
					}
					q = first
				} else {
					q.Title, q.Content, q.Code = "", nil, nil
				}
				src := snapshotItem{QuestionID: p.Question, QuestionRevision: p.Revision, Question: q,
					snapshotAnswerAttempts: item.source.snapshotAnswerAttempts}
				label.item = &variantItem{source: &src, maxPoints: item.maxPoints}
			}
			catalog.labels = append(catalog.labels, label)
		}
	}
	return catalog, rows.Err()
}

const questionLabelsSQL = `WITH labels AS MATERIALIZED (
	SELECT (label->>'version_id')::uuid AS version_id, (label->>'item_id')::uuid AS item_id, n
	FROM jsonb_array_elements(@labels::jsonb) WITH ORDINALITY AS l(label,n)
)`

// Ограничиваем публикации до раскрытия JSON. Иначе планировщик может
// сначала развернуть разделы всех версий и лишь потом соединить с labels.
const questionVersionsSQL = `, label_versions AS MATERIALIZED (
	SELECT id, test_id, version, data FROM test_versions
	WHERE id IN (SELECT version_id FROM labels)
)`

// Для сортировки читаем только заголовки, для страницы или порции
// экспорта — также текст и имя раздела.
const questionTextSourceSQL = `
	FROM label_versions v
	CROSS JOIN LATERAL jsonb_array_elements(v.data->'sections') part
	CROSS JOIN LATERAL jsonb_array_elements(part->'items') item
	JOIN labels l ON l.version_id=v.id AND l.item_id=(item->>'id')::uuid`

// Документы ответов не раскрываем. События нужны только для последней очистки.
const questionIssuesSQL = questionLabelsSQL + `, issues AS (
	SELECT b.id AS answer_id,v.test_version_id, b.section_id, b.item_id, b.question_id, b.question_revision,
		b.max_score, b.score, b.is_correct, b.started_at IS NOT NULL AS opened,
		b.answer IS NOT NULL AS answered, b.time_expired, run.current_position IS NULL AS historical,
		CASE WHEN b.answer IS NOT NULL THEN extract(epoch FROM b.answered_at-b.started_at) END AS duration,
		` + answerClearedSQL + ` AS cleared`

const questionPlacementSQL = `CASE WHEN @placement THEN test_version_id END AS version_id,
		CASE WHEN @placement THEN section_id END AS section_id,
		CASE WHEN @placement THEN i.item_id END AS item_id,
		CASE WHEN @placement THEN max_score END AS possible`

const questionRowsSQL = " AND " + questionIncludedSQL + `
), selected AS (
	SELECT answer_id, question_id, question_revision, n, score, max_score, is_correct, opened, answered, time_expired,
		historical, duration, cleared,
		` + questionPlacementSQL + `
	FROM issues i JOIN labels l ON l.version_id=i.test_version_id AND l.item_id=i.item_id
)`

const questionKeySQL = "question_id, question_revision, version_id, section_id, item_id, possible"

// Оставляем все выдачи подходящих групп, включая пропуски. Итог по ним
// считается теми же формулами, что и строки, до сортировки и пагинации.
func questionSampleSQL(f analyticsFilters, args pgx.NamedArgs) string {
	if f.MinSample == 0 && f.Difficulty == nil {
		return ", observations AS (SELECT * FROM selected)"
	}
	w := analyticsWhere{args: args}
	w.numbers("difficulty", "difficulty", f.Difficulty)
	if f.MinSample != 0 {
		args["min_sample"] = f.MinSample
		w.add("sample_size>=@min_sample")
	}
	return `, samples AS (
		SELECT *, count(is_correct) OVER sample AS sample_size,
			100.0*count(*) FILTER (WHERE NOT is_correct) OVER sample/nullif(count(is_correct) OVER sample,0) AS difficulty
		FROM selected WINDOW sample AS (PARTITION BY ` + questionKeySQL + `)
	), observations AS (SELECT * FROM samples WHERE ` + w.sql() + ")"
}

// Обе суммы взвешенного процента относятся к одним и тем же выдачам.
const questionMeasuresSQL = `, grouped AS (
	SELECT ` + questionKeySQL + `, grouping(question_id) AS overall, max(n) AS label_index,
		count(*) AS issued, count(*) FILTER (WHERE opened) AS opened,
		count(*) FILTER (WHERE answered) AS answered, count(*) FILTER (WHERE NOT answered) AS skipped,
		count(*) FILTER (WHERE opened AND NOT answered) AS opened_skipped,
		count(*) FILTER (WHERE NOT opened) AS not_opened,
		count(*) FILTER (WHERE is_correct) AS correct, count(*) FILTER (WHERE NOT is_correct) AS incorrect,
		count(*) FILTER (WHERE answered AND is_correct IS NULL) AS ungraded, count(is_correct) AS sample_size,
		count(*) FILTER (WHERE time_expired) AS time_expired, count(*) FILTER (WHERE cleared) AS cleared,
		count(*) FILTER (WHERE historical) AS historical, count(score) AS scored, count(duration) AS timed,
		trim_scale(sum(score)) AS sum_score, trim_scale(sum(max_score) FILTER (WHERE score IS NOT NULL)) AS sum_max_score,
		trim_scale(avg(score)) AS average_score, trim_scale(avg(duration)) AS average_answer_duration
	FROM observations GROUP BY GROUPING SETS ((` + questionKeySQL + `), ())
), metrics AS (
	SELECT g.*, ROW(` + questionKeySQL + `) AS key,
		trim_scale(100.0*answered/nullif(issued,0)) AS answered_rate,
		trim_scale(100.0*correct/nullif(issued,0)) AS correct_total_rate,
		trim_scale(100.0*correct/nullif(answered,0)) AS correct_answered_rate,
		trim_scale(100.0*correct/nullif(sample_size,0)) AS correct_graded_rate,
		trim_scale(100.0*incorrect/nullif(sample_size,0)) AS difficulty,
		trim_scale(100.0*skipped/nullif(issued,0)) AS skipped_rate,
		trim_scale(100.0*not_opened/nullif(issued,0)) AS not_opened_rate,
		trim_scale(100.0*time_expired/nullif(issued,0)) AS time_expired_rate,
		trim_scale(100.0*sum_score/nullif(sum_max_score,0)) AS weighted_percent`

func questionPageSQL(in analyticsRequest, source string, args pgx.NamedArgs) (string, error) {
	fields := measureFields(in)
	fields["name"] = "lower(name)"
	order, err := analyticsOrder(in.Sort, "key", fields)
	if err != nil {
		return "", err
	}
	args["placement"] = in.GroupBy == "placement"
	args["limit"], args["offset"] = in.Limit, in.Offset
	observations := questionIssuesSQL + source + questionRowsSQL + questionSampleSQL(in.Filters, args)
	in.detailQuery.source(observations, args)
	metrics := questionMeasuresSQL + " FROM grouped g)"
	if in.Sort != nil && in.Sort.Field == "name" {
		metrics = questionVersionsSQL + questionMeasuresSQL + `, l.name FROM grouped g LEFT JOIN (
			SELECT l.n, item #>> '{question,title}' AS name` + questionTextSourceSQL + `
		) l ON l.n=g.label_index)`
	}
	return observations + metrics + in.metricPageSQL("metrics", args) + order + ` LIMIT @limit OFFSET @offset)
	)
	SELECT overall=1, coalesce(label_index,0), coalesce(question_id::text,''), coalesce(question_revision,0),
		coalesce(section_id::text,''), trim_scale(possible)::text,
		(SELECT count(*) FROM metrics WHERE overall=0),
		EXISTS (SELECT FROM metrics WHERE overall=0 AND sample_size<10),
		to_jsonb(page)-ARRAY['key','overall','label_index','name','question_id','question_revision',
			'version_id','section_id','item_id','possible']
	FROM page ORDER BY overall DESC, ` + order, nil
}

var questionRatios = map[analyticsMetricID]struct{ numerator, denominator analyticsMetricID }{
	"answered_rate":         {"answered", "issued"},
	"correct_total_rate":    {"correct", "issued"},
	"correct_answered_rate": {"correct", "answered"},
	"correct_graded_rate":   {"correct", "sample_size"},
	"difficulty":            {"incorrect", "sample_size"},
	"skipped_rate":          {"skipped", "issued"},
	"not_opened_rate":       {"not_opened", "issued"},
	"time_expired_rate":     {"time_expired", "issued"},
	"weighted_percent":      {"sum_score", "sum_max_score"},
}

func (v resultMeasures) questionIndicators(in analyticsRequest) []analyticsMetric {
	metrics := make([]analyticsMetric, 0, len(questionMetrics))
	for _, id := range questionMetrics {
		if !in.metricColumn(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: in.basis(), Value: v[id], DetailParts: []string{"records"}}
		switch id {
		case "average_score":
			m.Unit, m.SampleSize = "points", v.count("scored")
		case "average_answer_duration":
			m.Unit, m.SampleSize = "seconds", v.count("timed")
		default:
			r, ratio := questionRatios[id]
			if !ratio {
				m.Unit, m.SampleSize = "count", v.count(id)
				metrics = append(metrics, m)
				continue
			}
			m.Unit, m.DetailParts = "percent", []string{"numerator", "denominator"}
			m.Numerator, m.Denominator = v[r.numerator], v[r.denominator]
			if id == "weighted_percent" {
				m.SampleSize = v.count("scored")
			} else {
				m.SampleSize = v.count(r.denominator)
			}
		}
		m.Excluded = v.count("issued") - m.SampleSize
		metrics = append(metrics, m)
	}
	return metrics
}

func (v resultMeasures) explainQuestions(in analyticsRequest, out *analyticsResponse[analyticsGroup], invalidated int64, small bool) {
	add := func(reason string, n int64) {
		if n > 0 {
			out.Excluded = append(out.Excluded, analyticsExclusion{reason, n})
		}
	}
	if in.Filters.Validity != "invalidated" {
		add("invalidated", invalidated)
	}
	add("skipped", v.count("skipped"))
	add("ungraded", v.count("ungraded"))
	add("missing_score", v.count("issued")-v.count("scored"))
	add("missing_answer_time", v.count("answered")-v.count("timed"))
	if small {
		out.Warnings = append(out.Warnings, "В некоторых группах менее 10 оценённых ответов. Учитывайте размер выборки при оценке сложности.")
	}
	if v.count("historical") > 0 {
		out.Warnings = append(out.Warnings, "Для попыток, закрытых до переноса, выдача и отметки времени могут быть неполными. Открытия и время ответа учтены по сохранённым данным.")
	}
	if len(out.Totals) != len(questionMetrics) {
		out.Warnings = append(out.Warnings, "Из-за фильтров по состоянию ответа скрыты доли, для которых нужны исключённые выдачи.")
	}
}

func (s analyticsSnapshot) questionReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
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
	query, err := questionPageSQL(in, source, w.args)
	if err != nil {
		return err
	}
	return s.groupPages(ctx, query, w.args, out, func(rows pgx.Rows) error {
		var indices []int
		for rows.Next() {
			var overall, small bool
			var idx int
			var g analyticsGroup
			var values resultMeasures
			if err := rows.Scan(&overall, &idx, &g.QuestionID, &g.QuestionRevision,
				&g.Selection.SectionID, &g.Selection.MaxScore, &out.Total, &small, &values); err != nil {
				return err
			}
			g.Metrics = values.questionIndicators(in)
			if overall {
				out.Totals = g.Metrics
				values.explainQuestions(in, out, catalog.invalidated, small)
				continue
			}
			g.SmallSample = values.count("sample_size") < 10
			g.Incomplete = values.count("historical") > 0 || values.count("ungraded") > 0 ||
				values.count("scored") < values.count("issued") || values.count("timed") < values.count("answered")
			indices = append(indices, idx)
			out.Items = append(out.Items, g)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return catalog.labelPage(ctx, s.tx, in.GroupBy, indices, out.Items)
	})
}

func (catalog questionCatalog) labelPage(ctx context.Context, tx pgx.Tx, groupBy string, indices []int, groups []analyticsGroup) error {
	if len(indices) == 0 {
		return nil
	}
	labels := make([]questionLabel, len(indices))
	for i, idx := range indices {
		if idx < 1 || idx > len(catalog.labels) {
			return errResultData
		}
		labels[i] = catalog.labels[idx-1]
	}
	const sql = questionLabelsSQL + questionVersionsSQL + `
		SELECT l.n, v.test_id::text, v.version, part->>'name',
			item #>> '{question,title}', item #>> '{question,type}', item #>> '{question,content}'` + questionTextSourceSQL
	rows, err := tx.Query(ctx, sql, pgx.NamedArgs{"labels": labels})
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n, version int
		var testID, sectionName, title string
		var kind questionType
		var content *string
		if err := rows.Scan(&n, &testID, &version, &sectionName, &title, &kind, &content); err != nil {
			return err
		}
		if n < 1 || n > len(groups) || groups[n-1].Label != "" {
			return errResultData
		}
		g := &groups[n-1]
		g.Label, g.QuestionType, g.QuestionContent = title, kind, content
		if groupBy == "placement" {
			g.Selection.TestVersionID, g.Selection.ItemID = labels[n-1].VersionID, labels[n-1].ItemID
			g.TestID, g.Version, g.SectionName = testID, version, sectionName
		} else {
			g.Selection.QuestionID, g.Selection.QuestionRevision = g.QuestionID, g.QuestionRevision
			g.QuestionID, g.QuestionRevision = "", 0
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if rows.CommandTag().RowsAffected() != int64(len(groups)) {
		return errResultData
	}
	return nil
}
