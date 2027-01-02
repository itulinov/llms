package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"
)

func openAnalyticsBook(t *testing.T, data []byte, details bool) *excelize.File {
	t.Helper()
	book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := book.Close(); err != nil {
			t.Error(err)
		}
	})
	want := []string{"Параметры", "Сводка", "Данные"}
	if details {
		want = append(want, "Детализация")
	}
	if names := book.GetSheetList(); !slices.Equal(names, want) {
		t.Fatalf("состав книги %q", names)
	}
	for _, name := range want {
		panes, err := book.GetPanes(name)
		if err != nil || !panes.Freeze || panes.YSplit != 1 || panes.TopLeftCell != "A2" {
			t.Fatalf("закрепление %s: %+v, %v", name, panes, err)
		}
		style, err := book.GetCellStyle(name, "A1")
		if err != nil || style == 0 {
			t.Fatalf("стиль заголовка %s: %d, %v", name, style, err)
		}
	}
	return book
}

func excelRows(t *testing.T, book *excelize.File, sheet string) []map[string]string {
	t.Helper()
	rows, err := book.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil || len(rows) == 0 {
		t.Fatalf("нет заголовков %s: %v", sheet, err)
	}
	data := make([]map[string]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		values := map[string]string{}
		for i, key := range rows[0] {
			if _, ok := values[key]; ok || key == "" {
				t.Fatalf("неверный заголовок %q в %s", key, sheet)
			}
			values[key] = ""
			if i < len(row) {
				values[key] = row[i]
			}
		}
		data = append(data, values)
	}
	return data
}

func excelValues(t *testing.T, book *excelize.File, name, field string) map[string]string {
	t.Helper()
	values := make(map[string]string)
	for _, row := range excelRows(t, book, name) {
		values[row["key"]] = row[field]
	}
	return values
}

func testAnalyticsXLSX(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	export := func(t *testing.T, in analyticsRequest) *excelize.File {
		t.Helper()
		in.Format = "xlsx"
		w := c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
		h := w.Header()
		if w.Code != 200 || h.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
			h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
			!regexp.MustCompile(`^attachment; filename="[-_a-zA-Z0-9]+\.xlsx"$`).MatchString(h.Get("Content-Disposition")) {
			t.Fatalf("ответ XLSX: HTTP %d %v %.200s", w.Code, h, w.Body.Bytes())
		}
		return openAnalyticsBook(t, w.Body.Bytes(), in.DetailPart != "")
	}
	t.Run("Empty", func(t *testing.T) {
		book := export(t, analyticsReportRequest(analyticsResults))
		params := excelValues(t, book, "Параметры", "text")
		totals := excelValues(t, book, "Сводка", "value")
		if len(excelRows(t, book, "Данные")) != 0 || totals["results"] != "0" || totals["average_score"] != "" || params["total"] != "0" || params["title"] != "Результаты" || params["server_time"] == "" {
			t.Fatal(params, totals)
		}
	})
	p, _ := completedResult(t, db)
	t.Run("Results", func(t *testing.T) {
		in := analyticsGrouped(analyticsResults, p.testID)
		in.Filters.CollaboratorIDs = []string{p.owner}
		book := export(t, in)
		params := excelValues(t, book, "Параметры", "text")
		data := excelRows(t, book, "Данные")
		if params["filters.collaborator_ids"] != "" || params["filters.collaborator_count"] != "1" || params["total"] != "1" ||
			len(data) != 1 || data[0]["passed"] != "1" || data[0]["average_percent"] != "100" || data[0]["failed"] != "0" {
			t.Fatal(params, data)
		}
	})
	t.Run("Details", func(t *testing.T) {
		in := analyticsGrouped(analyticsAttempts, p.testID)
		in.Metric, in.DetailPart, in.ComparisonSide, in.Format = "average_change", "records", "previous", "xlsx"
		checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in)), 400, analyticsValidationFailed, "include_personal_data")
		in.IncludePersonalData = true
		book := export(t, in)
		metric := excelRows(t, book, "Данные")
		rows := excelRows(t, book, "Детализация")
		if len(metric) != 1 || metric[0]["value"] != "-100" || metric[0]["key"] != "average_change" || len(rows) != 1 || rows[0]["value"] != "-100" ||
			rows[0]["attempt_number"] != "1" || rows[0]["assignment_id"] != p.id || rows[0]["collaborator_id"] != p.owner {
			t.Fatal(metric, rows)
		}
	})
	t.Run("Periods", func(t *testing.T) {
		in := analyticsGrouped(analyticsDynamics, p.testID)
		in.Metric, in.Interval, in.Sort = "assigned", "year", &analyticsSort{"from", "desc"}
		rows := excelRows(t, export(t, in), "Данные")
		if len(rows) != 100 || rows[0]["from"] != "72686" || rows[99]["from"] != "36526" {
			t.Fatalf("порядок интервалов: %d, %v", len(rows), rows[:min(1, len(rows))])
		}
		in = analyticsGrouped(analyticsSummary, p.testID)
		in.Interval = "year"
		book := export(t, in)
		if len(excelRows(t, book, "Данные")) <= 100 || excelValues(t, book, "Сводка", "value")["completed"] != "1" {
			t.Fatal("неполная сводка")
		}
	})
	t.Run("Distribution", func(t *testing.T) {
		in := analyticsGrouped(analyticsDistribution, p.testID)
		var id string
		err := pool.QueryRow(ctx, "SELECT question_id,question_revision FROM test_assignment_answers WHERE assignment_id=$1 LIMIT 1", p.id).
			Scan(&id, &in.Filters.QuestionRevision)
		if err != nil {
			t.Fatal(err)
		}
		in.Filters.QuestionIDs = []string{id}
		book := export(t, in)
		choices := 0
		for _, row := range excelRows(t, book, "Данные") {
			if row["choices"] == "1" && row["choice_rate"] == "100" {
				choices++
			}
		}
		if choices != 1 || excelValues(t, book, "Сводка", "value")["answered"] != "1" {
			t.Fatal("распределение не совпало с зачтённым ответом")
		}
	})
	t.Run("Size", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("TMPDIR", dir)
		auth := &authService{store: pgAuthStore{pool}}
		h := newAnalyticsExporter(newAnalyticsReader(newAssignmentStore(pool)), auth)
		h.maxBytes = 256
		admin := c.questionAdmin
		admin.handler = auth.RequireAuth(RequireRole("admin", h))
		in := analyticsGrouped(analyticsResults, p.testID)
		in.Format = "xlsx"
		w := admin.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
		checkQuestionHTTPError(t, w, 422, analyticsExportLimit, "")
		if w.Header().Get("Content-Disposition") != "" || bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
			t.Fatal("передан неполный документ")
		}
		checkExcelCleanup(t, dir)
	})
}

func TestAnalyticsXLSXCells(t *testing.T) {
	in := analyticsReportRequest(analyticsPublications)
	file := &exportBuffer{limit: 32 << 20}
	x := newAnalyticsXLSX(file, in)
	defer x.close()
	e := analyticsExport{ctx: context.Background(), in: in, writer: x, maxRows: 100_000, at: in.Period.From}
	labels := []string{`=HYPERLINK("https://example.org","текст")`, "+1", "-2", "@Имя", "\t =2\nкириллица", "https://example.org/",
		" <f>1+2</f> & «вариант»", strings.Repeat("Я", excelize.TotalCellChars-2) + "📝"}
	if err := e.begin(int64(len(labels)), nil, nil, nil, nil, []analyticsExclusion{{Reason: "legacy", Count: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := e.warnings([]string{"Проверьте выборку"}); err != nil {
		t.Fatal(err)
	}
	const exact = "99999999999999.9999"
	const stamp = "2026-12-31T14:53:55.123456Z"
	for i, label := range labels {
		row := exportRow{"row_type": "data", "label": label}
		if i == 0 {
			row["published_at"] = "2000-01-01T12:00:00Z"
			row["version"] = "9007199254740993"
			row["min_possible_score"] = exact
			row["max_possible_score"] = "14.0001"
			row["average_percent"] = "74.999"
			row["total_duration"] = "0.000001"
			row["passed"] = "0"
			row["average_score"] = "84.1666666666666667"
		} else if i == 1 {
			row["published_at"] = stamp
		}
		if err := e.data(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.finish(e.ctx); err != nil {
		t.Fatal(err)
	}
	book := openAnalyticsBook(t, file.data.Bytes(), false)
	summary := excelRows(t, book, "Сводка")
	if len(summary) != 2 || summary[0]["row_type"] != "excluded" || summary[0]["value"] != "2" || summary[1]["text"] != "Проверьте выборку" {
		t.Fatal(summary)
	}
	rows, err := book.GetRows("Данные", excelize.Options{RawCellValue: true})
	if err != nil || len(rows) != len(labels)+1 {
		t.Fatal(len(rows), err)
	}
	check := func(key string, line int, expected string, text bool, format string) {
		t.Helper()
		col := slices.Index(rows[0], key) + 1
		cell, err := excelize.CoordinatesToCellName(col, line)
		if err != nil {
			t.Fatal(key, err)
		}
		got, err := book.GetCellValue("Данные", cell, excelize.Options{RawCellValue: true})
		if err != nil || got != expected {
			t.Fatalf("%s %s: %.100q, нужно %.100q, %v", cell, key, got, expected, err)
		}
		kind, err := book.GetCellType("Данные", cell)
		// В OOXML число задаётся отсутствием атрибута t или явным t="n".
		if err != nil || text && kind != excelize.CellTypeInlineString || !text && kind != excelize.CellTypeUnset && kind != excelize.CellTypeNumber {
			t.Fatalf("%s %s: неверный тип %v, %v", cell, key, kind, err)
		}
		idx, err := book.GetCellStyle("Данные", cell)
		if err != nil {
			t.Fatal(err)
		}
		if idx != 0 {
			style, err := book.GetStyle(idx)
			if err != nil {
				t.Fatal(err)
			}
			if text && (style.Alignment == nil || !style.Alignment.WrapText) {
				t.Fatal("не включён перенос", cell)
			}
			if format != "" && (style.CustomNumFmt == nil || !strings.Contains(*style.CustomNumFmt, format)) {
				t.Fatalf("%s: ожидался формат %s", key, format)
			}
		} else if text || format != "" {
			t.Fatal("нет стиля", cell)
		}
	}
	check("published_at", 2, "36526.5", false, "yyyy-mm-dd")
	check("published_at", 3, stamp, true, "")
	check("version", 2, "9007199254740993", true, "")
	check("min_possible_score", 2, exact, true, "")
	check("max_possible_score", 2, "14.0001", false, "0.00")
	check("average_percent", 2, "74.999", false, `"%"`)
	check("total_duration", 2, "0.000001", false, "с")
	check("average_score", 2, "84.1666666666666667", true, "")
	check("passed", 2, "0", false, "")
	check("passed", 3, "", false, "")
	for i, label := range labels {
		check("label", i+2, label, true, "")
	}
	z, err := zip.NewReader(bytes.NewReader(file.data.Bytes()), int64(file.data.Len()))
	if err != nil {
		t.Fatal(err)
	}
	filters := 0
	for _, part := range z.File {
		r, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(part.Name, "externalLinks") || strings.HasSuffix(part.Name, ".bin") ||
			bytes.Contains(data, []byte(`TargetMode="External"`)) || bytes.Contains(data, []byte("<hyperlink")) ||
			regexp.MustCompile(`<f[ >]`).Match(data) {
			t.Fatalf("активное содержимое %s", part.Name)
		}
		if bytes.Contains(data, []byte("<autoFilter ")) {
			filters++
		}
		if part.Name == "xl/worksheets/sheet3.xml" {
			end, _ := excelize.ColumnNumberToName(len(rows[0]))
			ref := "$A$1:$" + end + "$" + strconv.Itoa(len(rows))
			if !bytes.Contains(data, []byte(ref)) {
				t.Fatalf("нет фильтра %s", ref)
			}
		}
	}
	if filters != 3 {
		t.Fatal("нет фильтров на всех листах", filters)
	}
}

func TestAnalyticsXLSXDetailUnits(t *testing.T) {
	// В сводке доля выражена в процентах. Исходные значения зависят от
	// показателя и могут быть баллами, количеством или длительностью.
	for _, tc := range []struct {
		metric     analyticsMetricID
		part, unit string
	}{
		{"weighted_percent", "numerator", "points"},
		{"weighted_percent", "denominator", "points"},
		{"passed_rate", "numerator", "count"},
		{"average_change", "records", "percentage_points"},
		{"average_duration_change", "records", "seconds"},
		{"average_percent_change", "records", "percent"},
	} {
		x := analyticsXLSX{in: analyticsRequest{Metric: tc.metric, DetailPart: tc.part}}
		if got := x.unit("value", exportRow{"row_type": "data"}); got != tc.unit {
			t.Errorf("%s/%s: получено %s, ожидалось %s", tc.metric, tc.part, got, tc.unit)
		}
	}
	x := analyticsXLSX{in: analyticsRequest{Metric: "passed_rate", DetailPart: "numerator"}}
	row := exportRow{"row_type": "metric", "unit": "percent"}
	for field, want := range map[string]string{"value": "percent", "absolute": "percentage_points", "relative": "percent"} {
		if got := x.unit(field, row); got != want {
			t.Errorf("сравнение долей, %s: получено %s, ожидалось %s", field, got, want)
		}
	}
}

func TestAnalyticsXLSXLimit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	h := newAnalyticsExporter(analyticsReader{}, nil)
	in := analyticsReportRequest(analyticsResults)
	file := &exportBuffer{limit: h.maxBytes}
	x := newAnalyticsXLSX(file, in)
	defer x.close()
	e := analyticsExport{ctx: context.Background(), in: in, writer: x, maxRows: h.maxRows, at: in.Period.From}
	if err := e.begin(100_000, nil, nil, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	row := exportRow{"row_type": "data", "label": strings.Repeat("Меры длины ", 15)}
	for i := 1; i <= 100_000; i++ {
		row["results"] = strconv.Itoa(i)
		if err := e.data(row); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := e.data(row); err != errExportLimit {
		t.Fatal("лишняя строка", err)
	}
	checkExcelSpill(t, x.dir)
	if err := x.finish(e.ctx); err != nil {
		t.Fatal(err)
	}
	checkExcelCleanup(t, dir)
	// Читаем большой лист тоже последовательно, без GetRows.
	book, err := excelize.OpenReader(bytes.NewReader(file.data.Bytes()), excelize.Options{UnzipXMLSizeLimit: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	rows, err := book.Rows("Данные")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		if n == 0 || n == 100_000 {
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil || len(cols) < 2 || n == 0 && cols[1] != "label" || n > 0 && (cols[1] != row["label"] || cols[len(cols)-1] != "100000") {
				t.Fatal(n, cols, err)
			}
		}
		n++
	}
	if err := rows.Error(); err != nil || n != 100_001 {
		t.Fatal(n, err)
	}
}

func checkExcelSpill(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		t.Fatal("не проверена запись временного файла", err)
	}
	for _, file := range files {
		info, err := file.Info()
		if err != nil || info.Mode().Perm()&0077 != 0 || info.Size() == 0 {
			t.Fatal(info, err)
		}
	}
}

func checkExcelCleanup(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatal("временные файлы не удалены", files, err)
	}
}

func xlsxWithSpill(t *testing.T, in analyticsRequest) *analyticsXLSX {
	t.Helper()
	x := newAnalyticsXLSX(&exportBuffer{limit: 32 << 20}, in)
	t.Cleanup(x.close)
	if err := x.header(in.exportColumns()); err != nil {
		t.Fatal(err)
	}
	row := exportRow{"row_type": "data", "label": strings.Repeat("Ж", 32767)}
	for range 260 {
		if err := x.row(row); err != nil {
			t.Fatal(err)
		}
	}
	checkExcelSpill(t, x.dir)
	return x
}

// Приостанавливаем упаковку после начала записи ZIP, пока на диске ещё
// лежит XML. После отмены имитируем задержку перед выходом из обработчика.
type pausedXLSX struct {
	context.Context
	file            *exportBuffer
	writing, resume chan struct{}
}

func (p *pausedXLSX) Err() error {
	if p.file.data.Len() > 0 && p.Context.Err() == nil {
		close(p.writing)
		<-p.resume
	}
	return p.Context.Err()
}

func TestAnalyticsXLSXShutdown(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	x := xlsxWithSpill(t, analyticsReportRequest(analyticsEmployees))
	exports := exportRegistry{sessions: make(map[[sha256.Size]byte]bool)}
	ctx, cancel := context.WithCancel(t.Context())
	pause := &pausedXLSX{ctx, x.file, make(chan struct{}), make(chan struct{})}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session := sha256.Sum256([]byte("first"))
		if !exports.reserve(session) {
			t.Error("выгрузка отклонена до остановки")
			return
		}
		defer exports.release(session)
		defer x.close()
		if err := x.finish(pause); err != context.Canceled {
			t.Errorf("ожидалась отмена при упаковке, получено %v", err)
		}
	}))
	defer server.Close()
	defer close(pause.resume)
	defer cancel()
	disconnected := make(chan struct{})
	go func() {
		defer close(disconnected)
		if resp, err := server.Client().Get(server.URL); err == nil {
			resp.Body.Close()
		}
	}()
	select {
	case <-pause.writing:
	case <-disconnected:
		t.Fatal("обработчик завершился до упаковки")
	case <-time.After(10 * time.Second):
		t.Fatal("упаковка не началась")
	}
	shutdown, expire := context.WithCancel(t.Context())
	expire()
	stopped := make(chan struct{})
	go func() {
		shutdownAPI(shutdown, server.Config, cancel, &exports)
		close(stopped)
	}()
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("соединение не закрыто по истечении срока остановки")
	}
	if ctx.Err() == nil {
		t.Fatal("после истечения срока остановки запрос не отменён")
	}
	second := sha256.Sum256([]byte("second"))
	if exports.reserve(second) {
		exports.release(second)
		t.Fatal("при остановке принята новая выгрузка")
	}
	select {
	case <-stopped:
		t.Fatal("API завершился до очистки XML")
	default:
	}
	pause.resume <- struct{}{}
	select {
	case <-stopped:
		checkExcelCleanup(t, dir)
	case <-time.After(5 * time.Second):
		t.Fatal("остановка не завершилась после очистки")
	}
}

func TestAnalyticsXLSXFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	in := analyticsReportRequest(analyticsQuestions)
	t.Run("Cancel", func(t *testing.T) {
		x := xlsxWithSpill(t, in)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := x.finish(ctx); err != context.Canceled || x.file.data.Len() != 0 {
			t.Fatal("отмена записи", err)
		}
	})
	checkExcelCleanup(t, dir)
	t.Run("Limits", func(t *testing.T) {
		x := newAnalyticsXLSX(&exportBuffer{limit: 32 << 20}, in)
		defer x.close()
		if err := x.header(in.exportColumns()); err != nil {
			t.Fatal(err)
		}
		if err := x.row(exportRow{"row_type": "data", "label": strings.Repeat("📝", 16384)}); err != errExportLimit {
			t.Fatal("строка обрезана", err)
		}
		tmp, err := os.CreateTemp(x.dir, "spill-")
		if err != nil {
			t.Fatal(err)
		}
		defer tmp.Close()
		if err = tmp.Truncate((512 << 20) + 1); err != nil {
			t.Fatal(err)
		}
		if err = x.finish(context.Background()); err != errExportLimit {
			t.Fatal("нет ограничения временного пространства", err)
		}
	})
	checkExcelCleanup(t, dir)
}

func TestAnalyticsXLSXValidation(t *testing.T) {
	x := newAnalyticsXLSX(&exportBuffer{limit: 32 << 20}, analyticsReportRequest(analyticsResults))
	defer x.close()
	if err := x.header(x.in.exportColumns()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := x.finish(ctx); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := x.validate(cancelled); err != context.Canceled {
		t.Fatal(err)
	}
	x.file.data.Truncate(x.file.data.Len() / 2)
	if err := x.validate(ctx); err != errResultData {
		t.Fatal("принят неполный ZIP", err)
	}
	for _, bad := range []string{
		"<row><c><f>1+1</f></c></row>",
		`<row><hyperlink ref="A1"/></row>`,
		`<Relationship TargetMode="External"/>`,
		"<row></row><row></row>",
		"<row>",
		`<sheet name="Чужой"/>`,
	} {
		if err := x.checkXML(ctx, strings.NewReader(bad), x.sheets[0], false); err != errResultData {
			t.Fatalf("принят XML %s: %v", bad, err)
		}
	}
}
