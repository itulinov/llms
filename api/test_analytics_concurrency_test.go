package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Останавливаем только читающий пул перед выбранным SQL. Предыдущие
// запросы уже получили снимок, запись идёт через другое соединение.
type analyticsPause struct {
	before string
	pid    chan uint32
	resume chan struct{}
}

func (p *analyticsPause) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, p.before) {
		select {
		case p.pid <- conn.PgConn().PID():
		case <-p.resume:
			return ctx
		case <-ctx.Done():
			return ctx
		}
		select {
		case <-p.resume:
		case <-ctx.Done():
		}
	}
	return ctx
}

func (*analyticsPause) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// После отмены pgx может уничтожить соединение асинхронно. До конца
// очистки оно учитывается в AcquiredConns даже после выхода из обработчика.
func waitForAnalyticsRelease(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for pool.Stat().AcquiredConns() != 0 {
		select {
		case <-ctx.Done():
			t.Fatalf("после отмены остались занятые соединения: %d (%v)", pool.Stat().AcquiredConns(), ctx.Err())
		case <-ticker.C:
		}
	}
}

type analyticsRace struct {
	analyticsClient
	pool *pgxpool.Pool
}

func (c analyticsRace) during(t *testing.T, path string, in analyticsRequest, before string, change func()) *httptest.ResponseRecorder {
	t.Helper()
	pause := &analyticsPause{before, make(chan uint32), make(chan struct{})}
	cfg := c.pool.Config()
	cfg.ConnConfig.Tracer = pause
	reader, err := pgxpool.NewWithConfig(c.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	ctx, cancel := context.WithTimeout(c.ctx, 8*time.Second)
	defer cancel()
	admin := c.questionAdmin
	admin.handler = analyticsHandler(reader, pgAuthStore{c.pool})
	body := builderJSON(t, in)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- admin.request(ctx, "POST", path, body) }()

	var at time.Time
	select {
	case pid := <-pause.pid:
		err := c.pool.QueryRow(ctx, `SELECT xact_start FROM pg_stat_activity
			WHERE pid=$1 AND state='idle in transaction' AND backend_xmin IS NOT NULL`, pid).Scan(&at)
		if err != nil {
			t.Fatal("нет активного снимка PostgreSQL", err)
		}
	case w := <-done:
		t.Fatalf("запрос завершился до параллельной записи: HTTP %d %s", w.Code, w.Body)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	change()
	close(pause.resume)
	select {
	case w := <-done:
		out := questionResult[struct {
			ServerTime time.Time `json:"server_time"`
		}](t, w, 200)
		if !out.ServerTime.Equal(at) {
			t.Fatalf("server_time %v отличается от начала транзакции %v", out.ServerTime, at)
		}
		return w
	case <-ctx.Done():
		t.Fatal("чтение не завершилось после записи", ctx.Err())
		return nil
	}
}

// Между расчётом доступности и группировкой меняется состав выборки.
// Весь ответ, включая страницу и исключения, должен остаться прежним.
func (c analyticsRace) report(t *testing.T, in analyticsRequest, oldCount, newCount int, change func()) analyticsResponse[analyticsGroup] {
	t.Helper()
	old := c.page(t, in, oldCount)
	w := c.during(t, analyticsReportPath, in, ", states AS (", change)
	during := questionResult[analyticsResponse[analyticsGroup]](t, w, 200)
	old.ServerTime = during.ServerTime
	checkBuilderJSON(t, old, w.Body.String())
	after := c.page(t, in, newCount)
	if !after.ServerTime.After(during.ServerTime) {
		t.Fatal("повторный запрос не получил новое серверное время")
	}
	return after
}

func testAnalyticsConcurrency(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	author, editor := versionAdmins(t, ctx, pgTestStore{pool})
	db := portalPlayDB{ctx, pool, author}
	db.admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	results := resultReader{editor, ctx}
	results.handler = resultHandler(pool, pgAuthStore{pool})
	c := analyticsRace{analyticsClient{editor, ctx}, pool}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})

	t.Run("Finish", func(t *testing.T) {
		p := db.assign(t, analyticsSingle(t), assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		in := analyticsGrouped(analyticsSummary, p.testID)
		in.Period.From, in.Period.To = p.now.Add(-time.Hour), p.now.Add(time.Hour)
		in.Interval = "day"
		// Итоги и временные ряды уже прочитаны, диаграммы ещё нет.
		w := c.during(t, analyticsSummaryPath, in, summaryChartsSQL, func() {
			p.send(t, finishStep(rightChoice))
		})
		old := questionResult[analyticsResponse[analyticsGroup]](t, w, 200)
		for i, page := range []analyticsResponse[analyticsGroup]{old, c.calendar(t, in)} {
			checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 1, "launches": 1, "completed": i, "results": i})
			status := summarySeries(t, page, "status").Points
			if len(status) != 1 || status[0].Selection.Value != []string{"in_progress", "completed"}[i] {
				t.Fatalf("статус расходится с итогом: %+v", status)
			}
			if page.ObservedTo == nil || !page.ObservedTo.Equal(page.ServerTime) {
				t.Fatal("граница наблюдений не совпала со временем снимка")
			}
			for _, series := range page.Series {
				if series.GroupBy == "interval" && !slices.ContainsFunc(series.Points, func(g analyticsGroup) bool {
					return g.Partial && g.Selection.To != nil && g.Selection.To.Equal(page.ServerTime)
				}) {
					t.Fatalf("в ряду %s нет точки на границе снимка", series.Metric)
				}
			}
		}
	})
	t.Run("Cancel", func(t *testing.T) {
		p := db.assign(t, analyticsSingle(t), assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		analyticsPeer(t, p.portalReadFixture, 1).assign(t, testPublication{ID: p.version.TestVersionID}, p.now)
		in := assignmentReport(p.testID)
		in.GroupBy, in.Limit, in.Offset = "availability", 1, 1
		after := c.report(t, in, 2, 2, func() {
			cmd := assignmentCancelInput{p.out.Revision, raceReason}
			w := assignmentPost(t, db.admin, "/"+p.id+"/cancel", p.id, cmd)(ctx)
			checkAssignmentChange(t, w, p.id, p.out.Revision+1)
		})
		if after.Total != 2 || len(after.Items) != 1 || after.Items[0].Selection.Value != "cancelled" ||
			!slices.Contains(after.Excluded, analyticsExclusion{"cancelled", 1}) {
			t.Fatalf("отмена не отражена на второй странице: %+v", after.Excluded)
		}
		checkAnalyticsRate(t, after.Totals, "completed_rate", 0, 1, "0")
	})
	t.Run("Extend", func(t *testing.T) {
		due := attemptInstant(time.Now().Add(time.Hour))
		p := db.assign(t, analyticsSingle(t), assignmentPeriod{DueAt: &due})
		p.send(t, attemptCommand{action: startAttempt})
		in := assignmentReport(p.testID)
		in.Filters.DueAt = &analyticsDateRange{To: analyticsPtr(due.Add(time.Minute))}
		after := c.report(t, in, 1, 0, func() {
			cmd := &assignmentExtendInput{p.out.Revision, due.Add(time.Hour)}
			w := (scheduleClient{db.admin, ctx}).send(t, p.id, "extend", cmd)
			checkAssignmentChange(t, w, p.id, p.out.Revision+1)
		})
		if after.Total != 0 || len(after.Items) != 0 || len(after.Excluded) != 0 {
			t.Fatal("после продления остались строки с прежним сроком")
		}
	})
	t.Run("Reassign", func(t *testing.T) {
		p, _ := completedResult(t, db)
		in := assignmentReport(p.testID)
		in.GroupBy = "issuance"
		after := c.report(t, in, 1, 2, func() {
			cmd := assignmentReassignInput{Revision: p.out.Revision, assignmentVersion: p.version}
			assignmentAccepted(t, assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, cmd)(ctx))
		})
		checkAnalyticsCounts(t, after.Totals, map[analyticsMetricID]int{
			"primary": 1, "reassigned": 1, "recipients": 1, "completed": 1, "can_start": 1,
		})
	})
	t.Run("Invalidate", func(t *testing.T) {
		p, _ := completedResult(t, db)
		in := analyticsGrouped(analyticsEvents, p.testID)
		in.AttemptScope, in.Metric, in.DetailPart = "all_completed", "submitted", "records"
		in.Limit, in.Offset, in.Sort = 1, 1, &analyticsSort{"attempt_number", "asc"}
		// Аннулирование после расчёта показателя не должно опустошить
		// страницу исходных событий в той же детализации.
		w := c.during(t, analyticsDetailsPath, in, ", contributions(", func() {
			checkAssignmentChange(t, results.invalidate(t, p.id, p.id, p.out.Revision, raceReason), p.id, p.out.Revision+1)
		})
		old := questionResult[analyticsResponse[analyticsRecord]](t, w, 200)
		if old.Total != 2 || len(old.Items) != 1 || old.Items[0].ResultID != p.id || old.Items[0].AttemptNumber != 2 ||
			old.Items[0].SequenceNumber != 1 || len(old.Excluded) != 0 || old.Metric == nil {
			t.Fatal("аннулирование изменило страницу событий открытого отчёта")
		}
		checkAnalyticsCounts(t, []analyticsMetric{*old.Metric}, map[analyticsMetricID]int{"submitted": 2})
		after := c.details(t, in, in.Metric, in.DetailPart)
		if after.Total != 0 || len(after.Items) != 0 || !slices.Contains(after.Excluded, analyticsExclusion{"invalidated", 2}) {
			t.Fatalf("после аннулирования не исключены обе выдачи: %+v", after.Excluded)
		}
		checkAnalyticsCounts(t, after.Totals, map[analyticsMetricID]int{"submitted": 0})
	})
	t.Run("Transfer", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Завод')")
		dept := func(name string) string {
			return f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ($1,$2)", name, org)
		}
		a, b := dept("А"), dept("Б")
		const position = "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)"
		f.insert(t, position, a, f.owner)
		startResultPlayer(t, f, v, f.now).send(t, finishStep(rightChoice))
		f.assign(t, v, f.now)
		next := f.insert(t, position, b, f.owner)
		in := analyticsGrouped(analyticsSubdivisions, f.testID)
		in.Sort = &analyticsSort{"name", "asc"}
		after := c.report(t, in, 2, 2, func() {
			f.exec(t, "UPDATE collaborators SET main_position_id=$1 WHERE id=$2", next, f.owner)
		})
		if len(after.Items) != 2 || after.Items[0].Selection.ID != a || after.Items[0].StaffSource != "snapshot" ||
			after.Items[1].Selection.ID != b || after.Items[1].StaffSource != "current" {
			t.Fatal("перевод должен изменить только подразделение незапущенного назначения")
		}
		checkAnalyticsCounts(t, after.Items[0].Metrics, map[analyticsMetricID]int{"assigned": 1, "completed": 1})
		checkAnalyticsCounts(t, after.Items[1].Metrics, map[analyticsMetricID]int{"assigned": 1, "completed": 0})
	})
	t.Run("Publish", func(t *testing.T) {
		card, _ := singleSnapshotTest(t, ctx, pgTestStore{pool}, author)
		first := publishForRestore(t, ctx, author, card, card.ID)
		f := newPortalReader(t, ctx, pool)
		startResultPlayer(t, f, first, f.now).send(t, finishStep(`{"text":"Ошибка"}`))
		current := getBuilderCard(t, ctx, author, card.ID)
		current.Name = "Новая публикация"
		current = putBuilderCard(t, ctx, author, current)
		in := analyticsGrouped(analyticsPublications, card.ID)
		var second testPublication
		after := c.report(t, in, 1, 1, func() {
			second = publishForRestore(t, ctx, author, &current, first.ID)
		})
		if len(after.Items) != 2 || after.Items[0].Selection.ID != first.ID || after.Items[1].Selection.ID != second.ID ||
			after.Items[1].PreviousVersion != 1 || after.Items[1].Label != current.Name {
			t.Fatal("не обновился ряд публикаций теста")
		}
		checkAnalyticsCounts(t, after.Items[0].Metrics, map[analyticsMetricID]int{"results": 1})
		checkAnalyticsCounts(t, after.Items[1].Metrics, map[analyticsMetricID]int{"results": 0})
	})
}

func testAnalyticsLocks(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	// Один слот отчёта и всего два соединения в общем пуле API.
	cfg := pool.Config()
	cfg.MaxConns = 2
	shared, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Close()
	admin, db := resultClients(t, ctx, shared)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(shared, pgAuthStore{shared})

	t.Run("Player", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections = s.Sections[:1]
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := db.assign(t, s, assignmentPeriod{})
		in := assignmentReport(p.testID)
		in.GroupBy, in.Limit = "availability", 50
		r := newAnalyticsReader(newAssignmentStore(shared))
		for _, tc := range []struct {
			metric analyticsMetricID
			step   attemptCommand
		}{
			{"can_start", attemptCommand{action: startAttempt}},
			{"can_continue", moveStep(2, rightChoice)},
			{"can_continue", finishStep("null")},
		} {
			err := r.read(ctx, func(readCtx context.Context, snapshot analyticsSnapshot) error {
				var page analyticsResponse[analyticsGroup]
				if err := snapshot.buildReport(readCtx, in, &page); err != nil {
					return err
				}
				checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{tc.metric: 1})
				// Второе соединение должно принять команду до закрытия отчёта.
				commands, cancel := context.WithTimeout(readCtx, 4*time.Second)
				defer cancel()
				key, body := p.command(t, tc.step)
				p.accept(t, tc.step, key, p.postContext(commands, body))
				return nil
			})
			if err != nil {
				t.Fatal(tc.step.action, err)
			}
		}
		checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"completed": 1, "can_start": 0})
	})

	t.Run("CancelRead", func(t *testing.T) {
		p := db.assign(t, analyticsSingle(t), assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		before := analyticsHistory(t, ctx, pool)
		check, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		// Блокировка на отдельном соединении нужна только для гарантии,
		// что отмена попадёт в выполняемый SQL, а не в проверку сессии.
		tx, err := pool.Begin(check)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(check, "LOCK TABLE test_assignments IN ACCESS EXCLUSIVE MODE"); err != nil {
			t.Fatal(err)
		}
		in := assignmentReport(p.testID)
		body := builderJSON(t, in)
		request, cancel := context.WithCancel(check)
		defer cancel()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- c.request(request, "POST", analyticsReportPath, body) }()
		waitForBlockedRequests(t, check, tx, done, 1)
		cancel()
		select {
		case w := <-done:
			checkQuestionHTTPError(t, w, 503, analyticsTimeout, "")
		case <-check.Done():
			t.Fatal("отмена не прервала чтение", check.Err())
		}
		// pgx отменяет SQL асинхронно. Ждём исчезновения запроса из
		// очереди PostgreSQL, пока сама блокировка всё ещё удерживается.
		waitForBlockedRequests(t, check, tx, done, 0)
		waitForAnalyticsRelease(t, check, shared)
		if err := tx.Rollback(check); err != nil {
			t.Fatal(err)
		}
		// Повтор через тот же обработчик проверяет освобождение единственного слота.
		retry := analyticsClient{c.questionAdmin, check}
		checkAnalyticsCounts(t, retry.page(t, in, 1).Totals, map[analyticsMetricID]int{"active": 1})
		if before != analyticsHistory(t, check, pool) {
			t.Fatal("отмена или повтор чтения изменили данные")
		}
	})
}
