package main

import (
	"context"
	"slices"
	"strconv"
	"strings"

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
	w.list("staff", staffSourceSQL, f.StaffSources)
	w.list("sources", "v.source_type", f.SourceTypes)
	w.list("methods", "v.creation_method", f.CreationMethods)
	w.ids("operations", "a.creation_operation_id", f.CreationOperationIDs, false)
	w.list("actions", "op.action", f.CreationActions)
	w.list("issuance", analyticsIssuanceSQL, f.Issuance)
}

const (
	analyticsOverdueSQL  = "v.status='expired' OR (v.status='assigned' AND v.due_at IS NOT NULL AND v.due_at<=@at)"
	analyticsAfterDueSQL = "v.status='in_progress' AND v.effective_due_at IS NOT NULL AND v.effective_due_at<=@at"
)

func (w *analyticsWhere) assignments(f analyticsFilters) {
	w.list("statuses", "v.status", f.Statuses)
	w.flag("started", "v.started_at IS NOT NULL", f.Started)
	w.flag("active", "v.active_attempt_id IS NOT NULL", f.Active)
	w.flag("open", "v.status IN ('assigned','in_progress')", f.Open)
	w.flag("unfinished", "v.status IN ('assigned','in_progress','expired')", f.Unfinished)
	w.flag("has_due", "v.due_at IS NOT NULL", f.HasDue)
	w.dates("available", "v.available_from", f.AvailableFrom)
	w.dates("due", "v.due_at", f.DueAt)
	w.flag("overdue", analyticsOverdueSQL, f.OverdueUnstarted)
	w.flag("after_due", analyticsAfterDueSQL, f.AfterDue)
	w.list("policies", "pub.data #>> '{test,data,deadline_policy}'", f.DeadlinePolicies)
}

func (w *analyticsWhere) scores(f analyticsFilters) {
	// Действительность проверяется в отчёте после общих ограничений.
	// Для доли аннулирований нужны все подходящие завершения.
	w.list("outcomes", "state.outcome", f.Outcomes)
	w.anyOf("grades", "p.grade", f.Grades, "::text[]", slices.Contains(f.Missing, "grade"))
	w.numbers("score", "p.score", f.Score)
	w.numbers("percent", "p.score_percent", f.Percent)
	w.numbers("duration", "state.duration_seconds", f.DurationSeconds)
}

func (w *analyticsWhere) attemptSettings(f analyticsFilters) {
	w.list("result_policies", resultPolicySQL, f.ResultPolicies)
	w.numbers("attempt_count", "v.attempts_started", f.AttemptCount)
	w.flag("has_retry", "v.attempts_started>1", f.HasRetry)
}

// Смешанные отчёты сохраняют исходную выборку получателей. При подсчёте
// запусков проверяем настройки назначения независимо от наличия результата.
func launchEligibilitySQL(f analyticsFilters, args pgx.NamedArgs) string {
	w := analyticsWhere{args: args}
	w.attemptSettings(f)
	if len(w.terms) == 0 {
		return ", true AS include_launches"
	}
	return ", (" + w.sql() + ") AS include_launches"
}

func (run *analyticsWhere) runFilters(f analyticsFilters) {
	run.numbers("attempt_number", "run.attempt_number", f.AttemptNumber)
	run.flag("credited", "run.id=v.credited_attempt_id", f.Credited)
	run.flag("legacy", `run.data @> '{"legacy":true}'`, f.Legacy)
	run.list("reasons", "run.finish_reason", f.FinishReasons)
}

// Отбор по запуску и вопросу должен выполняться на одной попытке run.
func (run *analyticsWhere) attempts(f analyticsFilters) {
	run.runFilters(f)
	answer := analyticsWhere{args: run.args}
	answer.questions(f)
	if len(answer.terms) > 0 {
		run.add(`EXISTS (SELECT FROM test_assignment_answers b
			WHERE b.assignment_id=v.id AND b.attempt_id=run.id AND ` + answer.sql() + ")")
	}
}

// Зачёт определён только для завершённых попыток итогового назначения.
// При отборе запусков проверяем и саму попытку, и выданные именно в ней вопросы.
func (run *analyticsWhere) launches(f analyticsFilters) {
	run.attempts(f)
	if f.Credited != nil {
		run.add("v.status='completed' AND run.status='completed'")
	}
}

func (w *analyticsWhere) results(f analyticsFilters, scope string) {
	// Даже в режиме всех попыток баллы результата относятся к зачёту p.
	w.scores(f)
	w.attemptSettings(f)
	run := analyticsWhere{args: w.args}
	run.attempts(f)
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
	w.flag("cleared", answerClearedSQL, f.Cleared)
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

// Источник даёт одну строку на назначение, запуск (attempts, sections)
// или фактически выданный вопрос (questions, distribution, events).
func (w *analyticsWhere) base(in analyticsRequest) (string, error) {
	f := in.Filters
	w.common(f)
	var source string
	switch in.Report {
	case analyticsAssignments, analyticsSummary, analyticsDynamics:
		source = " FROM v_test_assignments v"
		w.assignments(f)
	case analyticsResults:
		source = resultSourceAt("@at")
		w.results(f, in.AttemptScope)
	case analyticsSections, analyticsQuestions, analyticsDistribution, analyticsEvents:
		source = resultSourceAt("@at")
		if in.AttemptScope == "credited" {
			// Зачёт p уже выбран по составному FK назначения. Повторный
			// JOIN по двум зависимым UUID занижал оценку до одной строки.
			source += " CROSS JOIN LATERAL (SELECT p.*) run"
		} else {
			source += " JOIN test_assignment_attempts run ON run.assignment_id=v.id AND run.status='completed'"
		}
		w.scores(f)
		w.attemptSettings(f)
		if in.Report != analyticsSections {
			// UUID попытки уникален, принадлежность тому же назначению
			// обеспечивает FK (assignment_id, attempt_id).
			source += " JOIN test_assignment_answers b ON b.attempt_id=run.id"
			w.runFilters(f)
			// Тип проверяем пакетно по размещениям выбранных публикаций.
			f.QuestionTypes = nil
			w.questions(f)
			if len(f.EventTypes) > 0 {
				w.args["event_types"] = f.EventTypes
				w.add(`EXISTS (SELECT FROM test_answer_attempts e WHERE e.assignment_answer_id=b.id
					AND e.event_type=ANY(@event_types::text[]))`)
			}
		} else {
			w.attempts(f)
		}
	case analyticsAttempts:
		source = " FROM v_test_assignments v JOIN test_assignment_attempts run ON run.assignment_id=v.id"
		w.attemptSettings(f)
		w.launches(f)
		w.dates("due", "run.effective_due_at", f.DueAt)
		w.flag("has_due", "run.effective_due_at IS NOT NULL", f.HasDue)
	default:
		return "", unsupportedAnalytics("report")
	}
	if in.Report == analyticsAssignments || len(f.CreationOperationIDs)+len(f.CreationActions)+len(f.Issuance) > 0 {
		source += " JOIN test_assignments a ON a.id=v.id"
	}
	if in.Report == analyticsAssignments || len(f.CreationActions) > 0 {
		source += " LEFT JOIN test_assignment_operations op ON op.id=a.creation_operation_id"
	}
	if len(f.DeadlinePolicies)+len(f.ResultPolicies)+len(f.QuestionTypes) > 0 {
		source += " JOIN test_versions pub ON pub.id=v.test_version_id"
	}
	return source, nil
}

func (w *analyticsWhere) source(in analyticsRequest, basis string) (string, error) {
	// В групповых отчётах исходная выборка назначений включает также
	// запуски в выбранном периоде, даже если выдача состоялась раньше.
	events := assignmentEventSQL
	if in.grouped() {
		in.Report, events = analyticsAssignments, groupEventSQL
	}
	source, err := w.base(in)
	if err != nil {
		return "", err
	}
	if basis == "event" && in.Report == analyticsAssignments {
		w.args["period_from"], w.args["period_to"] = in.Period.From, in.Period.To
		w.add(events)
		return source + " WHERE " + w.sql(), nil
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

func (in analyticsRequest) basis() string {
	if in.Period.Basis != "event" {
		return in.Period.Basis
	}
	switch in.Report {
	case analyticsResults, analyticsAttempts, analyticsSections, analyticsQuestions, analyticsDistribution, analyticsEvents:
		return "finished_at"
	}
	return "assigned_at"
}

// Выбор строки после агрегации сохраняет общий знаменатель, результаты
// оконных функций и предыдущую публикацию независимо от страницы отчёта.
func (in analyticsRequest) metricPageSQL(table string, args pgx.NamedArgs) string {
	return `, page AS (
		SELECT * FROM ` + table + ` WHERE overall=1
		UNION ALL
		(SELECT * FROM ` + table + ` WHERE overall=0 AND ` + in.selectionSQL(args) + ` ORDER BY `
}

// Выражения ключей одинаковы у исходных наблюдений и агрегатов.
func (in analyticsRequest) selectionSQL(args pgx.NamedArgs) string {
	s := in.Selection
	if s == nil {
		return "true"
	}
	switch in.GroupBy {
	case "question":
		args["sel_question"], args["sel_revision"] = s.QuestionID, s.QuestionRevision
		return "question_id=@sel_question::uuid AND question_revision=@sel_revision"
	case "placement":
		args["sel_version"], args["sel_section"], args["sel_item"], args["sel_points"] = s.TestVersionID, s.SectionID, s.ItemID, string(*s.MaxScore)
		return "version_id=@sel_version::uuid AND section_id=@sel_section::uuid AND item_id=@sel_item::uuid AND possible=@sel_points::text::numeric"
	case "section":
		args["sel_version"], args["sel_section"] = s.TestVersionID, s.SectionID
		return "key=ARRAY[@sel_version::uuid,@sel_section::uuid]"
	case "percent_bin", "duration_bin":
		args["sel_bin"] = *s.Bin
		return "key=@sel_bin"
	case "attempt_number", "attempt_count":
		args["sel_number"] = s.Number
		return "key=@sel_number"
	case "max_score":
		args["sel_points"] = string(*s.MaxScore)
		return "key=@sel_points::text::numeric"
	}
	if s.Missing {
		return "key IS NULL"
	}
	if s.ID != "" {
		args["sel_id"] = s.ID
		return "key=@sel_id::uuid"
	}
	args["sel_value"] = s.Value
	return "key=@sel_value::text"
}

// Обычный запрос читает одну страницу. Для документа SQL выполняется один
// раз, с нулевым смещением. Между FETCH соединение свободно для пакетной
// проверки публикаций. Курсор без HOLD закрывается вместе с транзакцией.
const exportBatchSize = 128

func (s analyticsSnapshot) groupPages(ctx context.Context, sql string, args pgx.NamedArgs, out *analyticsResponse[analyticsGroup], read func(pgx.Rows) error) error {
	if s.export == nil {
		rows, err := s.tx.Query(ctx, sql, args)
		if err != nil {
			return err
		}
		defer rows.Close()
		return read(rows)
	}
	return exportPages(ctx, s.tx, sql, args, exportBatchSize, func(rows pgx.Rows) error {
		if err := read(rows); err != nil {
			return err
		}
		return s.export.groups(out)
	})
}

// При превышении лимита или ошибке записи достаточно закрыть текущую
// порцию. Остальные строки курсора не передаются из PostgreSQL в API.
func exportPages(ctx context.Context, tx pgx.Tx, sql string, args pgx.NamedArgs, batch int, read func(pgx.Rows) error) error {
	if _, err := tx.Exec(ctx, "DECLARE export_rows NO SCROLL CURSOR FOR "+sql, args); err != nil {
		return err
	}
	for {
		// Один и тот же FETCH возвращает разные столбцы для разных
		// отчётов. Описание результата нельзя кэшировать между курсорами.
		rows, err := tx.Query(ctx, "FETCH FORWARD "+strconv.Itoa(batch)+" FROM export_rows", pgx.QueryExecModeExec)
		if err != nil {
			return err
		}
		err = read(rows)
		rows.Close()
		if err != nil {
			return err
		}
		if rows.CommandTag().RowsAffected() < int64(batch) {
			return nil
		}
	}
}

// Для экспорта сохраняем состав records и сортировку из детализации.
// Считаем размер и сумму до первой строки. Не собираем весь ответ в jsonb_agg
// и не вычисляем смещения страниц интерфейса для каждой записи документа.
func (e *analyticsExport) records(ctx context.Context, tx pgx.Tx, prefix string, args pgx.NamedArgs, page, order string, out *analyticsResponse[analyticsRecord]) error {
	query := prefix + `, details AS (SELECT * FROM records)
		SELECT count(*) OVER (), trim_scale(sum(val) OVER ())::text,
			aid::text,coalesce(result_id::text,''),collaborator_id::text,test_id::text,test_version_id::text,
			coalesce(operation::text,''),coalesce(pid::text,''),coalesce(attempt_number,0),
			coalesce(sid::text,''),coalesce(item_id::text,''),coalesce(position,0),coalesce(section_position,0),
			coalesce(seq,0),coalesce(staff_label,''),coalesce(staff_source,''),trim_scale(val)::text
		FROM (` + page + `) d ORDER BY ` + order
	// Детализация передаёт строки сразу в документ. Можно сократить
	// число FETCH без накопления групп и публикаций в памяти.
	const recordBatchSize = 1024
	return exportPages(ctx, tx, query, args, recordBatchSize, func(rows pgx.Rows) error {
		for rows.Next() {
			var r analyticsRecord
			var sum *testNumber
			if err := rows.Scan(&out.Total, &sum, &r.AssignmentID, &r.ResultID, &r.CollaboratorID, &r.TestID, &r.TestVersionID,
				&r.OperationID, &r.AttemptID, &r.AttemptNumber, &r.SectionID, &r.ItemID, &r.Position, &r.SectionPosition,
				&r.SequenceNumber, &r.StaffLabel, &r.StaffSource, &r.Value); err != nil {
				return err
			}
			if !e.started {
				e.in.detailSum(out.Metric, sum)
				if err := e.details(out); err != nil {
					return err
				}
			}
			if err := e.record(r); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if !e.started {
			return e.details(out)
		}
		return nil
	})
}
