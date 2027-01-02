package main

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testAnalyticsSummary(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	client := analyticsClient{admin.questionAdmin, ctx}
	client.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Access", func(t *testing.T) {
		denied := analyticsHandler(pool, &fakeStore{u: user{Role: "employee"}})
		w := questionRequest(denied, "POST", analyticsSummaryPath, analyticsBody(""))
		checkPlayError(t, w, 403, map[string]string{"error": "Forbidden"})
		if w := client.request(ctx, "GET", analyticsSummaryPath, nil); w.Code != 405 {
			t.Fatalf("метод GET вернул %d", w.Code)
		}
	})
	t.Run("Lifecycle", func(t *testing.T) {
		in := analyticsGrouped(analyticsSummary, testAnalyticsLifecycle(t, db, admin))
		history := assignmentRaces{ctx: ctx, pool: pool}
		before := history.history(t)
		in.Interval = "year"
		page := client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 9, "completed": 4, "unfinished": 4,
			"expired": 1, "overdue_unstarted": 1, "launches": 7, "retries": 0, "results": 3, "participants": 3, "invalidated": 1})
		checkAnalyticsRate(t, page.Totals, "completed_rate", 4, 8, "50")
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
		for _, tc := range []struct {
			report        analyticsReport
			group, metric string
			n             int
		}{
			{analyticsAssignments, "status", "assigned", 9},
			{analyticsResults, "outcome", "results", 3},
			{analyticsResults, "duration_bin", "duration_count", 3},
			{analyticsResults, "percent_bin", "percent_count", 3},
		} {
			req := analyticsGrouped(tc.report, in.Filters.TestIDs[0])
			req.GroupBy = tc.group
			report := client.page(t, req, tc.n)
			series := summarySeries(t, page, tc.group)
			if len(series.Points) != len(report.Items) {
				t.Fatalf("группы %s: %d вместо %d", tc.group, len(series.Points), len(report.Items))
			}
			for i, point := range series.Points {
				item := report.Items[i]
				got := findAnalyticsMetric(t, point.Metrics, analyticsMetricID(tc.metric))
				want := findAnalyticsMetric(t, item.Metrics, got.ID)
				if !reflect.DeepEqual(point.Selection, item.Selection) || point.Label != item.Label || !reflect.DeepEqual(got, want) {
					t.Errorf("группа %s: %s, ожидалось %s", tc.group, builderJSON(t, point), builderJSON(t, want))
				}
				for _, m := range point.Metrics {
					if m.ID.isRatio() && !reflect.DeepEqual(m, findAnalyticsMetric(t, item.Metrics, m.ID)) {
						t.Errorf("неверная доля в интервале %s", point.Label)
					}
				}
			}
			for _, metric := range page.Totals {
				if !slices.ContainsFunc(report.Totals, func(m analyticsMetric) bool { return m.ID == metric.ID }) {
					continue
				}
				metric.Comparison = nil
				if !reflect.DeepEqual(metric, findAnalyticsMetric(t, report.Totals, metric.ID)) {
					t.Errorf("расхождение сводки и отчёта %s по %s", tc.report, metric.ID)
				}
			}
		}
		if !slices.Contains(page.Excluded, analyticsExclusion{"diagnostic", 1}) ||
			!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 1}) ||
			!slices.Contains(page.Excluded, analyticsExclusion{"cancelled", 1}) {
			t.Error("нет причин исключения")
		}
		// Журнал подключается только при отборе по операции. У двух
		// получателей одной массовой выдачи запущена лишь одна попытка.
		bulk := in
		bulk.Filters.CreationActions = []string{"bulk_create"}
		checkAnalyticsCounts(t, client.calendar(t, bulk).Totals, map[analyticsMetricID]int{"assigned": 2, "launches": 1})
		bulk.Report, bulk.Metric = analyticsDynamics, "assigned"
		checkAnalyticsCounts(t, client.calendar(t, bulk).Totals, map[analyticsMetricID]int{"assigned": 2})
		in.Filters.Availability = []string{"waiting_next_attempt"}
		page = client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 1, "completed": 0, "results": 0, "launches": 1})
		checkHiddenRate(t, page, "completed_rate")
		in.Filters = analyticsFilters{TestIDs: in.Filters.TestIDs, Validity: "invalidated", Outcomes: []string{"passed"}, PercentBounds: []testNumber{"0", "50"}}
		page = client.calendar(t, in)
		checkHiddenRate(t, page, "passed_rate")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 9, "completed": 4, "results": 1, "invalidated": 1})
		if !slices.Contains(page.Excluded, analyticsExclusion{"outside_percent_bounds", 1}) {
			t.Error("не учтён результат вне интервалов")
		}
		if before != history.history(t) {
			t.Fatal("чтение сводки изменило историю")
		}
	})
	t.Run("Basis", func(t *testing.T) {
		id := testAnalyticsPeriods(t, db)
		dec := calendarRequest(analyticsSummary, "assigned_at", "2025-12-01T00:00:00Z", "2026-01-01T00:00:00Z")
		dec.Interval, dec.Filters.TestIDs = "month", []string{id}
		page := client.calendar(t, dec)
		checkAnalyticsRate(t, page.Totals, "completed_rate", 4, 10, "40")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 10, "results": 4, "launches": 4})
		jan := calendarRequest(analyticsSummary, "event", "2026-01-01T00:00:00Z", "2026-02-01T00:00:00Z")
		jan.Interval, jan.Filters.TestIDs = "month", []string{id}
		page = client.calendar(t, jan)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 2, "completed": 6, "results": 6, "launches": 6})
		checkHiddenRate(t, page, "completed_rate")
		m := findAnalyticsMetric(t, page.Totals, "assigned")
		if *m.Comparison.Previous != "10" || *m.Comparison.Relative != "-80" || !page.PreviousPeriod.From.Equal(dec.Period.From) {
			t.Error("неверная предыдущая выдача")
		}
		checkAnalyticsCounts(t, summarySeries(t, page, "outcome").Points[0].Metrics, map[analyticsMetricID]int{"results": 6})
	})
	t.Run("Invalidation", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		p := startResultPlayer(t, f, f.publish(t, analyticsSingle(t), 1), f.now.AddDate(0, 0, -5))
		p.send(t, finishStep(rightChoice))
		checkAssignmentChange(t, admin.invalidate(t, p.id, p.id, p.out.Revision, "Отмена"), p.id, p.out.Revision+1)
		in := analyticsGrouped(analyticsSummary, f.testID)
		in.Period = &analyticsPeriod{"event", f.now, f.now.Add(time.Hour)}
		page := client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"completed": 0, "invalidated": 1, "assigned": 0, "results": 0})
		if findAnalyticsMetric(t, page.Totals, "invalidated").Basis != "invalidated_at" {
			t.Error("аннулирование отнесено к завершению")
		}
	})
	t.Run("Transfer", func(t *testing.T) {
		in := analyticsGrouped(analyticsSummary, testAnalyticsTransfer(t, db))
		in.Interval = "year"
		page := client.calendar(t, in)
		checkAnalyticsRate(t, page.Totals, "passed_rate", 2, 10, "20")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"participants": 9, "results": 10})
		groups := summarySeries(t, page, "subdivisions").Points
		if len(groups) != 2 || groups[0].Label != "Б" || groups[1].Label != "А" || groups[0].StaffSource != "snapshot" {
			t.Fatal("неверные группы по историческому подразделению")
		}
		checkAnalyticsRate(t, groups[0].Metrics, "passed_rate", 1, 9, "11.1111111111111111")
		checkAnalyticsRate(t, groups[1].Metrics, "passed_rate", 1, 1, "100")
	})
	t.Run("Others", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		in := analyticsGrouped(analyticsSummary, f.testID)
		in.Period = &analyticsPeriod{"assigned_at", f.now.Add(-time.Hour), f.now.Add(time.Hour)}
		// У двух меньших выпусков один и тот же участник. Доли 1/1
		// и 0/2 дают 1/3 по исходным результатам.
		for i := 1; i <= 12; i++ {
			v := f.publish(t, analyticsSingle(t), i)
			n := 3
			if i > 10 {
				n = i - 10
			}
			for range n {
				answer := wrongChoice
				if i == 11 {
					answer = rightChoice
				}
				startResultPlayer(t, f, v, f.now).send(t, finishStep(answer))
			}
		}
		page := client.calendar(t, in)
		rows := summarySeries(t, page, "publications").Points
		if len(rows) != 11 || !rows[10].Other || rows[10].Label != "Остальные" || rows[0].Version == 0 || rows[0].TestID != f.testID ||
			rows[10].Selection.Missing || rows[10].Selection.ID != "" {
			t.Fatal("неверная свёртка публикаций")
		}
		checkAnalyticsCounts(t, rows[10].Metrics, map[analyticsMetricID]int{"participants": 1, "results": 3})
		checkAnalyticsRate(t, rows[10].Metrics, "passed_rate", 1, 3, "33.3333333333333333")
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"participants": 1, "results": 33})
		in.GroupBy, in.Selection = "publications", &rows[10].Selection
		client.checkDetails(t, in, rows[10].Metrics)
		if !summarySeries(t, page, "organizations").Points[0].Selection.Missing {
			t.Error("утрачена группа без организации")
		}
	})
}

func summarySeries(t *testing.T, page analyticsResponse[analyticsGroup], group string) analyticsSeries {
	t.Helper()
	for _, s := range page.Series {
		if s.GroupBy == group {
			return s
		}
	}
	t.Fatalf("отсутствует ряд %s", group)
	return analyticsSeries{}
}
