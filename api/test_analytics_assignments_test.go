package main

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsAssignments(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	results, db := resultClients(t, ctx, pool)
	client := analyticsClient{results.questionAdmin, ctx}
	client.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Lifecycle", func(t *testing.T) {
		in := assignmentReport(testAnalyticsLifecycle(t, db, results))
		history := assignmentRaces{ctx: ctx, pool: pool}
		before := history.history(t)
		page := client.page(t, in, 9)
		if page.Total != 5 || len(page.Totals) != len(assignmentMetrics) {
			t.Fatalf("получено групп %d, показателей %d", page.Total, len(page.Totals))
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"assigned": 9, "recipients": 9, "primary": 2, "reassigned": 0, "unknown_issuance": 7,
			"self_assigned": 0, "bulk_assigned": 2, "bulk_operations": 1, "started": 7, "not_started": 1,
			"active": 1, "between_attempts": 1, "in_progress": 2, "completed": 4, "cancelled": 1,
			"expired": 1, "open": 3, "unfinished": 4, "waiting_start": 0, "can_start": 1,
			"can_continue": 1, "waiting_next_attempt": 1, "can_start_next_attempt": 0, "window_closed": 0,
			"overdue_unstarted": 1, "after_due": 0, "soft_continuations": 0, "pending_expiration": 0,
			"missed_deadline": 1, "completed_after_due": 0,
		})
		checkAnalyticsRate(t, page.Totals, "started_rate", 6, 8, "75")
		checkAnalyticsRate(t, page.Totals, "completed_rate", 4, 8, "50")
		checkAnalyticsRate(t, page.Totals, "unfinished_rate", 4, 8, "50")
		checkAnalyticsRate(t, page.Totals, "cancelled_rate", 1, 9, "11.1111111111111111")
		checkAnalyticsRate(t, page.Totals, "reassigned_rate", 0, 2, "0")
		checkAnalyticsRate(t, page.Totals, "missed_deadline_rate", 1, 1, "100")
		if findAnalyticsMetric(t, page.Totals, "reassigned_rate").Excluded != 7 ||
			findAnalyticsMetric(t, page.Totals, "completed_rate").Excluded != 1 ||
			findAnalyticsMetric(t, page.Totals, "missed_deadline_rate").Excluded != 8 ||
			!slices.Contains(page.Excluded, analyticsExclusion{"unknown_issuance", 7}) {
			t.Fatalf("не показаны исключения из знаменателей: %+v", page.Excluded)
		}

		// Каждое состояние берём из справочника Admin. Группировка по
		// доступности не должна менять сохранённые статусы или редакции.
		admin := scheduleClient{db.admin, ctx}
		counts := map[string]int{}
		for _, a := range admin.page(t, "test_id="+in.Filters.TestIDs[0], 9, 9) {
			counts[a.Availability]++
		}
		in.GroupBy = "availability"
		page = client.page(t, in, 9)
		if int(page.Total) != len(counts) {
			t.Fatalf("групп %d, в справочнике %v", page.Total, counts)
		}
		for _, item := range page.Items {
			checkAnalyticsCounts(t, item.Metrics, map[analyticsMetricID]int{"assigned": counts[item.Selection.Value]})
		}
		in.Filters.Availability = []string{"waiting_next_attempt", "in_progress", "completed"}
		in.Sort, in.Limit = &analyticsSort{"assigned", "desc"}, 1
		for i, want := range []string{"completed", "in_progress", "waiting_next_attempt", ""} {
			in.Offset = i
			page = client.page(t, in, 6)
			if page.Total != 3 || want == "" && len(page.Items) != 0 ||
				want != "" && (len(page.Items) != 1 || page.Items[0].Selection.Value != want) {
				t.Fatalf("неверная страница %d, ожидалась группа %q", i, want)
			}
			checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"in_progress": 2, "waiting_next_attempt": 1})
			if slices.ContainsFunc(page.Totals, func(m analyticsMetric) bool { return m.ID == "completed_rate" }) {
				t.Fatal("показана общая доля после отбора по доступности")
			}
		}
		if history.history(t) != before {
			t.Fatal("отчёт изменил историю назначений")
		}
	})
	t.Run("Issuance", func(t *testing.T) { testAnalyticsIssuance(t, db, client) })
	t.Run("LegacyAndSelf", func(t *testing.T) {
		p := db.player(t, analyticsSingle(t))
		f := bulkFixture{p.recipientFixture, db.admin, assignmentPreviewInput{TestID: p.testID, assignmentVersion: p.version}}
		previous := f.legacy(t, p.owner)
		p.exec(t, `UPDATE test_assignments SET status='expired', finished_at=now(), finish_reason='deadline' WHERE id=$1`, previous)
		p.publish(t, analyticsSingle(t), 2)
		assignmentAccepted(t, selfPost(t, p.client, p.testID, p.testID, 2)(ctx))
		in := assignmentReport(p.testID)
		in.GroupBy, in.Sort = "source_type", &analyticsSort{"reassigned_rate", "desc"}
		page := client.page(t, in, 2)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"primary": 0, "unknown_issuance": 1, "reassigned": 1, "self_assigned": 1,
			"overdue_unstarted": 1, "missed_deadline": 1, "recipients": 1,
		})
		checkAnalyticsRate(t, page.Totals, "reassigned_rate", 1, 1, "100")
		checkAnalyticsRate(t, page.Totals, "missed_deadline_rate", 0, 0, "")
		if page.Total != 2 || page.Items[1].Selection.Value != "api" {
			t.Fatal("неизвестная доля должна оставаться в конце списка")
		}
		in.Sort.Direction = "asc"
		if client.page(t, in, 2).Items[1].Selection.Value != "api" {
			t.Fatal("неизвестная доля отсортирована как ноль")
		}
	})
	t.Run("Events", func(t *testing.T) { testAssignmentEventPeriod(t, client, pool) })
	t.Run("Deadlines", func(t *testing.T) { testAssignmentDeadlinesReport(t, db, client) })
	t.Run("Versions", func(t *testing.T) { testAssignmentReportVersions(t, db, client) })
	t.Run("Empty", func(t *testing.T) {
		page := client.page(t, assignmentReport(answerID1), 0)
		for _, id := range assignmentMetrics {
			if id.isRatio() {
				checkAnalyticsRate(t, page.Totals, id, 0, 0, "")
			} else {
				checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{id: 0})
			}
		}
	})
}

func assignmentReport(testID string) analyticsRequest {
	in := analyticsReportRequest(analyticsAssignments)
	in.Filters.TestIDs = []string{testID}
	return in
}

func findAnalyticsMetric(t *testing.T, metrics []analyticsMetric, id analyticsMetricID) analyticsMetric {
	t.Helper()
	for _, m := range metrics {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("нет показателя %s", id)
	return analyticsMetric{}
}

func checkAnalyticsCounts(t *testing.T, metrics []analyticsMetric, counts map[analyticsMetricID]int) {
	t.Helper()
	for id, n := range counts {
		m := findAnalyticsMetric(t, metrics, id)
		if m.Unit != "count" || m.Value == nil || string(*m.Value) != strconv.Itoa(n) ||
			m.Basis == "" || !slices.Equal(m.DetailParts, []string{"records"}) {
			t.Errorf("ожидалось %s=%d, получено %s", id, n, builderJSON(t, m))
		}
	}
}

func checkAnalyticsRate(t *testing.T, metrics []analyticsMetric, id analyticsMetricID, num, den int, value string) {
	t.Helper()
	m := findAnalyticsMetric(t, metrics, id)
	if m.Unit != "percent" || m.Numerator == nil || string(*m.Numerator) != strconv.Itoa(num) ||
		m.Denominator == nil || string(*m.Denominator) != strconv.Itoa(den) || m.SampleSize != int64(den) ||
		!slices.Equal(m.DetailParts, []string{"numerator", "denominator"}) || (m.Value == nil) != (den == 0) ||
		m.Value != nil && string(*m.Value) != value {
		t.Errorf("ожидалось %s для %d/%d, получено %s", value, num, den, builderJSON(t, m))
	}
}

func testAnalyticsIssuance(t *testing.T, db portalPlayDB, c analyticsClient) {
	p := db.player(t, analyticsSingle(t))
	first := assignmentAccepted(t, selfPost(t, p.client, p.testID, p.testID, 1)(db.ctx))
	p.open(t, first.AssignmentID)
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, finishStep(rightChoice))

	bulk := bulkFixture{p.recipientFixture, db.admin, assignmentPreviewInput{TestID: p.testID, assignmentVersion: p.version}}
	bulk.in.CollaboratorIDs, bulk.in.IncludeReassignments = []string{p.owner, bulk.person(t)}, true
	from := p.now.Add(time.Hour)
	bulk.in.AvailableFrom = &from
	op := questionResult[assignmentBulkResult](t, bulk.confirm(t, bulk.request(bulk.preview(t, "")))(db.ctx), 201)
	in := assignmentReport(p.testID)
	in.GroupBy, in.Sort = "issuance", &analyticsSort{"reassigned_rate", "desc"}
	page := c.page(t, in, 3)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
		"recipients": 2, "self_assigned": 1, "bulk_assigned": 2, "bulk_operations": 1, "primary": 2, "reassigned": 1, "waiting_start": 2,
	})
	if page.Total != 2 || page.Items[0].Selection.Value != "repeat" {
		t.Fatal("повторная массовая выдача не отделена от первичной")
	}
	checkAnalyticsRate(t, page.Items[0].Metrics, "reassigned_rate", 1, 1, "100")
	in.Filters.CreationOperationIDs = []string{op.OperationID}
	checkAnalyticsRate(t, c.page(t, in, 2).Totals, "reassigned_rate", 1, 2, "50")
	admin := scheduleClient{db.admin, db.ctx}
	in.Filters.Availability = []string{admin.page(t, "operation_id="+op.OperationID, 2, 2)[0].Availability}
	checkAnalyticsCounts(t, c.page(t, in, 2).Totals, map[analyticsMetricID]int{"waiting_start": 2})
	in.Filters.CreationActions = []string{"self_assign"}
	c.page(t, in, 0)
}

// В этом запросе заменяем только момент T в снимке. Это позволяет проверить
// соседние микросекунды по одним и тем же строкам без ожидания реальных часов.
func assignmentMetricsAt(t *testing.T, db portalPlayDB, testID string, at time.Time) []analyticsMetric {
	t.Helper()
	in := assignmentReport(testID)
	in.GroupBy, in.Limit = "availability", 50
	var out analyticsResponse[analyticsGroup]
	err := newAnalyticsReader(newAssignmentStore(db.pool)).read(db.ctx, func(ctx context.Context, s analyticsSnapshot) error {
		s.at = at
		return s.assignmentReport(ctx, in, &out)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.Totals
}

func testAssignmentDeadlinesReport(t *testing.T, db portalPlayDB, c analyticsClient) {
	admin := scheduleClient{db.admin, db.ctx}
	f := newPortalReader(t, db.ctx, db.pool)
	f.exec(t, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')")
	start, due := f.now.Add(-10*time.Minute), f.now.Add(-5*time.Minute)
	const tick = time.Microsecond
	t.Run("BeforeStart", func(t *testing.T) {
		s := analyticsSingle(t)
		s.Test.Data.DeadlinePolicy = "require_full_time"
		v := f.publish(t, s, 1)
		a := f.assign(t, v, start)
		limit := 120
		a.setWindow(t, db.ctx, db.pool, start, due, &limit)
		last := due.Add(-2 * time.Minute)
		checkAnalyticsCounts(t, assignmentMetricsAt(t, db, f.testID, last), map[analyticsMetricID]int{
			"can_start": 1, "window_closed": 0, "overdue_unstarted": 0,
		})
		checkAnalyticsCounts(t, assignmentMetricsAt(t, db, f.testID, last.Add(tick)), map[analyticsMetricID]int{
			"can_start": 0, "window_closed": 1, "pending_expiration": 0, "overdue_unstarted": 0, "missed_deadline": 0,
		})
		late := assignmentMetricsAt(t, db, f.testID, due)
		checkAnalyticsCounts(t, late, map[analyticsMetricID]int{
			"not_started": 1, "expired": 0, "window_closed": 0, "pending_expiration": 1, "overdue_unstarted": 1, "missed_deadline": 1,
		})
		in := assignmentReport(f.testID)
		in.Filters.Availability = []string{admin.card(t, a.id).Availability}
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"pending_expiration": 1})
		a.checkUnstarted(t, db.ctx, db.pool)
		store := pgAttemptStore{pool: db.pool, now: func() time.Time { return due }}
		if _, err := store.state(db.ctx, a.owner, a.id); err != nil {
			t.Fatal(err)
		}
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{
			"not_started": 0, "expired": 1, "window_closed": 0, "pending_expiration": 0, "overdue_unstarted": 1, "missed_deadline": 1,
		})
	})
	for _, policy := range []string{"hard", "soft"} {
		t.Run(policy, func(t *testing.T) {
			s := analyticsSingle(t)
			s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = policy, nil
			p := admin.start(t, db.pool, s, start, due, 1200)
			in := assignmentReport(s.Test.ID)
			history := assignmentRaces{ctx: db.ctx, pool: db.pool}
			before := history.history(t)
			checkAnalyticsCounts(t, assignmentMetricsAt(t, db, s.Test.ID, due.Add(-tick)), map[analyticsMetricID]int{
				"after_due": 0, "can_continue": 1, "missed_deadline": 0, "pending_expiration": 0,
			})
			continuing, missed := 0, 1
			if policy == "soft" {
				continuing, missed = 1, 0
			}
			atDue := assignmentMetricsAt(t, db, s.Test.ID, due)
			want := map[analyticsMetricID]int{
				"active": 1, "after_due": 1, "can_continue": continuing, "soft_continuations": continuing,
				"pending_expiration": missed, "missed_deadline": missed, "window_closed": 0,
			}
			checkAnalyticsCounts(t, atDue, want)
			checkAnalyticsRate(t, atDue, "missed_deadline_rate", missed, 1, strconv.Itoa(100*missed))
			in.Filters.Availability = []string{admin.card(t, p.id).Availability}
			in.Filters.AfterDue = analyticsPtr(true)
			checkAnalyticsCounts(t, c.page(t, in, 1).Totals, want)
			checkAnalyticsCounts(t, assignmentMetricsAt(t, db, s.Test.ID, start.Add(20*time.Minute)), map[analyticsMetricID]int{
				"active": 1, "can_continue": 0, "pending_expiration": 1, "missed_deadline": 1,
			})
			if history.history(t) != before {
				t.Fatal("чтение обработало истечение срока")
			}
			if policy == "hard" {
				if _, err := (pgAttemptStore{pool: db.pool}).state(db.ctx, p.owner, p.id); err != nil {
					t.Fatal(err)
				}
			} else {
				p.finish(t, due.Add(tick).Sub(attemptStartTime), p.request(finishStep(rightChoice)))
			}
			page := c.page(t, assignmentReport(s.Test.ID), 1)
			checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
				"completed": 1, "completed_after_due": continuing, "missed_deadline": 0, "pending_expiration": 0,
			})
			checkAnalyticsRate(t, page.Totals, "missed_deadline_rate", 0, 1, "0")
		})
	}
	t.Run("AttemptTimer", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "hard", nil
		p := admin.start(t, db.pool, s, start, f.now.Add(time.Hour), 60)
		in := assignmentReport(s.Test.ID)
		in.Filters.Availability = []string{admin.card(t, p.id).Availability}
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{
			"active": 1, "after_due": 0, "can_continue": 0, "window_closed": 0, "pending_expiration": 0, "missed_deadline": 0,
		})
	})
	t.Run("EffectiveDeadline", func(t *testing.T) {
		// Назначенный срок ещё впереди, но период публикации уже истёк.
		s := analyticsSingle(t)
		s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "hard", nil
		s.Test.CompletionPeriodDays = analyticsPtr(1)
		p := admin.start(t, db.pool, s, f.now.Add(-25*time.Hour), f.now.Add(time.Hour), 100000)
		card := admin.card(t, p.id)
		if card.CanContinue || !card.DueAt.After(card.ServerTime) || !card.EffectiveDueAt.Before(card.ServerTime) {
			t.Fatal("не воспроизведено ограничение срока периодом публикации")
		}
		in := assignmentReport(s.Test.ID)
		page := c.page(t, in, 1)
		checkAnalyticsRate(t, page.Totals, "missed_deadline_rate", 1, 1, "100")
		in.Filters.AfterDue = analyticsPtr(true)
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{
			"after_due": 1, "missed_deadline": 1, "pending_expiration": 1, "overdue_unstarted": 0,
		})
	})
	t.Run("NextAndExtension", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "require_full_time", nil
		s.Test.Data.Attempts.IntervalSeconds = 120
		oldDue := f.now.Add(30 * time.Minute)
		p := admin.start(t, db.pool, s, start, oldDue, 1200)
		finish := start.Add(time.Second)
		p.out = p.finish(t, finish.Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
		next := finish.Add(2 * time.Minute)
		last := oldDue.Add(-20 * time.Minute)
		for _, tc := range []struct {
			at                     time.Time
			waiting, ready, closed int
		}{{next.Add(-tick), 1, 0, 0}, {next, 0, 1, 0}, {last, 0, 1, 0}, {last.Add(tick), 0, 0, 1}} {
			checkAnalyticsCounts(t, assignmentMetricsAt(t, db, s.Test.ID, tc.at), map[analyticsMetricID]int{
				"between_attempts": 1, "waiting_next_attempt": tc.waiting, "can_start_next_attempt": tc.ready,
				"window_closed": tc.closed, "pending_expiration": tc.closed, "after_due": 0, "missed_deadline": 0,
			})
		}
		in := &assignmentExtendInput{p.out.revision, oldDue.Add(time.Hour)}
		checkAssignmentChange(t, admin.send(t, p.id, "analytics", in), p.id, in.Revision+1)
		request := assignmentReport(s.Test.ID)
		request.Filters.Availability = []string{admin.card(t, p.id).Availability}
		checkAnalyticsCounts(t, c.page(t, request, 1).Totals, map[analyticsMetricID]int{"can_start_next_attempt": 1})
		checkAnalyticsCounts(t, assignmentMetricsAt(t, db, s.Test.ID, oldDue), map[analyticsMetricID]int{
			"can_start_next_attempt": 1, "window_closed": 0, "after_due": 0, "missed_deadline": 0,
		})
		checkAttemptRows(t, db.ctx, db.pool, `SELECT a.effective_due_at=$2 AND p.effective_due_at=$3 AND a.revision=$4
			FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
			p.id, in.DueAt, oldDue, in.Revision+1)
	})
}

func testAssignmentReportVersions(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	v := f.publish(t, s, 1)
	f.exec(t, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assigned_by,assignment_key)
		SELECT test_id,id,$2,'manual','manual',published_by,n::text FROM test_versions
		CROSS JOIN generate_series(1,301) n WHERE id=$1`, v.ID, f.owner)
	s.Test.Data.DeadlinePolicy = "unknown"
	bad := f.assign(t, f.publish(t, s, 2), f.now)
	in := assignmentReport(f.testID)
	in.Filters.TestVersionIDs = []string{v.ID}
	in.GroupBy = "availability"
	page := c.page(t, in, 301)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"recipients": 1, "can_start": 301})
	in.Filters.TestVersionIDs = nil
	w := c.request(db.ctx, "POST", analyticsReportPath, builderJSON(t, in))
	checkQuestionHTTPError(t, w, 500, analyticsInvalidData, "")
	bad.checkUnstarted(t, db.ctx, db.pool)
}

func testAssignmentEventPeriod(t *testing.T, c analyticsClient, pool *pgxpool.Pool) {
	f := newPortalReader(t, c.ctx, pool)
	v := f.publish(t, analyticsSingle(t), 1)
	in := assignmentReport(f.testID)
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	in.Period = &analyticsPeriod{"event", start, start.AddDate(0, 1, 0)}
	for i := 0; i < 6; i++ {
		// Четыре выдачи в декабре, две в январе. Все завершения в январе.
		at := start.Add(time.Duration(i) * 15 * time.Minute)
		startResultPlayer(t, f, v, at).send(t, finishStep(rightChoice))
	}
	expired := analyticsPeer(t, f, 0).assign(t, v, start.Add(-time.Hour))
	expired.setWindow(t, c.ctx, pool, start.Add(-time.Hour), start, nil)
	if _, err := (pgAttemptStore{pool: pool}).state(c.ctx, expired.owner, expired.id); err != nil {
		t.Fatal(err)
	}
	page := c.page(t, in, 2)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"completed": 6, "expired": 1, "recipients": 1, "started": 2})
	for id, basis := range map[analyticsMetricID]string{"assigned": "assigned_at", "completed": "finished_at", "expired": "due_at"} {
		if findAnalyticsMetric(t, page.Totals, id).Basis != basis {
			t.Errorf("неверное основание для %s", id)
		}
	}
	for _, group := range page.Items {
		in.Selection = &group.Selection
		for id, count := range map[analyticsMetricID]int64{"completed": 6, "expired": 1} {
			d := c.details(t, in, id, "records")
			if group.Selection.Value != string(id) {
				count = 0
			}
			if d.Total != count || *d.Metric.Value != *analyticsInteger(count) {
				t.Errorf("группа %s, %s: ожидалось %d, получено %d", group.Selection.Value, id, count, d.Total)
			}
		}
	}
	in.Selection, in.Period.Basis = nil, "assigned_at"
	checkAnalyticsCounts(t, c.page(t, in, 2).Totals, map[analyticsMetricID]int{"completed": 2, "expired": 0})
}
