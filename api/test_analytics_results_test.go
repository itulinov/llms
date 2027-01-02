package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func resultReportRequest(id string) analyticsRequest {
	in := analyticsReportRequest(analyticsResults)
	in.Filters.TestIDs = []string{id}
	return in
}

func checkResultValues(t *testing.T, metrics []analyticsMetric, sample int64, unit string, values map[analyticsMetricID]string) {
	t.Helper()
	for id, want := range values {
		m := findAnalyticsMetric(t, metrics, id)
		if m.Unit != unit || m.SampleSize != sample || m.Basis == "" ||
			(m.Value == nil) != (want == "") || m.Value != nil && string(*m.Value) != want {
			t.Errorf("ожидалось %s=%q для %d результатов, получено %s", id, want, sample, builderJSON(t, m))
		}
	}
}

func checkHiddenRate(t *testing.T, page analyticsResponse[analyticsGroup], id analyticsMetricID) {
	t.Helper()
	if len(page.Warnings) == 0 || slices.ContainsFunc(page.Totals, func(m analyticsMetric) bool { return m.ID == id }) {
		t.Fatalf("после фильтрации доля %s должна быть скрыта с пояснением", id)
	}
	for _, g := range page.Items {
		if slices.ContainsFunc(g.Metrics, func(m analyticsMetric) bool { return m.ID == id }) {
			t.Fatalf("в группе %q осталась доля %s", g.Label, id)
		}
	}
}

func testAnalyticsResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	results, db := resultClients(t, ctx, pool)
	c := analyticsClient{results.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		in := resultReportRequest(answerID1)
		page := c.page(t, in, 0)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"participants": 0, "graded": 0, "invalidated": 0})
		for _, id := range []analyticsMetricID{"passed_rate", "failed_rate", "diagnostic_rate", "invalidated_rate"} {
			checkAnalyticsRate(t, page.Totals, id, 0, 0, "")
		}
		checkResultValues(t, page.Totals, 0, "percent", map[analyticsMetricID]string{
			"weighted_percent": "", "average_percent": "", "median_percent": "", "min_percent": "", "max_percent": "",
		})
		checkResultValues(t, page.Totals, 0, "points", map[analyticsMetricID]string{
			"average_score": "", "average_max_score": "", "min_score": "", "max_score": "",
		})
		checkResultValues(t, page.Totals, 0, "seconds", map[analyticsMetricID]string{
			"average_duration": "", "median_duration": "", "min_duration": "", "max_duration": "", "p90_duration": "",
			"total_duration": "", "attempts_duration": "", "calendar_duration": "",
		})
		in.GroupBy = "duration_bin"
		page = c.page(t, in, 0)
		if page.Total != 6 {
			t.Fatal("пустая гистограмма потеряла диапазоны")
		}
		for _, g := range page.Items {
			checkAnalyticsRate(t, g.Metrics, "duration_rate", 0, 0, "")
		}
	})
	t.Run("Lifecycle", func(t *testing.T) {
		in := resultReportRequest(testAnalyticsLifecycle(t, db, results))
		history := assignmentRaces{ctx: ctx, pool: pool}
		before := history.history(t)
		page := c.page(t, in, 3)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"participants": 3, "passed": 1, "failed": 1, "diagnostic": 1, "invalidated": 1,
			"current": 3, "expired_results": 0,
		})
		checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 4, "25")
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "failed_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "diagnostic_rate", 1, 3, "33.3333333333333333")
		if findAnalyticsMetric(t, page.Totals, "passed_rate").Excluded != 1 ||
			!slices.Contains(page.Excluded, analyticsExclusion{"diagnostic", 1}) ||
			!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 1}) {
			t.Fatal("не указаны исключения диагностики и аннулирования")
		}
		in.Filters.Validity = "current"
		checkAnalyticsRate(t, c.page(t, in, 3).Totals, "invalidated_rate", 1, 4, "25")
		in.Filters.Validity = "invalidated"
		page = c.page(t, in, 1)
		checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 4, "25")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"passed": 1, "current": 0, "expired_results": 0})
		in.Filters.Outcomes = []string{"passed"}
		page = c.page(t, in, 1)
		checkHiddenRate(t, page, "passed_rate")
		checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 2, "50")
		in.Period.Basis = "invalidated_at"
		checkHiddenRate(t, c.page(t, in, 1), "invalidated_rate")
		if history.history(t) != before {
			t.Fatal("чтение отчёта изменило историю")
		}
	})
	t.Run("README", func(t *testing.T) {
		p := db.readmePlayer(t, false)
		in := resultReportRequest(p.testID)
		in.AttemptScope = "all_completed"
		in.Period.Basis = "event"
		in.Filters.QuestionTypes = []string{string(questionGapFill)}
		in.Filters.HasRetry = analyticsPtr(true)
		page := c.page(t, in, 1)
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 1, "100")
		checkResultValues(t, page.Totals, 1, "percent", map[analyticsMetricID]string{"average_percent": "100"})
		checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{
			"average_duration": "5", "total_duration": "5", "attempts_duration": "10", "calendar_duration": "70",
		})
		for _, m := range page.Totals {
			if m.Basis != "finished_at" {
				t.Fatalf("основание показателя %s: %s", m.ID, m.Basis)
			}
		}
		in.Filters.Credited = analyticsPtr(false)
		checkResultValues(t, c.page(t, in, 1).Totals, 1, "seconds", map[analyticsMetricID]string{"total_duration": "5", "attempts_duration": "10"})
		checkAssignmentChange(t, results.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		page = c.page(t, in, 0)
		checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 1, "100")
		in.Filters.Validity = "invalidated"
		checkResultValues(t, c.page(t, in, 1).Totals, 1, "seconds", map[analyticsMetricID]string{"attempts_duration": "10"})
	})
	t.Run("ValidityBoundary", func(t *testing.T) {
		// Передаём в запрос точное время границы, без ожидания и правок результата.
		f := newPortalReader(t, ctx, pool)
		s := analyticsSingle(t)
		s.Test.ResultValidityDays = analyticsPtr(1)
		p := startResultPlayer(t, f, f.publish(t, s, 1), f.now)
		p.send(t, finishStep(rightChoice))
		until := results.card(t, p.id).ValidUntil
		in := resultReportRequest(f.testID)
		in.GroupBy, in.Limit = "validity", 1
		reader := newAnalyticsReader(newAssignmentStore(pool))
		for _, tc := range []struct {
			at   time.Time
			want string
		}{{until.Add(-time.Microsecond), "current"}, {*until, "expired"}} {
			var page analyticsResponse[analyticsGroup]
			err := reader.read(ctx, func(ctx context.Context, snapshot analyticsSnapshot) error {
				snapshot.at = tc.at
				return snapshot.resultReport(ctx, in, &page)
			})
			if err != nil || len(page.Items) != 1 || page.Items[0].Selection.Value != tc.want {
				t.Fatalf("ожидалось состояние %s при %v, получено %v: %v", tc.want, tc.at, page.Items, err)
			}
			checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 1, "100")
		}
	})
	t.Run("Scores", func(t *testing.T) { testResultScores(t, db, c) })
	t.Run("Grades", func(t *testing.T) { testResultGrades(t, db, c) })
	t.Run("Durations", func(t *testing.T) { testResultDurations(t, db, c) })
	t.Run("Policies", func(t *testing.T) { testResultPolicies(t, db, c, results) })
}

func testResultScores(t *testing.T, db portalPlayDB, c analyticsClient) {
	ids := testAnalyticsScores(t, db)
	in := analyticsReportRequest(analyticsResults)
	in.Filters.TestVersionIDs = ids[:2]
	in.GroupBy = "max_score"
	page := c.page(t, in, 2)
	if len(page.Warnings) == 0 || page.Total != 2 || *page.Items[0].Selection.MaxScore != "10" || *page.Items[1].Selection.MaxScore != "20" {
		t.Fatal("нет распределения или предупреждения о разных максимумах")
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"participants": 1, "passed": 1, "failed": 1})
	checkResultValues(t, page.Totals, 2, "percent", map[analyticsMetricID]string{
		"average_percent": "65", "min_percent": "50", "max_percent": "80", "median_percent": "50", "weighted_percent": "60",
	})
	weighted := findAnalyticsMetric(t, page.Totals, "weighted_percent")
	if *weighted.Numerator != "18" || *weighted.Denominator != "30" {
		t.Fatal("нет точных сумм баллов")
	}
	checkResultValues(t, page.Totals, 2, "points", map[analyticsMetricID]string{
		"average_score": "9", "average_max_score": "15", "min_score": "8", "max_score": "10",
	})
	in.Filters.TestVersionIDs = ids[2:3]
	page = c.page(t, in, 1)
	checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 1, "0")
	checkResultValues(t, page.Totals, 1, "points", map[analyticsMetricID]string{"average_score": "7.4999"})
	checkResultValues(t, page.Totals, 1, "percent", map[analyticsMetricID]string{"average_percent": "75", "weighted_percent": "74.999"})
	in.Filters.TestVersionIDs = ids[3:]
	page = c.page(t, in, 3)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"diagnostic": 3, "participants": 1})
	checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 0, "")
	checkAnalyticsRate(t, page.Totals, "diagnostic_rate", 3, 3, "100")
	checkResultValues(t, page.Totals, 3, "percent", map[analyticsMetricID]string{"average_percent": "100"})

	in.Filters.TestVersionIDs = ids
	in.GroupBy = "percent_bin"
	page = c.page(t, in, 6)
	if page.Total != 5 {
		t.Fatal("пропущены пустые интервалы")
	}
	for i, n := range []int{0, 0, 1, 1, 4} {
		g := page.Items[i]
		if *g.Selection.Bin != i {
			t.Fatal("нарушен порядок интервалов")
		}
		checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"percent_count": n, "results": n})
	}
	in.Filters.PercentBounds = []testNumber{"0", "50", "74.99", "75", "80", "100"}
	in.Sort = &analyticsSort{"percent_rate", "desc"}
	in.Limit = 1
	page = c.page(t, in, 6)
	if *page.Items[0].Selection.Bin != 4 {
		t.Fatal("последний диапазон не включает 100%")
	}
	checkAnalyticsRate(t, page.Items[0].Metrics, "percent_rate", 4, 6, "66.6666666666666667")
	in.Offset = 5
	page = c.page(t, in, 6)
	if len(page.Items) != 0 || page.Total != 5 {
		t.Fatal("потерян итог за последней страницей")
	}
	in.Limit, in.Offset, in.Sort = 50, 0, nil
	in.Filters.PercentBounds = []testNumber{"50.01", "75", "80"}
	page = c.page(t, in, 6)
	if !slices.Contains(page.Excluded, analyticsExclusion{"outside_percent_bounds", 4}) {
		t.Fatal(page.Excluded)
	}
	checkAnalyticsRate(t, page.Items[1].Metrics, "percent_rate", 2, 6, "33.3333333333333333")
}

func testResultGrades(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	v := f.publish(t, analyticsSingle(t), 1)
	for _, choice := range []string{rightChoice, wrongChoice, rightChoice, rightChoice} {
		startResultPlayer(t, f, v, f.now).send(t, finishStep(choice))
	}
	s := analyticsDiagnostic(t)
	s.Test.Data.GradingScale = testGradingScale{Boundaries: []testGradeBoundary{}}
	startResultPlayer(t, f, f.publish(t, s, 2), f.now).send(t, finishStep(wrongChoice))
	in := resultReportRequest(f.testID)
	in.GroupBy = "grade"
	in.Sort = &analyticsSort{"grade_rate", "desc"}
	page := c.page(t, in, 5)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"graded": 4, "ungraded": 1, "participants": 1})
	if page.Total != 3 || page.Items[0].Selection.Value != "Зачёт" || !page.Items[2].Selection.Missing ||
		!slices.Contains(page.Excluded, analyticsExclusion{"ungraded", 1}) {
		t.Fatal("ошибка распределения оценок")
	}
	checkAnalyticsRate(t, page.Items[0].Metrics, "grade_rate", 3, 4, "75")
	checkAnalyticsRate(t, page.Items[1].Metrics, "grade_rate", 1, 4, "25")
	if findAnalyticsMetric(t, page.Items[0].Metrics, "grade_rate").Excluded != 1 {
		t.Fatal("отсутствующая оценка включена в знаменатель")
	}
	in.Sort = &analyticsSort{"passed_rate", "asc"}
	page = c.page(t, in, 5)
	if page.Items[0].Selection.Value != "Повторить" || !page.Items[2].Selection.Missing {
		t.Fatal("неизвестная успешность оказалась перед нулевой")
	}
	in.Filters.Grades = []string{"Зачёт"}
	checkHiddenRate(t, c.page(t, in, 3), "grade_rate")
}

func testResultDurations(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	s.Test.TimeLimitSeconds, s.Sections[0].TimeLimitSeconds = analyticsPtr(7200), nil
	v := f.publish(t, s, 1)
	for _, elapsed := range []time.Duration{
		0, time.Minute - time.Microsecond, time.Minute, 5 * time.Minute,
		15*time.Minute - time.Microsecond, 15 * time.Minute, 30*time.Minute - time.Microsecond,
		30 * time.Minute, time.Hour - time.Microsecond, time.Hour,
	} {
		p := startResultPlayer(t, f, v, f.now.Add(-2*time.Hour))
		p.now = p.now.Add(elapsed)
		p.send(t, finishStep(rightChoice))
	}
	in := resultReportRequest(f.testID)
	in.GroupBy = "duration_bin"
	page := c.page(t, in, 10)
	checkResultValues(t, page.Totals, 10, "seconds", map[analyticsMetricID]string{
		"average_duration": "1301.9999996", "min_duration": "0", "max_duration": "3600",
		"median_duration": "899.999999", "p90_duration": "3599.999999", "total_duration": "13019.999996",
		"attempts_duration": "13019.999996", "calendar_duration": "13019.999996",
	})
	for i, n := range []int{2, 1, 2, 2, 2, 1} {
		g := page.Items[i]
		if *g.Selection.Bin != i || g.Label == "" {
			t.Fatal("потерян интервал длительности")
		}
		checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"duration_count": n})
		checkAnalyticsRate(t, g.Metrics, "duration_rate", n, 10, []string{"", "10", "20"}[n])
	}
	in.Filters.DurationSeconds = &analyticsRange{Max: analyticsPtr(testNumber("0"))}
	page = c.page(t, in, 1)
	checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{"average_duration": "0"})
	in.Filters.DurationSeconds = nil
	in.Sort = &analyticsSort{"median_duration", "desc"}
	in.Limit = 1
	page = c.page(t, in, 10)
	if *page.Items[0].Selection.Bin != 5 {
		t.Fatal("длительности отсортированы как строки")
	}
}

func testResultPolicies(t *testing.T, db portalPlayDB, c analyticsClient, results resultReader) {
	for _, tc := range []struct {
		policy, second, percent, seconds string
		credit                           int
	}{
		{"best", wrongChoice, "100", "2.000001", 1},
		{"best", rightChoice, "100", "2.000001", 1},
		{"last", wrongChoice, "0", "5", 2},
		{"last", rightChoice, "100", "5", 2},
	} {
		scenario := "Lower"
		if tc.second == rightChoice {
			scenario = "Equal"
		}
		t.Run(tc.policy+"/"+scenario, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: tc.policy, AllowAfterPass: true}
			p := db.assign(t, s, assignmentPeriod{})
			p.send(t, attemptCommand{action: startAttempt})
			p.now = p.now.Add(2*time.Second + time.Microsecond)
			p.send(t, finishStep(rightChoice))
			in := resultReportRequest(p.testID)
			in.Filters.ResultPolicies = []string{tc.policy}
			checkAnalyticsRate(t, c.page(t, in, 0).Totals, "invalidated_rate", 0, 0, "")
			p.now = p.now.Add(4 * time.Second)
			p.send(t, attemptCommand{action: nextAttempt})
			p.now = p.now.Add(5 * time.Second)
			p.send(t, finishStep(tc.second))
			runs := results.attempts(t, p.id, "", 2, 2)
			if !runs[tc.credit-1].IsCredited {
				t.Fatalf("ожидался зачёт попытки %d", tc.credit)
			}
			page := c.page(t, in, 1)
			checkResultValues(t, page.Totals, 1, "percent", map[analyticsMetricID]string{"average_percent": tc.percent})
			checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{
				"total_duration": tc.seconds, "attempts_duration": "7.000001", "calendar_duration": "11.000001",
			})
		})
	}
}

func testLegacyResultReport(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	results, _ := resultClients(t, ctx, pool)
	c := analyticsClient{results.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	in := analyticsReportRequest(analyticsResults)
	in.GroupBy = "validity"
	in.Filters.Legacy = analyticsPtr(true)
	checkAttemptRows(t, ctx, pool, `SELECT count(*)=0 FROM test_assignment_operations WHERE action='invalidate'`)
	page := c.page(t, in, 2)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"passed": 1, "failed": 1, "current": 1, "expired_results": 1, "invalidated": 1})
	checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 3, "33.3333333333333333")
	checkResultValues(t, page.Totals, 2, "seconds", map[analyticsMetricID]string{"total_duration": "335"})
	checkResultValues(t, page.Totals, 2, "percent", map[analyticsMetricID]string{"average_percent": "37.5"})
	in.Filters.Validity = "expired"
	page = c.page(t, in, 1)
	checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 1, "0")
	checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 3, "33.3333333333333333")
	in.Filters.Validity = "invalidated"
	page = c.page(t, in, 1)
	checkResultValues(t, page.Totals, 1, "points", map[analyticsMetricID]string{"average_score": "1.25"})
	checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{"total_duration": "20"})
	in.Filters.Validity = ""
	in.Filters.Percent = &analyticsRange{Min: analyticsPtr(testNumber("25")), Max: analyticsPtr(testNumber("25"))}
	checkAnalyticsRate(t, c.page(t, in, 0).Totals, "invalidated_rate", 1, 1, "100")

	// Миграция перенесла также активный запуск, отмену после запуска
	// и попытку аннулированного результата. Все пять видны в оперативных данных.
	for _, tc := range []struct {
		legacy   bool
		launches int
	}{{true, 5}, {false, 0}} {
		req := analyticsReportRequest(analyticsTests)
		req.Filters.Legacy = &tc.legacy
		counts := map[analyticsMetricID]int{"launches": tc.launches, "assigned": 8}
		checkAnalyticsCounts(t, c.page(t, req, 8).Totals, counts)
		req.Report, req.Interval = analyticsSummary, "year"
		checkAnalyticsCounts(t, c.calendar(t, req).Totals, counts)
		req.Report, req.Metric = analyticsDynamics, "launches"
		checkAnalyticsCounts(t, c.calendar(t, req).Totals, map[analyticsMetricID]int{"launches": tc.launches})
	}
}
