package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsFixtures(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, editor := versionAdmins(t, ctx, store)
	db := portalPlayDB{ctx, pool, author}
	db.admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	editor.handler = resultHandler(pool, pgAuthStore{pool})
	c := resultReader{editor, ctx}
	t.Run("Lifecycle", func(t *testing.T) { testAnalyticsLifecycle(t, db, c) })
	t.Run("README", func(t *testing.T) { testAnalyticsREADME(t, db, c) })
	t.Run("Events", func(t *testing.T) { testAnalyticsEvents(t, db, c) })
	t.Run("Scores", func(t *testing.T) { testAnalyticsScores(t, db) })
	t.Run("Transfer", func(t *testing.T) { testAnalyticsTransfer(t, db) })
	t.Run("Deadlines", func(t *testing.T) { testAnalyticsDeadlines(t, db) })
	t.Run("Periods", func(t *testing.T) { testAnalyticsPeriods(t, db) })
	t.Run("Preview", func(t *testing.T) { testAnalyticsPreview(t, ctx, store, author) })
	checkAnalyticsViews(t, ctx, pool)
}

func analyticsSingle(t *testing.T) *testSnapshot {
	t.Helper()
	s := singleQuestionAssignment(t)
	s.Test.Data.Attempts.Limit = 1
	return s
}

func analyticsDiagnostic(t *testing.T) *testSnapshot {
	t.Helper()
	s := analyticsSingle(t)
	s.Test.Data.PassingMode, s.Test.Data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
	s.Sections[0].Data.PassingMode, s.Sections[0].PassingPercent = "none", nil
	return s
}

// Другой сотрудник получает ту же публикацию. Обработчик Portal и часы
// остаются общими, а проверка владельца проходит по новой сессии.
func analyticsPeer(t *testing.T, f portalReadFixture, n int) portalReadFixture {
	t.Helper()
	client, owner := f.portalEmployee(t, fmt.Sprintf("analytics.%s.%d", f.testID, n))
	client.handler = f.client.handler
	f.client, f.owner = client, owner
	return f
}

// Примеры 1 и 14. У двух назначений из одной массовой операции разные
// состояния. Ещё семь строк без операции воспроизводят прежнюю выдачу.
func testAnalyticsLifecycle(t *testing.T, db portalPlayDB, c resultReader) string {
	p := db.player(t, analyticsSingle(t))
	f := p.portalReadFixture
	bulk := bulkFixture{f.recipientFixture, db.admin, assignmentPreviewInput{TestID: f.testID, assignmentVersion: p.version}}
	bulk.in.CollaboratorIDs = []string{f.owner, bulk.person(t)}
	op := questionResult[assignmentBulkResult](t, bulk.confirm(t, bulk.request(bulk.preview(t, "")))(db.ctx), 201)
	p.open(t, p.page(t, "", 1, 1)[0].ID)
	p.send(t, attemptCommand{action: startAttempt})

	v := testPublication{ID: p.version.TestVersionID}
	at := f.now.Add(-time.Hour)
	expired := analyticsPeer(t, f, 1).assign(t, v, at)
	expired.setWindow(t, db.ctx, db.pool, at, f.now, nil)
	if _, err := (pgAttemptStore{pool: db.pool}).state(db.ctx, expired.owner, expired.id); err != nil {
		t.Fatal(err)
	}
	cancelled := startResultPlayer(t, analyticsPeer(t, f, 2), v, f.now)
	cancel := assignmentCancelInput{cancelled.out.Revision, "Отмена после запуска"}
	post := assignmentPost(t, db.admin, "/"+cancelled.id+"/cancel", cancelled.id, cancel)
	checkAssignmentChange(t, post(db.ctx), cancelled.id, cancel.Revision+1)
	for i, choice := range []string{rightChoice, wrongChoice, rightChoice} {
		done := startResultPlayer(t, analyticsPeer(t, f, i+3), v, at)
		done.send(t, finishStep(choice))
		if i == 2 {
			w := c.invalidate(t, done.id, done.id, done.out.Revision, "Ошибка выдачи")
			checkAssignmentChange(t, w, done.id, done.out.Revision+1)
		}
	}
	diagnostic := f.publish(t, analyticsDiagnostic(t), 2)
	startResultPlayer(t, analyticsPeer(t, f, 6), diagnostic, at).send(t, finishStep(wrongChoice))

	repeat := singleQuestionAssignment(t)
	repeat.Test.Data.Attempts.AllowAfterPass = true
	repeat.Test.Data.Attempts.IntervalSeconds = 7200
	item := &repeat.Sections[0].Items[0]
	// Этого вопроса нет в других сценариях, поэтому отсутствие строки
	// в общей статистике проверяется независимо от порядка подгрупп.
	item.QuestionID = creationID("question", t.Name(), "provisional").String()
	item.Question.ID = item.QuestionID
	between := startResultPlayer(t, analyticsPeer(t, f, 7), f.publish(t, repeat, 3), at)
	between.send(t, finishStep(rightChoice))

	checkAttemptRows(t, db.ctx, db.pool, `WITH counts AS (
		SELECT count(*) total, count(*) FILTER (WHERE status<>'cancelled') kept,
			count(*) FILTER (WHERE status='assigned') assigned,
			count(*) FILTER (WHERE status='in_progress') running,
			count(*) FILTER (WHERE status IN ('assigned','in_progress')) opened,
			count(*) FILTER (WHERE status IN ('assigned','in_progress','expired')) unfinished,
			count(*) FILTER (WHERE status='expired') expired,
			count(*) FILTER (WHERE status='completed') completed,
			count(invalidated_at) invalidated, count(creation_operation_id) known,
			count(*) FILTER (WHERE creation_operation_id=$2) bulk,
			count(DISTINCT collaborator_id) recipients, count(DISTINCT test_version_id) versions
		FROM test_assignments WHERE test_id=$1
	) SELECT total=9 AND kept=8 AND assigned=1 AND running=2 AND opened=3
		AND unfinished=4 AND expired=1 AND completed=4 AND invalidated=1
		AND known=2 AND bulk=2 AND recipients=9 AND versions=3
		AND 100.0*completed/kept=50 AND 100.0*unfinished/kept=50 AND 100.0*invalidated/completed=25
		FROM counts`, f.testID, op.OperationID)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=3 AND count(*) FILTER (WHERE p.is_passed)=1
		AND count(*) FILTER (WHERE NOT p.is_passed)=1 AND count(*) FILTER (WHERE p.is_diagnostic)=1
		AND 100.0*count(*) FILTER (WHERE p.is_passed)/nullif(count(p.is_passed),0)=50
		FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		WHERE a.test_id=$1 AND a.status='completed' AND a.invalidated_at IS NULL`, f.testID)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=2 AND count(active_attempt_id)=1
		AND count(*) FILTER (WHERE id=$2 AND active_attempt_id IS NULL AND attempts_started=1)=1
		FROM v_test_assignments WHERE test_id=$1 AND status='in_progress'`, f.testID, between.id)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=1 AND bool_and(p.status='completed' AND p.is_passed AND p.is_credited)
		AND NOT EXISTS (SELECT FROM v_test_results WHERE id=$1)
		AND NOT EXISTS (SELECT FROM v_test_question_statistics WHERE question_id=$2 AND question_revision=$3)
		FROM v_test_assignment_attempts p WHERE p.assignment_id=$1`, between.id, item.QuestionID, item.QuestionRevision)
	return f.testID
}

// Пример 3. Последовательность test-player создаёт две попытки через HTTP.
// События и итог из test-attempt сопоставляем с реальными строками, до
// агрегации попыток и без соединения результатов с отдельными ответами.
func testAnalyticsREADME(t *testing.T, db portalPlayDB, c resultReader) {
	p := db.readmePlayer(t, false)
	examples := readmeTestExamples(t, "test-attempt", "history", "result")
	e := readResultExamples(t)
	checkAttemptRows(t, db.ctx, db.pool, `WITH history AS (
		SELECT * FROM jsonb_to_recordset($2::jsonb) AS h(run_number int, sequence_number int,
			event_type text, answered_at timestamptz, answer jsonb, is_correct boolean, score numeric)
	) SELECT count(*)=2 AND bool_and(
		(e.event_type,e.answered_at,e.answer,e.is_correct,e.score)
			IS NOT DISTINCT FROM (h.event_type,h.answered_at,h.answer,h.is_correct,h.score))
		FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
		JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
		JOIN history h ON h.run_number=p.attempt_number AND h.sequence_number=e.sequence_number
		WHERE p.assignment_id=$1`, p.id, examples["history"])
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=1 AND count(*) FILTER (WHERE p.is_passed)=1
		AND 100.0*count(*) FILTER (WHERE p.is_passed)/nullif(count(p.is_passed),0)=100
		AND bool_and(p.attempt_number=1 AND p.score_percent=100 AND v.data #>> '{test,data,attempts,result_policy}'='best'
			AND p.data=$2::jsonb->'data' AND p.attempt_number=($2->>'credited_attempt_number')::int
			AND p.score=($2->>'score')::numeric AND a.finished_at=($2->>'finished_at')::timestamptz
			AND extract(epoch FROM p.finished_at-p.started_at)=5 AND extract(epoch FROM a.finished_at-a.started_at)=70)
		FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
		JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		WHERE a.id=$1 AND a.status='completed' AND a.invalidated_at IS NULL`, p.id, examples["result"])
	checkAttemptRows(t, db.ctx, db.pool, `WITH runs AS (
		SELECT p.*, p.id=a.credited_attempt_id AS credited,
			extract(epoch FROM p.finished_at-p.started_at) seconds
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		WHERE a.id=$1 AND a.status='completed' AND a.invalidated_at IS NULL AND p.status='completed'
	) SELECT count(*)=2 AND count(*) FILTER (WHERE attempt_number>1)=1
		AND 100.0*count(*) FILTER (WHERE is_passed)/nullif(count(is_passed),0)=50
		AND avg(score_percent)=50 AND avg(seconds)=5 AND sum(seconds)=10
		AND max(score_percent) FILTER (WHERE attempt_number=2)-max(score_percent) FILTER (WHERE attempt_number=1)=-100
		AND (SELECT count(*)=2 AND count(*) FILTER (WHERE r.credited)=1
			FROM runs r JOIN test_assignment_answers b ON b.attempt_id=r.id)
		FROM runs`, p.id)
	card := c.card(t, p.id)
	if card.TestName != e.card.TestName || card.ResultPolicy != e.card.ResultPolicy ||
		card.AttemptsStarted != e.card.AttemptsStarted || card.CreditedAttemptNumber != e.card.CreditedAttemptNumber ||
		card.ScorePercent != e.card.ScorePercent || card.DurationSeconds != e.card.DurationSeconds {
		t.Fatal("результат «Меры длины» отличается от test-result card")
	}
	checkAnalyticsViews(t, db.ctx, db.pool)
	before := preservedOnInvalidate(t, db.ctx, db.pool, p.id)
	w := c.requestWithKey(db.ctx, "POST", testResultsPath+"/"+p.id+"/invalidate", e.invalidate, resultREADMEKey)
	checkAssignmentChange(t, w, p.id, e.confirmation.Revision)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=1 AND count(a.invalidated_at)=1
		AND count(r.id)=0 AND count(p.id)=0 AND count(b.id)=0
		FROM test_assignments a LEFT JOIN v_test_results r ON r.id=a.id
		LEFT JOIN test_assignment_attempts p ON p.assignment_id=r.id AND p.status='completed'
		LEFT JOIN test_assignment_answers b ON b.attempt_id=p.id
		WHERE a.id=$1 AND a.status='completed'`, p.id)
	if preservedOnInvalidate(t, db.ctx, db.pool, p.id) != before {
		t.Fatal("после аннулирования изменились попытки или ответы")
	}
	checkAnalyticsViews(t, db.ctx, db.pool)
}

// Пример 12. События считаются отдельно от единственной выдачи вопроса.
func testAnalyticsEvents(t *testing.T, db portalPlayDB, c resultReader) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	for _, answer := range []string{wrongChoice, rightChoice} {
		p.send(t, moveStep(2, answer))
		p.send(t, moveStep(1, "null"))
	}
	p.send(t, finishStep("null"))
	item := first.State.Question.ItemID
	checkAttemptRows(t, db.ctx, db.pool, `WITH issued AS (
		SELECT b.id,b.answer FROM test_assignments a
		JOIN test_assignment_answers b ON b.attempt_id=a.credited_attempt_id
		WHERE a.id=$1 AND a.status='completed' AND a.invalidated_at IS NULL AND b.item_id=$2
	) SELECT count(*)=1 AND count(answer)=0 AND count(*) FILTER (WHERE answer IS NULL)=1
		AND (SELECT array_agg(event_type ORDER BY sequence_number)=ARRAY['submitted','submitted','cleared']
			FROM test_answer_attempts WHERE assignment_answer_id IN (SELECT id FROM issued))
		FROM issued`, p.id, item)
	events := c.events(t, eventPath(p.id, first.AttemptID, item), 3, 3)
	for i, kind := range []string{"submitted", "submitted", "cleared"} {
		if events[i].EventType != kind || events[i].SequenceNumber != int64(i+1) {
			t.Fatalf("событие %d протокола не совпадает с историей в БД", i+1)
		}
	}
}

// Примеры 4, 8 и 15. Одного верного ответа в каждой из трёх публикаций
// достаточно, чтобы получить 8/10, 10/20 и 7,4999/10 без правки итогов.
func testAnalyticsScores(t *testing.T, db portalPlayDB) []string {
	var ids []string
	f := newPortalReader(t, db.ctx, db.pool)
	for i, points := range [][]testNumber{{"8", "1", "1"}, {"10", "5", "5"}, {"7.4999", "1.5", "1.0001"}} {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		threshold := testNumber("75")
		s.Test.PassingPercent, s.Test.Data.RequireAllSections = &threshold, false
		s.Test.Revision += int64(i)
		for j, cost := range points {
			item := &s.Sections[0].Items[j]
			item.Points, item.EffectivePoints, item.PointsSource = &cost, questionPoints(cost), "test"
		}
		v := f.publish(t, s, i+1)
		ids = append(ids, v.ID)
		startResultPlayer(t, f, v, f.now).send(t, finishStep(rightChoice))
	}
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=2 AND avg(p.score_percent)=65
		AND 100*sum(p.score)/sum(p.max_score)=60
		AND count(*) FILTER (WHERE p.score=8 AND p.max_score=10)=1
		AND count(*) FILTER (WHERE p.score=10 AND p.max_score=20)=1
		FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
		JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		WHERE a.test_id=$1 AND a.status='completed' AND a.invalidated_at IS NULL AND v.version IN (1,2)`, f.testID)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=1 AND avg(100*score/max_score)=74.999
		AND avg(score_percent)=75 AND 100.0*count(*) FILTER (WHERE is_passed)/nullif(count(is_passed),0)=0
		FROM v_test_results WHERE test_id=$1 AND version=3`, f.testID)

	v := f.publish(t, analyticsDiagnostic(t), 4)
	for range 3 {
		startResultPlayer(t, f, v, f.now).send(t, finishStep(rightChoice))
	}
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=3 AND count(*) FILTER (WHERE is_diagnostic)=3
		AND count(is_passed)=0 AND 100.0*count(*) FILTER (WHERE is_passed)/nullif(count(is_passed),0) IS NULL
		FROM v_test_results WHERE test_version_id=$1`, v.ID)
	return append(ids, v.ID)
}

// Примеры 5 и 13. Смена основной должности между запуском и завершением.
// После повторной выдачи участник входит в обе группы, но в общий итог один раз.
func testAnalyticsTransfer(t *testing.T, db portalPlayDB) string {
	p := db.player(t, analyticsSingle(t))
	f := p.portalReadFixture
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Производство')")
	a := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('А',$1)", org)
	b := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Б',$1)", org)
	const position = `INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Инженер',$1,$2)`
	f.insert(t, position, a, f.owner)
	first := assignmentAccepted(t, selfPost(t, p.client, p.testID, p.testID, 1)(db.ctx))
	p.open(t, first.AssignmentID)
	p.send(t, attemptCommand{action: startAttempt})
	next := f.insert(t, position, b, f.owner)
	f.exec(t, "UPDATE collaborators SET main_position_id=$1 WHERE id=$2", next, f.owner)
	p.send(t, finishStep(rightChoice))

	s := analyticsSingle(t)
	s.Test.Revision++
	s.Test.Name = "Повторная аттестация"
	item := &s.Sections[0].Items[0]
	item.QuestionRevision++
	item.Question.Revision = item.QuestionRevision
	item.Question.Content = ptr("Новая редакция")
	v := f.publish(t, s, 2)
	in := assignmentReassignInput{Revision: p.out.Revision, assignmentVersion: assignmentVersion{v.ID, 2}}
	again := assignmentAccepted(t, assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, in)(db.ctx))
	p.open(t, again.AssignmentID)
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, finishStep(rightChoice))
	checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=2 AND count(r.id)=2
		AND count(DISTINCT r.collaborator_id)=1 AND count(DISTINCT r.subdivision_id)=2
		AND count(*) FILTER (WHERE a.id=$2 AND a.source_type='self' AND r.subdivision_id=$3 AND r.version=1)=1
		AND count(*) FILTER (WHERE a.previous_assignment_id=$2 AND r.subdivision_id=$4 AND r.version=2
			AND o.action='reassign')=1
		FROM test_assignments a LEFT JOIN v_test_results r ON r.id=a.id
		JOIN test_assignment_operations o ON o.id=a.creation_operation_id WHERE a.test_id=$1`,
		f.testID, first.AssignmentID, a, b)

	for i := range 8 {
		peer := analyticsPeer(t, f, i)
		peer.insert(t, position, b, peer.owner)
		startResultPlayer(t, peer, v, f.now).send(t, finishStep(wrongChoice))
	}
	checkAttemptRows(t, db.ctx, db.pool, `WITH results AS (
		SELECT a.subdivision_id, a.collaborator_id, p.is_passed
		FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		WHERE a.test_id=$1 AND a.status='completed' AND a.invalidated_at IS NULL
	) SELECT count(is_passed)=10 AND count(DISTINCT collaborator_id)=9
		AND count(*) FILTER (WHERE subdivision_id=$2)=1 AND count(*) FILTER (WHERE subdivision_id=$3)=9
		AND count(*) FILTER (WHERE subdivision_id=$2 AND is_passed)=1
		AND count(*) FILTER (WHERE subdivision_id=$3 AND is_passed)=1
		AND 100.0*count(*) FILTER (WHERE is_passed)/count(is_passed)=20 FROM results`, f.testID, a, b)
	return f.testID
}

// Примеры 6, 7 и 9. Сравниваем одни и те же сроки до и после обработки.
// Границы запуска задаём явно, без ожидания таймеров.
func testAnalyticsDeadlines(t *testing.T, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	start, due := f.now.Add(-2*time.Minute), f.now.Add(-time.Minute)
	s := analyticsSingle(t)
	s.Test.Data.DeadlinePolicy = "hard"
	v := f.publish(t, s, 1)
	late := f.assign(t, v, start)
	late.setWindow(t, db.ctx, db.pool, start, due, nil)
	checkOverdue := func(status string) {
		t.Helper()
		checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=1 AND bool_and(status=$3 AND started_at IS NULL)
			FROM test_assignments WHERE id=$1 AND (status='expired' OR (status='assigned' AND due_at<=$2))`,
			late.id, due, status)
	}
	before := publishedHistory(t, db.ctx, db.pool, v)
	checkOverdue("assigned")
	client := scheduleClient{db.admin, db.ctx}
	if card := client.card(t, late.id); card.Status != "assigned" || card.CanStart || card.Availability != "window_closed" {
		t.Fatal("просроченное назначение осталось доступным для запуска")
	}
	if publishedHistory(t, db.ctx, db.pool, v) != before {
		t.Fatal("чтение просроченного назначения изменило его до обработки срока")
	}
	store := pgAttemptStore{pool: db.pool, now: func() time.Time { return due }}
	if _, err := store.state(db.ctx, late.owner, late.id); err != nil {
		t.Fatal(err)
	}
	checkOverdue("expired")

	s.Test.Data.DeadlinePolicy = "soft"
	s.Sections[0].TimeLimitSeconds = nil
	limit := 1200
	soft := f.assign(t, f.publish(t, s, 2), start)
	soft.setWindow(t, db.ctx, db.pool, start, due, &limit)
	store.now = func() time.Time { return start }
	if _, err := store.start(db.ctx, soft.owner, soft.id, answerID1, soft.revision); err != nil {
		t.Fatal(err)
	}
	card := client.card(t, soft.id)
	if !card.CanContinue || card.Availability != "in_progress" {
		t.Fatal("таймер попытки ещё действует, но продолжение по soft недоступно")
	}
	checkAttemptRows(t, db.ctx, db.pool, `WITH overdue AS (
		SELECT v.data #>> '{test,data,deadline_policy}'='soft' AND p.expires_at>$2 AS continuing
		FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
		JOIN test_assignment_attempts p ON p.assignment_id=a.id AND p.status='in_progress'
		WHERE a.id=$1 AND a.status='in_progress' AND a.effective_due_at<=$2 AND p.started_at<a.effective_due_at
	) SELECT count(*)=1 AND count(*) FILTER (WHERE continuing)=1
		AND count(*) FILTER (WHERE NOT continuing)=0 FROM overdue`, soft.id, card.ServerTime)

	s.Test.Data.DeadlinePolicy = "require_full_time"
	full := f.assign(t, f.publish(t, s, 3), start)
	end := f.now.Add(time.Duration(limit) * time.Second)
	full.setWindow(t, db.ctx, db.pool, start, end, &limit)
	closed, problem := storedAttemptStartBefore(&end, s.Test.Data.DeadlinePolicy, &limit)
	if problem != nil || !closed.Equal(f.now.Add(time.Microsecond)) {
		t.Fatalf("неверная граница полного времени %v: %v", closed, problem)
	}
	for _, tc := range []struct {
		at           time.Time
		availability string
	}{{f.now, "available"}, {closed, "window_closed"}} {
		var row assignmentReadRow
		var enoughTime bool
		err := db.pool.QueryRow(db.ctx, `SELECT status, available_from, due_at, time_limit_seconds,
			due_at-$2::timestamptz>=time_limit_seconds*interval '1 second'
			FROM test_assignments WHERE id=$1 AND status='assigned' AND due_at>$2`, full.id, tc.at).
			Scan(&row.Status, &row.AvailableFrom, &row.DueAt, &row.TimeLimitSeconds, &enoughTime)
		if err != nil {
			t.Fatal(err)
		}
		row.fillProgress(s, tc.at)
		if enoughTime != (tc.availability == "available") || row.CanStart != enoughTime || row.Availability != tc.availability {
			t.Fatalf("при %v окно полного времени рассчитано неверно: %+v", tc.at, row.assignmentProgress)
		}
	}
	full.checkUnstarted(t, db.ctx, db.pool)
}

// Пример 10. startResultPlayer выдаёт назначение за час до запуска.
// Первые четыре выдачи приходятся на последний час декабря, а первое
// завершение ровно на включённую левую границу январского интервала.
func testAnalyticsPeriods(t *testing.T, db portalPlayDB) string {
	f := newPortalReader(t, db.ctx, db.pool)
	s := storedSnapshot(t, 2)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	v := f.publish(t, s, 1)
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range 12 {
		peer := analyticsPeer(t, f, i)
		if i >= 6 {
			peer.assign(t, v, jan.Add(-24*time.Hour))
			continue
		}
		at := jan.Add(time.Duration(i) * time.Minute)
		if i >= 4 {
			at = at.Add(24 * time.Hour)
		}
		startResultPlayer(t, peer, v, at).send(t, finishStep(rightChoice))
	}
	checkAttemptRows(t, db.ctx, db.pool, `WITH dates AS (
		SELECT assigned_at>=$2 AND assigned_at<$3 AS december,
			status='completed' AND finished_at>=$3 AND finished_at<$4 AS january,
			status FROM test_assignments WHERE test_version_id=$1
	) SELECT count(*)=12 AND count(*) FILTER (WHERE december)=10
		AND count(*) FILTER (WHERE january)=6 AND count(*) FILTER (WHERE december AND january)=4
		AND 100.0*count(*) FILTER (WHERE december AND status='completed')
			/nullif(count(*) FILTER (WHERE december AND status<>'cancelled'),0)=40
		FROM dates`, v.ID, jan.AddDate(0, -1, 0), jan, jan.AddDate(0, 1, 0))
	return f.testID
}
