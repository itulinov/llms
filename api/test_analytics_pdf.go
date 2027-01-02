package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/signintech/gopdf"
)

const pdfMaxRows = 1000

// Для повторения ключей на полосах широкой таблицы нужны все её строки.
// Ограничиваем объём до вёрстки, которая выполняется уже вне снимка БД.
type analyticsPDF struct {
	file    *exportBuffer
	in      analyticsRequest
	columns []exportColumn
	rows    map[string][]exportRow
	bytes   int
}

func (d *analyticsPDF) header(cols []exportColumn) error {
	d.columns = cols
	d.rows = make(map[string][]exportRow)
	return nil
}

func (d *analyticsPDF) row(row exportRow) error {
	kind := row["row_type"]
	for _, v := range row {
		d.bytes += len(v)
	}
	if d.bytes > 8<<20 || kind == "data" && len(d.rows[kind]) >= pdfMaxRows {
		return errExportLimit
	}
	switch kind {
	case "parameter":
		switch row["key"] {
		case "title":
			return nil // Заголовок печатается на каждой странице.
		case "period.basis":
			if label := pdfBases[row["text"]]; label != "" {
				row["text"] = label
			}
		case "group_by":
			row["text"] = pdfGroupName(row["text"])
		case "metric":
			row["text"] = d.caption(row["text"])
		case "interval":
			row["text"] = pdfSteps[row["text"]]
		case "validity":
			if row["text"] == "current,expired" {
				row["text"] = "Действующие и истёкшие"
			}
		case "attempt_scope":
			if row["text"] == "credited" {
				row["text"] = "Засчитанные"
			} else {
				row["text"] = "Все завершённые"
			}
		case "include_personal_data":
			row["text"] = pdfBool(row["text"])
		}
		row["key"] = d.caption(row["key"])
	case "excluded", "total", "metric":
		row["key"] = d.caption(row["key"])
	case "data":
		row["index"] = strconv.Itoa(len(d.rows[kind]) + 1)
		// Единственный показатель ряда уже представлен полями key и value.
		if row["key"] != "" {
			delete(row, row["key"])
		}
		switch row["group_by"] {
		case "status", "outcome", "availability", "validity", "finish_reason", "event_type":
			if row["label"] == "diagnostic" {
				row["label"] = "Диагностический тест"
			} else {
				row["label"] = d.caption(row["label"])
			}
		}
	case "warning":
	default:
		return errResultData
	}
	if unit := pdfUnits[row["unit"]]; unit != "" {
		row["unit"] = unit
	}
	if basis := pdfBases[row["basis"]]; basis != "" {
		row["basis"] = basis
	}
	for _, k := range []string{"limited_comparability", "missing", "partial", "future", "small_sample", "incomplete", "other"} {
		if row[k] != "" {
			row[k] = pdfBool(row[k])
		}
	}
	d.rows[kind] = append(d.rows[kind], row)
	return nil
}

func pdfBool(s string) string {
	if s == "true" {
		return "Да"
	}
	return "Нет"
}

func (d *analyticsPDF) finish(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p := pdfLayout{ctx: ctx, title: exportTitles[d.in.Report]}
	if err := p.start(); err != nil {
		return err
	}
	defer p.doc.Close()
	p.table("Параметры отчёта", nil, []pdfColumn{
		{key: "key", title: "Параметр", width: 155}, {key: "text", title: "Значение", width: 360},
	}, d.rows["parameter"])
	p.table("Предупреждения", nil, []pdfColumn{{key: "text", title: "Пояснение", width: 510}}, d.rows["warning"])
	p.table("Исключения", nil, []pdfColumn{
		{key: "key", title: "Причина", width: 350}, {key: "value", title: "Количество", width: 150},
	}, d.rows["excluded"])
	d.metrics(&p, "Итоговые показатели", d.rows["total"])
	d.metrics(&p, "Выбранный показатель", d.rows["metric"])
	d.data(&p)
	if p.err != nil {
		return p.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// gopdf.WriteTo игнорирует часть ошибок io.Writer. bufio запоминает
	// первую ошибку exportBuffer и обязательно возвращает её из Flush.
	w := bufio.NewWriter(d.file)
	if _, err := p.doc.WriteTo(w); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	data := d.file.data.Bytes()
	if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		return io.ErrUnexpectedEOF
	}
	return ctx.Err()
}

func (d *analyticsPDF) metrics(p *pdfLayout, title string, rows []exportRow) {
	if len(rows) == 0 {
		return
	}
	keys := []pdfColumn{{key: "key", title: "Показатель", width: 164}}
	fields := d.fields(d.in.exportMetricColumns()[3:], rows, nil)
	p.table(title, keys, fields, rows)
}

// Не печатаем технические колонки чужих группировок и пустых сравнений.
// Если показатель присутствует и не определён, в его ячейке остаётся тире.
func (d *analyticsPDF) fields(cols []exportColumn, rows []exportRow, keys []pdfColumn) []pdfColumn {
	var fields []pdfColumn
	for _, c := range cols {
		if c.key == "group_by" || slices.ContainsFunc(keys, func(k pdfColumn) bool { return k.key == c.key }) {
			continue
		}
		length := 0
		present := false
		for _, row := range rows {
			if v, ok := row[c.key]; ok {
				present = true
				length = max(length, len(v))
			}
		}
		if !present || length == 0 && c.key != "value" && pdfMetrics[c.key] == "" {
			continue
		}
		w := 76
		switch {
		case c.kind == exportNumber:
			w = min(160, max(64, length*5+10))
		case c.kind == exportDate:
			w = max(106, length*5+8)
		case c.key == "future" || c.key == "partial":
			w = 54
		case strings.HasSuffix(c.key, "_id"):
			w = 179
		case c.key == "label" || c.key == "right_label" || c.key == "staff_label" || c.key == "section_name":
			w = 165
		case c.key == "unit":
			w = 42
		}
		fields = append(fields, pdfColumn{key: c.key, title: d.caption(c.key), width: float64(w)})
	}
	return fields
}

func (d *analyticsPDF) data(p *pdfLayout) {
	rows := d.rows["data"]
	if len(rows) == 0 {
		p.table("Данные отчёта", nil, []pdfColumn{{key: "text", title: "Выборка", width: 510}}, []exportRow{{"text": "Нет данных"}})
		return
	}
	title := "Данные отчёта"
	if d.in.DetailPart != "" {
		title = "Детализация"
	}
	// В сводке разные ряды имеют разные наборы колонок, но общий
	// сквозной порядок строк. В остальных отчётах группа одна.
	for len(rows) > 0 && p.err == nil {
		n := 1
		for n < len(rows) && rows[n]["group_by"] == rows[0]["group_by"] {
			n++
		}
		group := rows[:n]
		rows = rows[n:]
		d.charts(p, group)
		by := group[0]["group_by"]
		if by == "interval" {
			d.intervals(p, group)
			continue
		}
		keys := []pdfColumn{{key: "index", title: "№", width: 32}}
		for _, k := range []string{"label", "assignment_id", "group_id", "question_id"} {
			if slices.ContainsFunc(d.columns, func(c exportColumn) bool { return c.key == k }) &&
				slices.ContainsFunc(group, func(row exportRow) bool { return row[k] != "" }) {
				keys = append(keys, pdfColumn{key: k, title: d.caption(k), width: 179})
			}
		}
		for _, r := range group {
			if r["key"] != "" {
				r["key"] = d.caption(r["key"])
			}
		}
		fields := d.fields(d.columns[1:], group, keys)
		name := title
		if by != "" {
			name += "   /   " + pdfGroupName(by)
		}
		p.table(name, keys, fields, group)
	}
}

// Все календарные ряды сводки используют одни и те же интервалы. Границы
// и признаки печатаем один раз, сохраняя дату в каждой строке показателей.
func (d *analyticsPDF) intervals(p *pdfLayout, rows []exportRow) {
	n := 1
	for n < len(rows) && rows[n]["key"] == rows[0]["key"] {
		n++
	}
	keys := []pdfColumn{{key: "label", title: "Дата", width: 63}}
	dates := []exportColumn{{"from", exportDate}, {"to", exportDate}, {"previous_from", exportDate},
		{"previous_to", exportDate}, {"future", exportText}, {"partial", exportText}}
	p.table("Границы интервалов, UTC", keys, d.fields(dates, rows[:n], keys), rows[:n])
	for _, row := range rows {
		row["key"] = d.caption(row["key"])
	}
	keys = append(keys, pdfColumn{key: "key", title: "Показатель", width: 112})
	p.table("Данные отчёта   /   Динамика", keys, d.fields(d.in.exportMetricColumns()[3:], rows, keys), rows)
}

// Число с плавающей точкой используется только для длины полосы.
// В таблицах остаётся исходный десятичный текст из PostgreSQL.
func pdfAmount(value string) float64 {
	v, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (d *analyticsPDF) charts(p *pdfLayout, rows []exportRow) {
	by := rows[0]["group_by"]
	if d.in.DetailPart != "" {
		return
	}
	if by == "interval" || d.in.Report == analyticsDynamics {
		for len(rows) > 0 {
			n := 1
			for n < len(rows) && rows[n]["key"] == rows[0]["key"] {
				n++
			}
			p.timeline(d.caption(rows[0]["key"]), rows[:n])
			rows = rows[n:]
		}
		return
	}
	// В категориальном ряду сводки с одним показателем имя хранится
	// в key. Для нескольких показателей берём тот же срез, что и Admin.
	metrics := []string{"passed_rate", "results"}
	switch by {
	case "status", "availability", "source_type", "issuance":
		metrics = []string{"assigned"}
	case "percent_bin":
		metrics = []string{"percent_count"}
	case "duration_bin":
		metrics = []string{"duration_count"}
	case "answer":
		metrics = []string{"choices", "bin_count"}
	case "question", "placement":
		metrics = []string{"difficulty"}
	case "section":
		metrics = []string{"sections"}
	case "outcome", "validity", "grade", "max_score":
		metrics = []string{"results"}
	}
	if d.in.Report == analyticsEvents {
		metrics = []string{"submitted"}
	}
	if key := rows[0]["key"]; key != "" {
		metrics = []string{key}
	}
	for _, id := range metrics {
		key := id
		if rows[0]["key"] == id {
			key = "value"
		}
		var points []exportRow
		var scale float64
		for _, row := range rows {
			if v, ok := row[key]; ok {
				points = append(points, exportRow{"index": row["index"], "label": pdfPointLabel(by, row), key: v})
				scale = max(scale, pdfAmount(v))
			}
		}
		if len(points) == 0 {
			continue
		}
		name := "Диаграмма   /   " + d.caption(id)
		if by != "" {
			name += "   /   " + pdfGroupName(by)
		}
		p.table(name, nil, []pdfColumn{
			{key: "index", title: "№", width: 32}, {key: "label", title: "Группа", width: 166},
			{key: key, title: "Значение", width: 92}, {key: key, title: "Сравнение", width: 220, scale: max(scale, 1)},
		}, points)
		if by != "answer" {
			return
		}
	}
}

func pdfPointLabel(by string, row exportRow) string {
	label := row["label"]
	switch {
	case by == "answer" && row["right_label"] != "":
		return label + " — " + row["right_label"]
	case by == "answer" && row["group_id"] != "" && row["number"] != "":
		return label + " · Позиция " + row["number"]
	case row["question_revision"] != "":
		return label + " · Ред. " + row["question_revision"]
	case row["version"] != "":
		return label + " · Версия " + row["version"]
	}
	return label
}

// Сортировка таблицы динамики не меняет календарный порядок диаграммы.
// У будущих и неопределённых точек остаётся разрыв, у нуля — отметка.
func (p *pdfLayout) timeline(name string, rows []exportRow) {
	if p.err != nil {
		return
	}
	points := slices.Clone(rows)
	slices.SortStableFunc(points, func(a, b exportRow) int { return strings.Compare(a["from"], b["from"]) })
	size := p.size
	if size == nil {
		size = gopdf.PageSizeA4
	}
	if p.size == nil || p.y+125 > size.H-pdfBottom {
		p.newPage(size)
	}
	var peak float64
	var label string
	for _, row := range points {
		if v := pdfAmount(row["value"]); v > peak {
			peak, label = v, row["value"]
		}
	}
	p.text(pdfMargin, p.y+11, 11, pdfBlue, "Диаграмма   /   "+name+" ("+points[0]["unit"]+")")
	if label != "" {
		p.text(pdfMargin+325, p.y+11, pdfBody, pdfInk, "Максимум  "+label)
	}
	w := size.W - 2*pdfMargin
	step := w / float64(len(points))
	p.fill(pdfMargin, p.y+21, w, 72, pdfPale)
	for i, row := range points {
		if row["value"] != "" {
			h := 1.0
			if peak > 0 {
				h = max(h, 70*pdfAmount(row["value"])/peak)
			}
			x := pdfMargin + float64(i)*step
			p.fill(x+step*0.1, p.y+93-h, step*0.8, h, pdfTeal)
		}
	}
	p.text(pdfMargin, p.y+108, pdfBody, pdfInk, points[0]["label"])
	if len(points) > 1 {
		p.text(size.W-pdfMargin-56, p.y+108, pdfBody, pdfInk, points[len(points)-1]["label"])
	}
	p.y += 125
}
