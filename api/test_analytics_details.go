package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errAnalyticsSelection = errors.New("недоступная группа аналитики")

// На один запрос сохраняем SQL исходной выборки до группировки и её
// параметры. Повторно разбирать публикации и вычислять доступность не нужно.
type analyticsDetailQuery struct {
	prefix          string
	args            pgx.NamedArgs
	previousVersion string
	periodKey       int
}

func (q *analyticsDetailQuery) source(prefix string, args pgx.NamedArgs) {
	if q != nil {
		q.prefix, q.args = prefix, args
	}
}

func (r analyticsReader) details(w http.ResponseWriter, req *http.Request) {
	in, problem := readAnalyticsRequest(req)
	if problem != nil {
		writeAnalyticsError(w, problem)
		return
	}
	var out analyticsResponse[analyticsRecord]
	err := r.read(req.Context(), func(ctx context.Context, s analyticsSnapshot) error {
		return s.detailPage(ctx, in, &out)
	})
	if err != nil {
		writeAnalyticsError(w, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func (s analyticsSnapshot) detailPage(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsRecord]) error {
	q := &analyticsDetailQuery{}
	report := in
	report.detailQuery = q
	report.Offset, report.Limit, report.Sort = 0, 0, nil
	if in.Selection != nil {
		report.Limit = 1
	}
	var result analyticsResponse[analyticsGroup]
	// В выгрузку детализации попадают только исходные строки. Первая
	// выборка по-прежнему возвращает итог и максимум одну выбранную группу.
	summary := s
	summary.export = nil
	if err := summary.buildReport(ctx, report, &result); err != nil {
		return err
	}
	*out = analyticsResponse[analyticsRecord]{ServerTime: s.at, Report: in.Report, Filters: in.Filters, Period: in.Period,
		Timezone: in.Timezone, Interval: in.Interval, GroupBy: in.GroupBy, AttemptScope: in.AttemptScope,
		Selection: in.Selection, DetailPart: in.DetailPart, ComparisonSide: in.ComparisonSide,
		Items: []analyticsRecord{}, Totals: result.Totals, Warnings: result.Warnings, Excluded: result.Excluded,
		ObservedTo: result.ObservedTo, PreviousPeriod: result.PreviousPeriod, Future: result.Future}
	metrics := result.Totals
	if in.Selection != nil {
		switch {
		case in.Report == analyticsSummary || in.Report == analyticsDynamics:
			point, key := in.selectedPoint(result.Series)
			if point == nil {
				return errAnalyticsSelection
			}
			metrics, q.periodKey = point.Metrics, key
			out.Selection, out.PreviousPeriod, out.Future = &point.Selection, point.PreviousPeriod, point.Future
		case len(result.Items) == 1:
			metrics = result.Items[0].Metrics
		default:
			return errAnalyticsSelection
		}
	}
	for i := range metrics {
		if metrics[i].ID == in.Metric {
			m := metrics[i]
			out.Metric = &m
			break
		}
	}
	if out.Metric == nil && in.Selection == nil && in.DetailPart == "denominator" {
		out.Metric = in.distributionDenominator(metrics)
	}
	if out.Metric == nil {
		return unsupportedAnalytics("metric")
	}
	if out.Future {
		return unsupportedAnalytics("selection")
	}
	if in.ComparisonSide == "previous" {
		if slices.Contains(publicationChanges, in.Metric) {
			if q.previousVersion == "" {
				return errAnalyticsSelection
			}
			in.Selection = &analyticsSelection{ID: q.previousVersion}
			out.Selection = in.Selection
		} else if in.Report == analyticsSummary || in.Report == analyticsDynamics {
			if q.periodKey == 0 {
				q.periodKey = -2
			} else if q.periodKey == 1 {
				q.periodKey = -1
			} else {
				q.periodKey--
			}
		}
	}
	rows := q.records(in)
	return s.readDetailRows(ctx, in, q, rows, out)
}

// Без выбранного интервала доля и её числитель неизвестны. Общий
// знаменатель доступен до выбора группы, даже для пустой гистограммы.
func (in analyticsRequest) distributionDenominator(metrics []analyticsMetric) *analyticsMetric {
	id := map[analyticsMetricID]analyticsMetricID{
		"percent_rate": "average_percent", "duration_rate": "average_duration", "grade_rate": "graded",
		"choice_rate": "answered", "bin_rate": "answered", "finish_reason_rate": "average_score",
	}[in.Metric]
	for _, m := range metrics {
		if m.ID == id {
			return &analyticsMetric{ID: in.Metric, Unit: "percent", Basis: m.Basis, SampleSize: m.SampleSize,
				Denominator: analyticsInteger(m.SampleSize), DetailParts: []string{"denominator"}}
		}
	}
	return nil
}

func (in analyticsRequest) selectedPoint(series []analyticsSeries) (*analyticsGroup, int) {
	s := in.Selection
	for _, line := range series {
		if line.GroupBy != in.GroupBy || line.GroupBy == "interval" && line.Metric != in.Metric {
			continue
		}
		for i := range line.Points {
			g := &line.Points[i]
			k := g.Selection
			if s.From != nil {
				// Точка могла закрыться после построения диаграммы. Разрешаем
				// прежний конец только внутри того же интервала.
				if k.From.Equal(*s.From) && !s.To.After(*k.To) {
					return g, i + 1
				}
			} else if s.Other && g.Other || s.Bin != nil && k.Bin != nil && *s.Bin == *k.Bin || !g.Other && *s == k {
				return g, 0
			}
		}
	}
	return nil, 0
}

// Каждая строка описывает одно слагаемое. Имена полей и SQL-выражения
// задаются только сервером. Отсутствующие уровни перехода остаются NULL.
type detailRows struct {
	from, where, value                                        string
	assignment, attempt, answer, section, sequence, operation string
	unique, score, percent, duration                          string
}

func orSQL(expr, fallback string) string {
	if expr != "" {
		return expr
	}
	return fallback
}

// Строка назначения не содержит ссылку на попытку. Читаем её зачёт
// только для выбранного ключа сортировки, без соединения всей выборки
// с таблицей попыток и без изменения уровня перехода в протокол.
func (in analyticsRequest) detailSortColumn(field, expr, column, attempt string) string {
	if in.Sort == nil || in.Sort.Field != field {
		return "NULL::numeric"
	}
	if expr != "" {
		return column
	}
	return "CASE WHEN p.id IS NOT NULL THEN " + attempt + " WHEN a.status='completed' THEN (SELECT " +
		attempt + " FROM test_assignment_attempts p WHERE p.id=a.credited_attempt_id) END"
}

func (r detailRows) sql() string {
	fields := []string{r.assignment, r.attempt, r.answer, r.section, r.operation}
	for i, f := range fields {
		fields[i] = orSQL(f, "NULL::uuid")
	}
	fields = append(fields, orSQL(r.sequence, "NULL::bigint"), "("+orSQL(r.value, "1")+")::numeric")
	for _, field := range []string{r.score, r.percent, r.duration} {
		fields = append(fields, orSQL(field, "NULL::numeric"))
	}
	return `, contributions(aid,pid,bid,sid,operation,seq,val,points,percent,seconds) AS (
        SELECT ` + strings.Join(fields, ",") + " FROM " + r.from + " WHERE " + orSQL(r.where, "true") + `
    )`
}

func (s analyticsSnapshot) readDetailRows(ctx context.Context, in analyticsRequest, q *analyticsDetailQuery, r detailRows, out *analyticsResponse[analyticsRecord]) error {
	args := q.args
	args["limit"], args["offset"] = in.Limit, in.Offset
	args["by_section"] = len(in.Filters.SectionIDs) == 1 || in.Selection != nil && in.Selection.SectionID != ""
	fields := map[string]string{"value": "val", "assigned_at": "assigned_at", "started_at": "started_at",
		"due_at": "due_at", "finished_at": "finished_at", "score": "points", "score_percent": "percent",
		"duration_seconds": "seconds", "attempt_number": "attempt_number", "position": "position", "sequence_number": "seq"}
	if in.Sort == nil && slices.Contains([]analyticsMetricID{"median_percent", "median_duration", "p90_duration", "median_value"}, in.Metric) {
		in.Sort = &analyticsSort{"value", "asc"}
	}
	order, err := analyticsOrder(in.Sort, "ROW(aid,pid,sid,bid,seq)", fields)
	if err != nil {
		return err
	}
	// При одинаковых значениях порядок определяется UUID всех уровней.
	// Для уникального участника оставляем последнее подходящее назначение.
	members := "SELECT * FROM links"
	if r.unique != "" {
		value := "val"
		if in.Metric == "results_per_participant" {
			value = "count(*) OVER (PARTITION BY collaborator_id)"
		}
		members = "SELECT DISTINCT ON (" + r.unique + ") links.*, " + value + " AS individual FROM links ORDER BY " + r.unique + ",assigned_at DESC,aid,pid"
	}
	value := "val"
	if r.unique != "" {
		value = "individual"
	}
	// Для кадровых групп показываем название на дату каждой выдачи.
	// В остальных отчётах дополнительные кадровые поля не передаём.
	page := "SELECT details.*,NULL::text AS staff_label,NULL::text AS staff_source FROM details"
	if _, staff := analyticsStaff[in.Report]; staff {
		page = "SELECT d.*,f.name AS staff_label,f.staff_source FROM details d JOIN facts f ON f.id=d.aid"
	}
	sql := q.prefix + r.sql() + `, links AS (
        SELECT a.id AS aid,p.id AS pid,b.id AS bid,coalesce(b.section_id,c.sid) AS sid,c.operation,c.seq,c.val,
            a.collaborator_id,a.test_id,a.test_version_id,a.assigned_at,a.due_at,
            CASE WHEN a.status='completed' THEN a.id END AS result_id,
            coalesce(p.started_at,a.started_at) AS started_at,coalesce(p.finished_at,a.finished_at) AS finished_at,
            p.attempt_number,b.position,b.section_position,b.item_id,
            ` + in.detailSortColumn("score", r.score, "c.points", "p.score") + ` AS points,
            ` + in.detailSortColumn("score_percent", r.percent, "c.percent", "p.score_percent") + ` AS percent,
            ` + in.detailSortColumn("duration_seconds", r.duration, "c.seconds", "extract(epoch FROM p.finished_at-p.started_at)") + ` AS seconds
        FROM contributions c
        LEFT JOIN test_assignment_answers b ON b.id=c.bid
        JOIN test_assignments a ON a.id=coalesce(c.aid,b.assignment_id)
        LEFT JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.id=coalesce(c.pid,b.attempt_id)
        WHERE (c.pid IS NULL OR p.id=c.pid) AND (c.bid IS NULL OR b.assignment_id=a.id AND b.attempt_id=p.id)
    ), individuals AS (` + members + `), records AS (
        SELECT aid,pid,bid,sid,operation,seq,collaborator_id,test_id,test_version_id,result_id,
            assigned_at,due_at,started_at,finished_at,attempt_number,position,section_position,item_id,
            points,percent,seconds,` + value + ` AS val FROM individuals
    )`
	if s.export != nil {
		return s.export.records(ctx, s.tx, sql, args, page, order, out)
	}
	sql += `, details AS (
        SELECT *,row_number() OVER (ORDER BY ` + order + `) AS ordinal FROM records
        ORDER BY ` + order + ` LIMIT @limit OFFSET @offset
    )
    SELECT count(*),trim_scale(sum(val))::text,(` + detailLinksSQL(page) + `) FROM records`
	var sum *testNumber
	if err := s.tx.QueryRow(ctx, sql, args).Scan(&out.Total, &sum, &out.Items); err != nil {
		return err
	}
	in.detailSum(out.Metric, sum)
	return nil
}

func (in analyticsRequest) detailSum(metric *analyticsMetric, sum *testNumber) {
	if strings.HasPrefix(string(in.Metric), "average_") || slices.Contains([]analyticsMetricID{"results_per_participant", "submissions_per_issue"}, in.Metric) {
		metric.Sum = sum
	}
}

// Считаем ранг только для строк страницы в порядке соответствующего
// маршрута TestResults. В частности, position до 013 может иметь пропуски.
// Фильтры отчёта по вопросу и типу события не сужают страницы протокола.
func detailLinksSQL(page string) string {
	return `
    SELECT coalesce(jsonb_agg(jsonb_build_object(
        'staff_label',staff_label,'staff_source',staff_source,
        'assignment_id',aid,'result_id',result_id,'collaborator_id',collaborator_id,
        'test_id',test_id,'test_version_id',test_version_id,'operation_id',operation,
        'attempt_id',pid,'attempt_number',attempt_number,'section_id',sid,
        'item_id',item_id,'position',position,'section_position',section_position,
        'sequence_number',seq,'value',trim_scale(val),
        'protocol_section_id',CASE WHEN @by_section AND bid IS NOT NULL THEN sid END,
        'attempt_offset',CASE WHEN pid IS NOT NULL THEN
            (SELECT count(*)/50*50 FROM test_assignment_attempts p WHERE p.assignment_id=d.aid AND p.attempt_number<d.attempt_number) END,
        'question_offset',CASE WHEN bid IS NOT NULL THEN CASE WHEN @by_section THEN section_page ELSE full_page END END,
        'section_offset',CASE WHEN bid IS NOT NULL THEN section_page END,
        'event_offset',CASE WHEN seq IS NOT NULL THEN
            (SELECT count(*)/50*50 FROM test_answer_attempts e WHERE e.assignment_answer_id=d.bid AND e.sequence_number<d.seq) END
    ) ORDER BY ordinal),'[]'::jsonb)
    FROM (` + page + `) d LEFT JOIN LATERAL (
        SELECT count(*)/50*50 AS full_page,(count(*) FILTER (WHERE b.section_id=d.sid))/50*50 AS section_page
        FROM test_assignment_answers b WHERE b.assignment_id=d.aid AND b.attempt_id=d.pid AND b.position<d.position
    ) ranks ON d.bid IS NOT NULL`
}
