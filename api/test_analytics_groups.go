package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (in analyticsRequest) grouped() bool {
	_, staff := analyticsStaff[in.Report]
	return staff || in.Report == analyticsTests || in.Report == analyticsPublications
}

// При группировке по событию выдача и завершение одного назначения могут
// попасть в разные периоды. Этот предикат ограничивает чтение их объединением.
const groupEventSQL = `(v.assigned_at>=@period_from AND v.assigned_at<@period_to
	OR v.status='completed' AND v.finished_at>=@period_from AND v.finished_at<@period_to
	OR v.status='expired' AND v.due_at>=@period_from AND v.due_at<@period_to
	OR EXISTS (SELECT FROM test_assignment_attempts run WHERE run.assignment_id=v.id
		AND run.started_at>=@period_from AND run.started_at<@period_to))`

// Сведения о версиях извлекаются один раз на публикацию. В ряду сравнения
// оставляем и выпуски без наблюдений. Ограничение по UUID версий действует
// до lag(), а порядок и размер страницы не влияют на выбор предшественника.
func groupDimensionSQL(report analyticsReport) (extra, facts string) {
	extra = ", v.test_id, v.test_version_id, v.assigned_at, v.due_at, v.credited_attempt_id, v.attempts_started"
	if dim, staff := analyticsStaff[report]; staff {
		extra += ", " + dim.id + " AS key, " + dim.name + " AS name, " + staffSourceSQL + " AS staff_source"
		return extra, `, facts AS (SELECT * FROM filtered), labels AS (
			SELECT DISTINCT ON (key) key, name, staff_source, NULL::uuid AS test_id, NULL::text AS test_code,
				NULL::integer AS version, NULL::timestamptz AS published_at
			FROM facts ORDER BY key,started_at DESC NULLS FIRST,id DESC
		)`
	}
	const columns = `pub.data #>> '{test,name}' AS name, pub.data #>> '{test,code}' AS test_code,
		NULL::text AS staff_source, pub.test_id`
	if report == analyticsTests {
		return extra, `, facts AS (SELECT filtered.*, test_id AS key FROM filtered), labels AS (
			SELECT DISTINCT ON (pub.test_id) pub.test_id AS key, ` + columns + `,
				NULL::integer AS version, NULL::timestamptz AS published_at
			FROM test_versions pub WHERE pub.id IN (SELECT test_version_id FROM facts)
			ORDER BY pub.test_id, pub.version DESC
		)`
	}
	return extra, `, labels AS (
		SELECT pub.id AS key, ` + columns + `, pub.version, pub.published_at
		FROM test_versions pub
		WHERE (@versions::text[] IS NULL OR pub.id=ANY(@versions::text[]::uuid[]))
			AND (pub.test_id IN (SELECT test_id FROM filtered) OR pub.test_id=ANY(@tests::text[]::uuid[])
				OR pub.id=ANY(@versions::text[]::uuid[]))
	), facts AS (
		SELECT f.*, l.key FROM labels l LEFT JOIN filtered f ON f.test_version_id=l.key
	)`
}

// В counts и cohort сохраняется одна строка на назначение, в том числе
// при нескольких попытках, вопросах и событиях. Фильтры результата действуют
// только на показатели знаний. Знаменатель охвата включает всех получателей
// неотменённых назначений независимо от наличия подходящего зачёта.
const groupCountsSQL = `, counts AS (
	SELECT key, grouping(key) AS overall, ` + assignmentCountsSQL + `,
		count(DISTINCT collaborator_id) FILTER (WHERE status<>'cancelled') AS kept_recipients,
		count(DISTINCT completed_by) AS completed_recipients,
		count(DISTINCT collaborator_id) FILTER (WHERE status IN ('assigned','in_progress')) AS open_recipients,
		count(DISTINCT collaborator_id) FILTER (WHERE overdue) AS overdue_recipients
	FROM (
		SELECT f.key, issued.*, done AS completion, expired AS expiration,
			CASE WHEN done THEN f.collaborator_id END AS completed_by, f.finished_at, f.deadline
		FROM facts f
		CROSS JOIN LATERAL (SELECT
			f.status='completed' AND (NOT @event OR f.finished_at>=@period_from AND f.finished_at<@period_to) AS done,
			f.status='expired' AND (NOT @event OR f.due_at>=@period_from AND f.due_at<@period_to) AS expired
		) events
		LEFT JOIN LATERAL (SELECT f.id,f.collaborator_id,f.status,f.source_type,f.issuance,f.bulk_id,
			f.active,f.started_at,f.availability,f.overdue,f.after_due,f.soft,f.missed
		) issued ON NOT @event OR f.assigned_at>=@period_from AND f.assigned_at<@period_to
	) observed
	GROUP BY GROUPING SETS ((key),())
), samples AS (
	SELECT counts.*,assigned-cancelled AS kept,assigned-unknown_issuance AS known FROM counts
), results AS (
	SELECT ` + resultCohortColumns

// Попытки сворачиваются до их соединения с результатами. Для времени и
// изменения процента используем всю историю завершённого назначения.
const groupAttemptsSQL = `
), cohort AS (
	SELECT f.key, f.id AS assignment_id, r.* FROM facts f LEFT JOIN results r ON r.id=f.id
), retries AS (
	SELECT p.assignment_id,
		count(*) FILTER (WHERE launched) AS launches,
		count(*) FILTER (WHERE launched AND p.status='in_progress') AS active_attempts,
		count(*) FILTER (WHERE launched AND p.status='completed') AS completed_attempts,
		count(*) FILTER (WHERE launched AND p.status='cancelled') AS cancelled_attempts,
		count(*) FILTER (WHERE launched AND p.attempt_number>1) AS retries,
		count(*) FILTER (WHERE p.status='completed' AND p.id<>p.credited_attempt_id) AS uncredited,
		count(*) FILTER (WHERE p.finish_reason='submitted') AS submitted,
		count(*) FILTER (WHERE p.finish_reason='timeout') AS timeout,
		count(*) FILTER (WHERE p.finish_reason='deadline') AS deadline,
		bool_or(p.is_passed) FILTER (WHERE p.attempt_number=1) AS first_pass,
		max(p.score_percent) FILTER (WHERE p.attempt_number=p.attempts_started)
			- max(p.score_percent) FILTER (WHERE p.attempt_number=1) AS change,
		sum(extract(epoch FROM p.finished_at-p.started_at)) FILTER (WHERE p.status='completed') AS seconds
	FROM (
		SELECT run.assignment_id,run.id,run.status,run.attempt_number,run.is_passed,run.finish_reason,
			run.started_at,run.finished_at,run.score_percent,f.credited_attempt_id,f.attempts_started,
			NOT @event OR run.started_at>=@period_from AND run.started_at<@period_to AS launched
		FROM facts f JOIN test_assignment_attempts run ON run.assignment_id=f.id
	) p GROUP BY p.assignment_id
), attempts AS (
	SELECT key, grouping(key) AS overall,
		coalesce(sum(launches),0) AS launches,coalesce(sum(active_attempts),0) AS active_attempts,
		coalesce(sum(completed_attempts),0) AS completed_attempts,coalesce(sum(cancelled_attempts),0) AS cancelled_attempts,
		coalesce(sum(retries),0) AS retries,count(*) FILTER (WHERE retries>0) AS retried_assignments,
		count(DISTINCT c.collaborator_id) FILTER (WHERE included AND is_passed) AS passed_participants,
		count(*) FILTER (WHERE included AND attempts_started>1) AS retried_results,
		trim_scale(avg(attempts_started) FILTER (WHERE included)) AS average_attempts,
		count(*) FILTER (WHERE included) AS credited,
		coalesce(sum(uncredited) FILTER (WHERE included),0) AS uncredited,
		coalesce(sum(submitted) FILTER (WHERE included),0) AS submitted,
		coalesce(sum(timeout) FILTER (WHERE included),0) AS timeout,
		coalesce(sum(deadline) FILTER (WHERE included),0) AS deadline,
		count(*) FILTER (WHERE included AND first_pass) AS first_passed,
		count(first_pass) FILTER (WHERE included) AS first_evaluated,
		count(*) FILTER (WHERE included AND NOT first_pass AND is_passed) AS retry_passed,
		count(is_passed) FILTER (WHERE included AND NOT first_pass AND attempts_started>1) AS retry_evaluated,
		count(change) FILTER (WHERE included AND attempts_started>1) AS changes,
		trim_scale(avg(change) FILTER (WHERE included AND attempts_started>1)) AS average_change,
		count(*) FILTER (WHERE included AND change>0) AS improved,
		count(*) FILTER (WHERE included AND change<0) AS worsened,
		count(*) FILTER (WHERE included AND change=0 AND attempts_started>1) AS unchanged
	FROM cohort c LEFT JOIN retries p USING(assignment_id)
	GROUP BY GROUPING SETS ((key),())
)`

const participantRatesSQL = `
		trim_scale(100.0*participants/nullif(kept_recipients,0)) AS participant_rate,
		trim_scale(results::numeric/nullif(participants,0)) AS results_per_participant,
		trim_scale(100.0*retried_results/nullif(results,0)) AS retried_rate,
		trim_scale(100.0*first_passed/nullif(first_evaluated,0)) AS first_passed_rate,
		trim_scale(100.0*retry_passed/nullif(retry_evaluated,0)) AS retry_passed_rate`

const changesSQL = `,
		lag(version) OVER releases AS previous_version, lag(m.key) OVER releases AS previous_id,
		results-lag(results) OVER releases AS results_change,
		passed_rate-lag(passed_rate) OVER releases AS passed_rate_change,
		average_percent-lag(average_percent) OVER releases AS average_percent_change,
		average_duration-lag(average_duration) OVER releases AS average_duration_change`

func groupReportSQL(in analyticsRequest, source, resultSource string) (string, error) {
	extra, facts := groupDimensionSQL(in.Report)
	fields := map[string]string{in.GroupBy: "key", "name": "lower(name)", "version": "version", "published_at": "published_at"}
	rates := assignmentRatesSQL(in, fields, "s.")
	for _, id := range groupMetrics {
		if _, exists := fields[string(id)]; !exists && in.metricColumn(id) {
			fields[string(id)] = pgx.Identifier{string(id)}.Sanitize()
		}
	}
	for _, id := range []string{"completed_recipients", "open_recipients", "overdue_recipients"} {
		fields[id] = "(sizes)." + id
	}
	changes, window := ", NULL::integer AS previous_version, NULL::uuid AS previous_id", ""
	if in.Report == analyticsPublications {
		changes, window = changesSQL, " WINDOW releases AS (PARTITION BY l.test_id ORDER BY l.version)"
		for _, id := range publicationChanges {
			if in.metricAvailable(id) {
				fields[string(id)] = string(id)
			}
		}
	}
	order, err := analyticsOrder(in.Sort, "key", fields)
	if err != nil {
		return "", err
	}
	if in.Sort == nil && in.Report == analyticsPublications {
		order = "test_id,version,key"
	}
	// GROUPING отличает итог от «Нет данных». Для соединения двух NULL
	// используем пустую строку, которая не может совпасть с UUID.
	return assignmentStatesSQL(source, extra) + facts + groupCountsSQL + resultSource + groupAttemptsSQL +
		resultAggregateSQL + " GROUP BY GROUPING SETS ((key),())" + resultRatesSQL + `, combined AS (
		SELECT m.*, s AS sizes, l.name,l.staff_source,l.test_id,l.test_code,l.version,l.published_at,
			p.launches,p.active_attempts,p.completed_attempts,p.cancelled_attempts,p.retries,p.retried_assignments,
			p.passed_participants,p.retried_results,p.average_attempts,p.credited,p.uncredited,
			p.submitted,p.timeout,p.deadline,p.first_passed,p.first_evaluated,p.retry_passed,p.retry_evaluated,
			p.changes,p.average_change,p.improved,p.worsened,p.unchanged,
			` + participantRatesSQL + rates + changes + `
		FROM metrics m JOIN samples s ON s.overall=m.overall AND coalesce(s.key::text,'')=coalesce(m.key::text,'')
		JOIN attempts p ON p.overall=m.overall AND coalesce(p.key::text,'')=coalesce(m.key::text,'')
		LEFT JOIN labels l ON m.overall=0 AND coalesce(l.key::text,'')=coalesce(m.key::text,'')` + window + `
	), page AS (
		SELECT * FROM combined WHERE overall=1
		UNION ALL
		(SELECT * FROM combined WHERE overall=0 ORDER BY ` + order + ` LIMIT @limit OFFSET @offset)
	)
	SELECT overall=1,key::text,name,staff_source,test_id::text,test_code,version,published_at,previous_version,previous_id::text,
		(SELECT count(*) FROM combined WHERE overall=0), to_jsonb(sizes)-'key'-'overall',
		to_jsonb(page)-ARRAY['key','overall','sizes','name','staff_source','test_id','test_code','version','published_at','previous_version','previous_id']
	FROM page ORDER BY overall DESC, ` + order, nil
}

func (s analyticsSnapshot) groupReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	args := pgx.NamedArgs{"at": s.at, "event": in.Period.Basis == "event", "validity": in.Filters.Validity,
		"availability": in.Filters.Availability, "limit": in.Limit, "offset": in.Offset}
	assignments, results := in, in
	assignments.Report, results.Report = analyticsAssignments, analyticsResults
	source, err := (&analyticsWhere{args: args}).source(assignments, in.Period.Basis)
	if err != nil {
		return err
	}
	resultSource, err := (&analyticsWhere{args: args}).source(results, results.basis())
	if err != nil {
		return err
	}
	sql, err := groupReportSQL(in, source, resultSource)
	if err != nil {
		return err
	}
	if err = s.assignmentAvailability(ctx, source, args); err != nil {
		return err
	}
	rows, err := s.tx.Query(ctx, sql, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	previous := map[string]string{}
	for rows.Next() {
		var overall bool
		var key, label, staff, test, code, prev *string
		var version, previousVersion *int
		var g analyticsGroup
		var a assignmentObservations
		var values resultMeasures
		if err := rows.Scan(&overall, &key, &label, &staff, &test, &code, &version, &g.PublishedAt, &previousVersion, &prev,
			&out.Total, &a.counts, &values); err != nil {
			return err
		}
		a.rates = values
		g.Metrics = a.indicators(in, assignments.basis())
		g.Metrics = append(g.Metrics, values.indicators(results, overall)...)
		g.Metrics = append(g.Metrics, values.groupIndicators(in, a, overall)...)
		if overall {
			out.Totals = g.Metrics
			out.Excluded = a.exclusions(in)
			values.explain(in, out)
			continue
		}
		if key == nil {
			g.Selection.Missing, g.Label = true, "Нет данных"
		} else if label == nil || *label == "" {
			return errResultData
		} else {
			g.Selection.ID, g.Label = *key, *label
		}
		if staff != nil {
			g.StaffSource = *staff
		}
		if test != nil {
			g.TestID = *test
		}
		if code != nil {
			g.TestCode = *code
		}
		if version != nil {
			g.Version = *version
		}
		if previousVersion != nil && prev != nil {
			g.PreviousVersion = *previousVersion
			previous[g.Selection.ID] = *prev
		}
		out.Items = append(out.Items, g)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if in.Report == analyticsPublications && len(out.Items) > 0 {
		return s.comparePublications(ctx, out, previous)
	}
	return nil
}

func (v resultMeasures) groupIndicators(in analyticsRequest, a assignmentObservations, overall bool) []analyticsMetric {
	basis := "assigned_at"
	if in.Period.Basis == "event" {
		basis = "finished_at"
	}
	var metrics []analyticsMetric
	for _, id := range groupExtraMetrics {
		if !in.metricColumn(id) {
			continue
		}
		m := analyticsMetric{ID: id, Basis: basis, Value: v[id], Unit: "count", DetailParts: []string{"records"}}
		ratio := func(num, den int64) {
			m.Unit, m.SampleSize = "percent", den
			m.Numerator, m.Denominator = analyticsInteger(num), analyticsInteger(den)
			m.DetailParts = []string{"numerator", "denominator"}
			m.Excluded = v.count("results") - den
		}
		switch id {
		case "completed_recipients", "open_recipients", "overdue_recipients":
			m.SampleSize = a.counts[id]
			m.Value = analyticsInteger(m.SampleSize)
			if id != "completed_recipients" {
				m.Basis = "assigned_at"
			}
		case "participant_rate":
			ratio(v.count("participants"), a.counts["kept_recipients"])
			m.Excluded = a.counts["recipients"] - m.SampleSize
		case "results_per_participant":
			m.SampleSize = v.count("participants")
			m.Numerator, m.Denominator = v["results"], v["participants"]
		case "launches", "active_attempts", "completed_attempts", "cancelled_attempts", "retries", "retried_assignments":
			if in.Period.Basis == "event" {
				m.Basis = "attempt_started_at"
			}
			m.SampleSize = v.count(id)
		case "average_attempts":
			m.SampleSize = v.count("results")
		case "retried_rate":
			ratio(v.count("retried_results"), v.count("results"))
		case "first_passed_rate":
			ratio(v.count("first_passed"), v.count("first_evaluated"))
		case "retry_passed_rate":
			ratio(v.count("retry_passed"), v.count("retry_evaluated"))
		case "average_change":
			m.Unit, m.SampleSize = "percentage_points", v.count("changes")
			m.Excluded = v.count("results") - m.SampleSize
		default:
			m.SampleSize = v.count(id)
		}
		metrics = append(metrics, m)
	}
	if in.Report == analyticsPublications && !overall {
		for _, id := range publicationChanges {
			if !in.metricAvailable(id) {
				continue
			}
			m := analyticsMetric{ID: id, Basis: basis, Value: v[id], SampleSize: v.count("results"), Unit: "percentage_points", DetailParts: []string{"records"}}
			switch id {
			case "results_change":
				m.Unit = "count"
			case "passed_rate_change":
				m.SampleSize = v.count("evaluated")
			case "average_duration_change":
				m.Unit, m.SampleSize = "seconds", v.count("duration_count")
			}
			metrics = append(metrics, m)
		}
	}
	return metrics
}

// PostgreSQL выдаёт числа JSONB в десятичной записи и сохраняет конечные
// нули. В условиях сравнения 42 и 42.00 должны обозначать один порог.
func comparisonNumber(n *testNumber) *testNumber {
	if n == nil || !strings.Contains(string(*n), ".") {
		return n
	}
	value := testNumber(strings.TrimSuffix(strings.TrimRight(string(*n), "0"), "."))
	return &value
}

// Для сравнения нужны условия выдачи и зачёта. Название, служебная редакция
// и тексты инструкций на сопоставимость результатов не влияют.
func publicationConditions(s *testSnapshot) testInput {
	t := s.Test
	attempts := t.Data.attemptSettings()
	in := testInput{PassingPercent: comparisonNumber(t.PassingPercent), PassingPoints: comparisonNumber(t.passingPoints()),
		TimeLimitSeconds: t.TimeLimitSeconds,
		Data: testData{Attempts: &attempts, RequireAllSections: t.Data.RequireAllSections,
			DeadlinePolicy: t.Data.DeadlinePolicy}}
	in.Data.GradingScale.Enabled = t.Data.GradingScale.Enabled
	for _, boundary := range t.Data.GradingScale.Boundaries {
		boundary.Percent = *comparisonNumber(&boundary.Percent)
		in.Data.GradingScale.Boundaries = append(in.Data.GradingScale.Boundaries, boundary)
	}
	for _, part := range s.Sections {
		section := testSection{ID: part.ID, SelectionMode: part.SelectionMode, SelectionCount: part.SelectionCount, OrderMode: part.OrderMode,
			PassingPercent: comparisonNumber(part.PassingPercent), PassingPoints: comparisonNumber(part.passingPoints()),
			TimeLimitSeconds: part.TimeLimitSeconds}
		for i := range part.Items {
			item := &part.Items[i]
			points := testNumber(item.EffectivePoints)
			limit := (&variantItem{source: item}).maxAttempts()
			section.Items = append(section.Items, testItem{ID: item.ID, QuestionID: item.QuestionID, IsRequired: item.IsRequired,
				MaxAnswerAttempts: &limit, TestQuestionInfo: &TestQuestionInfo{QuestionRevision: item.QuestionRevision,
					DefaultPoints: questionPoints(*comparisonNumber(&points)), QuestionStatus: questionActive}})
		}
		in.Sections = append(in.Sections, section)
	}
	return in
}

// Единственный курсор на страницу и её предшественников. Полные документы
// не накапливаются. При любой сортировке страницы для сравнения достаточно
// предыдущих условий в порядке test_id,version.
func (s analyticsSnapshot) comparePublications(ctx context.Context, out *analyticsResponse[analyticsGroup], previous map[string]string) error {
	items := map[string]*analyticsGroup{}
	var ids []string
	for i := range out.Items {
		g := &out.Items[i]
		id := g.Selection.ID
		items[id] = g
		ids = append(ids, id)
		if prev := previous[id]; prev != "" {
			ids = append(ids, prev)
		}
	}
	rows, err := s.tx.Query(ctx, `SELECT id::text,test_id::text,source_revision,data FROM test_versions
		WHERE id=ANY($1::text[]::uuid[]) ORDER BY test_id,version`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	var lastID string
	var last testInput
	for rows.Next() {
		var pub testPublication
		var raw []byte
		if err := rows.Scan(&pub.ID, &pub.TestID, &pub.SourceRevision, &raw); err != nil {
			return err
		}
		snapshot, problem := pub.readSnapshot(raw)
		if problem != nil {
			return errResultData
		}
		conditions := publicationConditions(snapshot)
		if g := items[pub.ID]; g != nil {
			g.ResultPolicy = conditions.Data.Attempts.ResultPolicy
			g.PassingMode = (&testInput{Data: snapshot.Test.Data.testData}).passingMode()
			points, _, warnings := conditions.pointRanges(cardQuestionPoints)
			if len(warnings) != 0 {
				return errResultData
			}
			g.MinPossibleScore, g.MaxPossibleScore = pointsForPlayer(points.minimum), pointsForPlayer(points.maximum)
			if g.PreviousVersion != 0 {
				if lastID != previous[pub.ID] {
					return errResultData
				}
				g.LimitedComparability = !reflect.DeepEqual(last, conditions)
				if g.LimitedComparability {
					out.Warnings = append(out.Warnings, fmt.Sprintf("«%s», версии %d и %d: различаются состав или условия прохождения. Сопоставимость результатов ограничена.", g.Label, g.PreviousVersion, g.Version))
				}
			}
		}
		lastID, last = pub.ID, conditions
	}
	return rows.Err()
}
