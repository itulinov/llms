package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func unsupportedAnalytics(field string) *analyticsError {
	return &analyticsError{analyticsValidationFailed, field, "Параметр недоступен для этого отчёта"}
}

// Проверяем каждое зависимое значение, в том числе при смешанном списке
// допустимых и чужих UUID. Размещения сверяем с закреплёнными публикациями,
// а не с текущим конструктором или случайной выдачей конкретной попытки.
func (s analyticsSnapshot) validateLinks(ctx context.Context, f analyticsFilters) error {
	levels := 0
	for _, ids := range [][]string{f.TestIDs, f.TestVersionIDs, f.SectionIDs, f.ItemIDs} {
		if len(ids) > 0 {
			levels++
		}
	}
	if levels < 2 {
		return nil
	}
	const sql = `WITH versions AS NOT MATERIALIZED (
		SELECT id, data FROM test_versions
		WHERE (@tests::text[] IS NULL OR test_id=ANY(@tests::text[]::uuid[]))
			AND (@versions::text[] IS NULL OR id=ANY(@versions::text[]::uuid[]))
	), sections AS NOT MATERIALIZED (
		SELECT part FROM versions CROSS JOIN LATERAL jsonb_array_elements(data->'sections') part
	)
	SELECT CASE
		WHEN @versions::text[] IS NOT NULL AND EXISTS (
			SELECT unnest(@versions::text[]::uuid[]) EXCEPT SELECT id FROM versions
		) THEN 'filters.test_version_ids'
		WHEN @sections::text[] IS NOT NULL AND EXISTS (
			SELECT unnest(@sections::text[]::uuid[]) EXCEPT SELECT (part->>'id')::uuid FROM sections
		) THEN 'filters.section_ids'
		WHEN @items::text[] IS NOT NULL AND EXISTS (
			SELECT unnest(@items::text[]::uuid[]) EXCEPT
			SELECT (item->>'id')::uuid FROM sections CROSS JOIN LATERAL jsonb_array_elements(part->'items') item
			WHERE @sections::text[] IS NULL OR (part->>'id')::uuid=ANY(@sections::text[]::uuid[])
		) THEN 'filters.item_ids'
		ELSE '' END`
	var field string
	err := s.tx.QueryRow(ctx, sql, pgx.NamedArgs{
		"tests": f.TestIDs, "versions": f.TestVersionIDs, "sections": f.SectionIDs, "items": f.ItemIDs,
	}).Scan(&field)
	if err != nil {
		return err
	}
	if field != "" {
		return &analyticsError{analyticsValidationFailed, field, "Выберите значения из указанных тестов, публикаций и разделов"}
	}
	return nil
}

// Имена параметров и выражения задаёт только сервер. Вложенные EXISTS
// разделяют с родителем параметры, но имеют собственные списки условий.
type analyticsWhere struct {
	args  pgx.NamedArgs
	terms []string
}

func (w *analyticsWhere) add(expr string) {
	w.terms = append(w.terms, expr)
}

func (w analyticsWhere) sql() string {
	return strings.Join(w.terms, " AND ")
}

func (w *analyticsWhere) list(name, expr string, values []string) {
	w.anyOf(name, expr, values, "::text[]", false)
}

func (w *analyticsWhere) ids(name, expr string, values []string, missing bool) {
	w.anyOf(name, expr, values, "::text[]::uuid[]", missing)
}

func (w *analyticsWhere) anyOf(name, expr string, values []string, cast string, missing bool) {
	if len(values) == 0 {
		if missing {
			w.add(expr + " IS NULL")
		}
		return
	}
	w.args[name] = values
	term := expr + "=ANY(@" + name + cast + ")"
	if missing {
		term = "(" + term + " OR " + expr + " IS NULL)"
	}
	w.add(term)
}

func (w *analyticsWhere) flag(name, expr string, value *bool) {
	if value != nil {
		w.args[name] = *value
		w.add("(" + expr + ")=@" + name)
	}
}

func (w *analyticsWhere) dates(name, expr string, r *analyticsDateRange) {
	if r == nil {
		return
	}
	if r.From != nil {
		w.args[name+"_from"] = *r.From
		w.add(expr + ">=@" + name + "_from")
	}
	if r.To != nil {
		w.args[name+"_to"] = *r.To
		w.add(expr + "<@" + name + "_to")
	}
}

func (w *analyticsWhere) numbers(name, expr string, r *analyticsRange) {
	if r == nil {
		return
	}
	// Передаём десятичную запись без промежуточного float64.
	if r.Min != nil {
		w.args[name+"_min"] = string(*r.Min)
		w.add(expr + ">=@" + name + "_min::text::numeric")
	}
	if r.Max != nil {
		w.args[name+"_max"] = string(*r.Max)
		w.add(expr + "<=@" + name + "_max::text::numeric")
	}
}

const analyticsIssuanceSQL = `CASE WHEN a.creation_operation_id IS NULL THEN 'unknown'
	WHEN a.previous_assignment_id IS NOT NULL THEN 'repeat' ELSE 'primary' END`

func (w *analyticsWhere) common(f analyticsFilters) {
	w.ids("tests", "v.test_id", f.TestIDs, false)
	w.ids("versions", "v.test_version_id", f.TestVersionIDs, false)
	w.ids("people", "v.collaborator_id", f.CollaboratorIDs, false)
	w.ids("orgs", "v.org_id", f.OrgIDs, slices.Contains(f.Missing, "org_id"))
	w.ids("subdivisions", "v.subdivision_id", f.SubdivisionIDs, slices.Contains(f.Missing, "subdivision_id"))
	w.ids("positions", "v.position_id", f.PositionIDs, slices.Contains(f.Missing, "position_id"))
	w.list("staff", "CASE WHEN v.started_at IS NULL THEN 'current' ELSE 'snapshot' END", f.StaffSources)
	w.list("sources", "v.source_type", f.SourceTypes)
	w.list("methods", "v.creation_method", f.CreationMethods)
	w.ids("operations", "a.creation_operation_id", f.CreationOperationIDs, false)
	w.list("actions", "op.action", f.CreationActions)
	w.list("issuance", analyticsIssuanceSQL, f.Issuance)
}

func (w *analyticsWhere) assignments(f analyticsFilters) {
	w.list("statuses", "v.status", f.Statuses)
	w.flag("started", "v.started_at IS NOT NULL", f.Started)
	w.flag("active", "v.active_attempt_id IS NOT NULL", f.Active)
	w.flag("open", "v.status IN ('assigned','in_progress')", f.Open)
	w.flag("unfinished", "v.status IN ('assigned','in_progress','expired')", f.Unfinished)
	w.flag("has_due", "v.due_at IS NOT NULL", f.HasDue)
	w.dates("available", "v.available_from", f.AvailableFrom)
	w.dates("due", "v.due_at", f.DueAt)
	w.flag("overdue", "v.status='expired' OR (v.status='assigned' AND v.due_at IS NOT NULL AND v.due_at<=@at)", f.OverdueUnstarted)
	w.flag("after_due", "v.status='in_progress' AND v.effective_due_at IS NOT NULL AND v.effective_due_at<=@at", f.AfterDue)
	w.list("policies", "pub.data #>> '{test,data,deadline_policy}'", f.DeadlinePolicies)
}

func (w *analyticsWhere) results(f analyticsFilters, scope string) {
	if f.Validity == "" {
		w.add("v.invalidated_at IS NULL")
	} else {
		w.args["validity"] = f.Validity
		w.add("state.validity=@validity")
	}
	w.list("outcomes", "state.outcome", f.Outcomes)
	w.anyOf("grades", "p.grade", f.Grades, "::text[]", slices.Contains(f.Missing, "grade"))
	w.list("result_policies", resultPolicySQL, f.ResultPolicies)
	w.numbers("score", "p.score", f.Score)
	w.numbers("percent", "p.score_percent", f.Percent)
	w.numbers("duration", "state.duration_seconds", f.DurationSeconds)
	w.numbers("attempt_count", "v.attempts_started", f.AttemptCount)
	w.flag("has_retry", "v.attempts_started>1", f.HasRetry)

	// Даже в режиме всех попыток баллы результата относятся к зачёту p.
	// Критерии запуска и вопроса должны совпасть внутри одной попытки run.
	run := analyticsWhere{args: w.args}
	run.numbers("attempt_number", "run.attempt_number", f.AttemptNumber)
	run.flag("credited", "run.id=v.credited_attempt_id", f.Credited)
	run.flag("legacy", `run.data @> '{"legacy":true}'`, f.Legacy)
	run.list("reasons", "run.finish_reason", f.FinishReasons)
	answer := analyticsWhere{args: w.args}
	answer.questions(f)
	if len(answer.terms) > 0 {
		run.add(`EXISTS (SELECT FROM test_assignment_answers b
			WHERE b.assignment_id=v.id AND b.attempt_id=run.id AND ` + answer.sql() + ")")
	}
	if len(run.terms) > 0 {
		if scope != "all_completed" {
			run.add("run.id=v.credited_attempt_id")
		}
		w.add(`EXISTS (SELECT FROM test_assignment_attempts run
			WHERE run.assignment_id=v.id AND run.status='completed' AND ` + run.sql() + ")")
	}
}

func (w *analyticsWhere) questions(f analyticsFilters) {
	w.ids("questions", "b.question_id", f.QuestionIDs, false)
	if f.QuestionRevision != 0 {
		w.args["revision"] = f.QuestionRevision
		w.add("b.question_revision=@revision")
	}
	w.ids("sections", "b.section_id", f.SectionIDs, false)
	w.ids("items", "b.item_id", f.ItemIDs, false)
	w.list("correctness", `CASE WHEN b.is_correct THEN 'correct' WHEN NOT b.is_correct THEN 'incorrect'
		WHEN b.answer IS NOT NULL THEN 'ungraded' END`, f.Correctness)
	w.flag("skipped", "b.answer IS NULL", f.Skipped)
	w.flag("not_opened", "b.started_at IS NULL", f.NotOpened)
	w.flag("expired", "b.time_expired", f.TimeExpired)
	w.flag("cleared", `b.answer IS NULL AND coalesce((SELECT e.event_type='cleared'
		FROM test_answer_attempts e WHERE e.assignment_answer_id=b.id
		ORDER BY e.sequence_number DESC LIMIT 1), false)`, f.Cleared)
	if len(f.QuestionTypes) > 0 {
		w.args["types"] = f.QuestionTypes
		w.add(`EXISTS (SELECT FROM jsonb_array_elements(pub.data->'sections') part
			CROSS JOIN LATERAL jsonb_array_elements(part->'items') item
			WHERE (part->>'id')::uuid=b.section_id AND (item->>'id')::uuid=b.item_id
				AND (item->>'question_id')::uuid=b.question_id
				AND (item->>'question_revision')::bigint=b.question_revision
				AND item #>> '{question,type}'=ANY(@types::text[]))`)
	}
}

// Общий источник сохраняет одну строку на назначение. Его можно использовать
// для итогов и группировок до добавления сортировки и ограничений страницы.
func (w *analyticsWhere) source(in analyticsRequest, basis string) (string, error) {
	f := in.Filters
	w.common(f)
	var source string
	switch in.Report {
	case analyticsAssignments:
		source = " FROM v_test_assignments v"
		w.assignments(f)
	case analyticsResults:
		source = resultSourceAt("@at")
		w.results(f, in.AttemptScope)
	default:
		return "", unsupportedAnalytics("report")
	}
	if len(f.CreationOperationIDs)+len(f.CreationActions)+len(f.Issuance) > 0 || in.GroupBy == "issuance" {
		source += " JOIN test_assignments a ON a.id=v.id"
	}
	if len(f.CreationActions) > 0 {
		source += " JOIN test_assignment_operations op ON op.id=a.creation_operation_id"
	}
	if len(f.DeadlinePolicies)+len(f.ResultPolicies)+len(f.QuestionTypes) > 0 {
		source += " JOIN test_versions pub ON pub.id=v.test_version_id"
	}
	date := map[string]string{"assigned_at": "v.assigned_at", "finished_at": "v.finished_at",
		"due_at": "v.due_at", "invalidated_at": "v.invalidated_at"}[basis]
	if date == "" {
		return "", unsupportedAnalytics("period.basis")
	}
	if basis == "finished_at" && in.Report == analyticsAssignments {
		w.add("v.status='completed'")
	}
	w.dates("period", date, &analyticsDateRange{&in.Period.From, &in.Period.To})
	return source + " WHERE " + w.sql(), nil
}

func analyticsOrder(sort *analyticsSort, key string, fields map[string]string) (string, error) {
	if sort == nil {
		return key + " ASC NULLS LAST", nil
	}
	direction := "ASC"
	switch sort.Direction {
	case "desc":
		direction = "DESC"
	case "asc":
	default:
		return "", unsupportedAnalytics("sort.direction")
	}
	expr, ok := fields[sort.Field]
	if !ok {
		return "", unsupportedAnalytics("sort.field")
	}
	order := expr + " " + direction + " NULLS LAST"
	if expr != key {
		order += ", " + key + " ASC NULLS LAST"
	}
	return order, nil
}

func analyticsReportSQL(in analyticsRequest, at time.Time) (string, pgx.NamedArgs, error) {
	f := in.Filters
	var key string
	switch in.Report {
	case analyticsAssignments:
		if len(f.Availability) != 0 {
			return "", nil, unsupportedAnalytics("filters.availability")
		}
		key = map[string]string{"status": "v.status", "source_type": "v.source_type", "issuance": analyticsIssuanceSQL}[in.GroupBy]
	case analyticsResults:
		if len(f.PercentBounds) != 0 {
			return "", nil, unsupportedAnalytics("filters.percent_bounds")
		}
		key = map[string]string{"outcome": "state.outcome", "validity": "state.validity", "grade": "p.grade"}[in.GroupBy]
	default:
		return "", nil, unsupportedAnalytics("report")
	}
	if key == "" {
		return "", nil, unsupportedAnalytics("group_by")
	}
	id, basis := analyticsCount(in.Report, in.Period.Basis)
	order, err := analyticsOrder(in.Sort, "key", map[string]string{in.GroupBy: "key", string(id): "n"})
	if err != nil {
		return "", nil, err
	}
	w := analyticsWhere{args: pgx.NamedArgs{"at": at, "limit": in.Limit, "offset": in.Offset}}
	source, err := w.source(in, basis)
	if err != nil {
		return "", nil, err
	}
	sql := `WITH buckets AS (
		SELECT ` + key + ` AS key, count(*) AS n` + source + ` GROUP BY 1
	), page AS (
		SELECT key, n FROM buckets ORDER BY ` + order + ` LIMIT @limit OFFSET @offset
	)
	SELECT count(*), coalesce(sum(n),0)::bigint,
		(SELECT coalesce(jsonb_agg(page ORDER BY ` + order + `), '[]'::jsonb) FROM page)
	FROM buckets`
	return sql, w.args, nil
}

func analyticsCount(report analyticsReport, basis string) (analyticsMetricID, string) {
	id, event := analyticsMetricID("assigned"), "assigned_at"
	if report == analyticsResults {
		id, event = "results", "finished_at"
	}
	if basis == "event" {
		basis = event
	}
	return id, basis
}
