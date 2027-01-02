package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type assignmentListQuery struct {
	id, search, status, sourceType                 string
	testID, versionID, collaboratorID, operationID string
	availableFrom, dueFrom, dueTo                  *time.Time
	limit, offset                                  int
}

func assignmentListParams(r *http.Request) (assignmentListQuery, *assignmentError) {
	var q assignmentListQuery
	search, limit, offset, problem := questionListParams(r)
	if problem != nil {
		return q, invalidAssignmentField(problem.Field, problem.Message)
	}
	q.search, q.limit, q.offset = questionSearchPattern(search), limit, offset
	params := r.URL.Query()
	q.status, q.sourceType = params.Get("status"), params.Get("source_type")
	switch q.status {
	case "", "assigned", "in_progress", "completed", "expired", "cancelled":
	default:
		return q, invalidAssignmentField("status", "Неизвестный статус назначения")
	}
	switch q.sourceType {
	case "", "manual", "self", "adaptation", "course", "learning_program", "assessment", "rule", "schedule", "api":
	default:
		return q, invalidAssignmentField("source_type", "Неизвестный источник назначения")
	}
	for _, field := range []struct {
		name string
		id   *string
	}{
		{"test_id", &q.testID}, {"test_version_id", &q.versionID},
		{"collaborator_id", &q.collaboratorID}, {"operation_id", &q.operationID},
	} {
		if value := params.Get(field.name); value != "" {
			id, err := assignmentUUID(field.name, value)
			if err != nil {
				return q, err
			}
			*field.id = id
		}
	}
	for _, field := range []struct {
		name string
		at   **time.Time
	}{
		{"available_from", &q.availableFrom}, {"due_from", &q.dueFrom}, {"due_to", &q.dueTo},
	} {
		if value := params.Get(field.name); value != "" {
			at, err := parseAssignmentDate(field.name, value)
			if err != nil {
				return q, err
			}
			*field.at = at
		}
	}
	if q.dueFrom != nil && q.dueTo != nil && q.dueFrom.After(*q.dueTo) {
		return q, invalidAssignmentPeriod("due_to", "Верхняя граница срока раньше нижней")
	}
	return q, nil
}

// Для расчёта доступности в Admin и Portal нужны одни и те же поля.
const assignmentProgressColumns = `v.id, v.test_id, v.test_version_id, v.version, v.status,
	v.assigned_at, v.available_from, v.due_at, v.time_limit_seconds, v.attempts_started,
	v.next_attempt_at, v.effective_due_at, v.active_attempt_id IS NOT NULL AS active,
	v.revision, v.expires_at`

var assignmentReadSQL = `WITH matches AS NOT MATERIALIZED (
	SELECT ` + assignmentProgressColumns + `, v.collaborator_id, v.collaborator_fullname, v.source_type,
		v.creation_method, v.assigned_by, coalesce(o.actor_login, author.login) AS assigned_by_login,
		a.creation_operation_id, a.previous_assignment_id, v.started_at, v.last_activity_at,
		v.finished_at, v.created_at, v.updated_at
	FROM v_test_assignments v JOIN test_assignments a ON a.id=v.id
	LEFT JOIN test_assignment_operations o ON o.id=a.creation_operation_id
	LEFT JOIN accounts author ON author.id=v.assigned_by
	LEFT JOIN collaborators c ON c.id=v.collaborator_id
	WHERE (@id='' OR v.id=nullif(@id,'')::uuid)
		AND (@status='' OR v.status=@status)
		AND (@source='' OR v.source_type=@source)
		AND (@test='' OR v.test_id=nullif(@test,'')::uuid)
		AND (@version='' OR v.test_version_id=nullif(@version,'')::uuid)
		AND (@person='' OR v.collaborator_id=nullif(@person,'')::uuid)
		AND (@operation='' OR a.creation_operation_id=nullif(@operation,'')::uuid)
		AND (@available::timestamptz IS NULL OR v.available_from>=@available)
		AND (@due_from::timestamptz IS NULL OR v.due_at>=@due_from)
		AND (@due_to::timestamptz IS NULL OR v.due_at<=@due_to)
		AND (@q='' OR ` + cardSearch(assignmentSearchDocument, "@q") + ` OR ` + assignmentTestSearchSQL + `)
), ` + assignmentPageSQL

// Одна команда даёт странице, счётчику и настройкам общий снимок и время.
// Сначала ограничиваем страницу. Даже при массовой выдаче настройки и
// таймеры разделов каждой публикации читаем один раз, без items и ответов.
const assignmentPageSQL = `page AS (
	SELECT * FROM matches ORDER BY assigned_at DESC, id DESC LIMIT @limit OFFSET @offset
), ` + assignmentProgressSQL + `
SELECT (SELECT jsonb_agg(cards ORDER BY assigned_at DESC, id DESC) FROM cards),
	(SELECT count(*) FROM matches), statement_timestamp(),
	(SELECT jsonb_object_agg(id, settings) FROM publications)`

// Для справочника и аналитики достаточно последней попытки и сокращённых
// настроек закреплённых публикаций из одной и той же выборки page.
const assignmentProgressSQL = `cards AS (
	SELECT page.*, p.data ? 'legacy' AS legacy, p.current_section_id, p.section_deadline
	FROM page LEFT JOIN test_assignment_attempts p
		ON p.assignment_id=page.id AND p.attempt_number=page.attempts_started
), publications AS (
	SELECT p.id, jsonb_build_object(
		'schema_version', p.data->'schema_version', 'grading_engine_version', p.data->'grading_engine_version',
		'test', jsonb_build_object(
			'name', jsonb_path_query_first(p.data, 'strict $.test.name ? (@.type() == "string")', '{}', true),
			'time_limit_seconds', p.data #> '{test,time_limit_seconds}',
			'completion_period_days', p.data #> '{test,completion_period_days}',
			'result_validity_days', p.data #> '{test,result_validity_days}',
			'data', jsonb_build_object(
				'schema_version', p.data #> '{test,data,schema_version}',
				'deadline_policy', p.data #> '{test,data,deadline_policy}',
				'attempts', CASE WHEN p.data #>> '{test,data,schema_version}'='2'
					THEN jsonb_build_object('limit', p.data #> '{test,data,attempts,limit}') END)),
		'sections', (SELECT jsonb_agg(jsonb_build_object(
			'id', part->'id', 'time_limit_seconds', part->'time_limit_seconds') ORDER BY part->'sort_order')
			FROM jsonb_path_query(p.data, 'strict $.sections[*]', '{}', true) part)
	) AS settings
	FROM test_versions p WHERE p.id IN (SELECT test_version_id FROM page)
		-- Как в readSnapshot, несовпадение с метаданными исключает запуск.
		AND p.data #> '{test,id}' = to_jsonb(p.test_id)
		AND p.data #> '{test,revision}' = to_jsonb(p.source_revision)
)`

type assignmentReadRow struct {
	assignmentCard
	Active           bool       `json:"active"`
	Legacy           bool       `json:"legacy"`
	CurrentSectionID string     `json:"current_section_id"`
	SectionDeadline  *time.Time `json:"section_deadline"`
}

func (s pgAssignmentStore) readAssignments(ctx context.Context, q assignmentListQuery) ([]assignmentCard, int64, error) {
	args := pgx.NamedArgs{
		"id": q.id, "q": q.search, "limit": q.limit, "offset": q.offset,
		"status": q.status, "source": q.sourceType, "test": q.testID, "version": q.versionID,
		"person": q.collaboratorID, "operation": q.operationID, "available": q.availableFrom,
		"due_from": q.dueFrom, "due_to": q.dueTo,
	}
	return scanAssignmentPage(s.pool.QueryRow(ctx, assignmentReadSQL, args))
}

func scanAssignmentPage(result pgx.Row) ([]assignmentCard, int64, error) {
	var rows []assignmentReadRow
	var total int64
	var now time.Time
	var publications map[string]json.RawMessage
	if err := result.Scan(&rows, &total, &now, &publications); err != nil {
		return nil, 0, err
	}
	settings := make(map[string]*testSnapshot, len(publications))
	for id, raw := range publications {
		var snapshot testSnapshot
		// Неизвестный формат одной версии не должен скрывать остальные
		// назначения. Разрешаем запуск только по распознанным настройкам.
		if err := json.Unmarshal(raw, &snapshot); err != nil {
			continue
		}
		settings[id] = &snapshot
	}
	cards := make([]assignmentCard, len(rows))
	for i := range rows {
		row := &rows[i]
		row.fillProgress(settings[row.TestVersionID], now.UTC())
		cards[i] = row.assignmentCard
	}
	return cards, total, nil
}

// Читаем сохранённую фазу. Таймеры и окончательный зачёт обрабатывает
// движок прохождения. GET не вызывает state, advance или выдачу вопроса.
// Возвращает false, если настройки не позволяют подтвердить доступность.
func (r *assignmentReadRow) fillProgress(snapshot *testSnapshot, now time.Time) bool {
	r.ServerTime = now
	r.Availability = "window_closed"
	// При повреждении настроек сохраняем число начатых попыток, но
	// не обещаем новых запусков и не показываем прежний срок ожидания.
	nextAt := r.NextAttemptAt
	r.NextAttemptAt = nil
	r.AttemptsLimit = max(1, r.AttemptsStarted)
	if r.Status == "completed" || r.Status == "cancelled" {
		r.Availability = r.Status
	}
	if snapshot == nil {
		return false
	}
	r.TestName = snapshot.Test.Name
	if !supportedAttemptSnapshot(snapshot) || strings.TrimSpace(r.TestName) == "" {
		return false
	}
	data := snapshot.Test.Data
	if snapshot.SchemaVersion < 3 && data.SchemaVersion != 1 || snapshot.SchemaVersion == 3 && data.SchemaVersion != 2 {
		return false
	}
	switch data.DeadlinePolicy {
	case "hard", "soft", "require_full_time":
	default:
		return false
	}
	limit := data.attemptSettings().Limit
	if r.Legacy {
		limit = 1
	}
	if !validTestInteger(limit) || r.AttemptsStarted > limit {
		return false
	}
	r.AttemptsLimit = limit
	if r.Status != "assigned" && r.Status != "in_progress" {
		return true
	}
	r.AttemptsRemaining = limit - r.AttemptsStarted
	if r.Status == "assigned" {
		if r.AvailableFrom != nil && now.Before(*r.AvailableFrom) {
			r.Availability = "waiting_start"
		} else if r.assignmentPeriod.validate(snapshot, now) == nil {
			r.Availability, r.CanStart = "available", true
		} else {
			// Отказ проверки периода может быть вызван ошибкой настроек.
			// Только реальная граница запуска подтверждает закрытие окна.
			a := lockedAssignment{snapshot: snapshot, timeLimitSeconds: r.TimeLimitSeconds}
			before, problem := a.startBefore(r.DueAt)
			return problem == nil && !before.IsZero() && !now.Before(before)
		}
		return true
	}

	// Между попытками движок уже учёл результат и интервал. После
	// продления используем действующий срок, после ожидания убираем дату.
	series := attemptSeries{started: r.AttemptsStarted, settings: testAttempts{Limit: r.AttemptsLimit}}
	if !r.Active {
		a := lockedAssignment{snapshot: snapshot, timeLimitSeconds: r.TimeLimitSeconds}
		before, problem := a.startBefore(r.EffectiveDueAt)
		if problem != nil || r.AttemptsStarted >= r.AttemptsLimit {
			return false
		}
		series.startBefore = before
		if nextAt != nil {
			series.nextAt = *nextAt
		}
	}
	progress := series.forPlayer(r.Active, now)
	r.NextAttemptAt, r.CanStartNextAttempt = progress.NextAttemptAt, progress.CanStartNext
	switch {
	case r.Active && r.canContinue(snapshot.Sections, now):
		r.Availability, r.CanContinue = "in_progress", true
	case r.NextAttemptAt != nil:
		r.Availability = "waiting_next_attempt"
	case r.CanStartNextAttempt:
		r.Availability = "next_attempt_available"
	}
	return true
}

// Таймер вопроса не закрывает попытку. После истечения раздела следующий
// отсчитывается от его границы, даже если фоновый обработчик ещё не запускался.
func (r *assignmentReadRow) canContinue(sections []snapshotSection, now time.Time) bool {
	if r.ExpiresAt != nil && !now.Before(*r.ExpiresAt) {
		return false
	}
	end := r.SectionDeadline
	if end == nil || now.Before(*end) {
		return true
	}
	for i := range sections {
		if !strings.EqualFold(sections[i].ID, r.CurrentSectionID) {
			continue
		}
		for _, next := range sections[i+1:] {
			end = attemptTimeLimit(*end, next.TimeLimitSeconds)
			if end == nil || now.Before(*end) {
				return true
			}
		}
		break
	}
	return false
}
