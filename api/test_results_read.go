package main

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Для одиночного запроса Admin и Portal сохраняем время начала команды.
// В составном отчёте вместо него передаём параметр со временем снимка.
var resultValiditySQL = resultValidityAt("statement_timestamp()")
var resultSourceSQL = resultSourceAt("statement_timestamp()")

func resultValidityAt(atSQL string) string {
	return `CASE
	WHEN v.invalidated_at IS NOT NULL THEN 'invalidated'
	WHEN v.valid_until <= ` + atSQL + ` THEN 'expired'
	ELSE 'current'
END`
}

// v_test_results исключает аннулированные назначения. В Admin читаем все
// завершённые назначения и именно ту попытку, которую зачёл движок.
func resultSourceAt(atSQL string) string {
	return `
	FROM (SELECT * FROM v_test_assignments WHERE status='completed') v
	JOIN test_assignment_attempts p ON p.assignment_id=v.id AND p.id=v.credited_attempt_id AND p.status='completed'
	CROSS JOIN LATERAL (SELECT ` + resultValidityAt(atSQL) + ` AS validity,
		extract(epoch FROM p.finished_at - p.started_at) AS duration_seconds,
		CASE WHEN p.is_passed THEN 'passed' WHEN NOT p.is_passed THEN 'failed' ELSE 'diagnostic' END AS outcome
	) state`
}

const resultItemColumns = `v.id, v.collaborator_id, v.collaborator_fullname,
	v.test_id, v.test_version_id, v.version, v.finished_at, v.credited_attempt_id,
	p.attempt_number AS credited_attempt_number, v.valid_until, state.validity, statement_timestamp() AS server_time,
	p.score, p.max_score, p.score_percent, p.is_passed, p.grade, p.finish_reason, state.duration_seconds`

const resultTestNameSQL = `jsonb_path_query_first(pub.data, 'strict $.test.name ? (@.type() == "string")', '{}', true)`

// Загружаем только название каждой публикации выбранной страницы. Отдельный
// подсчёт в том же запросе сохраняет total даже за последней страницей.
var resultListSQL = `WITH matches AS NOT MATERIALIZED (
	SELECT ` + resultItemColumns + resultSourceSQL + `
	WHERE (@person='' OR v.collaborator_id=nullif(@person,'')::uuid)
		AND (@test='' OR v.test_id=nullif(@test,'')::uuid)
		AND (@version='' OR v.test_version_id=nullif(@version,'')::uuid)
		AND (@org='' OR v.org_id=nullif(@org,'')::uuid)
		AND (@subdivision='' OR v.subdivision_id=nullif(@subdivision,'')::uuid)
		AND (@outcome='' OR state.outcome=@outcome)
		AND (@validity='' OR state.validity=@validity)
		AND (@finished_from::timestamptz IS NULL OR v.finished_at>=@finished_from)
		AND (@finished_to::timestamptz IS NULL OR v.finished_at<=@finished_to)
		AND (@q='' OR ` + cardSearch(resultSearchDocument, "@q") + ` OR ` + assignmentTestSearchSQL + `)
), page AS (
	SELECT * FROM matches ORDER BY finished_at DESC, id DESC LIMIT @limit OFFSET @offset
), names AS MATERIALIZED (
	SELECT pub.id, ` + resultTestNameSQL + ` AS test_name
	FROM test_versions pub WHERE pub.id IN (SELECT test_version_id FROM page)
), items AS (
	SELECT page.*, names.test_name FROM page JOIN names ON names.id=page.test_version_id
)
SELECT coalesce(jsonb_agg(items ORDER BY finished_at DESC, id DESC), '[]'::jsonb),
	(SELECT count(*) FROM matches)
FROM items`

func (s pgAssignmentStore) resultPage(ctx context.Context, q resultListQuery) (testPage[resultListItem], error) {
	args := pgx.NamedArgs{
		"person": q.collaboratorID, "test": q.testID, "version": q.versionID,
		"org": q.orgID, "subdivision": q.subdivisionID, "outcome": q.outcome, "validity": q.validity,
		"finished_from": q.finishedFrom, "finished_to": q.finishedTo,
		"q": q.search, "limit": q.limit, "offset": q.offset,
	}
	var page testPage[resultListItem]
	err := s.pool.QueryRow(ctx, resultListSQL, args).Scan(&page.Items, &page.Total)
	return page, err
}

// Снимки 1/1 и 2/2 используют исходное правило единственной попытки.
const resultPolicySQL = `CASE pub.data #>> '{test,data,schema_version}'
	WHEN '1' THEN 'best'
	WHEN '2' THEN pub.data #>> '{test,data,attempts,result_policy}'
END`

// Для аннулирований до миграции 015 в журнале нет снимка логина.
var resultCardSQL = `SELECT to_jsonb(card) FROM (
	SELECT ` + resultItemColumns + `, ` + resultTestNameSQL + ` AS test_name,
		jsonb_path_query_first(pub.data, 'strict $.test.code ? (@.type() == "string")', '{}', true) AS test_code,
		` + resultPolicySQL + ` AS result_policy,
		v.revision, v.position_id, v.position_name, v.subdivision_id, v.subdivision_name, v.org_id, v.org_name,
		v.source_type, v.assigned_at, v.started_at, v.attempts_started,
		p.started_at AS credited_started_at, p.finished_at AS credited_finished_at,
		v.invalidated_at, v.invalidated_by, coalesce(op.actor_login, author.login) AS invalidated_by_login,
		v.invalidation_reason
	` + resultSourceSQL + `
	JOIN test_versions pub ON pub.id=v.test_version_id
	LEFT JOIN test_assignment_operations op ON op.assignment_id=v.id AND op.action='invalidate'
	LEFT JOIN accounts author ON author.id=v.invalidated_by
	WHERE v.id=$1
) card`

func (s pgAssignmentStore) resultByID(ctx context.Context, id string) (resultCard, error) {
	var card resultCard
	if err := s.pool.QueryRow(ctx, resultCardSQL, id).Scan(&card); err != nil {
		return resultCard{}, err
	}
	if strings.TrimSpace(card.TestName) == "" || (card.ResultPolicy != "best" && card.ResultPolicy != "last") {
		return resultCard{}, errResultData
	}
	return card, nil
}
