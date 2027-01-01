package main

import (
	"context"
	"maps"
	"math/big"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Достаточно для полного високосного года по дням. Более длинный ряд
// запрашивают с укрупнённым интервалом, без усечения последних точек.
const analyticsPointLimit = 366

type analyticsCalendar struct {
	points   []analyticsGroup
	starts   []time.Time
	previous analyticsPeriod
	end      time.Time
}

// Календарные даты сдвигаем без часового пояса, в моменты времени
// переводим каждую границу отдельно. Сутки могут не содержать полуночи.
func calendarMidnight(date time.Time, zone *time.Location) time.Time {
	y, m, d := date.Date()
	at := time.Date(y, m, d, 0, 0, 0, 0, zone)
	ay, am, ad := at.Date()
	if time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC).Before(date) {
		_, next := at.ZoneBounds()
		return next
	}
	// При переводе часов назад time.Date может выбрать вторую полночь.
	// Проверяем, действовало ли предыдущее смещение в первую полночь.
	if start, _ := at.ZoneBounds(); !start.IsZero() {
		_, offset := start.Add(-time.Microsecond).Zone()
		earlier := date.Add(-time.Duration(offset) * time.Second).In(zone)
		if _, actual := earlier.Zone(); earlier.Before(start) && actual == offset {
			return earlier
		}
	}
	return at
}

// Для диапазона с произвольными границами сохраняем длину по местным
// часам. Во время повторного часа возможен обратный порядок местных дат.
func previousRangeStart(from, to time.Time) time.Time {
	wall := func(t time.Time) int64 {
		_, offset := t.Zone()
		return t.UnixMicro() + int64(offset)*1_000_000
	}
	start := time.UnixMicro(2*wall(from) - wall(to)).UTC()
	result := time.Date(start.Year(), start.Month(), start.Day(), start.Hour(),
		start.Minute(), start.Second(), start.Nanosecond(), from.Location())
	if !result.Before(from) {
		return from.Add(-to.Sub(from))
	}
	return result
}

func (in analyticsRequest) calendar(at time.Time) (analyticsCalendar, error) {
	var c analyticsCalendar
	zone, err := time.LoadLocation(in.Timezone)
	if err != nil {
		return c, unsupportedAnalytics("timezone")
	}
	from, to := in.Period.From.In(zone), in.Period.To.In(zone)
	y, m, d := from.Date()
	years, months, days := 0, 0, 0
	switch in.Interval {
	case "day":
		days = 1
	case "week":
		days = 7
		d -= (int(from.Weekday()) + 6) % 7
	case "month":
		months, d = 1, 1
	case "quarter":
		months, m, d = 3, m-(m-1)%3, 1
	case "year":
		years, m, d = 1, 1, 1
	default:
		return c, unsupportedAnalytics("interval")
	}
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	boundary := func(i int) time.Time {
		return calendarMidnight(date.AddDate(years*i, months*i, days*i), zone)
	}
	// При возврате часов на предыдущую дату первая полночь следующих
	// суток уже прошла. Начинаем с интервала, содержащего from.
	if !boundary(1).After(from) {
		date = date.AddDate(years, months, days)
	}
	first := boundary(0)
	if first.After(from) || !from.Before(to) {
		return c, unsupportedAnalytics("period")
	}
	// При переносе линии перемены дат две соседние календарные
	// границы могут указывать на один момент (Pacific/Apia, декабрь 2011).
	previousStart := func(n int) time.Time {
		start := first
		for i := -1; n > 0; i-- {
			if before := boundary(i); before.Before(start) {
				start = before
				n--
			}
		}
		return start
	}
	prev := analyticsPeriod{in.Period.Basis, previousStart(1), first}
	c.end = to
	if at.Before(to) {
		c.end = at.In(zone)
	}
	start := first
	for i := 1; start.Before(to); i++ {
		if i > analyticsPointLimit+1 || len(c.points) >= analyticsPointLimit {
			return c, &analyticsError{analyticsValidationFailed, "period", "Выберите не более 366 интервалов или увеличьте шаг"}
		}
		next := boundary(i)
		if !start.Before(next) {
			continue
		}
		left, right := start, next
		if left.Before(from) {
			left = from
		}
		if right.After(to) {
			right = to
		}
		g := analyticsGroup{Label: start.Format(time.DateOnly), Future: !left.Before(at)}
		if !g.Future {
			if right.After(c.end) {
				right = c.end
			}
			g.PreviousPeriod = &analyticsPeriod{prev.Basis, prev.From, prev.To}
		}
		g.Partial = !left.Equal(start) || !right.Equal(next)
		g.Selection = analyticsSelection{From: &left, To: &right}
		c.points = append(c.points, g)
		c.starts = append(c.starts, left)
		prev = analyticsPeriod{prev.Basis, left, right}
		start = next
	}
	// Для целого числа интервалов сравниваем с таким же числом предыдущих
	// календарных интервалов. Для произвольных дат сохраняем местное время.
	c.previous = analyticsPeriod{in.Period.Basis, previousStart(len(c.points)), from}
	if !first.Equal(from) || !start.Equal(to) {
		c.previous.From = previousRangeStart(from, to)
	}
	if c.previous.From.Year() < 1 || from.Year() < 1 || to.Year() > 9999 ||
		c.points[0].PreviousPeriod != nil && c.points[0].PreviousPeriod.From.Year() < 1 {
		return c, unsupportedAnalytics("period")
	}
	return c, nil
}

// Отбор по состоянию назначения относится и к его результату. Отбор
// по баллам и исходу ограничивает только окончательные результаты.
// Для события аннулирования дата завершения может быть вне диапазона.
func (s analyticsSnapshot) periodSource(ctx context.Context, in analyticsRequest, args pgx.NamedArgs) (string, error) {
	source := func(report analyticsReport) (string, error) {
		w := analyticsWhere{args: args}
		q := in
		q.Report = report
		base, err := w.base(q)
		if err != nil {
			return "", err
		}
		date := "v.assigned_at>=@period_from AND v.assigned_at<@period_to"
		if in.Period.Basis == "event" {
			date = groupEventSQL
			if report == analyticsResults {
				date = "v.finished_at>=@period_from AND v.finished_at<@period_to"
			}
			date = "(" + date + " OR v.invalidated_at>=@period_from AND v.invalidated_at<@period_to)"
		}
		w.add(date)
		return base + " WHERE " + w.sql(), nil
	}
	// Временные ряды не используют источник выдачи и массовую операцию.
	// base добавляет связи с журналом только при фильтре по нему.
	issued, err := source(in.Report)
	if err != nil {
		return "", err
	}
	results, err := source(analyticsResults)
	if err != nil {
		return "", err
	}
	if len(in.Filters.Availability) > 0 {
		if err := s.assignmentAvailability(ctx, issued, args); err != nil {
			return "", err
		}
	}
	extra := ""
	columns := ""
	if in.Report == analyticsSummary {
		extra = ", v.started_at,v.test_id,v.test_version_id,v.version,v.org_id,v.org_name,v.subdivision_id,v.subdivision_name"
		columns = summaryBins(in, args)
	}
	// filtered читается несколько раз. Не материализуем в нём лишние
	// столбцы и не соединяем с вычисленными состояниями без отбора.
	filtered := `SELECT v.id,v.collaborator_id,v.status,v.assigned_at,v.finished_at,v.due_at,v.invalidated_at,
			(` + analyticsOverdueSQL + `) AS overdue` + extra + launchEligibilitySQL(in.Filters, args) + issued
	if len(in.Filters.Availability) > 0 {
		filtered = `SELECT selected.* FROM (` + filtered + `) selected
			LEFT JOIN unnest(@open_ids::uuid[], @states::text[]) progress(id,state) USING(id)
			WHERE ` + assignmentAvailabilitySQL + `=ANY(@availability::text[])`
	}
	// Фильтр legacy действует на каждый запуск в динамике и в ряду
	// успешности по номерам попыток, включая детализацию обоих рядов.
	run := analyticsWhere{args: args}
	run.runFilters(in.Filters)
	return "WITH filtered AS (" + filtered + `), scores AS (
		SELECT ` + resultCohortColumns + columns + results + `
	), runs AS NOT MATERIALIZED (
		SELECT run.* FROM test_assignment_attempts run WHERE ` + orSQL(run.sql(), "true") + `
	)`, nil
}

// Событие выдачи, завершения или истечения представлено одной строкой.
// Отдельная ветка запусков не размножает назначения и результаты.
// Временные границы передаём как timestamptz, без зависимости от TimeZone
// соединения и установленной в PostgreSQL версии базы часовых поясов.
const periodEventsSQL = `, events AS (
	SELECT f.id AS aid,NULL::uuid AS pid,f.collaborator_id,f.status,f.overdue,e.kind,
		CASE WHEN @event THEN e.stamp ELSE f.assigned_at END AS stamp,
		e.kind='completed' AND r.included AS scored,
		e.kind='completed' AND r.validity='invalidated' AS revoked,
		r.is_passed,r.score_percent,r.duration_seconds
	FROM filtered f LEFT JOIN scores r USING(id)
	CROSS JOIN LATERAL (VALUES
		('assigned',f.assigned_at),
		('completed',CASE WHEN f.status='completed' THEN f.finished_at END),
		('expired',CASE WHEN f.status='expired' AND NOT @event THEN f.assigned_at
			WHEN f.status='expired' THEN f.due_at END),
		('invalidated',CASE WHEN r.id IS NOT NULL THEN f.invalidated_at END)
	) e(kind,stamp) WHERE e.stamp IS NOT NULL
	UNION ALL
	SELECT f.id,p.id,f.collaborator_id,f.status,false,CASE WHEN p.attempt_number>1 THEN 'retry' ELSE 'launch' END,
		CASE WHEN @event THEN p.started_at ELSE f.assigned_at END,false,false,NULL,NULL,NULL
	FROM filtered f JOIN runs p ON p.assignment_id=f.id AND f.include_launches
), numbered AS (
	SELECT e.*,width_bucket(stamp,@starts::timestamptz[]) AS bucket
	FROM events e WHERE stamp>=@period_from AND stamp<@period_to
), first_results AS (
	SELECT min(bucket) AS key FROM numbered WHERE scored AND bucket>0 GROUP BY collaborator_id
), samples AS (
	SELECT e.*,k.key FROM numbered e
	CROSS JOIN LATERAL (VALUES
		(CASE WHEN bucket>0 THEN bucket END),
		(CASE WHEN bucket>0 THEN 0 END),
		(CASE WHEN stamp>=@last_from AND stamp<@last_to THEN -1 END),
		(CASE WHEN stamp>=@previous AND bucket=0 THEN -2 END)
	) k(key) WHERE k.key IS NOT NULL
)`

// Положительные ключи — интервалы, 0 — итог, -1 — предшественник
// первой точки, -2 — предшественник всего периода. Каждую совокупность
// считаем по исходным наблюдениям, включая distinct по сотрудникам.
const periodCountsSQL = `, counts AS (
	SELECT key,
		count(*) FILTER (WHERE kind='assigned') AS assigned,
		count(*) FILTER (WHERE kind='assigned' AND status='cancelled') AS cancelled,
		count(*) FILTER (WHERE kind='assigned' AND status IN ('assigned','in_progress','expired')) AS unfinished,
		count(*) FILTER (WHERE kind='assigned' AND overdue) AS overdue_unstarted,
		count(*) FILTER (WHERE kind='completed') AS completed,
		count(*) FILTER (WHERE kind='expired') AS expired,
		count(*) FILTER (WHERE kind='invalidated') AS invalidated,
		count(*) FILTER (WHERE kind IN ('launch','retry')) AS launches,
		count(*) FILTER (WHERE kind='retry') AS retries,
		count(*) FILTER (WHERE scored) AS results,
		count(*) FILTER (WHERE revoked) AS revoked,
		count(DISTINCT collaborator_id) FILTER (WHERE scored) AS participants,
		count(*) FILTER (WHERE scored AND is_passed) AS passed,
		count(is_passed) FILTER (WHERE scored) AS evaluated,
		count(score_percent) FILTER (WHERE scored) AS percent_count,
		count(duration_seconds) FILTER (WHERE scored) AS duration_count,
		trim_scale(avg(score_percent) FILTER (WHERE scored)) AS average_percent,
		trim_scale(avg(duration_seconds) FILTER (WHERE scored)) AS average_duration
	FROM generate_series(-2,@points::int) k(key) LEFT JOIN samples USING(key) GROUP BY key
), measures AS (
	SELECT key, to_jsonb(v)-'key' AS data FROM (
		SELECT counts.*,assigned-cancelled AS kept,
			CASE WHEN NOT @event THEN trim_scale(100.0*completed/nullif(assigned-cancelled,0)) END AS completed_rate,
			trim_scale(100.0*passed/nullif(evaluated,0)) AS passed_rate
		FROM counts
	) v
)
SELECT c.key,c.data,changes.comparison,coalesce(newcomers.n,0)
FROM measures c JOIN measures p ON p.key=CASE c.key WHEN 0 THEN -2 WHEN 1 THEN -1 ELSE c.key-1 END
LEFT JOIN (SELECT key,count(*) AS n FROM first_results GROUP BY key) newcomers ON newcomers.key=c.key
CROSS JOIN LATERAL (
	SELECT jsonb_object_agg(field,jsonb_build_object(
		'previous',prior,'absolute',trim_scale(val-prior),
		'relative',trim_scale(100.0*(val-prior)/nullif(prior,0)))) AS comparison
	FROM (SELECT field,value::numeric AS val,(p.data->>field)::numeric AS prior
		FROM jsonb_each_text(c.data) pair(field,value) WHERE field=ANY(@metrics::text[])) values
) changes
WHERE c.key>=0 ORDER BY c.key`

type periodMeasures struct {
	values          resultMeasures
	changes         map[analyticsMetricID]*analyticsComparison
	newParticipants int64
}

func (v periodMeasures) metric(in analyticsRequest, id analyticsMetricID, future bool) analyticsMetric {
	m := analyticsMetric{ID: id, Unit: "count", Basis: "assigned_at", DetailParts: []string{"records"}}
	total := analyticsMetricID("")
	switch id {
	case "passed_rate", "completed_rate":
		m.Unit = "percent"
		m.DetailParts = []string{"numerator", "denominator"}
		if !future {
			r := resultRatios[id]
			total = "results"
			if id == "completed_rate" {
				r = assignmentRates[id]
				total = "assigned"
			}
			m.Numerator, m.Denominator = v.values[r.numerator], v.values[r.denominator]
			m.SampleSize = v.values.count(r.denominator)
		}
	case "average_percent", "average_duration":
		m.Unit = "percent"
		count := analyticsMetricID("percent_count")
		if id == "average_duration" {
			m.Unit, count = "seconds", "duration_count"
		}
		total = "results"
		if !future {
			m.SampleSize = v.values.count(count)
		}
	default:
		if !future {
			m.SampleSize = v.values.count(id)
		}
	}
	if in.Period.Basis == "event" {
		switch id {
		case "completed", "results", "participants", "passed_rate", "average_percent", "average_duration":
			m.Basis = "finished_at"
		case "expired":
			m.Basis = "due_at"
		case "launches", "retries":
			m.Basis = "attempt_started_at"
		case "invalidated":
			m.Basis = "invalidated_at"
		}
	}
	if future {
		m.DetailParts = []string{}
		return m
	}
	if total != "" {
		m.Excluded = v.values.count(total) - m.SampleSize
	}
	m.Value, m.Comparison = v.values[id], v.changes[id]
	if m.Unit == "percent" && m.Comparison != nil {
		m.Comparison.PercentagePoints = m.Comparison.Absolute
	}
	return m
}

func (s analyticsSnapshot) readPeriodMeasures(ctx context.Context, source string, args pgx.NamedArgs, values []periodMeasures) error {
	rows, err := s.tx.Query(ctx, source+periodEventsSQL+periodCountsSQL, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var v periodMeasures
		if err := rows.Scan(&i, &v.values, &v.changes, &v.newParticipants); err != nil {
			return err
		}
		values[i] = v
	}
	return rows.Err()
}

func (s analyticsSnapshot) periodReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	c, err := in.calendar(s.at)
	if err != nil {
		return err
	}
	out.Interval = in.Interval
	out.Future = c.points[0].Future
	ids := []analyticsMetricID{in.Metric}
	if in.Report == analyticsSummary {
		rules, _ := in.Report.rules()
		ids = rules.metrics
	}
	values := make([]periodMeasures, len(c.points)+1)
	var source string
	var args pgx.NamedArgs
	if !out.Future {
		out.PreviousPeriod, out.ObservedTo = &c.previous, &c.end
		last := c.points[0].PreviousPeriod
		earliest := last.From
		if c.previous.From.Before(earliest) {
			earliest = c.previous.From
		}
		args = pgx.NamedArgs{"at": s.at, "event": in.Period.Basis == "event", "availability": in.Filters.Availability,
			"validity": in.Filters.Validity, "starts": c.starts, "points": len(c.points), "metrics": ids,
			"period_from": earliest, "period_to": c.end, "previous": c.previous.From,
			"last_from": last.From, "last_to": last.To}
		source, err = s.periodSource(ctx, in, args)
		if err != nil {
			return err
		}
		if in.detailQuery != nil {
			if in.GroupBy == "" || in.GroupBy == "interval" {
				in.detailQuery.source(source+periodEventsSQL, maps.Clone(args))
			} else {
				in.detailQuery.source(source+summaryMembersSQL, args)
			}
		}
		if err := s.readPeriodMeasures(ctx, source, args, values); err != nil {
			return err
		}
	}
	for _, id := range ids {
		if !in.metricAvailable(id) {
			continue
		}
		out.Totals = append(out.Totals, values[0].metric(in, id, out.Future))
		if !slices.Contains(dynamicsMetrics, id) {
			continue
		}
		series := analyticsSeries{Metric: id, GroupBy: "interval", Points: slices.Clone(c.points)}
		var cumulative int64
		for i := range series.Points {
			g, v := &series.Points[i], values[i+1]
			m := v.metric(in, id, g.Future)
			if !g.Future && m.Unit == "count" {
				if id == "participants" {
					cumulative += v.newParticipants
				} else {
					cumulative += m.SampleSize
				}
				m.Cumulative = analyticsInteger(cumulative)
			}
			g.Metrics = []analyticsMetric{m}
		}
		out.Series = append(out.Series, series)
	}
	if in.Report == analyticsDynamics {
		out.Total = int64(len(c.points))
		out.Items = in.periodPage(out.Series[0].Points)
		return nil
	}
	if out.Future {
		return nil
	}
	values[0].values.explainSummary(in, out)
	return s.summaryCharts(ctx, in, out, source, args)
}

// Сортируем копию ограниченного ряда, чтобы сравнение, накопление
// и сама диаграмма оставались в календарном порядке на всех страницах.
func (in analyticsRequest) periodPage(points []analyticsGroup) []analyticsGroup {
	if in.Offset >= len(points) {
		return []analyticsGroup{}
	}
	page := slices.Clone(points)
	if in.Sort != nil {
		if in.Sort.Field == string(in.Metric) {
			slices.SortStableFunc(page, func(a, b analyticsGroup) int {
				x, y := a.Metrics[0].Value, b.Metrics[0].Value
				if x == nil && y == nil {
					return 0
				}
				if x == nil {
					return 1
				}
				if y == nil {
					return -1
				}
				u, _ := new(big.Rat).SetString(string(*x))
				v, _ := new(big.Rat).SetString(string(*y))
				if in.Sort.Direction == "desc" {
					return v.Cmp(u)
				}
				return u.Cmp(v)
			})
		} else if in.Sort.Direction == "desc" {
			slices.Reverse(page)
		}
	}
	return page[in.Offset:min(len(page), in.Offset+in.Limit)]
}
