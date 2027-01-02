package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func calendarRequest(report analyticsReport, basis, from, to string) analyticsRequest {
	parse := func(value string) time.Time {
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			panic(err)
		}
		return at.UTC()
	}
	return analyticsRequest{Report: report, Timezone: "UTC", Interval: "day",
		Period: &analyticsPeriod{basis, parse(from), parse(to)}}
}

func (c analyticsClient) calendar(t *testing.T, in analyticsRequest) analyticsResponse[analyticsGroup] {
	t.Helper()
	if in.Interval == "" {
		in.Interval = "day"
	}
	path := analyticsReportPath
	if in.Report == analyticsSummary {
		path = analyticsSummaryPath
	}
	w := c.request(c.ctx, "POST", path, builderJSON(t, in))
	out := questionResult[analyticsResponse[analyticsGroup]](t, w, 200)
	checkBuilderJSON(t, out, w.Body.String())
	if out.Report != in.Report || out.Interval != in.Interval || out.Timezone != in.Timezone ||
		out.ServerTime.IsZero() || *out.Period != *in.Period || out.Items == nil || out.Excluded == nil || out.Warnings == nil {
		t.Fatalf("неполный ответ для %s", in.Report)
	}
	return out
}

func testAnalyticsPeriodReport(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	client := analyticsClient{admin.questionAdmin, ctx}
	client.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Calendar", func(t *testing.T) {
		for _, tt := range []struct {
			interval, zone, start, next, prev string
		}{
			{"day", "Europe/Berlin", "2024-03-31T00:00:00+01:00", "2024-04-01T00:00:00+02:00", "2024-03-30T00:00:00+01:00"},
			{"day", "America/New_York", "2024-11-03T00:00:00-04:00", "2024-11-04T00:00:00-05:00", "2024-11-02T00:00:00-04:00"},
			{"day", "America/Sao_Paulo", "2018-11-04T01:00:00-02:00", "2018-11-05T00:00:00-02:00", "2018-11-03T00:00:00-03:00"},
			{"day", "Pacific/Apia", "2011-12-31T00:00:00+14:00", "2012-01-01T00:00:00+14:00", "2011-12-29T00:00:00-10:00"},
			{"week", "Asia/Kathmandu", "2024-12-30T00:00:00+05:45", "2025-01-06T00:00:00+05:45", "2024-12-23T00:00:00+05:45"},
			{"month", "Europe/Moscow", "2024-02-01T00:00:00+03:00", "2024-03-01T00:00:00+03:00", "2024-01-01T00:00:00+03:00"},
			{"quarter", "UTC", "2024-01-01T00:00:00Z", "2024-04-01T00:00:00Z", "2023-10-01T00:00:00Z"},
			{"year", "UTC", "2024-01-01T00:00:00Z", "2025-01-01T00:00:00Z", "2023-01-01T00:00:00Z"},
		} {
			in := calendarRequest(analyticsDynamics, "event", tt.start, tt.next)
			in.Interval, in.Timezone, in.Metric = tt.interval, tt.zone, "launches"
			page := client.calendar(t, in)
			if page.Total != 1 || len(page.Items) != 1 || page.PreviousPeriod.From.Format(time.RFC3339) != tt.prev {
				t.Fatalf("границы %s %s: %+v", tt.zone, tt.interval, page.PreviousPeriod)
			}
			row := page.Items[0]
			if row.Partial || row.Future || row.Selection.From.Format(time.RFC3339) != tt.start ||
				row.Selection.To.Format(time.RFC3339) != tt.next || !row.PreviousPeriod.To.Equal(*row.Selection.From) {
				t.Fatalf("неверная граница %s: %s", tt.zone, builderJSON(t, row))
			}
			checkAttemptRows(t, ctx, pool, `SELECT date_trunc($1, $2::timestamptz, $3)=$2
				AND date_trunc($1, $4::timestamptz - interval '1 microsecond', $3)=$2`,
				tt.interval, in.Period.From, tt.zone, in.Period.To)
			checkAnalyticsCounts(t, row.Metrics, map[analyticsMetricID]int{"launches": 0})
		}
	})
	t.Run("Observations", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		in := calendarRequest(analyticsDynamics, "event", "2024-02-28T00:00:00Z", "2024-03-02T00:00:00Z")
		in.Filters.TestIDs = []string{f.testID}
		day := in.Period.From
		for _, offset := range []int{-1, 0, 1, 1, 3} {
			p := startResultPlayer(t, f, v, day.AddDate(0, 0, offset))
			answer := rightChoice
			if offset == 1 {
				answer = wrongChoice
			}
			p.send(t, finishStep(answer))
		}
		in.Metric = "completed"
		page := client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"completed": 3})
		if page.Total != 3 || len(page.Series) != 1 || len(page.Series[0].Points) != 3 {
			t.Fatal("неверная длина ряда")
		}
		for i, n := range []int{1, 2, 0} {
			row := page.Items[i]
			checkAnalyticsCounts(t, row.Metrics, map[analyticsMetricID]int{"completed": n})
			m := row.Metrics[0]
			if m.Basis != "finished_at" || *m.Cumulative != []testNumber{"1", "3", "3"}[i] ||
				*m.Comparison.Previous != []testNumber{"1", "1", "2"}[i] ||
				*m.Comparison.Absolute != []testNumber{"0", "1", "-2"}[i] ||
				*m.Comparison.Relative != []testNumber{"0", "100", "-100"}[i] {
				t.Errorf("сравнение завершений %d: %s", i, builderJSON(t, m))
			}
		}
		in.Metric = "participants"
		page = client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"participants": 1})
		for _, row := range page.Items {
			if *row.Metrics[0].Cumulative != "1" {
				t.Error("сотрудник учтён несколько раз")
			}
		}
		in.Metric = "passed_rate"
		page = client.calendar(t, in)
		checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 3, "33.3333333333333333")
		checkAnalyticsRate(t, page.Items[2].Metrics, "passed_rate", 0, 0, "")
		if *page.Items[1].Metrics[0].Comparison.PercentagePoints != "-100" || page.Items[2].Metrics[0].Comparison.Absolute != nil {
			t.Error("неверная разница успешности")
		}
		in.Sort = &analyticsSort{"passed_rate", "asc"}
		in.Limit = 1
		page = client.calendar(t, in)
		if page.Total != 3 || len(page.Items) != 1 || page.Items[0].Selection.From.Day() != 29 || page.Series[0].Points[0].Selection.From.Day() != 28 {
			t.Fatal("сортировка страницы изменила хронологию")
		}
		in.Sort.Direction = "desc"
		in.Offset = 2
		if client.calendar(t, in).Items[0].Metrics[0].Value != nil {
			t.Fatal("нет данных должно быть последним")
		}
		in.Sort, in.Offset, in.Limit = nil, 0, 0
		in.Metric = "completed"
		in.Period.Basis = "assigned_at"
		page = client.calendar(t, in)
		for i, n := range []int{2, 0, 1} {
			checkAnalyticsCounts(t, page.Items[i].Metrics, map[analyticsMetricID]int{"completed": n})
		}
		if page.Items[2].Metrics[0].Comparison.Relative != nil {
			t.Error("деление на нулевой предыдущий период")
		}
		in.Timezone = "Europe/Moscow"
		page = client.calendar(t, in)
		if page.Total != 4 || !page.Items[0].Partial || !page.Items[3].Partial {
			t.Fatal("обрезанные сутки при смене зоны")
		}
		checkAnalyticsCounts(t, page.Items[0].Metrics, map[analyticsMetricID]int{"completed": 0})
	})
	t.Run("Deadline", func(t *testing.T) { testPeriodExpiration(t, client, pool) })
	t.Run("Precision", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		in := calendarRequest(analyticsDynamics, "event", "2024-03-01T00:00:00Z", "2024-03-03T00:00:00Z")
		in.Metric, in.Filters.TestIDs = "average_duration", []string{f.testID}
		for i, answer := range []string{rightChoice, wrongChoice} {
			p := startResultPlayer(t, f, v, in.Period.From.AddDate(0, 0, i))
			p.now = p.now.Add(time.Second + time.Duration(i+1)*time.Microsecond)
			p.send(t, finishStep(answer))
		}
		page := client.calendar(t, in)
		checkResultValues(t, page.Totals, 2, "seconds", map[analyticsMetricID]string{"average_duration": "1.0000015"})
		if *page.Items[1].Metrics[0].Comparison.Absolute != "0.000001" {
			t.Fatal("потеряна микросекунда при сравнении длительностей")
		}
		in.Metric = "average_percent"
		page = client.calendar(t, in)
		checkResultValues(t, page.Totals, 2, "percent", map[analyticsMetricID]string{"average_percent": "50"})
		if *page.Items[1].Metrics[0].Comparison.PercentagePoints != "-100" {
			t.Fatal("разница средних процентов")
		}
	})
	t.Run("Future", func(t *testing.T) { testFuturePeriods(t, client, pool) })
	t.Run("Limits", func(t *testing.T) {
		in := analyticsReportRequest(analyticsDynamics)
		in.Metric = "assigned"
		w := client.request(ctx, "POST", analyticsReportPath, builderJSON(t, in))
		checkQuestionHTTPError(t, w, 400, analyticsValidationFailed, "period")
	})
	t.Run("Attempts", func(t *testing.T) {
		p := db.readmePlayer(t, false)
		in := analyticsGrouped(analyticsDynamics, p.testID)
		in.Interval, in.Metric = "year", "retries"
		page := client.calendar(t, in)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"retries": 1})
		in.Period.Basis, in.Metric = "event", "launches"
		checkAnalyticsCounts(t, client.calendar(t, in).Totals, map[analyticsMetricID]int{"launches": 2})
	})
}

func testFuturePeriods(t *testing.T, c analyticsClient, pool *pgxpool.Pool) {
	f := newPortalReader(t, c.ctx, pool)
	start := f.now.Truncate(24 * time.Hour)
	in := analyticsGrouped(analyticsDynamics, f.testID)
	in.Period = &analyticsPeriod{"event", start.AddDate(0, 0, -1), start.AddDate(0, 0, 2)}
	in.Metric, in.Sort = "average_duration", &analyticsSort{"from", "desc"}
	page := c.calendar(t, in)
	now := page.Items[1]
	if !now.Partial || now.Future || !now.Selection.To.Equal(page.ServerTime) || !page.ObservedTo.Equal(page.ServerTime) ||
		!now.PreviousPeriod.From.Equal(in.Period.From) || !now.PreviousPeriod.To.Equal(start) {
		t.Error("неполный период не ограничен временем снимка")
	}
	checkResultValues(t, page.Items[2].Metrics, 0, "seconds", map[analyticsMetricID]string{"average_duration": ""})
	if page.Items[2].Metrics[0].Comparison.Previous != nil || page.Items[2].Metrics[0].Comparison.Relative != nil {
		t.Error("сравнение отсутствующих средних")
	}
	in.Metric = "assigned"
	page = c.calendar(t, in)
	future := page.Items[0]
	m := future.Metrics[0]
	if !future.Future || m.Value != nil || m.Cumulative != nil || m.Comparison != nil || len(m.DetailParts) != 0 {
		t.Error("будущий день показан как пустой прошедший")
	}
	in.Offset = 3
	if page = c.calendar(t, in); page.Total != 3 || len(page.Items) != 0 {
		t.Error("утрачено число интервалов за последней страницей")
	}
	in = analyticsGrouped(analyticsSummary, f.testID)
	in.Period = &analyticsPeriod{"assigned_at", start.AddDate(0, 0, 1), start.AddDate(0, 0, 2)}
	page = c.calendar(t, in)
	if !page.Future || page.PreviousPeriod != nil || page.ObservedTo != nil || len(page.Totals) == 0 {
		t.Fatal("неверные границы будущей сводки")
	}
	for _, m := range page.Totals {
		if m.Value != nil || m.Numerator != nil || m.Comparison != nil || m.Cumulative != nil {
			t.Errorf("будущее значение %s", m.ID)
		}
	}
}

func testPeriodExpiration(t *testing.T, c analyticsClient, pool *pgxpool.Pool) {
	f := newPortalReader(t, c.ctx, pool)
	v := f.publish(t, analyticsSingle(t), 1)
	in := calendarRequest(analyticsDynamics, "event", "2024-03-01T00:00:00Z", "2024-03-02T00:00:00Z")
	in.Metric, in.Filters.TestIDs = "expired", []string{f.testID}
	from := in.Period.From.Add(-time.Hour)
	for i := range 2 {
		a := analyticsPeer(t, f, i).assign(t, v, from)
		a.setWindow(t, c.ctx, pool, from, in.Period.From, nil)
		if i == 0 {
			if _, err := (pgAttemptStore{pool: pool}).state(c.ctx, a.owner, a.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	legacy := f.assign(t, v, from)
	f.exec(t, `UPDATE test_assignments SET status='expired',finished_at=now(),finish_reason='deadline' WHERE id=$1`, legacy.id)
	page := c.calendar(t, in)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"expired": 1})
	if page.Totals[0].Basis != "due_at" {
		t.Error("истечение отнесено к дате обработки")
	}
	in.Period.Basis, in.Period.From = "assigned_at", from
	page = c.calendar(t, in)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"expired": 2})
	in.Report, in.Metric = analyticsSummary, ""
	page = c.calendar(t, in)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"overdue_unstarted": 3})
	for _, series := range page.Series {
		if series.Metric == "overdue_unstarted" {
			t.Error("задолженность восстановлена задним числом")
		}
	}
}

// Проверяется и в минимальном образе API без /usr/share/zoneinfo.
func TestAnalyticsCalendar(t *testing.T) {
	in := calendarRequest(analyticsDynamics, "event", "2024-01-01T00:00:00+01:00", "2025-01-01T00:00:00+01:00")
	in.Timezone = "Europe/Berlin"
	c, err := in.calendar(in.Period.To)
	if err != nil || len(c.points) != 366 {
		t.Fatalf("високосный год: %d, %v", len(c.points), err)
	}
	for i, g := range c.points {
		want := 24 * time.Hour
		switch g.Label {
		case "2024-03-31":
			want -= time.Hour
		case "2024-10-27":
			want += time.Hour
		}
		if g.Selection.To.Sub(*g.Selection.From) != want || i > 0 && !g.Selection.From.Equal(*c.points[i-1].Selection.To) {
			t.Errorf("неверные границы суток %s", g.Label)
		}
	}
	in.Period.To = in.Period.To.Add(time.Microsecond)
	if _, err := in.calendar(in.Period.To); err == nil {
		t.Error("принято более 366 точек")
	}
	in = calendarRequest(analyticsSummary, "assigned_at", "2024-03-31T12:30:00+02:00", "2024-04-01T12:30:00+02:00")
	in.Timezone = "Europe/Berlin"
	c, err = in.calendar(in.Period.To)
	if err != nil || c.previous.From.Format(time.RFC3339) != "2024-03-30T12:30:00+01:00" {
		t.Fatalf("сравнение неполных суток: %v, %v", c.previous, err)
	}
	in.Timezone = "Europe/Moscow"
	in.Interval = "week"
	c, err = in.calendar(in.Period.To)
	if err != nil || len(c.points) != 2 || c.points[0].Label != "2024-03-25" || c.points[1].Label != "2024-04-01" {
		t.Fatalf("начало недели: %v", err)
	}
}

func TestAnalyticsSkippedDate(t *testing.T) {
	in := calendarRequest(analyticsDynamics, "event", "2011-12-29T00:00:00-10:00", "2012-01-01T00:00:00+14:00")
	in.Timezone = "Pacific/Apia"
	c, err := in.calendar(in.Period.To)
	if err != nil || len(c.points) != 2 || c.points[0].Label != "2011-12-29" || c.points[1].Label != "2011-12-31" {
		t.Fatalf("пропущенная дата попала в ряд: %+v, %v", c.points, err)
	}
	first, last := c.points[0], c.points[1]
	if first.Partial || last.Partial || !first.Selection.To.Equal(*last.Selection.From) ||
		last.PreviousPeriod == nil || !last.PreviousPeriod.From.Equal(in.Period.From) ||
		!last.PreviousPeriod.To.Equal(*last.Selection.From) ||
		!c.previous.From.Equal(in.Period.From.Add(-48*time.Hour)) || !c.previous.To.Equal(in.Period.From) {
		t.Fatalf("границы сравнения при пропуске суток: %+v, %+v", last.PreviousPeriod, c.previous)
	}
}

func TestAnalyticsRepeatedHour(t *testing.T) {
	// На местных часах конец раньше начала, фактическая длина периода 30 минут.
	in := calendarRequest(analyticsDynamics, "event", "2024-11-03T01:45:00-04:00", "2024-11-03T01:15:00-05:00")
	in.Timezone = "America/New_York"
	c, err := in.calendar(in.Period.To)
	if err != nil || len(c.points) != 1 || !c.points[0].Partial ||
		!c.points[0].Selection.From.Equal(in.Period.From) || !c.points[0].Selection.To.Equal(in.Period.To) ||
		!c.previous.From.Equal(in.Period.From.Add(-30*time.Minute)) || !c.previous.To.Equal(in.Period.From) {
		t.Fatalf("сравнение внутри повторного часа: %+v, %v", c, err)
	}
}

func TestAnalyticsRepeatedMidnight(t *testing.T) {
	in := calendarRequest(analyticsDynamics, "event", "2007-10-26T00:00:00+03:00", "2007-10-26T00:30:00+03:00")
	in.Timezone = "Asia/Amman"
	c, err := in.calendar(in.Period.To)
	if err != nil || len(c.points) != 1 || !c.starts[0].Equal(in.Period.From) || !c.points[0].Selection.To.Equal(in.Period.To) {
		t.Fatalf("первая полночь: %d точек, %v", len(c.points), err)
	}
	in.Period.To = in.Period.From.Add(25 * time.Hour)
	c, err = in.calendar(in.Period.To)
	if err != nil || len(c.points) != 1 || c.points[0].Partial || !c.starts[0].Equal(in.Period.From) {
		t.Fatalf("сутки с повторной полуночью: %d точек, %v", len(c.points), err)
	}
	// После первой полуночи часы перевели с 02:00 на 23:00 прошлой даты.
	// Диапазон должен попадать в тот же интервал при любом начале выборки.
	in = calendarRequest(analyticsDynamics, "event", "2010-03-04T23:00:00+08:00", "2010-03-04T23:30:00+08:00")
	in.Timezone = "Antarctica/Casey"
	c, err = in.calendar(in.Period.To)
	if err != nil || len(c.points) != 1 || !c.starts[0].Equal(in.Period.From) || !c.points[0].Selection.To.Equal(in.Period.To) {
		t.Fatalf("возврат к прошлой дате: %d точек, %v", len(c.points), err)
	}
}
