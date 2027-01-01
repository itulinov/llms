package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresAnalytics(t *testing.T, raw string) {
	type check func(*testing.T, context.Context, *pgxpool.Pool)
	withDB := func(open func(*testing.T, context.Context, string) *pgxpool.Pool, run check) func(*testing.T) {
		return func(t *testing.T) {
			ctx := postgresTestContext(t)
			run(t, ctx, open(t, ctx, raw))
		}
	}
	t.Run("Fixtures", withDB(newTestDatabase, testAnalyticsFixtures))
	t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacy))
	t.Run("Query", withDB(newTestDatabase, testAnalyticsQuery))
	t.Run("Assignments", withDB(newTestDatabase, testAnalyticsAssignments))
	t.Run("Results", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsResults))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testLegacyResultReport))
	})
	t.Run("Groups", withDB(newTestDatabase, testAnalyticsGroups))
	t.Run("Options", withDB(newTestDatabase, testAnalyticsOptions))
	t.Run("Periods", withDB(newTestDatabase, testAnalyticsPeriodReport))
	t.Run("Summary", withDB(newTestDatabase, testAnalyticsSummary))
	t.Run("Attempts", withDB(newTestDatabase, testAnalyticsAttempts))
	t.Run("Sections", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsSections))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacySections))
	})
	t.Run("Questions", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsQuestions))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacyQuestions))
	})
	t.Run("Distribution", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsDistribution))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacyDistribution))
	})
	t.Run("Events", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsEventReport))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacyEvents))
	})
	t.Run("Details", func(t *testing.T) {
		t.Run("Report", withDB(newTestDatabase, testAnalyticsDetails))
		t.Run("Navigation", withDB(newTestDatabase, testAnalyticsDetailNavigation))
		t.Run("Distribution", withDB(newTestDatabase, testAnalyticsDetailDistribution))
		t.Run("Periods", withDB(newTestDatabase, testAnalyticsDetailPeriods))
		t.Run("Sparse", withDB(newEmptyTestDatabase, testAnalyticsSparseDetails))
		t.Run("Legacy", withDB(newEmptyTestDatabase, testAnalyticsLegacyDetails))
	})
	t.Run("Export", func(t *testing.T) {
		t.Run("CSV", withDB(newTestDatabase, testAnalyticsCSV))
		t.Run("XLSX", withDB(newTestDatabase, testAnalyticsXLSX))
		t.Run("PDF", withDB(newTestDatabase, testAnalyticsPDF))
		t.Run("Session", withDB(newTestDatabase, testAnalyticsExportSession))
		t.Run("Limits", withDB(newTestDatabase, testAnalyticsExportLimits))
	})
	t.Run("Security", withDB(newTestDatabase, testAnalyticsSecurity))
	t.Run("Concurrency", withDB(newTestDatabase, testAnalyticsConcurrency))
	t.Run("Locks", withDB(newTestDatabase, testAnalyticsLocks))
}

// Сравниваем в обе стороны, включая кратность строк и NULL. Эталон строится
// только по исходным таблицам, без SQL отчётов и проверяемых представлений.
func checkAnalyticsViews(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	const sameRows = `
		SELECT NOT EXISTS (
			(TABLE expected EXCEPT ALL TABLE actual)
			UNION ALL
			(TABLE actual EXCEPT ALL TABLE expected)
		)`
	checkAttemptRows(t, ctx, pool, `WITH expected AS (
		SELECT a.id, a.collaborator_id, a.subdivision_id, a.test_version_id, a.started_at, a.finished_at, p.id,
			p.attempt_number, p.finish_reason, p.score, p.max_score, p.score_percent,
			p.is_passed, p.is_diagnostic, p.grade, extract(epoch FROM p.finished_at-p.started_at),
			a.valid_until IS NULL OR a.valid_until>now()
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		WHERE a.status='completed' AND a.invalidated_at IS NULL
			AND p.status='completed' AND p.id=a.credited_attempt_id
	), actual AS (
		SELECT id, collaborator_id, subdivision_id, test_version_id, started_at, finished_at, credited_attempt_id,
			credited_attempt_number, finish_reason, score, max_score, score_percent,
			is_passed, is_diagnostic, grade, duration_seconds, is_current FROM v_test_results
	)`+sameRows)
	checkAttemptRows(t, ctx, pool, `WITH expected AS (
		SELECT p.id, p.assignment_id, p.attempt_number, p.status, p.revision, p.started_at,
			p.expires_at, p.last_activity_at, p.finished_at, p.finish_reason,
			p.score, p.max_score, p.score_percent, p.is_passed, p.is_diagnostic, p.grade,
			coalesce(a.credited_attempt_id=p.id,false)
		FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id
	), actual AS (
		SELECT id, assignment_id, attempt_number, status, revision, started_at,
			expires_at, last_activity_at, finished_at, finish_reason,
			score, max_score, score_percent, is_passed, is_diagnostic, grade, is_credited
		FROM v_test_assignment_attempts
	)`+sameRows)
	checkAttemptRows(t, ctx, pool, `WITH issued AS (
		SELECT b.* FROM test_assignments a
		JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.id=a.credited_attempt_id
		JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.assignment_id=a.id
		WHERE a.status='completed' AND a.invalidated_at IS NULL AND p.status='completed'
	), expected AS (
		SELECT question_id, question_revision, count(*), count(started_at), count(answer),
			count(*)-count(answer), count(started_at)-count(answer), count(*)-count(started_at),
			count(*) FILTER (WHERE is_correct),
			round(100.0*count(*) FILTER (WHERE is_correct)/count(*),2),
			round(100.0*count(*) FILTER (WHERE is_correct)/nullif(count(answer),0),2)
		FROM issued GROUP BY question_id, question_revision
	), actual AS (
		SELECT question_id, question_revision, issued_count, opened_count, answered_count,
			skipped_count, opened_skipped_count, not_opened_count, correct_count,
			correct_percent_total, correct_percent_answered FROM v_test_question_statistics
	)`+sameRows)
}

// Примеры 2 и 11. На 012 в первом вопросе уже есть верный и неверный ответы.
// Добавляем три прохождения до миграции, чтобы неизвестную оценку перенесла
// сама 013. У отменённого прохождения тоже есть ответ без оценки, он не входит
// в пять выдач засчитанных попыток.
func testAnalyticsLegacy(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	migration := prepareAttemptUpgrade(t, ctx, pool)
	f := recipientFixture{ctx: ctx, pool: pool}
	f.exec(t, `
		INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
			creation_method,assigned_by,assignment_key)
		SELECT test_id,test_version_id,collaborator_id,'manual','manual',assigned_by,k
		FROM test_assignments CROSS JOIN unnest(ARRAY['partial','opened','unopened']) k
		WHERE assignment_key='current';
		UPDATE test_assignments SET status='in_progress', started_at=now()
		WHERE assignment_key IN ('partial','opened','unopened');
		INSERT INTO test_assignment_answers(assignment_id,question_id,question_revision,section_id,
			item_id,position,max_score,data,started_at,answer,score)
		SELECT a.id,b.question_id,b.question_revision,b.section_id,b.item_id,b.position,b.max_score,b.data,
			CASE WHEN b.position=1 AND a.assignment_key<>'unopened' THEN a.started_at END,
			CASE WHEN b.position=1 AND a.assignment_key='partial' THEN b.answer END,
			CASE WHEN b.position<>1 OR a.assignment_key<>'partial' THEN 0 END
		FROM test_assignments a CROSS JOIN test_assignment_answers b
		JOIN test_assignments src ON src.id=b.assignment_id AND src.assignment_key='outdated'
		WHERE a.assignment_key IN ('partial','opened','unopened');
		UPDATE test_assignments SET status='completed', finish_reason='timeout',
			finished_at=started_at+interval '5 minutes', score=0,max_score=5,score_percent=0,is_passed=false
		WHERE assignment_key IN ('partial','opened','unopened')`)
	migrateLegacyResults(t, ctx, pool, migration)
	checkAttemptRows(t, ctx, pool, `SELECT count(*)=1 AND count(a.invalidated_at)=1
		AND count(a.invalidated_by)=1 AND count(o.id)=0 AND count(r.id)=0
		FROM test_assignments a
		LEFT JOIN test_assignment_operations o ON o.assignment_id=a.id AND o.action='invalidate'
		LEFT JOIN v_test_results r ON r.id=a.id
		WHERE a.assignment_key='invalidated' AND a.status='completed'`)
	checkAttemptRows(t, ctx, pool, `SELECT count(*)=5 AND count(*) FILTER (WHERE r.is_current)=4
		AND bool_and(p.data @> '{"legacy":true}' AND NOT p.data ? 'results')
		AND count(*) FILTER (WHERE r.assignment_key='current' AND r.subdivision_name='Отдел')=1
		FROM v_test_results r JOIN test_assignment_attempts p ON p.id=r.credited_attempt_id`)
	checkAttemptRows(t, ctx, pool, `WITH counts AS (
		SELECT count(*) issued, count(b.started_at) opened, count(b.answer) answered,
			count(*) FILTER (WHERE b.started_at IS NOT NULL AND b.answer IS NULL) skipped_open,
			count(*) FILTER (WHERE b.is_correct) correct,
			count(*) FILTER (WHERE NOT b.is_correct) incorrect,
			count(*) FILTER (WHERE b.answer IS NOT NULL AND b.is_correct IS NULL) ungraded,
			count(*) FILTER (WHERE EXISTS (
				SELECT FROM test_answer_attempts e WHERE e.assignment_answer_id=b.id
					AND e.event_type='legacy' AND e.is_correct IS NULL AND e.answered_at IS NULL
			)) partial
		FROM test_assignments a JOIN test_assignment_answers b ON b.attempt_id=a.credited_attempt_id
		WHERE a.status='completed' AND a.invalidated_at IS NULL AND b.position=1
		GROUP BY b.question_id,b.question_revision
	) SELECT count(*)=1 AND bool_and(issued=5 AND opened=4 AND answered=3
		AND issued-answered=2 AND skipped_open=1 AND issued-opened=1
		AND correct=1 AND incorrect=1 AND ungraded=1 AND partial=1 AND correct+incorrect=2
		AND 100.0*answered/issued=60 AND 100.0*correct/issued=20
		AND round(100.0*correct/answered,2)=33.33
		AND 100.0*correct/(correct+incorrect)=50 AND 100.0*incorrect/(correct+incorrect)=50)
		FROM counts`)
	checkAnalyticsViews(t, ctx, pool)
}

// Предпросмотр того же опубликованного теста даёт другой балл. Сверяем
// непустые представления, исходные строки, команды и журнал операций.
func testAnalyticsPreview(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	card, _ := singleSnapshotTest(t, ctx, store, author)
	v := publishForRestore(t, ctx, author, card, card.ID)
	f := newPortalReader(t, ctx, store.pool)
	p := startResultPlayer(t, f, v, f.now)
	p.send(t, finishStep(`{"text":"Ошибка"}`))
	checkAttemptRows(t, ctx, store.pool, `SELECT score=0 AND NOT is_passed FROM v_test_results WHERE id=$1`, p.id)

	history := assignmentRaces{ctx: ctx, pool: store.pool}
	before := history.history(t)
	sessions := newPreviewSessions(func() time.Time { return f.now })
	owner := previewOwner{testID: card.ID, adminID: v.PublishedBy}
	out, err := sessions.start(ctx, store, owner, expectedSnapshot(card))
	if err != nil {
		t.Fatal(err)
	}
	done, err := sessions.apply(owner, previewRequest{id: out.PreviewID, version: out.StateVersion,
		action: "finish", itemID: out.State.Question.ItemID, answer: []byte(`{"text":"  Эталон  с пробелами "}`)})
	if err != nil || done.Result == nil || done.Result.IsPassed == nil || !*done.Result.IsPassed {
		t.Fatalf("предпросмотр не завершился верным ответом: %v", err)
	}
	if history.history(t) != before {
		t.Fatal("предпросмотр изменил статистику или историю назначений")
	}
}
