package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	errExportLimit = &analyticsError{analyticsExportLimit, "", "Отчёт превышает допустимый объём. Сузьте выборку"}
	errExportBusy  = &analyticsError{analyticsExportBusy, "", "Формирование отчёта уже выполняется. Повторите запрос позже"}
)

// Общий предел на процесс, в том числе при нескольких обработчиках.
// Храним только отпечатки действующих запросов, без токенов и ФИО.
var activeExports = exportRegistry{sessions: make(map[[sha256.Size]byte]bool)}

type exportRegistry struct {
	sync.Mutex
	sessions map[[sha256.Size]byte]bool
	stopping bool
	running  sync.WaitGroup
}

func (r *exportRegistry) reserve(session [sha256.Size]byte) bool {
	r.Lock()
	defer r.Unlock()
	if r.stopping || len(r.sessions) >= 2 || r.sessions[session] {
		return false
	}
	r.sessions[session] = true
	r.running.Add(1)
	return true
}

func (r *exportRegistry) release(session [sha256.Size]byte) {
	r.Lock()
	delete(r.sessions, session)
	r.Unlock()
	r.running.Done()
}

// После выхода из блокировки ни один обработчик уже не вызовет Add,
// даже если в момент остановки он ещё читал тело запроса.
func (r *exportRegistry) stopAccepting() {
	r.Lock()
	r.stopping = true
	r.Unlock()
}

type analyticsExporter struct {
	reader   analyticsReader
	auth     *authService
	timeout  time.Duration
	maxRows  int64
	maxBytes int
}

func newAnalyticsExporter(reader analyticsReader, auth *authService) analyticsExporter {
	return analyticsExporter{reader, auth, 90 * time.Second, 100_000, 32 << 20}
}

// Ограничение применяется при записи, включая заголовок и служебные строки.
// До проверки документа и сессии клиент не получает ни одного байта файла.
type exportBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *exportBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.data.Len() {
		return 0, errExportLimit
	}
	return b.data.Write(p)
}

func (h analyticsExporter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	ctx, cancel := context.WithTimeout(req.Context(), h.timeout)
	defer cancel()
	admin := ctx.Value(userKey{}).(user)
	start := time.Now()
	in, problem := readAnalyticsRequest(req)
	file := exportBuffer{limit: h.maxBytes}
	e := analyticsExport{ctx: ctx, in: in, maxRows: h.maxRows}
	code := "failed"
	defer func() {
		log.Printf("test_analytics_export admin=%s report=%s format=%s personal=%t rows=%d duration_ms=%d bytes=%d result=%s",
			admin.ID, in.Report, in.Format, in.IncludePersonalData, e.rows, time.Since(start).Milliseconds(), file.data.Len(), code)
	}()
	if problem != nil {
		code = writeAnalyticsError(w, problem)
		return
	}
	token, err := h.auth.token(req)
	if err != nil {
		code = "unauthorized"
		fail(w, http.StatusUnauthorized)
		return
	}
	session := sha256.Sum256(token)
	if !activeExports.reserve(session) {
		code = writeAnalyticsError(w, errExportBusy)
		return
	}
	defer activeExports.release(session)

	var contentType string
	switch in.Format {
	case "csv":
		e.writer = newAnalyticsCSV(&file)
		contentType = "text/csv; charset=utf-8"
	case "xlsx":
		book := newAnalyticsXLSX(&file, in)
		defer book.close()
		e.writer = book
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case "pdf":
		e.maxRows = min(e.maxRows, pdfMaxRows)
		e.writer = &analyticsPDF{file: &file, in: in}
		contentType = "application/pdf"
	default:
		code = writeAnalyticsError(w, unsupportedAnalytics("format"))
		return
	}
	err = h.reader.snapshot(ctx, h.timeout, e.build)
	if err == nil {
		err = e.writer.finish(ctx)
	}
	if err != nil {
		code = writeAnalyticsError(w, err)
		return
	}
	// Проверяем тот же токен вне REPEATABLE READ. pgAuthStore.session заново
	// проверяет срок сессии, активность учётной записи и роль в БД.
	current, err := h.auth.store.session(ctx, token)
	switch {
	case ctx.Err() != nil:
		code = writeAnalyticsError(w, ctx.Err())
		return
	case errors.Is(err, pgx.ErrNoRows), err == nil && current.ID != admin.ID:
		code = "unauthorized"
		fail(w, http.StatusUnauthorized)
		return
	case err != nil:
		code = "service_unavailable"
		fail(w, http.StatusServiceUnavailable)
		return
	case current.Role != "admin":
		code = "forbidden"
		fail(w, http.StatusForbidden)
		return
	}
	// Срок действует и для записи медленному клиенту, пока занят лимит
	// выгрузок. В обработчиках без поддержки дедлайна остаётся контекст.
	deadline, _ := ctx.Deadline()
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(deadline) == nil {
		defer controller.SetWriteDeadline(time.Time{})
	}
	name := fmt.Sprintf("%s_%s_%s_%s.%s", in.Report, in.Period.From.UTC().Format("20060102T150405Z"),
		in.Period.To.UTC().Format("20060102T150405Z"), e.at.Format("20060102T150405Z"), in.Format)
	header := w.Header()
	header.Set("Content-Type", contentType)
	header.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	header.Set("Content-Length", strconv.Itoa(file.data.Len()))
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	code = "transfer_failed"
	if n, err := w.Write(file.data.Bytes()); err == nil && n == file.data.Len() {
		code = "ok"
	}
}

type exportKind int

const (
	exportText exportKind = iota
	exportNumber
	exportDate
)

type exportColumn struct {
	key  string
	kind exportKind
}

// Ключи совпадают с полями API. Числа остаются десятичным текстом до
// записи конкретного формата. Пустая ячейка отличается от нуля.
type exportRow map[string]string

type analyticsDocument interface {
	header([]exportColumn) error
	row(exportRow) error
	finish(context.Context) error
}

type analyticsExport struct {
	ctx                  context.Context
	in                   analyticsRequest
	writer               analyticsDocument
	maxRows, rows, total int64
	at                   time.Time
	started              bool
}

func (e *analyticsExport) build(ctx context.Context, s analyticsSnapshot) error {
	s.export, e.at = e, s.at
	in := e.in
	if in.DetailPart != "" {
		var out analyticsResponse[analyticsRecord]
		if err := s.detailPage(ctx, in, &out); err != nil {
			return err
		}
	} else {
		// Число групп до LIMIT приходит вместе с общим итогом. Страницы
		// Admin не влияют ни на этот счётчик, ни на порядок строк курсора.
		in.Limit, in.Offset = int(e.maxRows)+1, 0
		var out analyticsResponse[analyticsGroup]
		if err := s.buildReport(ctx, in, &out); err != nil {
			return err
		}
		if in.Report == analyticsSummary {
			for _, line := range out.Series {
				out.Total += int64(len(line.Points))
			}
		}
		if !e.started || len(out.Items) > 0 {
			if err := e.groups(&out); err != nil {
				return err
			}
		}
	}
	if !e.started || e.rows != e.total {
		return io.ErrUnexpectedEOF
	}
	return ctx.Err()
}

var exportTitles = map[analyticsReport]string{
	analyticsSummary: "Сводка тестирования", analyticsAssignments: "Назначения", analyticsResults: "Результаты",
	analyticsTests: "Тесты", analyticsPublications: "Публикации", analyticsEmployees: "Сотрудники",
	analyticsOrganizations: "Организации", analyticsSubdivisions: "Подразделения", analyticsPositions: "Должности",
	analyticsAttempts: "Попытки", analyticsSections: "Разделы", analyticsQuestions: "Вопросы",
	analyticsDistribution: "Распределение ответов", analyticsEvents: "История отправок", analyticsDynamics: "Динамика",
}

func (in analyticsRequest) exportMetricColumns() []exportColumn {
	columns := []exportColumn{
		{"row_type", exportText}, {"key", exportText}, {"text", exportText},
		{"value", exportNumber}, {"unit", exportText}, {"basis", exportText},
		{"metric_sample_size", exportNumber}, {"numerator", exportNumber},
		{"denominator", exportNumber}, {"sum", exportNumber}, {"metric_excluded", exportNumber},
	}
	if in.Report == analyticsSummary || in.Report == analyticsDynamics {
		for _, key := range []string{"previous", "absolute", "relative", "percentage_points", "cumulative"} {
			columns = append(columns, exportColumn{key, exportNumber})
		}
	}
	return columns
}

func (in analyticsRequest) exportColumns() []exportColumn {
	columns := in.exportMetricColumns()
	add := func(kind exportKind, names ...string) {
		for _, name := range names {
			columns = append(columns, exportColumn{name, kind})
		}
	}
	if in.DetailPart != "" {
		add(exportText, "assignment_id", "result_id", "collaborator_id", "test_id", "test_version_id", "operation_id", "attempt_id", "section_id", "item_id")
		add(exportNumber, "attempt_number", "position", "section_position", "sequence_number")
		if _, staff := analyticsStaff[in.Report]; staff {
			add(exportText, "staff_label", "staff_source")
		}
		return columns
	}
	add(exportText, "group_by", "label")
	switch in.Report {
	case analyticsEmployees, analyticsOrganizations, analyticsSubdivisions, analyticsPositions:
		add(exportText, "group_id", "staff_source", "missing")
	case analyticsTests, analyticsPublications:
		add(exportText, "group_id", "test_id", "test_code")
		if in.Report == analyticsPublications {
			add(exportNumber, "version", "previous_version", "min_possible_score", "max_possible_score")
			add(exportDate, "published_at")
			add(exportText, "passing_mode", "result_policy", "limited_comparability")
		}
	case analyticsSummary, analyticsDynamics:
		add(exportDate, "from", "to", "previous_from", "previous_to")
		add(exportText, "future", "partial")
		if in.Report == analyticsSummary {
			add(exportText, "group_id", "test_id", "staff_source", "missing", "other")
			add(exportNumber, "version", "number", "bin")
		}
	case analyticsQuestions, analyticsEvents, analyticsSections:
		add(exportText, "test_id", "test_version_id", "section_id")
		add(exportNumber, "version")
		if in.Report != analyticsSections {
			add(exportText, "item_id", "section_name", "question_id", "question_type", "incomplete")
			add(exportNumber, "question_revision", "possible_score")
			if in.Report == analyticsQuestions {
				add(exportText, "small_sample")
			}
		}
	case analyticsDistribution:
		add(exportText, "group_id", "left_id", "right_id", "right_label", "question_type", "incomplete")
		add(exportNumber, "number", "bin")
	case analyticsResults, analyticsAttempts:
		add(exportText, "missing")
		add(exportNumber, "number", "bin", "possible_score")
	}
	rules, _ := in.Report.rules()
	ids := rules.metrics
	if in.Report == analyticsDynamics {
		ids = []analyticsMetricID{in.Metric}
	}
	if in.Report == analyticsSummary {
		ids = slices.Concat(ids, summaryChartMetrics)
	}
	for _, id := range ids {
		if in.metricColumn(id) {
			add(exportNumber, string(id))
		}
	}
	return columns
}

func exportTime(at *time.Time) string {
	if at == nil {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

func exportDecimal(n *testNumber) string {
	if n == nil {
		return ""
	}
	return string(*n)
}

func exportIndex(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// В описании параметров используются только проверенные структуры запроса.
// Документы публикаций, ответы и сведения сессии сюда не передаются.
func exportParameters(params map[string]string, prefix string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for key, val := range fields {
		text := string(val)
		if val[0] == '"' {
			if err := json.Unmarshal(val, &text); err != nil {
				return err
			}
		}
		params[prefix+"."+key] = text
	}
	return nil
}

func (e *analyticsExport) begin(total int64, observed *time.Time, previous *analyticsPeriod, selection *analyticsSelection, totals []analyticsMetric, excluded []analyticsExclusion) error {
	if total > e.maxRows {
		return errExportLimit
	}
	e.started, e.total = true, total
	in := e.in
	if err := e.writer.header(in.exportColumns()); err != nil {
		return err
	}
	params := map[string]string{
		"title": exportTitles[in.Report], "report": string(in.Report), "server_time": exportTime(&e.at),
		"period.from": exportTime(&in.Period.From), "period.to": exportTime(&in.Period.To), "period.basis": in.Period.Basis,
		"timezone": in.Timezone, "total": strconv.FormatInt(total, 10), "group_by": in.GroupBy,
		"attempt_scope": in.AttemptScope, "interval": in.Interval, "observed_to": exportTime(observed),
		"metric": string(in.Metric), "detail_part": in.DetailPart, "comparison_side": in.ComparisonSide,
		"include_personal_data": strconv.FormatBool(in.IncludePersonalData),
		"validity":              in.Filters.Validity,
	}
	if params["validity"] == "" {
		params["validity"] = "current,expired"
	}
	if previous != nil {
		params["previous_period.from"], params["previous_period.to"] = exportTime(&previous.From), exportTime(&previous.To)
	}
	if in.Sort != nil {
		params["sort"] = in.Sort.Field + " " + in.Sort.Direction
	}
	f := in.Filters
	if !in.IncludePersonalData && len(f.CollaboratorIDs) > 0 {
		params["filters.collaborator_count"] = strconv.Itoa(len(f.CollaboratorIDs))
		f.CollaboratorIDs = nil
	}
	if err := exportParameters(params, "filters", f); err != nil {
		return err
	}
	if selection != nil {
		if err := exportParameters(params, "selection", selection); err != nil {
			return err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(params)) {
		if params[k] != "" {
			if err := e.writer.row(exportRow{"row_type": "parameter", "key": k, "text": params[k]}); err != nil {
				return err
			}
		}
	}
	for _, m := range totals {
		if err := e.writer.row(exportMetric("total", m)); err != nil {
			return err
		}
	}
	for _, x := range excluded {
		if err := e.writer.row(exportRow{"row_type": "excluded", "key": x.Reason, "value": strconv.FormatInt(x.Count, 10)}); err != nil {
			return err
		}
	}
	return nil
}

func exportMetric(kind string, m analyticsMetric) exportRow {
	row := exportRow{"row_type": kind, "key": string(m.ID), "value": exportDecimal(m.Value), "unit": m.Unit, "basis": m.Basis,
		"metric_sample_size": strconv.FormatInt(m.SampleSize, 10), "metric_excluded": strconv.FormatInt(m.Excluded, 10),
		"numerator": exportDecimal(m.Numerator), "denominator": exportDecimal(m.Denominator),
		"sum": exportDecimal(m.Sum), "cumulative": exportDecimal(m.Cumulative)}
	if c := m.Comparison; c != nil {
		row["previous"], row["absolute"] = exportDecimal(c.Previous), exportDecimal(c.Absolute)
		row["relative"], row["percentage_points"] = exportDecimal(c.Relative), exportDecimal(c.PercentagePoints)
	}
	return row
}

func (e *analyticsExport) warnings(warnings []string) error {
	for _, warning := range warnings {
		if err := e.writer.row(exportRow{"row_type": "warning", "text": warning}); err != nil {
			return err
		}
	}
	return nil
}

func (e *analyticsExport) data(row exportRow) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if e.rows >= e.maxRows {
		return errExportLimit
	}
	if err := e.writer.row(row); err != nil {
		return err
	}
	e.rows++
	return nil
}

func (e *analyticsExport) details(out *analyticsResponse[analyticsRecord]) error {
	if err := e.begin(out.Total, out.ObservedTo, out.PreviousPeriod, out.Selection, out.Totals, out.Excluded); err != nil {
		return err
	}
	if err := e.writer.row(exportMetric("metric", *out.Metric)); err != nil {
		return err
	}
	return e.warnings(out.Warnings)
}

func (e *analyticsExport) record(r analyticsRecord) error {
	return e.data(exportRow{"row_type": "data", "assignment_id": r.AssignmentID, "result_id": r.ResultID,
		"collaborator_id": r.CollaboratorID, "test_id": r.TestID, "test_version_id": r.TestVersionID, "operation_id": r.OperationID,
		"attempt_id": r.AttemptID, "attempt_number": exportIndex(int64(r.AttemptNumber)), "section_id": r.SectionID, "item_id": r.ItemID,
		"position": exportIndex(int64(r.Position)), "section_position": exportIndex(int64(r.SectionPosition)),
		"sequence_number": exportIndex(r.SequenceNumber), "staff_label": r.StaffLabel, "staff_source": r.StaffSource, "value": exportDecimal(r.Value)})
}

func (e *analyticsExport) groups(out *analyticsResponse[analyticsGroup]) error {
	if !e.started {
		if err := e.begin(out.Total, out.ObservedTo, out.PreviousPeriod, nil, out.Totals, out.Excluded); err != nil {
			return err
		}
	}
	if err := e.warnings(out.Warnings); err != nil {
		return err
	}
	out.Warnings = nil
	if out.Report == analyticsSummary {
		for _, line := range out.Series {
			for _, g := range line.Points {
				if err := e.group(line.GroupBy, g); err != nil {
					return err
				}
			}
		}
	}
	for _, g := range out.Items {
		if err := e.group(out.GroupBy, g); err != nil {
			return err
		}
	}
	out.Items = nil
	return nil
}

func (e *analyticsExport) group(by string, g analyticsGroup) error {
	s := g.Selection
	row := exportRow{"row_type": "data"}
	if len(g.Metrics) == 1 && (e.in.Report == analyticsSummary || e.in.Report == analyticsDynamics) {
		row = exportMetric("data", g.Metrics[0])
	}
	row["group_by"], row["label"], row["group_id"] = by, g.Label, s.ID
	row["missing"], row["other"], row["staff_source"] = strconv.FormatBool(s.Missing), strconv.FormatBool(g.Other), g.StaffSource
	row["test_id"], row["test_version_id"], row["test_code"] = g.TestID, s.TestVersionID, g.TestCode
	row["version"], row["published_at"] = exportIndex(int64(g.Version)), exportTime(g.PublishedAt)
	row["previous_version"], row["limited_comparability"] = exportIndex(int64(g.PreviousVersion)), strconv.FormatBool(g.LimitedComparability)
	row["passing_mode"], row["result_policy"] = g.PassingMode, g.ResultPolicy
	row["min_possible_score"], row["max_possible_score"] = string(g.MinPossibleScore), string(g.MaxPossibleScore)
	row["from"], row["to"] = exportTime(s.From), exportTime(s.To)
	if p := g.PreviousPeriod; p != nil {
		row["previous_from"], row["previous_to"] = exportTime(&p.From), exportTime(&p.To)
	}
	row["future"], row["partial"] = strconv.FormatBool(g.Future), strconv.FormatBool(g.Partial)
	row["section_id"], row["section_name"], row["item_id"] = s.SectionID, g.SectionName, s.ItemID
	row["question_id"], row["question_revision"] = s.QuestionID, exportIndex(s.QuestionRevision)
	if g.QuestionID != "" {
		row["question_id"], row["question_revision"] = g.QuestionID, exportIndex(g.QuestionRevision)
	}
	row["question_type"], row["possible_score"] = string(g.QuestionType), exportDecimal(s.MaxScore)
	row["small_sample"], row["incomplete"] = strconv.FormatBool(g.SmallSample), strconv.FormatBool(g.Incomplete)
	row["left_id"], row["right_id"], row["right_label"] = s.LeftID, s.RightID, g.RightLabel
	row["number"] = exportIndex(int64(s.Number))
	if s.Bin != nil {
		row["bin"] = strconv.Itoa(*s.Bin)
	}
	for _, m := range g.Metrics {
		row[string(m.ID)] = exportDecimal(m.Value)
	}
	return e.data(row)
}
