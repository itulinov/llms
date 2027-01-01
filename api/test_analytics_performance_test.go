package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"
)

// Публикации и образцы выдачи строятся теми же функциями, что и в API.
// SQL меняет только даты и связи. В первом вопросе варьируем ответ и вес.
func loadPublication(t *testing.T, test, version int) *testSnapshot {
	card, questions := snapshotFixture(t)
	card.ID = creationID("load", "test", strconv.Itoa(test)).String()
	card.Name, card.Revision = fmt.Sprintf("Безопасность %d", test), int64(version)
	card.Status, card.TimeLimitSeconds, card.CompletionPeriodDays, card.ResultValidityDays = "active", nil, nil, nil
	card.Data.SchemaVersion, card.Data.PassingMode, card.Data.RequireAllSections = 2, "percent", false
	card.PassingPercent = analyticsPtr(testNumber("75"))
	card.Data.DeadlinePolicy = "hard"
	card.Data.Attempts = &testAttempts{Limit: 2, AllowAfterPass: true, ResultPolicy: "last"}
	if test == 4 {
		card.PassingPercent, card.Data.PassingMode = nil, "none"
	}
	part := &card.Sections[0]
	part.ID = creationID("load", card.ID, "part").String()
	part.Data.SchemaVersion, part.Data.PassingMode, part.PassingPercent = 2, "none", nil
	part.Data.Navigation = testNavigationOverrides{}
	part.SelectionMode, part.SelectionCount, part.OrderMode, part.TimeLimitSeconds = "all", nil, "sequential", nil
	part.Items = append(part.Items, card.Sections[1].Items...)
	card.Sections = card.Sections[:1]
	for i := 7; i <= 9; i++ {
		item := part.Items[0]
		q := questions[item.QuestionID]
		q.ID = creationID("load", "question", strconv.Itoa(i)).String()
		questions[q.ID], item.QuestionID = q, q.ID
		part.Items = append(part.Items, item)
	}
	for i := range part.Items {
		item := &part.Items[i]
		item.ID, item.SortOrder = creationID("load", card.ID, strconv.Itoa(i)).String(), i+1
		item.Points = analyticsPtr(testNumber("1"))
		if i == 0 {
			item.Points = analyticsPtr(testNumber(strconv.Itoa(4 + version)))
		}
	}
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	s, p := parseTestSnapshot(raw)
	if p != nil {
		t.Fatal(p)
	}
	return s
}

func loadVariant(t *testing.T, s *testSnapshot, correct bool) map[string]any {
	variant, _ := storedVariant(t, s)
	start := time.Unix(0, 0).UTC()
	a := newTestAttempt(variant, start, nil, nil)
	pairs := correctTestAnswers(&s.Sections[0].Items[4].Question)[0].Pairs
	answers := []string{rightChoice, answerIDs("option_ids", answerID2, answerID1), `{"text":"  Эталон  с пробелами "}`,
		`{"value":-999999999.999999}`, string(builderJSON(t, testAnswer{Pairs: pairs})), answerIDs("ordered_ids", answerID1, answerID2),
		rightChoice, rightChoice, rightChoice}
	if !correct {
		answers[0] = wrongChoice
	}
	now := start
	for i, answer := range answers {
		a.issueQuestion(now)
		cmd := moveStep(i+2, answer)
		if i == len(answers)-1 {
			cmd = finishStep(answer)
		}
		cmd.itemID = s.Sections[0].Items[i].ID
		now = now.Add(time.Second)
		if err := a.submit(cmd, now); err != nil {
			t.Fatal(err)
		}
	}
	r, err := a.record(now, false)
	if err != nil {
		t.Fatal(err)
	}
	var issues []map[string]any
	for i, q := range r.questions {
		if q.maxAttempts != 1 || q.correct == nil || *q.correct != (i != 0 || correct) {
			t.Fatalf("оценка ответа %d", i+1)
		}
		issues = append(issues, map[string]any{"item": q.itemID, "question": q.questionID, "rev": q.questionRevision,
			"points": pointsForPlayer(q.maxScore), "data": q.data, "answer": q.answer, "correct": q.correct})
	}
	return map[string]any{"ok": correct, "issues": issues, "result": r.data.Results[0], "passed": a.result.passed, "grade": a.result.grade}
}

func loadTemplates(t *testing.T) []byte {
	var templates []map[string]any
	for test := 1; test <= 4; test++ {
		for version := 1; version <= 2; version++ {
			s := loadPublication(t, test, version)
			templates = append(templates, map[string]any{"n": test, "v": version, "snapshot": s,
				"variants": []any{loadVariant(t, s, false), loadVariant(t, s, true)}})
		}
	}
	return builderJSON(t, templates)
}

func TestAnalyticsLoadTemplates(t *testing.T) {
	if a, b := loadTemplates(t), loadTemplates(t); !json.Valid(a) || !slices.Equal(a, b) {
		t.Fatal("неверные публикации")
	}
}

func TestAnalyticsLoadPercentiles(t *testing.T) {
	var times []time.Duration
	for n := 50; n > 0; n-- {
		times = append(times, time.Duration(n)*time.Millisecond)
	}
	if loadPercentile(times, 50) != 25*time.Millisecond || loadPercentile(times, 95) != 48*time.Millisecond ||
		loadPercentile(times[:3], 95) != 50*time.Millisecond || times[0] != 50*time.Millisecond {
		t.Fatal("неверный ранг или изменён исходный ряд")
	}
}

func loadData(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	sql, err := os.ReadFile("../postgres/tests/testing_analytics_load.sql")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "CREATE TEMP TABLE load_input AS SELECT $1::jsonb AS docs,(now() AT TIME ZONE 'UTC')::date AS anchor", loadTemplates(t)); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		start := time.Now()
		if _, err = conn.Exec(ctx, "SELECT pg_temp.load_batch($1)", i); err != nil {
			t.Fatalf("пакет %d: %+v", i, err)
		}
		t.Logf("пакет %d: %s", i, time.Since(start))
	}
	if _, err = conn.Exec(ctx, "VACUUM ANALYZE"); err != nil {
		t.Fatal(err)
	}
	var valid bool
	if err = conn.QueryRow(ctx, "SELECT pg_temp.check_load()").Scan(&valid); err != nil || !valid {
		t.Fatalf("проверка связей, выдачи и баллов: %v", err)
	}
}

func openLoadStand(t *testing.T) loadStand {
	t.Helper()
	raw := os.Getenv("LMS_ANALYTICS_LOAD_URL")
	if raw == "" {
		t.Skip("запуск через node tests/test-analytics-load.mjs")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Minute)
	t.Cleanup(cancel)
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || !regexp.MustCompile(`^llms_load_[a-f0-9]{32}$`).MatchString(cfg.ConnConfig.Database) {
		t.Fatal("нужна временная БД")
	}
	trace := &loadTrace{}
	cfg.ConnConfig.Tracer = trace
	cfg.MaxConns = 12
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return loadStand{ctx: ctx, pool: pool, trace: trace}
}

func TestAnalyticsLoadData(t *testing.T) {
	l := openLoadStand(t)
	loadData(t, l.ctx, l.pool)
}

func TestAnalyticsPerformance(t *testing.T) {
	l := openLoadStand(t)
	t.Setenv("TMPDIR", t.TempDir())
	var people, assigned, runs, issued, events int
	var version, settings string
	err := l.pool.QueryRow(l.ctx, `SELECT version(), concat('shared_buffers=',current_setting('shared_buffers'),
        ', work_mem=',current_setting('work_mem')),  (SELECT count(*) FROM collaborators), count(*),
        (SELECT count(*) FROM test_assignment_attempts), (SELECT count(*) FROM test_assignment_answers),
        (SELECT count(*) FROM test_answer_attempts), min(assigned_at)+interval '300 days' FROM test_assignments`).
		Scan(&version, &settings, &people, &assigned, &runs, &issued, &events, &l.end)
	t.Logf("%s, %s, пул %d: сотрудников %d, назначений %d, попыток %d, вопросов %d, событий %d", version, settings, l.pool.Stat().MaxConns(), people, assigned, runs, issued, events)
	if err != nil || people != 10000 || assigned != 100000 || runs != 129000 || issued != 1161000 || events != 1152000 {
		t.Fatalf("неверный объём: %v", err)
	}
	l.admin, l.peer = questionAdmins(t, l.ctx, l.pool)
	l.admin.handler = analyticsHandler(l.pool, pgAuthStore{l.pool})
	l.peer.handler = l.admin.handler
	cases := l.cases(t)
	for _, s := range cases {
		t.Run(s.name, func(t *testing.T) { l.explain(t, s); l.measure(t, s); l.checkFree(t) })
	}
	for _, format := range []string{"csv", "xlsx", "pdf"} {
		t.Run(format, func(t *testing.T) { l.export(t, format, 3); l.checkFree(t) })
	}
	t.Run("parallel", func(t *testing.T) { l.parallel(t, cases[0]) })
	t.Run("cancel", func(t *testing.T) { l.cancel(t, cases[0]) })
	t.Run("player", func(t *testing.T) { l.player(t, cases[0]); l.checkFree(t) })
}

type loadTrace struct{ count atomic.Int64 }
type loadPlanKey struct{}
type loadQuery struct {
	pgx.TraceQueryStartData
	at    time.Time
	spent time.Duration
}

func (p *loadTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	p.count.Add(1)
	if queries, ok := ctx.Value(loadPlanKey{}).(*[]loadQuery); ok && strings.HasPrefix(strings.TrimSpace(d.SQL), "WITH ") {
		// Между расчётом рядов и диаграмм меняется начало периода.
		d.Args = slices.Clone(d.Args)
		for i, arg := range d.Args {
			if named, ok := arg.(pgx.NamedArgs); ok {
				d.Args[i] = maps.Clone(named)
			}
		}
		*queries = append(*queries, loadQuery{TraceQueryStartData: d, at: time.Now()})
		return context.WithValue(ctx, loadPlanKey{}, &(*queries)[len(*queries)-1])
	}
	return ctx
}

func (*loadTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if q, ok := ctx.Value(loadPlanKey{}).(*loadQuery); ok {
		q.spent = time.Since(q.at)
	}
}

type loadStand struct {
	ctx         context.Context
	pool        *pgxpool.Pool
	trace       *loadTrace
	admin, peer questionAdmin
	end         time.Time
}
type loadCase struct {
	name  string
	in    analyticsRequest
	limit time.Duration
	total int64 // число групп или записей до пагинации, в сводке — назначений
}

func (l loadStand) cases(t *testing.T) []loadCase {
	request := func(report analyticsReport, days int) analyticsRequest {
		in := analyticsReportRequest(report)
		in.Period.From, in.Period.To = l.end.AddDate(0, 0, -days), l.end
		return in
	}
	var test, version, org string
	err := l.pool.QueryRow(l.ctx, `SELECT test_id::text,test_version_id::text,org_id::text
        FROM test_assignments WHERE status='completed' AND assigned_at>=$1
        GROUP BY 1,2,3 ORDER BY count(*) DESC,1,2,3 LIMIT 1`, l.end.AddDate(0, 0, -30)).Scan(&test, &version, &org)
	if err != nil {
		t.Fatal(err)
	}
	all := request(analyticsSummary, 300)
	all.Interval = "month"
	first := request(analyticsResults, 30)
	first.Limit = 1
	next := first
	next.Offset = 1
	combined := request(analyticsResults, 30)
	combined.Filters = analyticsFilters{TestIDs: []string{test}, TestVersionIDs: []string{version}, OrgIDs: []string{org}}
	open := request(analyticsAssignments, 30)
	open.GroupBy, open.Filters.Open = "availability", analyticsPtr(true)
	late := request(analyticsAssignments, 300)
	late.Filters.OverdueUnstarted = analyticsPtr(true)
	distribution := request(analyticsDistribution, 30)
	distribution.Filters.QuestionIDs = []string{"30000000-0000-4000-8000-000000000001"}
	distribution.Filters.QuestionRevision = 11
	details := request(analyticsAssignments, 300)
	details.Metric, details.DetailPart = "completed_rate", "denominator"
	series := request(analyticsDynamics, 30)
	series.Metric = "completed"
	return []loadCase{
		{"summary30", request(analyticsSummary, 30), 2 * time.Second, 10000},
		{"summaryAll", all, 0, 100000},
		{"results", first, 2 * time.Second, 3}, {"next", next, 2 * time.Second, 3},
		{"employees", request(analyticsEmployees, 30), 2 * time.Second, 10000},
		{"subdivisions", request(analyticsSubdivisions, 30), 2 * time.Second, 24},
		{"publications", request(analyticsPublications, 30), 2 * time.Second, 8},
		{"combined", combined, 2 * time.Second, 2}, {"open", open, 2 * time.Second, 2}, {"overdue", late, 2 * time.Second, 1},
		{"questions", request(analyticsQuestions, 30), 5 * time.Second, 9},
		{"distribution", distribution, 5 * time.Second, 2},
		{"events", request(analyticsEvents, 30), 5 * time.Second, 9},
		{"details", details, 2 * time.Second, 99000}, {"dynamics", series, 2 * time.Second, 30},
	}
}

func (s loadCase) path() string {
	switch {
	case s.in.DetailPart != "":
		return analyticsDetailsPath
	case s.in.Report == analyticsSummary:
		return analyticsSummaryPath
	}
	return analyticsReportPath
}

func (l loadStand) read(ctx context.Context, s loadCase, body []byte) (time.Duration, error) {
	start := time.Now()
	w := l.admin.request(ctx, "POST", s.path(), body)
	elapsed := time.Since(start)
	if w.Code != 200 {
		return elapsed, fmt.Errorf("%s: HTTP %d %.350s", s.name, w.Code, w.Body)
	}
	var result struct {
		Report        analyticsReport
		Series, Items []json.RawMessage
		Total         int64
		Totals        []analyticsMetric
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Report != s.in.Report ||
		len(result.Items)+len(result.Series) == 0 {
		return elapsed, fmt.Errorf("%s: нет ожидаемых данных: %v total=%d", s.name, err, result.Total)
	}
	total := result.Total
	if s.in.Report == analyticsSummary {
		for _, m := range result.Totals {
			if m.ID == "assigned" {
				total, _ = strconv.ParseInt(exportDecimal(m.Value), 10, 64)
			}
		}
	}
	if total != s.total {
		return elapsed, fmt.Errorf("%s: размер выборки %d вместо %d", s.name, total, s.total)
	}
	if ctx.Value(loadPlanKey{}) != nil {
		for _, m := range result.Totals {
			if m.ID == "assigned" || m.ID == "results" || m.ID == "issued" || m.ID == "answered" || m.ID == "submitted" {
				fmt.Printf("%s: %s=%s ", s.name, m.ID, exportDecimal(m.Value))
			}
		}
		fmt.Printf("размер выборки=%d\n", total)
	}
	return elapsed, nil
}

// Берём SQL и параметры реального запроса только при прогреве. EXPLAIN
// выполняется отдельно, без влияния на измеряемый интервал.
func (l loadStand) explain(t *testing.T, s loadCase) {
	var queries []loadQuery
	ctx := context.WithValue(l.ctx, loadPlanKey{}, &queries)
	d, err := l.read(ctx, s, builderJSON(t, s.in))
	t.Logf("проба %s %s, запросов с CTE %d", s.name, d, len(queries))
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) == 0 {
		t.Fatalf("%s: нет плана", s.name)
	}
	var plan strings.Builder
	// EXPLAIN должен использовать те же локальные настройки планирования
	// и JIT, что и измеренный запрос. Вне снимка пул вернёт настройки БД.
	reader := newAnalyticsReader(newAssignmentStore(l.pool))
	for _, q := range queries {
		fmt.Fprintf(&plan, "Время запроса %v\n", q.spent)
		err := reader.read(l.ctx, func(ctx context.Context, snapshot analyticsSnapshot) error {
			rows, err := snapshot.tx.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS,TIMING OFF) "+q.SQL, q.Args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					return err
				}
				fmt.Fprintln(&plan, line)
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("LMS_ANALYTICS_PLANS"), s.name+".txt"), []byte(plan.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

func loadPercentile(times []time.Duration, p int) time.Duration {
	ordered := slices.Sorted(slices.Values(times))
	return ordered[(p*len(times)-1)/100]
}

func (l loadStand) tempBytes(t *testing.T) int64 {
	var n int64
	if err := l.pool.QueryRow(l.ctx, "SELECT temp_bytes FROM pg_stat_database WHERE datname=current_database()").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type loadSamples struct {
	times         []time.Duration
	temp, queries int64
	acquire       time.Duration
	peak          uint64
}

func (l loadStand) beginSamples(t *testing.T) loadSamples {
	return loadSamples{temp: l.tempBytes(t), queries: l.trace.count.Load(), acquire: l.pool.Stat().AcquireDuration()}
}

func (s *loadSamples) add(d time.Duration) {
	s.times = append(s.times, d)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	s.peak = max(s.peak, m.HeapAlloc)
}

func (l loadStand) logSamples(t *testing.T, name string, s loadSamples) time.Duration {
	p95 := loadPercentile(s.times, 95)
	t.Logf("%s: n=%d p50=%s p95=%s max=%s ошибок=0 SQL=%d ожидание пула=%v heap=%d временные файлы PostgreSQL=%d",
		name, len(s.times), loadPercentile(s.times, 50), p95, slices.Max(s.times), l.trace.count.Load()-s.queries,
		l.pool.Stat().AcquireDuration()-s.acquire, s.peak, l.tempBytes(t)-s.temp)
	return p95
}

func (l loadStand) sample(t *testing.T, name string, limit time.Duration, n int, call func() (time.Duration, error)) time.Duration {
	s := l.beginSamples(t)
	for i := 0; i < n; i++ {
		d, err := call()
		if err != nil {
			t.Fatalf("%s, измерение %d: %v", name, i+1, err)
		}
		s.add(d)
	}
	p95 := l.logSamples(t, name, s)
	if limit > 0 && p95 > limit {
		t.Errorf("%s p95=%v превышает %v", name, p95, limit)
	}
	return p95
}

func (l loadStand) measure(t *testing.T, s loadCase) {
	body := builderJSON(t, s.in)
	call := func() (time.Duration, error) { return l.read(l.ctx, s, body) }
	for range 5 {
		if _, err := call(); err != nil {
			t.Fatal(err)
		}
	}
	l.sample(t, s.name, s.limit, 50, call)
}

// Сверяем каждую строку с независимым списком назначений, вне секундомера.
// Файлы на 100 тысяч строк читаются последовательно.
func (l loadStand) exportRequest(format string) analyticsRequest {
	in := analyticsReportRequest(analyticsAssignments)
	in.Period.From, in.Period.To = l.end.AddDate(0, 0, -300), l.end
	if format == "pdf" {
		in.Period.From = l.end.AddDate(0, 0, -12)
	}
	in.Format, in.IncludePersonalData, in.Metric, in.DetailPart = format, true, "assigned", "records"
	return in
}

func (l loadStand) export(t *testing.T, format string, n int) {
	in := l.exportRequest(format)
	var ids []string
	err := l.pool.QueryRow(l.ctx, `SELECT array_agg(id::text ORDER BY id) FROM test_assignments
        WHERE assigned_at>=$1 AND assigned_at<$2`, in.Period.From, in.Period.To).Scan(&ids)
	if err != nil || len(ids) != map[string]int{"csv": 100000, "xlsx": 100000, "pdf": 1000}[format] {
		t.Fatalf("%s: %d записей: %v", format, len(ids), err)
	}
	body := builderJSON(t, in)
	limit := 30 * time.Second
	if format == "xlsx" {
		limit = time.Minute
		defer monitorLoadXLSX(t)()
	}
	l.sample(t, format, limit, n, func() (time.Duration, error) {
		start := time.Now()
		w := l.admin.request(l.ctx, "POST", analyticsExportPath, body)
		elapsed := time.Since(start)
		if w.Code != 200 || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) || w.Body.Len() > 32<<20 {
			return elapsed, fmt.Errorf("%s: HTTP %d %.250s", format, w.Code, w.Body)
		}
		t.Logf("%s %d строк, %d байт, %v", format, len(ids), w.Body.Len(), elapsed)
		switch format {
		case "csv":
			return elapsed, checkLoadCSV(w.Body, ids)
		case "xlsx":
			return elapsed, checkLoadXLSX(w.Body, ids)
		case "pdf":
			return elapsed, checkLoadPDF(t, w.Body.Bytes(), ids)
		}
		return elapsed, fmt.Errorf("неизвестный формат %s", format)
	})
}

func monitorLoadXLSX(t *testing.T) func() {
	stop := make(chan struct{})
	sizes := make(chan int64)
	go func() {
		var peak int64
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				sizes <- peak
				return
			case <-ticker.C:
				paths, _ := filepath.Glob(filepath.Join(os.TempDir(), "lms-xlsx-*", "*"))
				var bytes int64
				for _, p := range paths {
					if info, err := os.Stat(p); err == nil {
						bytes += info.Size()
					}
				}
				peak = max(peak, bytes)
			}
		}
	}()
	return func() {
		close(stop)
		t.Logf("временные файлы XLSX, максимум за время записи: %d байт", <-sizes)
	}
}

func checkLoadCSV(data io.Reader, ids []string) error {
	r := csv.NewReader(data)
	r.Comma = ';'
	r.ReuseRecord = true
	head, err := r.Read()
	if err != nil {
		return err
	}
	col := slices.Index(head, "assignment_id")
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if row[0] != "data" {
			continue
		}
		if col < 0 || len(ids) == 0 || row[col] != ids[0] {
			return fmt.Errorf("CSV расходится с SQL")
		}
		ids = ids[1:]
	}
	if len(ids) != 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func checkLoadXLSX(data io.Reader, ids []string) error {
	book, err := excelize.OpenReader(data)
	if err != nil {
		return err
	}
	defer book.Close()
	rows, err := book.Rows("Детализация")
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return io.ErrUnexpectedEOF
	}
	head, err := rows.Columns()
	if err != nil {
		return err
	}
	col := slices.Index(head, "assignment_id")
	for rows.Next() {
		row, err := rows.Columns()
		if err != nil || col < 0 || col >= len(row) || len(ids) == 0 || row[col] != ids[0] {
			return fmt.Errorf("XLSX расходится с SQL: %v", err)
		}
		ids = ids[1:]
	}
	if rows.Error() != nil || len(ids) != 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func checkLoadPDF(t *testing.T, data []byte, ids []string) error {
	pages := strings.Count(pdfText(t, data), "\f")
	if pages < 1 || pages > 200 {
		return fmt.Errorf("PDF содержит %d страниц", pages)
	}
	text := strings.Join(strings.Fields(pdfCommand(t, data, "pdftotext", "-", "-")), "")
	for _, id := range ids {
		if !strings.Contains(text, id) {
			return fmt.Errorf("в PDF нет назначения %s", id)
		}
	}
	t.Logf("PDF: %d страниц", pages)
	return nil
}

// Две равные группы активных попыток из одной волны, одинаковые публикации
// и команда перехода со штатной записью ответа, события и подтверждения.
func (l loadStand) player(t *testing.T, report loadCase) {
	const warm, count = 20, 400
	type move struct {
		owner string
		cmd   assignmentCommand
	}
	rows, err := l.pool.Query(l.ctx, `SELECT a.collaborator_id::text,a.id::text,p.id::text,a.revision,b.item_id::text
        FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
        JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.position=1
        WHERE a.status='in_progress' AND p.status='in_progress' AND b.answer IS NULL
        ORDER BY a.test_version_id,a.id LIMIT $1`, 2*(warm+count))
	if err != nil {
		t.Fatal(err)
	}
	var moves []move
	for rows.Next() {
		m := move{cmd: assignmentCommand{attemptCommand: moveStep(2, rightChoice)}}
		c := &m.cmd
		if err := rows.Scan(&m.owner, &c.assignmentID, &c.attemptID, &c.expectedRevision, &c.itemID); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		c.requestID = c.assignmentID
		moves = append(moves, m)
	}
	if rows.Err() != nil || len(moves) != 2*(warm+count) {
		t.Fatalf("нет активных попыток: %v", rows.Err())
	}
	store := pgAttemptStore{pool: l.pool}
	run := func(name string, start int) time.Duration {
		index := start
		call := func() (time.Duration, error) {
			m := moves[index]
			index += 2
			at := time.Now()
			result, err := store.transact(l.ctx, m.owner, m.cmd)
			elapsed := time.Since(at)
			if err != nil || result.replayed || result.acceptedRevision <= m.cmd.expectedRevision || result.state == nil || result.state.Position != 2 {
				return elapsed, fmt.Errorf("нет подтверждения перехода: %v", err)
			}
			return elapsed, nil
		}
		for range warm {
			if _, err := call(); err != nil {
				t.Fatal(err)
			}
		}
		return l.sample(t, name, 0, count, call)
	}
	control := run("контроль", 0)
	tag, err := l.pool.Exec(l.ctx, `UPDATE test_assignments SET due_at=now()-interval '1 minute'
        WHERE id IN (SELECT id FROM test_assignments WHERE status='assigned' ORDER BY id LIMIT 32)`)
	if err != nil || tag.RowsAffected() != 32 {
		t.Fatal("не подготовлены сроки", err)
	}
	body := builderJSON(t, report.in)
	done := make(chan error, 2)
	stop := make(chan struct{})
	go func() {
		for {
			if _, err := l.read(l.ctx, report, body); err != nil {
				done <- err
				return
			}
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
		}
	}()
	go func() {
		worker := attemptTimeoutWorker{store: store}
		for range 2 {
			if err := worker.batch(l.ctx); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	var mixed time.Duration
	func() {
		defer func() {
			close(stop)
			for range 2 {
				if err := <-done; err != nil {
					t.Error(err)
				}
			}
		}()
		mixed = run("совместно", 1)
	}()
	checkAttemptRows(t, l.ctx, l.pool, `SELECT count(*) FILTER (WHERE status='expired')=1032
        AND count(*) FILTER (WHERE status='assigned' AND due_at<=now() OR status='in_progress' AND next_timeout_at<=now())=0
        AND (SELECT count(*) FROM test_assignment_commands)=$1 FROM test_assignments`, len(moves))
	t.Logf("рост p95 команд: %.2f%%, обработано сроков 32", 100*float64(mixed-control)/float64(control))
	if mixed*100 > control*120 {
		t.Errorf("рост p95 команд больше 20%%: %s → %s", control, mixed)
	}
}

// У каждого запроса собственный recorder, оба администратора пользуются
// одним обработчиком и общим ограничителем числа чтений.
func (l loadStand) parallel(t *testing.T, s loadCase) {
	body := builderJSON(t, s.in)
	const readers = 10
	var samples loadSamples
	// До синхронного старта подготавливаем соединения в том же пуле.
	conns := make([]*pgxpool.Conn, readers)
	for i := range conns {
		c, err := l.pool.Acquire(l.ctx)
		if err != nil {
			for _, conn := range conns[:i] {
				conn.Release()
			}
			t.Fatal(err)
		}
		conns[i] = c
	}
	for _, conn := range conns {
		conn.Release()
	}
	waited := l.pool.Stat().EmptyAcquireCount()
	for wave := 0; wave < 6; wave++ {
		if wave == 1 {
			samples = l.beginSamples(t)
		}
		type result struct {
			elapsed time.Duration
			err     error
		}
		results := make(chan result, readers)
		start := make(chan struct{})
		for range readers {
			go func() { <-start; d, err := l.read(l.ctx, s, body); results <- result{d, err} }()
		}
		close(start)
		for range readers {
			r := <-results
			if r.err != nil {
				t.Error(r.err)
			}
			if wave > 0 {
				samples.add(r.elapsed)
			}
		}
		l.checkFree(t)
	}
	if l.pool.Stat().EmptyAcquireCount() != waited {
		t.Error("исчерпан пул соединений")
	}
	if !t.Failed() {
		l.logSamples(t, "10 читателей", samples)
	}

	data := builderJSON(t, l.exportRequest("csv"))
	results := make(chan int, 2)
	for _, admin := range []questionAdmin{l.admin, l.peer} {
		go func() { results <- admin.request(l.ctx, "POST", analyticsExportPath, data).Code }()
	}
	if _, err := l.read(l.ctx, s, body); err != nil {
		t.Error(err)
	}
	for range 2 {
		if code := <-results; code != 200 {
			t.Errorf("совместная выгрузка: HTTP %d", code)
		}
	}
	l.checkFree(t)
}

func (l loadStand) checkFree(t *testing.T) {
	t.Helper()
	activeExports.Lock()
	n := len(activeExports.sessions)
	activeExports.Unlock()
	if n != 0 || l.pool.Stat().AcquiredConns() != 0 {
		t.Fatalf("занято выгрузок %d, соединений %d", n, l.pool.Stat().AcquiredConns())
	}
	files, err := filepath.Glob(filepath.Join(os.TempDir(), "lms-xlsx-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("временные файлы XLSX: %v %v", files, err)
	}
}

func (l loadStand) cancel(t *testing.T, s loadCase) {
	// Ждём начала SQL на сервере, чтобы отмена успела прервать чтение.
	ctx, cancel := context.WithCancel(l.ctx)
	defer cancel()
	body := builderJSON(t, s.in)
	done := make(chan int, 1)
	go func() { done <- l.admin.request(ctx, "POST", s.path(), body).Code }()
	wait, stop := context.WithTimeout(l.ctx, 5*time.Second)
	defer stop()
	waitQuery := func(active bool) {
		t.Helper()
		for {
			var busy bool
			err := l.pool.QueryRow(wait, `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE datname=current_database()
            AND pid<>pg_backend_pid() AND state='active' AND query LIKE 'WITH %')`).Scan(&busy)
			if err != nil {
				t.Fatal(err)
			}
			if busy == active && (active || l.pool.Stat().AcquiredConns() == 0) {
				break
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitQuery(true)
	cancel()
	select {
	case code := <-done:
		if code != 503 {
			t.Fatalf("отмена HTTP %d", code)
		}
	case <-wait.Done():
		t.Fatal("чтение не отменено")
	}
	// При отмене драйвер уничтожает занятое соединение асинхронно.
	// Требуем освобождения слота и завершения запроса на самом сервере.
	waitQuery(false)
	l.checkFree(t)
	in := l.exportRequest("xlsx")
	in.Report, in.Metric = "attempts", "launches"
	w := l.admin.request(l.ctx, "POST", analyticsExportPath, builderJSON(t, in))
	checkQuestionHTTPError(t, w, 422, analyticsExportLimit, "")
	l.checkFree(t)
	if _, err := l.read(l.ctx, s, body); err != nil {
		t.Fatal(err)
	}
	l.checkFree(t)
}
