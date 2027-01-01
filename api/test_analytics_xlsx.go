package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"
)

type analyticsXLSX struct {
	file                              *exportBuffer
	in                                analyticsRequest
	book                              *excelize.File
	dir                               string
	sheets                            []*exportSheet
	headerStyle, textStyle, dateStyle int
	numbers                           map[string]int
	pendingBytes                      int
}

type exportSheet struct {
	stream  *excelize.StreamWriter
	columns []exportColumn
	cells   []any
	rows    int
}

func newAnalyticsXLSX(file *exportBuffer, in analyticsRequest) *analyticsXLSX {
	return &analyticsXLSX{file: file, in: in}
}

// Освобождаем и незавершённые потоки при отмене или ошибке курсора.
func (x *analyticsXLSX) close() {
	if x.book != nil {
		_ = x.book.Close()
		x.book = nil
	}
	if x.dir != "" {
		_ = os.RemoveAll(x.dir)
		x.dir = ""
	}
}

func (x *analyticsXLSX) styles() error {
	var err error
	x.headerStyle, err = x.book.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"24466B"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	if err != nil {
		return err
	}
	x.textStyle, err = x.book.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}, NumFmt: 49,
	})
	if err != nil {
		return err
	}
	date := `yyyy-mm-dd hh:mm:ss.000" UTC"`
	x.dateStyle, err = x.book.NewStyle(&excelize.Style{CustomNumFmt: &date})
	if err != nil {
		return err
	}
	// Сервер отдаёт процент от 0 до 100 и длительность в секундах.
	// Литералы оставляют исходные числа пригодными для сумм и фильтров.
	x.numbers = make(map[string]int)
	for _, style := range []struct{ unit, format string }{
		{"decimal", "0.0##############"}, {"points", "0.00#############"}, {"percent", `0.00#############"%"`},
		{"seconds", `0.000############" с"`}, {"percentage_points", `0.00#############" п.п."`},
	} {
		id, err := x.book.NewStyle(&excelize.Style{CustomNumFmt: &style.format})
		if err != nil {
			return err
		}
		x.numbers[style.unit] = id
	}
	return nil
}

func (x *analyticsXLSX) header(columns []exportColumn) error {
	dir, err := os.MkdirTemp("", "lms-xlsx-")
	if err != nil {
		return err
	}
	x.dir = dir
	x.book = excelize.NewFile(excelize.Options{TmpDir: dir})
	if err = x.styles(); err != nil {
		return err
	}
	if err = x.sheet("Параметры", []exportColumn{{"key", exportText}, {"text", exportText}}); err != nil {
		return err
	}
	metrics := x.in.exportMetricColumns()
	if err = x.sheet("Сводка", metrics); err != nil {
		return err
	}
	data := columns[len(metrics):]
	if x.in.DetailPart != "" {
		if err = x.sheet("Данные", metrics); err != nil {
			return err
		}
		return x.sheet("Детализация", append([]exportColumn{{"value", exportNumber}}, data...))
	}
	// Точки временных рядов дополнительно содержат выбранный показатель
	// и его сравнение с предыдущим периодом.
	if x.in.Report == analyticsDynamics || x.in.Report == analyticsSummary {
		data = columns[1:]
	}
	return x.sheet("Данные", data)
}

func (x *analyticsXLSX) sheet(name string, columns []exportColumn) error {
	if len(x.sheets) == 0 {
		if err := x.book.SetSheetName("Sheet1", name); err != nil {
			return err
		}
	} else if _, err := x.book.NewSheet(name); err != nil {
		return err
	}
	stream, err := x.book.NewStreamWriter(name)
	if err != nil {
		return err
	}
	if err = stream.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	s := &exportSheet{stream: stream, columns: columns, cells: make([]any, len(columns)), rows: 1}
	for i, c := range columns {
		width := max(18, len(c.key)+5)
		switch {
		case c.key == "label" || c.key == "text" || c.key == "staff_label" || c.key == "right_label" || c.key == "section_name":
			width = 58
		case strings.HasSuffix(c.key, "_id"):
			width = 41
		case c.kind == exportDate || c.key == "key":
			width = 33
		}
		if err = stream.SetColWidth(i+1, i+1, float64(width)); err != nil {
			return err
		}
		s.cells[i] = c.key
	}
	x.sheets = append(x.sheets, s)
	return stream.SetRow("A1", s.cells, excelize.RowOpts{StyleID: x.headerStyle, Height: 28})
}

func (x *analyticsXLSX) row(row exportRow) error {
	var s *exportSheet
	switch row["row_type"] {
	case "parameter":
		s = x.sheets[0]
	case "total", "excluded", "warning":
		s = x.sheets[1]
	case "metric":
		s = x.sheets[2]
	case "data":
		s = x.sheets[len(x.sheets)-1]
	default:
		return errResultData
	}
	for i, col := range s.columns {
		value := row[col.key]
		s.cells[i] = nil
		if value == "" {
			continue
		}
		x.pendingBytes += len(value) + 32
		if len(value) > excelize.TotalCellChars {
			// excelize молча обрезает строки на границе UTF-16.
			n := 0
			for _, r := range value {
				n += utf16.RuneLen(r)
			}
			if n > excelize.TotalCellChars {
				return errExportLimit
			}
		}
		if col.key == "text" && row["row_type"] == "parameter" {
			switch row["key"] {
			case "server_time", "observed_to", "period.from", "period.to", "previous_period.from", "previous_period.to", "selection.from", "selection.to":
				col.kind = exportDate
			case "total", "filters.collaborator_count", "filters.min_sample", "filters.question_revision", "selection.question_revision", "selection.number", "selection.bin", "selection.max_score":
				col.kind = exportNumber
			}
		}
		s.cells[i] = x.cell(col, value, row)
	}
	s.rows++
	if err := s.stream.SetRow("A"+strconv.Itoa(s.rows), s.cells); err != nil {
		return err
	}
	if x.pendingBytes >= 2*excelize.StreamChunkSize {
		x.pendingBytes = 0
		return x.checkTemp(true)
	}
	return nil
}

// Оцениваем частоту проверки по заполненным ячейкам. Сам предел относится
// к фактическому объёму временных XML, включая экранированные строки.
// При ошибке CreateTemp excelize продолжает увеличивать буфер в памяти.
func (x *analyticsXLSX) checkTemp(expectFile bool) error {
	entries, err := os.ReadDir(x.dir)
	if err != nil {
		return err
	}
	if expectFile && len(entries) == 0 {
		return errResultData
	}
	var size int64
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			return err
		}
		size += info.Size()
	}
	if size > 512<<20 {
		return errExportLimit
	}
	return nil
}

// Excel сохраняет до 15 значащих цифр. Не пропускаем длинные десятичные
// значения через float64 даже для вывода исходной строки.
func excelNumber(value string) (float64, bool) {
	n := strings.TrimPrefix(value, "-")
	if strings.Contains(n, ".") {
		n = strings.TrimSuffix(strings.TrimRight(n, "0"), ".")
	}
	digits := strings.TrimLeft(strings.Replace(n, ".", "", 1), "0")
	if len(digits) > 15 {
		return 0, false
	}
	f, err := strconv.ParseFloat(value, 64)
	return f, err == nil && strings.TrimPrefix(strconv.FormatFloat(f, 'f', -1, 64), "-") == n
}

func (x *analyticsXLSX) cell(c exportColumn, value string, row exportRow) excelize.Cell {
	switch c.kind {
	case exportDate:
		// Excel ограничивает отображение долей секунды миллисекундами.
		at, err := time.Parse(time.RFC3339Nano, value)
		if err == nil && at.Year() >= 1900 && at.Nanosecond()%1_000_000 == 0 {
			return excelize.Cell{StyleID: x.dateStyle, Value: at.UTC()}
		}
	case exportNumber:
		if n, ok := excelNumber(value); ok {
			unit := x.unit(c.key, row)
			style := x.numbers[unit]
			if style == 0 && strings.Contains(value, ".") {
				style = x.numbers["decimal"]
			}
			return excelize.Cell{StyleID: style, Value: n}
		}
	}
	// Строковый Value записывается в inlineStr. Поле Formula не заполняем.
	return excelize.Cell{StyleID: x.textStyle, Value: value}
}

func (x *analyticsXLSX) unit(key string, row exportRow) string {
	switch key {
	case "value", "previous", "absolute", "sum":
		if row["row_type"] != "data" || x.in.DetailPart == "" {
			if key == "absolute" && row["unit"] == "percent" {
				return "percentage_points"
			}
			return row["unit"]
		}
		key = strings.TrimSuffix(string(x.in.Metric), "_change")
		if x.in.Metric == "average_change" {
			return "percentage_points"
		}
		if key == "weighted_percent" {
			return "points"
		}
		if analyticsMetricID(key).isRatio() {
			return "count"
		}
	case "relative":
		return "percent"
	case "percentage_points", "average_change", "average_percent_change", "passed_rate_change":
		return "percentage_points"
	}
	switch {
	case analyticsMetricID(key).isRatio() || strings.HasSuffix(key, "_percent"):
		return "percent"
	case strings.HasSuffix(key, "_duration") || key == "average_duration_change":
		return "seconds"
	case strings.HasSuffix(key, "_score"):
		return "points"
	}
	return ""
}

// По умолчанию excelize сначала собирает ZIP целиком в собственном буфере.
// Записываем сразу в общий ограниченный буфер, проверяя и отмену запроса.
type xlsxOutput struct {
	ctx  context.Context
	file *exportBuffer
}

func (w xlsxOutput) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

func (x *analyticsXLSX) finish(ctx context.Context) error {
	for _, s := range x.sheets {
		if err := ctx.Err(); err != nil {
			return err
		}
		end, err := excelize.CoordinatesToCellName(len(s.columns), s.rows)
		if err != nil {
			return err
		}
		if err = x.book.AutoFilter(s.stream.Sheet, "A1:"+end, nil); err != nil {
			return err
		}
		if err = s.stream.Flush(); err != nil {
			return err
		}
	}
	if err := x.checkTemp(false); err != nil {
		return err
	}
	x.book.SetZipWriter(func(io.Writer) excelize.ZipWriter {
		return zip.NewWriter(xlsxOutput{ctx, x.file})
	})
	if err := x.book.Write(io.Discard); err != nil {
		return err
	}
	x.close()
	return x.validate(ctx)
}

// Читаем окончательные XML из ZIP последовательно, без второй копии
// распакованной книги. Чтение частей до EOF также проверяет CRC.
func (x *analyticsXLSX) validate(ctx context.Context) error {
	data := x.file.data.Bytes()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return errResultData
	}
	expected := map[string]*exportSheet{}
	for i, s := range x.sheets {
		expected["xl/worksheets/sheet"+strconv.Itoa(i+1)+".xml"] = s
	}
	books := 0
	for _, part := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.HasPrefix(part.Name, "xl/externalLinks/") || !(strings.HasSuffix(part.Name, ".xml") || strings.HasSuffix(part.Name, ".rels")) {
			return errResultData
		}
		reader, err := part.Open()
		if err != nil {
			return errResultData
		}
		sheet := expected[part.Name]
		err = x.checkXML(ctx, reader, sheet, part.Name == "xl/workbook.xml")
		reader.Close()
		if err != nil {
			return err
		}
		if part.Name == "xl/workbook.xml" {
			books++
		}
		delete(expected, part.Name)
	}
	if books != 1 || len(expected) != 0 {
		return errResultData
	}
	return nil
}

func (x *analyticsXLSX) checkXML(ctx context.Context, r io.Reader, sheet *exportSheet, workbook bool) error {
	dec := xml.NewDecoder(r)
	rows, names := 0, 0
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errResultData
		}
		tag, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch tag.Name.Local {
		case "f", "hyperlink", "externalReference":
			return errResultData
		case "Relationship":
			for _, a := range tag.Attr {
				if a.Name.Local == "TargetMode" && a.Value == "External" {
					return errResultData
				}
			}
		case "sheet":
			for _, a := range tag.Attr {
				if a.Name.Local == "name" {
					if names >= len(x.sheets) || a.Value != x.sheets[names].stream.Sheet {
						return errResultData
					}
					names++
				}
			}
		case "row":
			if err := ctx.Err(); err != nil {
				return err
			}
			rows++
		}
	}
	if workbook && names != len(x.sheets) || sheet != nil && rows != sheet.rows {
		return errResultData
	}
	return nil
}
