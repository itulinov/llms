package main

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsAttempts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Empty", func(t *testing.T) {
		in := analyticsGrouped(analyticsAttempts, answerID1)
		page := c.page(t, in, 0)
		if page.GroupBy != "attempt_number" || page.AttemptScope != "all_completed" || page.Total != 0 {
			t.Fatal("неверная группировка или совокупность попыток")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"credited": 0, "uncredited": 0, "attempt_count": 0})
		for _, id := range []analyticsMetricID{"passed_rate", "first_passed_rate", "retry_passed_rate", "retried_rate"} {
			checkAnalyticsRate(t, page.Totals, id, 0, 0, "")
		}
		checkResultValues(t, page.Totals, 0, "percentage_points", map[analyticsMetricID]string{"average_change": ""})
		checkResultValues(t, page.Totals, 0, "count", map[analyticsMetricID]string{"average_attempts": ""})
	})
	t.Run("Lifecycle", func(t *testing.T) {
		in := analyticsGrouped(analyticsAttempts, testAnalyticsLifecycle(t, db, admin))
		history := assignmentRaces{ctx: ctx, pool: pool}
		before := history.history(t)
		page := c.page(t, in, 7)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"active_attempts": 1, "completed_attempts": 5, "cancelled_attempts": 1,
			"retries": 0, "retried_assignments": 0, "attempt_count": 3, "credited": 3, "uncredited": 0,
			"first_passed": 1, "passed": 1, "failed": 1, "diagnostic": 1, "submitted": 3,
		})
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "first_passed_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "diagnostic_rate", 1, 3, "33.3333333333333333")
		if !slices.Contains(page.Excluded, analyticsExclusion{"diagnostic", 1}) ||
			!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 1}) {
			t.Fatal("не отражены исключения", page.Excluded)
		}
		in.Filters.Validity = "invalidated"
		page = c.page(t, in, 7)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"credited": 1, "passed": 1, "failed": 0})
		in.Filters.Outcomes = []string{"passed"}
		checkHiddenRate(t, c.page(t, in, 7), "passed_rate")
		if history.history(t) != before {
			t.Fatal("отчёт изменил историю")
		}
	})
	t.Run("History", func(t *testing.T) { testAttemptHistoryReport(t, c, db, admin) })
	t.Run("Retries", func(t *testing.T) { testAttemptRetries(t, c, db) })
	t.Run("LaunchFilters", func(t *testing.T) { testLaunchFilters(t, c, db) })
	t.Run("CancelRetry", func(t *testing.T) {
		p := db.assign(t, singleQuestionAssignment(t), assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, finishStep(wrongChoice))
		p.send(t, attemptCommand{action: nextAttempt})
		in := analyticsGrouped(analyticsAttempts, p.testID)
		active := c.page(t, in, 2)
		checkAnalyticsCounts(t, active.Totals, map[analyticsMetricID]int{
			"completed_attempts": 1, "active_attempts": 1, "retries": 1, "attempt_count": 0, "failed": 0,
		})
		cancel := assignmentCancelInput{p.out.Revision, "Отмена повторного запуска"}
		w := assignmentPost(t, db.admin, "/"+p.id+"/cancel", p.id, cancel)(ctx)
		checkAssignmentChange(t, w, p.id, cancel.Revision+1)
		page := c.page(t, in, 2)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"completed_attempts": 1, "active_attempts": 0, "cancelled_attempts": 1,
			"retries": 1, "retried_assignments": 1, "credited": 0, "uncredited": 0, "first_passed": 0,
		})
		checkAnalyticsRate(t, page.Totals, "first_passed_rate", 0, 0, "")
		checkAnalyticsRate(t, page.Totals, "retry_passed_rate", 0, 0, "")
	})
	t.Run("LongSeries", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts = &testAttempts{Limit: 12, ResultPolicy: "best", AllowAfterPass: true}
		p := startResultPlayer(t, f, f.publish(t, s, 1), f.now)
		for i := 1; i <= 12; i++ {
			if i > 1 {
				p.send(t, attemptCommand{action: nextAttempt})
			}
			answer := wrongChoice
			if i == 11 {
				answer = rightChoice
			}
			p.send(t, finishStep(answer))
		}
		in := analyticsGrouped(analyticsAttempts, f.testID)
		page := c.page(t, in, 12)
		if page.Total != 12 || page.Items[9].Selection.Number != 10 {
			t.Fatal("потеряны группы или номера отсортированы как строки")
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"retried_assignments": 1, "retries": 11, "unchanged": 1})
		in.Report, in.Interval = analyticsSummary, "year"
		points := summarySeries(t, c.calendar(t, in), "attempt_number").Points
		if len(points) != 11 || !points[10].Other || points[9].Selection.Number != 10 {
			t.Fatal("в сводке нужны первые десять номеров и объединённый остаток")
		}
		checkAnalyticsRate(t, points[10].Metrics, "passed_rate", 1, 2, "50")
	})
	t.Run("Reasons", func(t *testing.T) { testAttemptReasons(t, c, db, admin) })
	t.Run("README", func(t *testing.T) {
		p := db.readmePlayer(t, false)
		in := analyticsGrouped(analyticsAttempts, p.testID)
		page := c.page(t, in, 2)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
			"completed_attempts": 2, "retries": 1, "retried_assignments": 1, "attempt_count": 1,
			"credited": 1, "uncredited": 1, "first_passed": 1, "worsened": 1, "improved": 0, "unchanged": 0,
		})
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
		checkAnalyticsRate(t, page.Totals, "first_passed_rate", 1, 1, "100")
		checkAnalyticsRate(t, page.Totals, "retried_rate", 1, 1, "100")
		checkResultValues(t, page.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "-100"})
		checkResultValues(t, page.Totals, 2, "seconds", map[analyticsMetricID]string{"average_duration": "5", "total_duration": "10"})
		checkResultValues(t, page.Totals, 2, "percent", map[analyticsMetricID]string{"average_percent": "50"})
		if page.Total != 2 || page.Items[0].Selection.Number != 1 || page.Items[1].Selection.Number != 2 {
			t.Fatal("нет групп по номерам запусков")
		}
		checkAnalyticsRate(t, page.Items[0].Metrics, "passed_rate", 1, 1, "100")
		checkAnalyticsRate(t, page.Items[1].Metrics, "passed_rate", 0, 1, "0")
		summary := analyticsGrouped(analyticsSummary, p.testID)
		summary.Interval = "year"
		points := summarySeries(t, c.calendar(t, summary), "attempt_number").Points
		if len(points) != 2 {
			t.Fatal("сводка потеряла один из запусков")
		}
		for i, g := range points {
			if g.Selection.Number != i+1 || !reflect.DeepEqual(findAnalyticsMetric(t, g.Metrics, "passed_rate"),
				findAnalyticsMetric(t, page.Items[i].Metrics, "passed_rate")) {
				t.Error("сводка расходится с отчётом по номеру попытки")
			}
		}
		in.AttemptScope = "credited"
		page = c.page(t, in, 2)
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 1, "100")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"credited": 1, "uncredited": 0, "worsened": 1})
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Ошибка"), p.id, p.out.Revision+1)
		if !slices.Contains(c.page(t, in, 2).Excluded, analyticsExclusion{"invalidated", 1}) {
			t.Fatal("в режиме зачёта должна исключаться одна аннулированная попытка")
		}
		in.AttemptScope = "all_completed"
		page = c.page(t, in, 2)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"completed_attempts": 2, "credited": 0, "uncredited": 0, "worsened": 0})
		checkAnalyticsRate(t, page.Totals, "passed_rate", 0, 0, "")
		in.Period.Basis = "invalidated_at"
		checkAnalyticsRate(t, c.page(t, in, 2).Totals, "passed_rate", 1, 2, "50")
	})
}

func testLaunchFilters(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	s.Test.Data.Attempts.ResultPolicy = "best"
	first := startResultPlayer(t, f, f.publish(t, s, 1), f.now)
	first.send(t, finishStep(rightChoice))
	s.Test.Revision++
	s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: "last"}
	second := startResultPlayer(t, f, f.publish(t, s, 2), f.now)
	second.send(t, finishStep(wrongChoice))
	second.send(t, attemptCommand{action: nextAttempt})
	second.send(t, finishStep(rightChoice))

	for _, tc := range []struct {
		name, basis, assignment    string
		filters                    analyticsFilters
		launches, retries, results int
	}{
		{"NoRetry", "assigned_at", first.id, analyticsFilters{HasRetry: analyticsPtr(false)}, 1, 0, 1},
		{"Count", "event", second.id, analyticsFilters{AttemptCount: &analyticsRange{Min: analyticsPtr(testNumber("2"))}}, 2, 1, 1},
		{"Policy", "event", first.id, analyticsFilters{ResultPolicies: []string{"best"}}, 1, 0, 1},
		{"Legacy", "event", "", analyticsFilters{Legacy: analyticsPtr(true)}, 0, 0, 0},
		{"Modern", "assigned_at", "", analyticsFilters{Legacy: analyticsPtr(false)}, 3, 1, 2},
		{"Number", "assigned_at", second.id, analyticsFilters{AttemptNumber: &analyticsRange{Min: analyticsPtr(testNumber("2"))}}, 1, 1, 1},
		{"Reason", "event", "", analyticsFilters{FinishReasons: []string{"timeout"}}, 0, 0, 0},
		{"Credited", "event", "", analyticsFilters{Credited: analyticsPtr(true)}, 2, 1, 2},
		{"SameRun", "event", "", analyticsFilters{
			AttemptNumber: &analyticsRange{Min: analyticsPtr(testNumber("2"))}, Correctness: []string{"incorrect"},
		}, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := analyticsReportRequest(analyticsAttempts)
			in.Period = &analyticsPeriod{tc.basis, f.now.Add(-2 * time.Hour), f.now.Add(time.Hour)}
			in.Filters = tc.filters
			in.Filters.TestIDs = []string{f.testID}
			counts := map[analyticsMetricID]int{"launches": tc.launches, "retries": tc.retries}
			checkAnalyticsCounts(t, c.page(t, in, tc.launches).Totals, counts)
			for _, report := range []analyticsReport{analyticsTests, analyticsSummary, analyticsDynamics} {
				rules, _ := report.rules()
				if rules.filters&filterAttempts == 0 && (tc.filters.AttemptNumber != nil || tc.filters.Credited != nil || len(tc.filters.FinishReasons) > 0) {
					continue
				}
				t.Run(string(report), func(t *testing.T) {
					req := in
					req.Report = report
					switch report {
					case analyticsTests:
						page := c.page(t, req, 2)
						checkAnalyticsCounts(t, page.Items[0].Metrics, counts)
						checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{
							"results": tc.results, "completed_attempts": tc.launches, "retried_assignments": tc.retries,
						})
						if tc.filters.AttemptNumber != nil && tc.results > 0 {
							checkResultValues(t, page.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "100"})
						}
					case analyticsSummary:
						page := c.calendar(t, req)
						checkAnalyticsCounts(t, page.Totals, counts)
						checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 2, "results": tc.results})
					case analyticsDynamics:
						for metric, n := range counts {
							req.Metric = metric
							checkAnalyticsCounts(t, c.calendar(t, req).Totals, map[analyticsMetricID]int{metric: n})
						}
					}
					d := c.details(t, req, "launches", "records")
					if d.Total != int64(tc.launches) || len(d.Items) != tc.launches {
						t.Fatalf("ожидалось %d запусков, получено %d", tc.launches, d.Total)
					}
					for _, row := range d.Items {
						if tc.assignment != "" && row.AssignmentID != tc.assignment {
							t.Fatal("в детализации запусков осталось исключённое назначение")
						}
					}
					if retries := c.details(t, req, "retries", "records"); retries.Total != int64(tc.retries) || len(retries.Items) != tc.retries ||
						tc.retries > 0 && (retries.Items[0].AssignmentID != second.id || retries.Items[0].AttemptNumber != 2) {
						t.Fatal("детализация повторов расходится с отбором запусков")
					}
				})
			}
		})
	}
}

// У первой попытки свой срок и свой вариант. Сравниваем отчёт с GET этапа 19
// и после отбора только второго запуска, без первого в заданном периоде.
func testAttemptHistoryReport(t *testing.T, c analyticsClient, db portalPlayDB, admin resultReader) {
	for _, policy := range []string{"best", "last"} {
		t.Run(policy, func(t *testing.T) {
			s := variantSnapshotV3(t, true)
			s.Sections = s.Sections[:1]
			s.Sections[0].OrderMode = "sequential"
			third := &s.Sections[0].Items[2]
			third.EffectivePoints, third.Question.DefaultPoints = "10.8765", "10.8765"
			s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: policy, AllowAfterPass: true, ReselectQuestions: true}
			due := attemptInstant(time.Now().Add(time.Hour))
			p := db.assign(t, s, assignmentPeriod{DueAt: &due})
			p.send(t, attemptCommand{action: startAttempt})
			p.send(t, answerStep(rightChoice))
			wait := p.send(t, finishStep("null"))
			in := analyticsGrouped(analyticsAttempts, p.testID)
			in.Filters.ResultPolicies = []string{policy}
			pre := c.page(t, in, 1)
			checkAnalyticsCounts(t, pre.Totals, map[analyticsMetricID]int{"completed_attempts": 1, "credited": 0, "passed": 0, "attempt_count": 0})

			extended := due.Add(time.Hour)
			client := scheduleClient{db.admin, db.ctx}
			w := client.send(t, p.id, "extend", &assignmentExtendInput{wait.Revision, extended})
			checkAssignmentChange(t, w, p.id, wait.Revision+1)
			p.now = p.now.Add(time.Second)
			p.connect(db.pool, rotateVariant)
			p.read(t)
			p.send(t, attemptCommand{action: nextAttempt})
			p.now = p.now.Add(2*time.Second + time.Microsecond)
			p.send(t, answerStep(wrongChoice))
			p.send(t, finishStep("null"))
			before := p.history(t)
			rows := admin.attempts(t, p.id, "", 2, 2)
			if !sameAttemptTime(rows[0].EffectiveDueAt, &due) || !sameAttemptTime(rows[1].EffectiveDueAt, &extended) ||
				rows[0].MaxScore == rows[1].MaxScore || rows[0].IsCredited != (policy == "best") || rows[1].IsCredited != (policy == "last") {
				t.Fatal("не воспроизведены продление, смена выборки и правило зачёта")
			}
			page := c.page(t, in, 2)
			if len(page.Warnings) == 0 || len(page.Items) != 2 {
				t.Fatal("потеряны запуски или предупреждение о разных максимумах")
			}
			checkResultValues(t, page.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "-100"})
			for i, row := range rows {
				g := page.Items[i]
				credited := 0
				if row.IsCredited {
					credited = 1
				}
				checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"credited": credited, "uncredited": 1 - credited,
					analyticsMetricID(row.FinishReason): 1, "passed": 1 - i, "failed": i})
				checkResultValues(t, g.Metrics, 1, "points", map[analyticsMetricID]string{"average_max_score": string(row.MaxScore)})
				in.Filters.DueAt = &analyticsDateRange{row.EffectiveDueAt, analyticsPtr(row.EffectiveDueAt.Add(time.Microsecond))}
				single := c.page(t, in, 1)
				if len(single.Items) != 1 || single.Items[0].Selection.Number != row.AttemptNumber || !reflect.DeepEqual(single.Items[0], g) {
					t.Fatalf("отбор по сроку запуска %d вернул другую попытку", row.AttemptNumber)
				}
			}
			in.Filters.DueAt = nil
			in.Filters.HasDue = analyticsPtr(false)
			c.page(t, in, 0)
			in.Filters.HasDue = analyticsPtr(true)
			in.AttemptScope = "credited"
			credited := c.page(t, in, 2)
			if policy == "best" {
				checkAnalyticsRate(t, credited.Totals, "passed_rate", 1, 1, "100")
			} else {
				checkAnalyticsRate(t, credited.Totals, "passed_rate", 0, 1, "0")
			}
			in.AttemptScope = "all_completed"
			in.Period = &analyticsPeriod{"attempt_finished_at", rows[1].FinishedAt, rows[1].FinishedAt.Add(time.Microsecond)}
			one := c.page(t, in, 1)
			checkAnalyticsCounts(t, one.Totals, map[analyticsMetricID]int{"passed": 0, "failed": 1, "worsened": 1, "first_passed": 1})
			checkResultValues(t, one.Totals, 1, "seconds", map[analyticsMetricID]string{"average_duration": string(rows[1].DurationSeconds)})
			checkResultValues(t, one.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "-100"})
			in.Period = &analyticsPeriod{"attempt_started_at", rows[0].StartedAt, rows[1].StartedAt}
			checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"retries": 0, "worsened": 1})
			in.Period.Basis = "event"
			early := c.page(t, in, 1)
			checkAnalyticsCounts(t, early.Totals, map[analyticsMetricID]int{"attempt_count": 0})
			in.Period = &analyticsPeriod{"event", rows[1].FinishedAt, rows[1].FinishedAt.Add(time.Microsecond)}
			late := c.page(t, in, 0)
			checkAnalyticsCounts(t, late.Totals, map[analyticsMetricID]int{"passed": 1, "failed": 1})
			if findAnalyticsMetric(t, late.Totals, "launches").Basis != "attempt_started_at" ||
				findAnalyticsMetric(t, late.Totals, "passed").Basis != "finished_at" {
				t.Fatal("смешаны основания периода")
			}
			in.Period.Basis = "finished_at"
			in.Filters.ItemIDs = []string{third.ID}
			in.Filters.AttemptNumber = &analyticsRange{Max: analyticsPtr(testNumber("1"))}
			c.page(t, in, 0)
			in.Filters.AttemptNumber = &analyticsRange{Min: analyticsPtr(testNumber("2"))}
			in.Filters.Credited = analyticsPtr(policy == "last")
			checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"failed": 1, "worsened": 1})
			if p.history(t) != before {
				t.Fatal("чтение изменило историю попыток")
			}
		})
	}
}

func testAttemptRetries(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	for i, choices := range [][]string{
		{wrongChoice, rightChoice, wrongChoice}, {wrongChoice, wrongChoice}, {wrongChoice}, {wrongChoice, rightChoice},
	} {
		s := singleQuestionAssignment(t)
		if i == 3 {
			s = analyticsDiagnostic(t)
		}
		s.Test.Data.Attempts = &testAttempts{Limit: len(choices), ResultPolicy: "best", AllowAfterPass: len(choices) > 1}
		p := startResultPlayer(t, f, f.publish(t, s, i+1), f.now)
		for j, choice := range choices {
			if j > 0 {
				p.send(t, attemptCommand{action: nextAttempt})
			}
			p.send(t, finishStep(choice))
		}
	}
	in := analyticsGrouped(analyticsAttempts, f.testID)
	in.GroupBy = "attempt_count"
	page := c.page(t, in, 8)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"retries": 4, "retried_assignments": 3, "attempt_count": 4,
		"credited": 4, "uncredited": 4, "retry_passed": 1, "improved": 1, "unchanged": 2, "worsened": 0, "diagnostic": 2})
	checkAnalyticsRate(t, page.Totals, "retry_passed_rate", 1, 2, "50")
	checkAnalyticsRate(t, page.Totals, "retried_rate", 3, 4, "75")
	checkAnalyticsRate(t, page.Totals, "first_passed_rate", 0, 3, "0")
	checkResultValues(t, page.Totals, 4, "count", map[analyticsMetricID]string{"average_attempts": "2"})
	checkResultValues(t, page.Totals, 3, "percentage_points", map[analyticsMetricID]string{"average_change": "33.3333333333333333"})
	if page.Total != 3 {
		t.Fatal("неверное распределение числа запусков")
	}
	for i, n := range []int{1, 2, 1} {
		g := page.Items[i]
		if g.Selection.Number != i+1 {
			t.Fatal("нарушен порядок по числу запусков")
		}
		checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"attempt_count": n, "launches": n * (i + 1)})
	}
	in.Limit, in.Sort = 1, &analyticsSort{"retry_passed_rate", "desc"}
	page = c.page(t, in, 8)
	if len(page.Items) != 1 || page.Items[0].Selection.Number != 3 {
		t.Fatal("неверная сортировка долей")
	}
	in.Offset = 3
	page = c.page(t, in, 8)
	if page.Total != 3 || len(page.Items) != 0 {
		t.Fatal("потерян итог за пределами страницы")
	}
	in.Limit, in.Offset, in.Sort = 50, 0, nil
	in.Filters.HasRetry = analyticsPtr(true)
	checkHiddenRate(t, c.page(t, in, 7), "retried_rate")
	in.Filters.HasRetry = nil
	in.GroupBy = "duration_bin"
	page = c.page(t, in, 8)
	if page.Total != 6 {
		t.Fatal("пропущены интервалы длительности")
	}
	checkAnalyticsRate(t, page.Items[0].Metrics, "duration_rate", 8, 8, "100")
	checkAnalyticsRate(t, page.Items[5].Metrics, "passed_rate", 0, 0, "")
	in.GroupBy = "percent_bin"
	in.Filters.PercentBounds = []testNumber{"50", "100"}
	page = c.page(t, in, 8)
	checkAnalyticsRate(t, page.Items[0].Metrics, "percent_rate", 2, 8, "25")
	if !slices.Contains(page.Excluded, analyticsExclusion{"outside_percent_bounds", 6}) {
		t.Fatal("потеряны наблюдения вне заданных интервалов")
	}
}

func testAttemptReasons(t *testing.T, c analyticsClient, db portalPlayDB, admin resultReader) {
	in := analyticsReportRequest(analyticsAttempts)
	for _, reason := range []attemptFinishReason{attemptTimeout, attemptDeadline, attemptSubmitted, attemptSubmitted} {
		t.Run(string(reason), func(t *testing.T) {
			s := analyticsSingle(t)
			s.Test.Data.DeadlinePolicy = "hard"
			period := assignmentPeriod{TimeLimitSeconds: analyticsPtr(10)}
			if reason == attemptDeadline {
				period.DueAt = analyticsPtr(attemptInstant(time.Now().Add(time.Hour)))
			}
			p := db.assign(t, s, period)
			if period.DueAt != nil {
				p.now = period.DueAt.Add(-10 * time.Second)
			}
			p.send(t, attemptCommand{action: startAttempt})
			if reason == attemptSubmitted {
				p.send(t, finishStep(wrongChoice))
			} else {
				p.now = p.now.Add(time.Minute)
				p.read(t)
			}
			if admin.attempts(t, p.id, "", 1, 1)[0].FinishReason != reason {
				t.Fatal("неверная причина завершения")
			}
			in.Filters.TestIDs = append(in.Filters.TestIDs, p.testID)
		})
	}
	in.GroupBy, in.Sort = "finish_reason", &analyticsSort{"finish_reason_rate", "desc"}
	page := c.page(t, in, 4)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"submitted": 2, "deadline": 1, "timeout": 1})
	if page.Total != 3 || page.Items[0].Selection.Value != "submitted" || page.Items[1].Selection.Value != "deadline" {
		t.Fatal("причины завершения отсортированы неверно")
	}
	checkAnalyticsRate(t, page.Items[0].Metrics, "finish_reason_rate", 2, 4, "50")
	for _, g := range page.Items[1:] {
		checkAnalyticsRate(t, g.Metrics, "finish_reason_rate", 1, 4, "25")
	}
	in.Sort = nil
	in.Filters.FinishReasons = []string{"deadline"}
	checkHiddenRate(t, c.page(t, in, 1), "finish_reason_rate")
}
