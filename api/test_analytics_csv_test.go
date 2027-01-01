package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type csvReport struct {
	params, totals, metric map[string]string
	data                   []map[string]string
}

func readAnalyticsCSV(t *testing.T, w *httptest.ResponseRecorder) csvReport {
	t.Helper()
	h := w.Header()
	if w.Code != 200 || h.Get("Content-Type") != "text/csv; charset=utf-8" || h.Get("Cache-Control") != "no-store" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) ||
		!regexp.MustCompile(`^attachment; filename="[-_a-zA-Z0-9]+\.csv"$`).MatchString(h.Get("Content-Disposition")) ||
		!strings.HasPrefix(w.Body.String(), "\uFEFF") {
		t.Fatalf("неверный ответ CSV: HTTP %d %v %.500s", w.Code, h, w.Body.String())
	}
	reader := csv.NewReader(strings.NewReader(w.Body.String()[3:]))
	reader.Comma = ';'
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 3 || rows[0][0] != "row_type" {
		t.Fatalf("неверная структура CSV: %v", err)
	}
	report := csvReport{params: map[string]string{}, totals: map[string]string{}}
	for _, row := range rows[1:] {
		values := map[string]string{}
		for i, name := range rows[0] {
			if _, exists := values[name]; exists {
				t.Fatalf("повтор столбца %q", name)
			}
			values[name] = row[i]
		}
		switch row[0] {
		case "parameter":
			report.params[values["key"]] = values["text"]
		case "total":
			report.totals[values["key"]] = values["value"]
		case "data":
			report.data = append(report.data, values)
		case "metric":
			report.metric = values
		case "excluded", "warning":
		default:
			t.Fatalf("тип строки %q", row[0])
		}
	}
	if report.params["total"] != strconv.Itoa(len(report.data)) || report.params["server_time"] == "" ||
		report.params["timezone"] != "UTC" || report.params["title"] == "" {
		t.Fatalf("параметры не соответствуют %d строкам: %v", len(report.data), report.params)
	}
	return report
}

func testAnalyticsCSV(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	admin := c.questionAdmin
	admin.handler = analyticsHandler(pool, pgAuthStore{pool})
	export := func(t *testing.T, in analyticsRequest) csvReport {
		t.Helper()
		in.Format = "csv"
		return readAnalyticsCSV(t, admin.request(ctx, "POST", analyticsExportPath, builderJSON(t, in)))
	}
	t.Run("Empty", func(t *testing.T) {
		out := export(t, analyticsReportRequest(analyticsResults))
		if len(out.data) != 0 || out.totals["results"] != "0" || out.totals["average_score"] != "" {
			t.Fatal(out)
		}
	})
	p, _ := completedResult(t, db)
	for _, report := range []analyticsReport{analyticsAssignments, analyticsResults, analyticsTests, analyticsPublications,
		analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions, analyticsAttempts,
		analyticsSections, analyticsQuestions, analyticsEvents, analyticsDistribution, analyticsDynamics, analyticsSummary} {
		t.Run(string(report), func(t *testing.T) {
			in := analyticsGrouped(report, p.testID)
			in.IncludePersonalData = report == analyticsEmployees
			switch report {
			case analyticsDynamics:
				in.Metric, in.Interval = "assigned", "year"
				in.Sort = &analyticsSort{"from", "desc"}
			case analyticsSummary:
				in.Interval = "year"
			case analyticsDistribution:
				var id string
				err := pool.QueryRow(ctx, "SELECT question_id::text,question_revision FROM test_assignment_answers LIMIT 1").Scan(&id, &in.Filters.QuestionRevision)
				if err != nil {
					t.Fatal(err)
				}
				in.Filters.QuestionIDs = []string{id}
			}
			out := export(t, in)
			if len(out.data) == 0 || len(out.totals) == 0 {
				t.Fatal("нет данных или итогов")
			}
			if report == analyticsDynamics && (len(out.data) != 100 || !strings.HasPrefix(out.data[0]["from"], "2099-")) {
				t.Fatal("нарушен порядок динамики")
			}
			if report == analyticsSummary && (len(out.data) <= 100 || out.totals["completed"] != "1") {
				t.Fatal("нет всех рядов сводки")
			}
			if report == analyticsPublications && out.data[0]["result_policy"] != "best" {
				t.Fatal(out.data[0])
			}
			if report == analyticsEmployees && out.data[0]["group_id"] != p.owner {
				t.Fatal(out.data[0])
			}
		})
	}
	t.Run("CreditedAttempts", func(t *testing.T) {
		in := analyticsGrouped(analyticsTests, p.testID)
		out := export(t, in)
		if out.params["attempt_scope"] != "credited" || out.totals["uncredited"] != "0" ||
			len(out.data) != 1 || out.data[0]["submitted"] != "1" || out.data[0]["launches"] != "2" {
			t.Error("выгрузка по тесту не разделяет итоговый зачёт и все запуски")
		}
		in.Metric, in.DetailPart, in.IncludePersonalData = "submitted", "records", true
		out = export(t, in)
		if len(out.data) != 1 || out.data[0]["attempt_number"] != "1" || out.data[0]["assignment_id"] != p.id {
			t.Error("в выгрузке завершений по команде нужна только засчитанная попытка")
		}
	})
	t.Run("FilteredLaunches", func(t *testing.T) {
		in := analyticsGrouped(analyticsTests, p.testID)
		in.Filters.AttemptNumber = &analyticsRange{Min: analyticsPtr(testNumber("2"))}
		out := export(t, in)
		if out.totals["launches"] != "1" || len(out.data) != 1 || out.data[0]["retries"] != "1" {
			t.Fatal("выгрузка по тесту не учитывает номер запуска")
		}
		in.Metric, in.DetailPart, in.IncludePersonalData = "launches", "records", true
		out = export(t, in)
		if len(out.data) != 1 || out.data[0]["attempt_number"] != "2" || out.data[0]["assignment_id"] != p.id {
			t.Fatal("выгрузка детализации содержит посторонние запуски")
		}
	})
	t.Run("SelectedMetric", func(t *testing.T) {
		in := analyticsGrouped(analyticsAttempts, p.testID)
		in.Metric, in.DetailPart, in.IncludePersonalData = "average_change", "records", true
		in.ComparisonSide = "previous"
		out := export(t, in)
		if len(out.data) != 1 || out.data[0]["value"] != "-100" || out.metric["sum"] != "-100" ||
			out.data[0]["attempt_number"] != "1" || out.params["comparison_side"] != "previous" {
			t.Fatalf("изменение процента: %+v", out)
		}
		in = analyticsGrouped(analyticsEvents, p.testID)
		in.GroupBy = "event_type"
		in.Selection = &analyticsSelection{Value: "submitted"}
		in.Metric, in.DetailPart, in.IncludePersonalData = "submitted", "records", true
		out = export(t, in)
		if len(out.data) != 1 || out.params["selection.value"] != "submitted" || out.data[0]["sequence_number"] != "1" ||
			out.data[0]["item_id"] == "" || out.data[0]["section_id"] == "" || out.data[0]["result_id"] != p.id {
			t.Fatalf("событие: %+v", out)
		}
		in = analyticsGrouped(analyticsResults, p.testID)
		in.Metric, in.DetailPart, in.IncludePersonalData = "failed_rate", "numerator", true
		out = export(t, in)
		if len(out.data) != 0 || out.metric["numerator"] != "0" || out.metric["denominator"] != "1" {
			t.Fatalf("пустой числитель: %+v", out)
		}
	})
	t.Run("QuestionBatches", func(t *testing.T) {
		s := analyticsSingle(t)
		part := &s.Sections[0]
		base := part.Items[0]
		part.Items = make([]snapshotItem, exportBatchSize+1)
		titles := map[string]string{}
		for i := range part.Items {
			item := base
			item.ID = creationID("item", t.Name(), strconv.Itoa(i)).String()
			item.QuestionID = creationID("question", t.Name(), strconv.Itoa(i)).String()
			item.Question.ID, item.SortOrder = item.QuestionID, i+1
			item.Question.Title = fmt.Sprintf("Вопрос %03d", i)
			titles[item.QuestionID] = item.Question.Title
			part.Items[i] = item
		}
		run := db.assign(t, s, assignmentPeriod{})
		run.send(t, attemptCommand{action: startAttempt})
		run.send(t, finishStep(rightChoice))
		for _, report := range []analyticsReport{analyticsQuestions, analyticsEvents} {
			in := analyticsGrouped(report, run.testID)
			if report == analyticsQuestions {
				in.Sort = &analyticsSort{"name", "desc"}
			} else {
				in.GroupBy = "placement"
			}
			out := export(t, in)
			if len(out.data) != len(titles) {
				t.Fatalf("%s: выгружено %d вопросов из %d", report, len(out.data), len(titles))
			}
			for i, row := range out.data {
				if row["label"] == "" || row["label"] != titles[row["question_id"]] ||
					report == analyticsQuestions && row["label"] != fmt.Sprintf("Вопрос %03d", exportBatchSize-i) {
					t.Fatalf("%s: неверный заголовок в строке %d", report, i)
				}
			}
		}
	})
	t.Run("AllRows", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		f.exec(t, `WITH people AS (
			INSERT INTO collaborators(lastname) SELECT 'Фамилия '||lpad(i::text,3,'0') FROM generate_series(1,260) i
			RETURNING id,lastname
		) INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
			creation_method,assigned_by,assigned_at,assignment_key)
			SELECT v.test_id,v.id,p.id,'manual','manual',v.published_by,now()-right(p.lastname,3)::int*interval '1 minute',p.lastname
			FROM test_versions v CROSS JOIN people p WHERE v.id=$1`, v.ID)
		in := analyticsGrouped(analyticsEmployees, f.testID)
		in.IncludePersonalData, in.Sort = true, &analyticsSort{"name", "desc"}
		grouped := export(t, in)
		in.Sort, in.Metric, in.DetailPart = &analyticsSort{"assigned_at", "asc"}, "assigned", "records"
		details := export(t, in)
		if len(grouped.data) != 260 || len(details.data) != 260 || grouped.totals["assigned"] != "260" {
			t.Fatal("потеря строк за пределами страницы")
		}
		for i, g := range grouped.data {
			d := details.data[i]
			if g["label"] != fmt.Sprintf("Фамилия %03d", 260-i) || g["assigned"] != "1" || d["staff_label"] != g["label"] ||
				d["collaborator_id"] != g["group_id"] || d["assignment_id"] == "" || d["value"] != "1" {
				t.Fatalf("строка %d: %v, %v", i, g, d)
			}
		}
	})
}

func TestAnalyticsCSVCells(t *testing.T) {
	file := &exportBuffer{limit: 1 << 16}
	c := newAnalyticsCSV(file)
	if err := c.header([]exportColumn{{"label", exportText}, {"score", exportNumber}, {"date", exportDate}}); err != nil {
		t.Fatal(err)
	}
	values := []string{"=1+1", "  +1", "\t\n-1", "\r@SUM(1)", "\u00a0\u200b\uFEFF\x01=2", "＠1", "-12.34"}
	const safe = "Раздел; «Пример», \"А\"\nВторая строка"
	const exact = "-9007199254740993.0000000000000001"
	const date = "2026-12-31T12:34:56.123456Z"
	for _, v := range append(values, safe) {
		if err := c.row(exportRow{"label": v, "score": exact, "date": date}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(file.data.String(), "\uFEFF")))
	reader.Comma = ';'
	rows, err := reader.ReadAll()
	if err != nil || len(rows) != len(values)+2 {
		t.Fatal(err, rows)
	}
	for i, v := range append(values, safe) {
		want := v
		if v != safe {
			want = "'" + v
		}
		if row := rows[i+1]; row[0] != want || row[1] != exact || row[2] != date {
			t.Fatalf("поле %q: %q", v, row)
		}
	}
}

func TestAnalyticsCSVValidation(t *testing.T) {
	for _, tc := range []struct{ name, corrupt string }{
		{"BOM", "x"}, {"Header", "\uFEFFwrong\n1\n"}, {"InvalidUTF8", "\uFEFFkey\n\xff\n"},
		{"Truncated", "\uFEFFkey\n"}, {"Width", "\uFEFFkey\n1;2\n"}, {"Quotes", "\uFEFFkey\n\"1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := &exportBuffer{limit: 1024}
			c := newAnalyticsCSV(file)
			if err := c.header([]exportColumn{{"key", exportText}}); err != nil {
				t.Fatal(err)
			}
			if err := c.row(exportRow{"key": "строка"}); err != nil {
				t.Fatal(err)
			}
			c.writer.Flush()
			file.data.Reset()
			file.data.WriteString(tc.corrupt)
			if err := c.finish(context.Background()); err == nil {
				t.Fatal("повреждённый файл признан корректным")
			}
		})
	}
}

func TestAnalyticsCSVLimit(t *testing.T) {
	h := newAnalyticsExporter(analyticsReader{}, nil)
	if h.maxBytes != 32<<20 || h.maxRows != 100_000 || h.timeout != 90*time.Second {
		t.Fatal("изменились ограничения выгрузки")
	}
	file := &exportBuffer{limit: h.maxBytes}
	c := newAnalyticsCSV(file)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := analyticsExport{ctx: ctx, maxRows: h.maxRows, writer: c}
	if err := c.header([]exportColumn{{"row_type", exportText}, {"value", exportNumber}}); err != nil {
		t.Fatal(err)
	}
	row := exportRow{"row_type": "data", "value": "-0.123456789012345678"}
	for i := 0; i < 100_000; i++ {
		if err := e.data(row); err != nil {
			t.Fatalf("строка %d: %v", i, err)
		}
	}
	if err := e.data(row); err != errExportLimit {
		t.Fatal("пропущена лишняя строка")
	}
	if err := c.finish(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := c.finish(ctx); err != context.Canceled {
		t.Fatal("отмена при проверке:", err)
	}
	if err := e.data(row); err != context.Canceled {
		t.Fatal("отмена при записи:", err)
	}
	file.limit = file.data.Len() + 1
	if n, err := file.Write([]byte("x")); n != 1 || err != nil {
		t.Fatal("точная граница", n, err)
	}
	if n, err := file.Write([]byte("y")); n != 0 || err != errExportLimit {
		t.Fatal("превышение размера", n, err)
	}
}
