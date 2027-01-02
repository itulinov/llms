package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func pdfCommand(t *testing.T, data []byte, name string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("%s: %v %s", name, err, stderr.String())
	}
	return string(out)
}

func pdfText(t *testing.T, data []byte) string {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("неполный PDF")
	}
	return pdfCommand(t, data, "pdftotext", "-layout", "-", "-")
}

func checkPDFText(t *testing.T, text string, want ...string) {
	t.Helper()
	flat := strings.Join(strings.Fields(text), " ")
	for _, s := range want {
		if !strings.Contains(flat, s) {
			t.Errorf("в PDF нет %q: %.900s", s, flat)
		}
	}
}

func testAnalyticsPDF(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	export := func(t *testing.T, in analyticsRequest) string {
		t.Helper()
		in.Format = "pdf"
		w := c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
		h := w.Header()
		if w.Code != 200 || h.Get("Content-Type") != "application/pdf" ||
			h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) || h.Get("Cache-Control") != "no-store" ||
			h.Get("X-Content-Type-Options") != "nosniff" ||
			!regexp.MustCompile(`^attachment; filename="[-_a-zA-Z0-9]+\.pdf"$`).MatchString(h.Get("Content-Disposition")) {
			t.Fatalf("ответ PDF: HTTP %d %v %.200s", w.Code, h, w.Body.Bytes())
		}
		data := w.Body.Bytes()
		text := pdfText(t, data)
		if in.Report == analyticsSummary {
			checkPDFBounds(t, data, text)
		}
		return text
	}
	t.Run("Empty", func(t *testing.T) {
		text := export(t, analyticsReportRequest(analyticsResults))
		checkPDFText(t, text, "Результаты", "Сформировано", "Часовой пояс UTC", "Строк данных 0", "Учтено результатов 0", "Нет данных")
	})
	p, _ := completedResult(t, db)
	for _, report := range []analyticsReport{analyticsAssignments, analyticsTests, analyticsPublications, analyticsEmployees,
		analyticsOrganizations, analyticsSubdivisions, analyticsPositions, analyticsAttempts, analyticsSections, analyticsQuestions, analyticsEvents} {
		t.Run(string(report), func(t *testing.T) {
			in := analyticsGrouped(report, p.testID)
			in.IncludePersonalData = report == analyticsEmployees
			text := export(t, in)
			checkPDFText(t, text, exportTitles[report], "Итоговые показатели", "Данные отчёта", "Диаграмма")
			if report == analyticsEmployees {
				checkPDFText(t, text, p.owner)
			} else if strings.Contains(text, p.owner) {
				t.Fatal("UUID сотрудника в агрегированном отчёте")
			}
		})
	}
	t.Run("Distribution", func(t *testing.T) {
		in := analyticsGrouped(analyticsDistribution, p.testID)
		var id string
		if err := pool.QueryRow(ctx, "SELECT question_id,question_revision FROM test_assignment_answers WHERE assignment_id=$1 LIMIT 1", p.id).
			Scan(&id, &in.Filters.QuestionRevision); err != nil {
			t.Fatal(err)
		}
		in.Filters.QuestionIDs = []string{id}
		checkPDFText(t, export(t, in), "Распределение ответов", "Отвечено 1", "Диаграмма / Выбрано", id)
	})
	t.Run("Results", func(t *testing.T) {
		in := analyticsGrouped(analyticsResults, p.testID)
		in.Filters.CollaboratorIDs = []string{p.owner}
		text := export(t, in)
		checkPDFText(t, text, "Средний процент 100", "Пройдено 1", "Не пройдено 0", "Выбрано сотрудников 1", "Строк данных 1", p.testID, "Диаграмма")
		if strings.Contains(text, p.owner) || strings.Contains(text, c.login) {
			t.Fatal("лишние персональные данные в PDF")
		}
	})
	t.Run("Details", func(t *testing.T) {
		in := analyticsGrouped(analyticsAttempts, p.testID)
		in.Metric, in.DetailPart, in.ComparisonSide, in.Format = "average_change", "records", "previous", "pdf"
		checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsExportPath, builderJSON(t, in)), 400, analyticsValidationFailed, "include_personal_data")
		in.IncludePersonalData = true
		text := export(t, in)
		checkPDFText(t, text, "Детализация", "Выбранный показатель", "-100", p.id, p.owner)
	})
	t.Run("Series", func(t *testing.T) {
		in := analyticsGrouped(analyticsSummary, p.testID)
		in.Interval = "year"
		in.Period.From = in.Period.From.AddDate(20, 0, 0)
		in.Period.To = in.Period.To.AddDate(-60, 0, 0)
		checkPDFText(t, export(t, in), "Сводка тестирования", "Завершено 1", "Диаграмма", "2020-01-01", "2039-01-01")
		in.Report, in.Metric, in.Sort = analyticsDynamics, "assigned", &analyticsSort{"from", "desc"}
		text := export(t, in)
		checkPDFText(t, text, "Динамика", "Строк данных 20", "Диаграмма", "2039-01-01", "2020-01-01")
		if strings.LastIndex(text, "2039-01-01") >= strings.LastIndex(text, "2020-01-01") {
			t.Fatal("таблица не сохранила обратную сортировку")
		}
	})
	t.Run("Limits", func(t *testing.T) {
		auth := &authService{store: pgAuthStore{pool}}
		h := newAnalyticsExporter(newAnalyticsReader(newAssignmentStore(pool)), auth)
		admin := c.questionAdmin
		in := analyticsGrouped(analyticsSummary, p.testID)
		in.Interval, in.Format = "year", "pdf"
		for _, small := range []bool{false, true} {
			if small {
				h.maxBytes = 512
				in = analyticsGrouped(analyticsResults, p.testID)
				in.Format = "pdf"
			}
			admin.handler = auth.RequireAuth(RequireRole("admin", h))
			w := admin.request(ctx, "POST", analyticsExportPath, builderJSON(t, in))
			checkQuestionHTTPError(t, w, 422, analyticsExportLimit, "")
			if w.Header().Get("Content-Disposition") != "" || bytes.Contains(w.Body.Bytes(), []byte("%PDF-")) ||
				len(h.reader.slots) != 0 || pool.Stat().AcquiredConns() != 0 {
				t.Fatal("передан неполный документ или не освобождены ресурсы")
			}
		}
		checkPDFText(t, export(t, in), "Результаты")
	})
}

type pdfWord struct {
	Left   float64 `xml:"xMin,attr"`
	Top    float64 `xml:"yMin,attr"`
	Right  float64 `xml:"xMax,attr"`
	Bottom float64 `xml:"yMax,attr"`
	Text   string  `xml:",chardata"`
}

// Сверяем текст и координаты из готового документа независимо от расчёта
// размеров в Go. Соседние слова не должны перекрывать друг друга.
func checkPDFBounds(t *testing.T, data []byte, text string) {
	t.Helper()
	var doc struct {
		Pages []struct {
			W     float64   `xml:"width,attr"`
			H     float64   `xml:"height,attr"`
			Words []pdfWord `xml:"word"`
		} `xml:"body>doc>page"`
	}
	boxes := pdfCommand(t, data, "pdftotext", "-bbox", "-", "-")
	if err := xml.Unmarshal([]byte(boxes), &doc); err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(strings.TrimSuffix(text, "\f"), "\f")
	if len(doc.Pages) < 2 || len(doc.Pages) != len(pages) || len(pages) > 200 {
		t.Fatalf("страниц текста %d, страниц PDF %d", len(pages), len(doc.Pages))
	}
	landscape := false
	for i, page := range doc.Pages {
		if min(page.W, page.H) != 595 || max(page.W, page.H) != 842 || len(page.Words) < 5 {
			t.Fatalf("пустая страница или неверный размер %d: %g x %g", i+1, page.W, page.H)
		}
		landscape = landscape || page.W > page.H
		if !strings.HasSuffix(strings.TrimSpace(pages[i]), fmt.Sprintf("Страница %d", i+1)) {
			t.Fatalf("сбита нумерация страниц на листе %d", i+1)
		}
		for j, w := range page.Words {
			if w.Left < 29 || w.Right > page.W-29 || w.Top < 15 || w.Bottom > page.H-15 || w.Right <= w.Left {
				t.Fatalf("слово выходит за поля страницы %d: %+v", i+1, w)
			}
			for _, prev := range page.Words[:j] {
				if min(w.Right, prev.Right)-max(w.Left, prev.Left) > 0.1 && min(w.Bottom, prev.Bottom)-max(w.Top, prev.Top) > 0.1 {
					t.Fatalf("наложение слов на странице %d: %+v и %+v", i+1, prev, w)
				}
			}
		}
	}
	if !landscape || doc.Pages[0].W != 595 {
		t.Fatal("ожидались книжная и альбомная ориентации")
	}
}

func pdfFixture(t *testing.T, report analyticsReport, total int64) (*analyticsPDF, *analyticsExport) {
	t.Helper()
	in := analyticsReportRequest(report)
	in.Format = "pdf"
	d := &analyticsPDF{file: &exportBuffer{limit: 32 << 20}, in: in}
	e := &analyticsExport{ctx: t.Context(), in: in, maxRows: pdfMaxRows, writer: d, at: in.Period.From}
	if err := e.begin(total, nil, nil, nil, nil, []analyticsExclusion{{Reason: "legacy_missing_sections", Count: 2}}); err != nil {
		t.Fatal(err)
	}
	return d, e
}

// Запускается также в штатном Alpine без Fontconfig, Poppler и файлов проекта.
func TestAnalyticsPDFEmbedded(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("TMPDIR", dir)
	t.Setenv("FONTCONFIG_FILE", dir+"/missing")
	d, e := pdfFixture(t, analyticsQuestions, 1)
	if err := e.data(exportRow{"row_type": "data", "label": "Кириллица — Й, ё, № 1", "difficulty": "48.1"}); err != nil {
		t.Fatal(err)
	}
	if err := d.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"/FontFile2", "/ToUnicode", "/OpenSans", "%%EOF"} {
		if !bytes.Contains(d.file.data.Bytes(), []byte(key)) {
			t.Errorf("нет %s", key)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatalf("временные файлы: %v, %v", files, err)
	}
}

func TestAnalyticsPDFLayout(t *testing.T) {
	d, e := pdfFixture(t, analyticsPublications, 65)
	if err := e.warnings([]string{"Проверьте источник данных"}); err != nil {
		t.Fatal(err)
	}
	const exact = "99999999999999.9999"
	const stamp = "2026-12-31T14:53:55.123456Z"
	for i := 1; i <= 65; i++ {
		row := exportRow{
			"row_type": "data", "label": fmt.Sprintf("Редакция%03d", i),
			"group_id": answerID1, "test_id": answerID2, "published_at": stamp,
			"version": strconv.Itoa(i), "min_possible_score": exact, "max_possible_score": "84.1666666666666667",
			"average_duration_change": "-12.125", "limited_comparability": "true", "passed": "0",
			"average_percent": "74.999", "total_duration": "0.000001",
		}
		if i == 1 {
			row["test_code"] = "Начало\r\n" + strings.Repeat("Ж", 5000) + "\nКонец\t📝"
		}
		if err := e.data(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	data := d.file.data.Bytes()
	text := pdfText(t, data)
	checkPDFText(t, text, "Публикации", "Нет итогов разделов до переноса 2", "Проверьте источник данных", "Начало", "Конец [U+1F4DD]", exact, stamp, "84.1666666666666667", "-12.125", "0.000001", "Столбцы 2 из")
	if strings.Count(text, "Ж") != 5000 || strings.Count(text, exact) != 65 || strings.Count(text, stamp) != 65 {
		t.Fatalf("потери в строках: %d букв, %d чисел, %d дат", strings.Count(text, "Ж"), strings.Count(text, exact), strings.Count(text, stamp))
	}
	labels := regexp.MustCompile(`Редакция[0-9]{3}`).FindAllString(text, -1)
	if len(labels) < 130 || len(labels)%65 != 0 {
		t.Fatalf("не повторились ключевые поля на каждой полосе: %d", len(labels))
	}
	for i, label := range labels {
		if want := fmt.Sprintf("Редакция%03d", i%65+1); label != want {
			t.Fatalf("ошибка порядка: %s вместо %s", label, want)
		}
	}
	for _, page := range strings.Split(strings.TrimSuffix(text, "\f"), "\f")[1:] {
		checkPDFText(t, page, "Публикации", "Данные отчёта", "UUID группы")
	}
	fonts := pdfCommand(t, data, "pdffonts", "-")
	if !regexp.MustCompile(`OpenSans\s+CID TrueType\s+Identity-H\s+yes\s+\w+\s+yes`).MatchString(fonts) {
		t.Fatal(fonts)
	}
	checkPDFBounds(t, data, text)
}

func TestAnalyticsPDFLimits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Run("Rows", func(t *testing.T) {
		d, e := pdfFixture(t, analyticsResults, 1000)
		for i := 1; i <= 1000; i++ {
			if err := e.data(exportRow{"row_type": "data", "label": fmt.Sprintf("Группа%04d", i), "results": strconv.Itoa(i)}); err != nil {
				t.Fatal(err)
			}
		}
		extra := exportRow{"row_type": "data", "label": "Лишняя"}
		if e.data(extra) != errExportLimit || d.row(extra) != errExportLimit || e.begin(1001, nil, nil, nil, nil, nil) != errExportLimit {
			t.Fatal("не сработал предел строк")
		}
		if err := d.finish(t.Context()); err != nil {
			t.Fatal(err)
		}
		text := pdfText(t, d.file.data.Bytes())
		checkPDFText(t, text, "Строк данных 1000", "Группа0001", "Группа1000 1000", "Диаграмма")
		if strings.Contains(text, "Лишняя") || strings.Count(text, "Группа0") != 1998 {
			t.Fatal("расхождение между диаграммой и таблицей")
		}
	})
	t.Run("Pages", func(t *testing.T) {
		d, e := pdfFixture(t, analyticsResults, 1)
		if err := e.data(exportRow{"row_type": "data", "label": strings.Repeat("Перенос\n", 11500)}); err != nil {
			t.Fatal(err)
		}
		if err := d.finish(t.Context()); err != errExportLimit || d.file.data.Len() != 0 {
			t.Fatalf("ожидался отказ до записи по числу страниц: %v", err)
		}
	})
	t.Run("Bytes", func(t *testing.T) {
		d, _ := pdfFixture(t, analyticsResults, 0)
		d.file.limit = 5000
		if err := d.finish(t.Context()); err != errExportLimit || d.file.data.Len() > 5000 {
			t.Fatalf("ошибка ограничения размера: %v", err)
		}
	})
	t.Run("Cancel", func(t *testing.T) {
		d, _ := pdfFixture(t, analyticsResults, 0)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := d.finish(ctx); err != context.Canceled || d.file.data.Len() != 0 {
			t.Fatalf("отмена не остановила запись: %v", err)
		}
	})
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatalf("остались файлы после ошибки: %v, %v", files, err)
	}
}

// Проверяем уже отрисованную диаграмму. В таблице даты идут в обратном
// порядке. На графике значения 8, 2 и пропуск следуют по календарю.
func TestAnalyticsPDFTimeline(t *testing.T) {
	d, e := pdfFixture(t, analyticsDynamics, 3)
	for i := 3; i >= 1; i-- {
		start := time.Date(2026, 12, i, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 0, 1)
		value := []*testNumber{analyticsInteger(8), analyticsInteger(2), nil}[i-1]
		g := analyticsGroup{Label: start.Format(time.DateOnly), Selection: analyticsSelection{From: &start, To: &end},
			Metrics: []analyticsMetric{{ID: "assigned", Value: value, Unit: "count"}}}
		if err := e.group("interval", g); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	data := d.file.data.Bytes()
	checkPDFText(t, pdfText(t, data), "Максимум 8", "2026-12-03 Назначено —", "2026-12-02 Назначено 2", "2026-12-01 Назначено 8")
	render := pdfCommand(t, data, "pdftoppm", "-singlefile", "-r", "72", "-png", "-")
	page, err := png.Decode(strings.NewReader(render))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{70, 18, 0} {
		height := 0
		x := (2*i + 1) * page.Bounds().Dx() / 6
		for y := 0; y < page.Bounds().Dy(); y++ {
			r, g, b, _ := page.At(x, y).RGBA()
			if r>>8 < 25 && g>>8 > 110 && b>>8 < 130 {
				height++
			}
		}
		if height < want-1 || height > want+1 {
			t.Errorf("высота столбца %d: %d вместо %d", i+1, height, want)
		}
	}
}
