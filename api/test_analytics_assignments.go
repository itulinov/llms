package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Первый проход нужен только для открытых назначений. PostgreSQL отдаёт
// настройки один раз в начале каждой серии назначений одной публикации.
// pgx читает строки последовательно, в Go разобрана только текущая версия.
// Для второго прохода сохраняем UUID и вычисленное состояние, без карточек.
func (s analyticsSnapshot) assignmentAvailability(ctx context.Context, source string, args pgx.NamedArgs) error {
	sql := `WITH page AS (
		SELECT ` + assignmentProgressColumns + source + ` AND v.status IN ('assigned','in_progress')
	), ` + assignmentProgressSQL + `, numbered AS (
		SELECT cards.*, row_number() OVER (PARTITION BY test_version_id ORDER BY id) AS n FROM cards
	)
	SELECT c.id, row_to_json(c), p.settings
	FROM numbered c LEFT JOIN publications p ON c.n=1 AND p.id=c.test_version_id
	ORDER BY c.test_version_id, c.id`
	rows, err := s.tx.Query(ctx, sql, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []pgtype.UUID
	var states []string
	var soft []bool
	var version string
	var settings *testSnapshot
	for rows.Next() {
		var id pgtype.UUID
		var row assignmentReadRow
		var next *testSnapshot
		if err := rows.Scan(&id, &row, &next); err != nil {
			return err
		}
		if version != row.TestVersionID {
			version, settings = row.TestVersionID, next
		}
		if !row.fillProgress(settings, s.at) {
			return errAttemptData
		}
		ids = append(ids, id)
		states = append(states, row.Availability)
		soft = append(soft, row.CanContinue && settings.Test.Data.DeadlinePolicy == "soft")
	}
	args["open_ids"], args["states"], args["soft"] = ids, states, soft
	return rows.Err()
}

// После запуска учитываем фактический срок назначения. Даже при закрытом
// таймере попытки до этого срока задолженности ещё нет. Между попытками
// окончательная граница запуска может наступить раньше при require_full_time.
var assignmentConditions = map[analyticsMetricID]string{
	"primary":                "issuance='primary'",
	"reassigned":             "issuance='repeat'",
	"unknown_issuance":       "issuance='unknown'",
	"self_assigned":          "source_type='self'",
	"not_started":            "status='assigned'",
	"active":                 "status='in_progress' AND active",
	"between_attempts":       "status='in_progress' AND NOT active",
	"in_progress":            "status='in_progress'",
	"completed":              "completion",
	"cancelled":              "status='cancelled'",
	"expired":                "expiration",
	"open":                   "status IN ('assigned','in_progress')",
	"unfinished":             "status IN ('assigned','in_progress','expired')",
	"waiting_start":          "availability='waiting_start'",
	"can_start":              "availability='available'",
	"can_continue":           "availability='in_progress'",
	"waiting_next_attempt":   "availability='waiting_next_attempt'",
	"can_start_next_attempt": "availability='next_attempt_available'",
	"window_closed":          "status IN ('assigned','in_progress') AND NOT active AND availability='window_closed' AND deadline>@at",
	"overdue_unstarted":      "overdue",
	"after_due":              "after_due",
	"soft_continuations":     "after_due AND soft",
	"pending_expiration":     "availability='window_closed' AND (status='assigned' AND overdue OR status='in_progress' AND (after_due OR NOT active))",
	"missed_deadline":        "missed",
	"missed_known":           "missed AND deadline<=@at",
	"due_count":              "status<>'cancelled' AND deadline<=@at",
	"no_deadline":            "status<>'cancelled' AND deadline IS NULL",
	"future_deadline":        "status<>'cancelled' AND deadline>@at",
	"completed_after_due":    "completion AND finished_at>deadline",
	"started":                "started_at IS NOT NULL",
	"started_kept":           "started_at IS NOT NULL AND status<>'cancelled'",
}

// В отчёте и детализации используем одни и те же предикаты. Уникальных
// сотрудников и операции считаем отдельно по их UUID.
var assignmentCountsSQL = func() string {
	columns := []string{"count(id) AS assigned", "count(DISTINCT collaborator_id) AS recipients",
		"count(bulk_id) AS bulk_assigned", "count(DISTINCT bulk_id) AS bulk_operations"}
	for _, id := range slices.Sorted(maps.Keys(assignmentConditions)) {
		columns = append(columns, "count(*) FILTER (WHERE "+assignmentConditions[id]+") AS "+pgx.Identifier{string(id)}.Sanitize())
	}
	return strings.Join(columns, ", ")
}()

var assignmentRates = map[analyticsMetricID]struct{ numerator, denominator analyticsMetricID }{
	"started_rate":         {"started_kept", "kept"},
	"completed_rate":       {"completed", "kept"},
	"unfinished_rate":      {"unfinished", "kept"},
	"cancelled_rate":       {"cancelled", "assigned"},
	"reassigned_rate":      {"reassigned", "known"},
	"missed_deadline_rate": {"missed_known", "due_count"},
}

func assignmentRatesSQL(in analyticsRequest, fields map[string]string, prefix string) string {
	rates := ""
	for _, id := range assignmentMetrics {
		if !in.metricAvailable(id) {
			continue
		}
		field := pgx.Identifier{string(id)}.Sanitize()
		if r, ok := assignmentRates[id]; ok {
			fields[string(id)] = field
			rates += ", trim_scale(100.0*" + prefix + string(r.numerator) + "/nullif(" + prefix + string(r.denominator) + ",0)) AS " + field
		} else {
			fields[string(id)] = "(sizes)." + field
		}
	}
	return rates
}

const assignmentAvailabilitySQL = `coalesce(state, CASE WHEN status='expired' THEN 'window_closed' ELSE status END)`

func assignmentStatesSQL(source, extra string) string {
	return `WITH selected AS (
		SELECT v.id, v.collaborator_id, v.source_type, v.status, v.started_at, v.finished_at, v.assigned_at, v.due_at,
			v.active_attempt_id IS NOT NULL AS active, ` + analyticsIssuanceSQL + ` AS issuance,
			CASE WHEN op.action='bulk_create' THEN a.creation_operation_id END AS bulk_id,
			CASE WHEN v.started_at IS NULL THEN v.due_at ELSE v.effective_due_at END AS deadline,
			(` + analyticsOverdueSQL + `) AS overdue, (` + analyticsAfterDueSQL + `) AS after_due` + extra + source + `
	), states AS (
		SELECT selected.*, soft, ` + assignmentAvailabilitySQL + ` AS availability
		FROM selected LEFT JOIN unnest(@open_ids::uuid[], @states::text[], @soft::boolean[]) progress(id,state,soft) USING(id)
	), filtered AS (
		SELECT states.*, overdue OR after_due AND availability='window_closed' AS missed FROM states
		WHERE @availability::text[] IS NULL OR availability=ANY(@availability::text[])
	)`
}

// Учитываем выдачу, завершение и истечение по собственным датам. Поля
// issued отсутствуют у назначений, выданных до выбранного периода.
const assignmentObservedSQL = `, observed AS (
		SELECT f.key,f.id AS source_id,issued.*, done AS completion, expired AS expiration,
			CASE WHEN done THEN f.collaborator_id END AS completed_by, f.finished_at, f.deadline
		FROM facts f
		CROSS JOIN LATERAL (SELECT
			f.status='completed' AND (NOT @event OR f.finished_at>=@period_from AND f.finished_at<@period_to) AS done,
			f.status='expired' AND (NOT @event OR f.due_at>=@period_from AND f.due_at<@period_to) AS expired
		) events
		LEFT JOIN LATERAL (SELECT f.id,f.collaborator_id,f.status,f.source_type,f.issuance,f.bulk_id,
			f.active,f.started_at,f.availability,f.overdue,f.after_due,f.soft,f.missed
		) issued ON NOT @event OR f.assigned_at>=@period_from AND f.assigned_at<@period_to
)`

func assignmentReportSQL(in analyticsRequest, source string, args pgx.NamedArgs) (string, error) {
	key := map[string]string{"status": "status", "source_type": "source_type", "issuance": "issuance", "availability": "availability"}[in.GroupBy]
	if key == "" {
		return "", unsupportedAnalytics("group_by")
	}
	fields := map[string]string{in.GroupBy: "key"}
	rates := assignmentRatesSQL(in, fields, "")
	order, err := analyticsOrder(in.Sort, "key", fields)
	if err != nil {
		return "", err
	}
	// GROUPING SETS считает общий итог по исходным строкам. Сотрудник
	// и операция могут одновременно присутствовать в нескольких группах.
	prefix := assignmentStatesSQL(source, "") + `, facts AS (
		SELECT filtered.*, ` + key + ` AS key FROM filtered
	)` + assignmentObservedSQL
	in.detailQuery.source(prefix, args)
	return prefix + `, counts AS (
        SELECT key, ` + assignmentCountsSQL + `
        FROM observed GROUP BY GROUPING SETS ((key), ())
	), samples AS (
		SELECT counts.*, assigned-cancelled AS kept, assigned-unknown_issuance AS known FROM counts
	), metrics AS (
		SELECT key, samples AS sizes` + rates + ` FROM samples
	)
	SELECT key, to_jsonb(sizes)-'key', to_jsonb(metrics)-'sizes'-'key'
	FROM metrics ORDER BY key IS NOT NULL, ` + order, nil
}

func (s analyticsSnapshot) assignmentReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	basis := in.basis()
	w := analyticsWhere{args: pgx.NamedArgs{"at": s.at, "event": in.Period.Basis == "event"}}
	source, err := w.source(in, in.Period.Basis)
	if err != nil {
		return err
	}
	sql, err := assignmentReportSQL(in, source, w.args)
	if err != nil {
		return err
	}
	if err := s.assignmentAvailability(ctx, source, w.args); err != nil {
		return err
	}
	w.args["availability"] = in.Filters.Availability
	rows, err := s.tx.Query(ctx, sql, w.args)
	if err != nil {
		return err
	}
	defer rows.Close()
	// Есть не более девяти категорий. Итоговая строка с NULL идёт первой
	// и доступна даже при пустой выборке или смещении за последнюю группу.
	for rows.Next() {
		var key *string
		var values assignmentObservations
		if err := rows.Scan(&key, &values.counts, &values.rates); err != nil {
			return err
		}
		if key == nil {
			out.Totals = values.indicators(in, basis)
			out.Excluded = values.exclusions(in)
			continue
		}
		out.Total++
		if (in.Selection == nil || *key == in.Selection.Value) && out.Total > int64(in.Offset) && len(out.Items) < in.Limit {
			out.Items = append(out.Items, analyticsGroup{
				Selection: analyticsSelection{Value: *key}, Label: *key, Metrics: values.indicators(in, basis),
			})
		}
	}
	return rows.Err()
}

// Счётчики остаются bigint. Доли приходят из PostgreSQL как numeric или
// NULL, в том числе при нуле в знаменателе отдельной группы.
type assignmentObservations struct {
	counts map[analyticsMetricID]int64
	rates  map[analyticsMetricID]*testNumber
}

func (v assignmentObservations) indicators(in analyticsRequest, basis string) []analyticsMetric {
	metrics := make([]analyticsMetric, 0, len(assignmentMetrics))
	for _, id := range assignmentMetrics {
		if !in.metricAvailable(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: basis}
		if in.Period.Basis == "event" {
			switch id {
			case "completed", "completed_after_due":
				m.Basis = "finished_at"
			case "expired":
				m.Basis = "due_at"
			}
		}
		if r, ok := assignmentRates[id]; ok {
			m.Unit, m.DetailParts = "percent", []string{"numerator", "denominator"}
			m.Value, m.SampleSize = v.rates[id], v.counts[r.denominator]
			m.Numerator, m.Denominator = analyticsInteger(v.counts[r.numerator]), analyticsInteger(m.SampleSize)
			m.Excluded = v.counts["assigned"] - m.SampleSize
		} else {
			m.Unit, m.DetailParts = "count", []string{"records"}
			m.Value, m.SampleSize = analyticsInteger(v.counts[id]), v.counts[id]
		}
		metrics = append(metrics, m)
	}
	return metrics
}

// Причины относятся к разным знаменателям и могут пересекаться.
func (v assignmentObservations) exclusions(in analyticsRequest) []analyticsExclusion {
	out := []analyticsExclusion{}
	add := func(id analyticsMetricID) {
		if n := v.counts[id]; n > 0 {
			out = append(out, analyticsExclusion{Reason: string(id), Count: n})
		}
	}
	if in.metricAvailable("reassigned_rate") {
		add("unknown_issuance")
	}
	if in.metricAvailable("completed_rate") || in.metricAvailable("missed_deadline_rate") {
		add("cancelled")
	}
	if in.metricAvailable("missed_deadline_rate") {
		add("no_deadline")
		add("future_deadline")
	}
	return out
}
