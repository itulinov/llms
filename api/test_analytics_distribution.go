package main

import (
	"cmp"
	"context"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Вся выборка относится к одной редакции. В матрицах храним только
// встреченные сочетания, индекс ячейки равен row*width+column.
// У множественного выбора после вариантов идут группы по числу выборов.
type answerDistribution struct {
	details             *distributionDetails
	kind                questionType
	basis               string
	options, right      []textAnswer
	index               map[string]int
	width, choices      int
	bins                []string
	counts              map[int]int64
	positions           []int64
	numbers             []int64
	numeric             resultMeasures
	answered, skipped   int64
	unknown, historical int64
	correct, incorrect  int64
	selected            int64
}

func (s analyticsSnapshot) distributionReport(ctx context.Context, in analyticsRequest, out *analyticsResponse[analyticsGroup]) error {
	w := analyticsWhere{args: pgx.NamedArgs{"at": s.at, "validity": in.Filters.Validity}}
	source, err := w.source(in, in.basis())
	if err != nil {
		return err
	}
	catalog, err := s.questionLabels(ctx, source, w.args, in)
	if err != nil {
		return err
	}
	d := answerDistribution{basis: in.basis(), counts: make(map[int]int64)}
	if len(catalog.labels) > 0 {
		d.init(*catalog.labels[0].item)
		// При отсутствии явного фильтра тип известен только после чтения публикации.
		in.Filters.QuestionTypes = []string{string(d.kind)}
		rules, _ := in.Report.rules()
		if in.Sort != nil && !in.canSort(in.Sort.Field, rules, false) {
			return unsupportedAnalytics("sort.field")
		}
	} else if len(in.Filters.QuestionTypes) == 1 {
		d.kind = questionType(in.Filters.QuestionTypes[0])
	}
	if in.detailQuery != nil {
		if !in.metricAvailable(in.Metric) {
			return unsupportedAnalytics("metric")
		}
		d.details = &distributionDetails{in: in}
		if err := d.details.selectCell(&d); err != nil {
			return err
		}
	}
	if len(catalog.labels) > 0 {
		if err := d.read(ctx, s.tx, source, w.args, catalog.labels); err != nil {
			return err
		}
	}
	if d.kind == questionNumerical {
		if err := d.histogram(ctx, s.tx, in.Filters.NumericBounds); err != nil {
			return err
		}
	}
	d.summary(out, catalog.invalidated)
	out.Total = int64(d.choices + len(d.bins))
	if d.details != nil {
		return d.details.finish(&d, out)
	}
	if s.export != nil && out.Total > s.export.maxRows {
		return errExportLimit
	}
	for _, i := range d.page(in) {
		out.Items = append(out.Items, d.group(i))
		if s.export != nil && len(out.Items) == exportBatchSize {
			if err := s.export.groups(out); err != nil {
				return err
			}
		}
	}
	return nil
}

// Подписи берём из публикации. Порядок пар и ранжирования в ней задаёт
// эталон, поэтому каждую ось матрицы упорядочиваем независимо по UUID.
// В каждом ответе UUID проверяются отдельно по его собственному размещению.
func (d *answerDistribution) init(item variantItem) {
	d.kind = item.source.Question.Type
	item.copyAnswers()
	d.width = 1
	d.options = item.options
	switch d.kind {
	case questionMultipleResponse:
		n := len(d.options)
		if limit := item.source.Question.Data.Settings.MaxChoices; limit != nil {
			n = *limit
		}
		for i := 1; i <= n; i++ {
			d.bins = append(d.bins, strconv.Itoa(i))
		}
	case questionMatchItem:
		d.options, d.right = item.left, item.right
		d.width = len(d.right)
	case questionOrder:
		d.width = len(d.options)
		d.positions = make([]int64, d.width)
	case questionGapFill:
		d.bins = []string{"1–10", "11–30", "31–100", "Более 100"}
	}
	d.choices = len(d.options) * d.width
	d.index = make(map[string]int)
	for _, axis := range [][]textAnswer{d.options, d.right} {
		for i := range axis {
			axis[i].ID = strings.ToLower(axis[i].ID)
		}
		if d.kind == questionMatchItem || d.kind == questionOrder {
			slices.SortFunc(axis, func(a, b textAnswer) int { return cmp.Compare(a.ID, b.ID) })
		}
		for i, option := range axis {
			d.index[option.ID] = i
		}
	}
}

// Повторяем отбор в том же снимке. PostgreSQL отдаёт документы только
// подходящих выдач, без размножения строк историей отправок.
func (d *answerDistribution) read(ctx context.Context, tx pgx.Tx, source string, args pgx.NamedArgs, labels []questionLabel) error {
	args["labels"] = labels
	query := questionLabelsSQL + `
	SELECT id, n, historical, legacy, ` + attemptQuestionColumns + `
	FROM (SELECT b.*, v.test_version_id AS version_id, run.current_position IS NULL AS historical,
		run.data @> '{"legacy":true}' AS legacy` + source + " AND " + questionIncludedSQL + `
	) AS issued JOIN labels USING(version_id, item_id)`
	rows, err := tx.Query(ctx, query, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row attemptQuestionRecord
		var id pgtype.UUID
		var n int
		var historical, legacy bool
		if err := rows.Scan(append([]any{&id, &n, &historical, &legacy}, row.scanFields()...)...); err != nil {
			return err
		}
		if n < 1 || n > len(labels) {
			return errResultData
		}
		// Восстановление порядка изменяет локальную копию, а не основу
		// следующей выдачи того же вопроса.
		item := *labels[n-1].item
		var grade gradedAnswer
		var ok bool
		if historical {
			d.historical++
			if !item.restoreLegacyOrder(&row) {
				return errResultData
			}
			if row.answer != nil {
				grade, ok = item.readLegacyAnswer(row.answer)
				if !ok {
					d.unknown++
					continue
				}
			}
		} else {
			if row.score == nil || !item.restoreIssuedQuestion(&row, legacy) {
				return errResultData
			}
			grade, ok = row.restoreAnswer(&item)
			if !ok {
				return errResultData
			}
		}
		if d.details == nil {
			d.add(grade.answer, row.correct)
		} else {
			d.details.observe(d, id, grade.answer, row.correct)
		}
	}
	return rows.Err()
}

// После проверки документа все элементы принадлежат одной редакции,
// а для статистики правильности нужна только сохранённая оценка.
func (d *answerDistribution) add(a *testAnswer, correct *bool) {
	if a == nil {
		d.skipped++
		return
	}
	d.answered++
	index := func(id string) int { return d.index[strings.ToLower(id)] }
	switch d.kind {
	case questionMultipleChoice:
		d.counts[index(a.OptionID)]++
	case questionMultipleResponse:
		d.counts[d.choices+len(a.OptionIDs)-1]++
		d.selected += int64(len(a.OptionIDs))
		for _, id := range a.OptionIDs {
			d.counts[index(id)]++
		}
	case questionMatchItem:
		// checkPairs принимает только полное соответствие. Каждый левый
		// элемент встречается в каждом распознанном ответе ровно один раз.
		for _, pair := range a.Pairs {
			d.counts[index(pair.LeftID)*d.width+index(pair.RightID)]++
		}
	case questionOrder:
		for j, id := range a.OrderedIDs {
			i := index(id)
			d.counts[i*d.width+j]++
			d.positions[i] += int64(j + 1)
		}
	case questionGapFill:
		bin, _ := slices.BinarySearch([]int{10, 30, 100}, utf8.RuneCountInString(a.Text))
		d.counts[bin]++
		if correct != nil {
			if *correct {
				d.correct++
			} else {
				d.incorrect++
			}
		}
	case questionNumerical:
		d.numbers = append(d.numbers, int64(*a.Value))
	}
}

// В PostgreSQL передаются только проверенные значения в миллионных долях.
// Умножение на 0.1 даёт точную границу даже между соседними миллионными.
// width_bucket относит внутреннюю границу к следующему интервалу, а точный
// максимум включаем в последний внутренний интервал, в том числе при min=max.
const distributionNumbersSQL = `WITH numbers AS (
	SELECT v * 0.000001 AS value FROM unnest($1::bigint[]) v
), stats AS (
	SELECT trim_scale(min(value)) AS min_value, trim_scale(max(value)) AS max_value,
		trim_scale(avg(value::numeric(25,16))) AS average_value,
		trim_scale(percentile_disc(0.5) WITHIN GROUP (ORDER BY value)) AS median_value
	FROM numbers
), edges AS (
	SELECT CASE WHEN cardinality($2::bigint[])>0 THEN ARRAY(SELECT v*0.000001 FROM unnest($2::bigint[]) v)
		WHEN min_value IS NULL THEN ARRAY[]::numeric[]
		WHEN min_value=max_value THEN ARRAY[min_value,max_value]
		ELSE ARRAY(SELECT min_value + (max_value-min_value)*i*0.1 FROM generate_series(0,10) i)
		END AS bounds FROM stats
), frequencies AS (
	SELECT CASE WHEN value=bounds[cardinality(bounds)] THEN cardinality(bounds)-1
		ELSE width_bucket(value,bounds) END AS bin, count(*) AS n
	FROM numbers CROSS JOIN edges GROUP BY 1
)
SELECT to_jsonb(stats), ARRAY(SELECT trim_scale(v)::text FROM unnest(bounds) v),
	ARRAY(SELECT coalesce(n,0) FROM generate_series(0,cardinality(bounds)) bin
		LEFT JOIN frequencies USING(bin) ORDER BY bin)
FROM stats CROSS JOIN edges`

func (d *answerDistribution) histogram(ctx context.Context, tx pgx.Tx, custom []questionDecimal) error {
	var edges []string
	var counts []int64
	bounds := make([]int64, len(custom))
	for i, b := range custom {
		bounds[i] = int64(b)
	}
	if err := tx.QueryRow(ctx, distributionNumbersSQL, d.numbers, bounds).Scan(&d.numeric, &edges, &counts); err != nil {
		return err
	}
	if d.details != nil {
		d.details.edges = edges
	}
	add := func(label string, n int64) {
		d.counts[len(d.bins)] = n
		d.bins = append(d.bins, label)
	}
	if len(custom) > 0 {
		add("< "+edges[0], counts[0])
	}
	for i := 1; i < len(edges); i++ {
		end := ")"
		if i == len(edges)-1 {
			end = "]"
		}
		add("["+edges[i-1]+", "+edges[i]+end, counts[i])
	}
	if len(custom) > 0 {
		add("> "+edges[len(edges)-1], counts[len(edges)])
	}
	return nil
}

func (d *answerDistribution) metric(id analyticsMetricID, unit string, value *testNumber, sample int64) analyticsMetric {
	return analyticsMetric{ID: id, Basis: d.basis, Unit: unit, Value: value, SampleSize: sample,
		Excluded: d.unknown, DetailParts: []string{"records"}}
}

func (d *answerDistribution) count(id analyticsMetricID, n int64) analyticsMetric {
	return d.metric(id, "count", analyticsInteger(n), n)
}

func (d *answerDistribution) mean(id analyticsMetricID, unit string, sum int64) analyticsMetric {
	m := d.metric(id, unit, nil, d.answered)
	m.Excluded += d.skipped
	if unit == "percent" {
		m.Numerator, m.Denominator = analyticsInteger(sum), analyticsInteger(d.answered)
		m.DetailParts = []string{"numerator", "denominator"}
	}
	if d.answered > 0 {
		ratio := big.NewRat(sum, d.answered)
		if unit == "percent" {
			ratio.Mul(ratio, big.NewRat(100, 1))
		}
		value := testNumber(strings.TrimRight(strings.TrimRight(ratio.FloatString(16), "0"), "."))
		m.Value = &value
	}
	return m
}

func (d *answerDistribution) summary(out *analyticsResponse[analyticsGroup], invalidated int64) {
	out.Totals = []analyticsMetric{d.count("answered", d.answered), d.count("skipped", d.skipped)}
	switch d.kind {
	case questionMultipleResponse:
		out.Totals = append(out.Totals, d.mean("average_choices", "count", d.selected))
	case questionGapFill:
		out.Totals = append(out.Totals, d.count("correct", d.correct), d.count("incorrect", d.incorrect),
			d.count("ungraded", d.answered-d.correct-d.incorrect))
	case questionNumerical:
		for _, id := range []analyticsMetricID{"min_value", "max_value", "average_value", "median_value"} {
			m := d.metric(id, "number", d.numeric[id], d.answered)
			m.Excluded += d.skipped
			out.Totals = append(out.Totals, m)
		}
	}
	if invalidated > 0 && out.Filters.Validity != "invalidated" {
		out.Excluded = append(out.Excluded, analyticsExclusion{"invalidated", invalidated})
	}
	if d.skipped > 0 {
		out.Excluded = append(out.Excluded, analyticsExclusion{"skipped", d.skipped})
	}
	if d.unknown > 0 {
		out.Excluded = append(out.Excluded, analyticsExclusion{"legacy_unrecognized_answer", d.unknown})
	}
	if d.historical > 0 {
		out.Warnings = append(out.Warnings, "Выдача до переноса может быть неполной. В распределении учтены только распознанные ответы.")
	}
}

func (d *answerDistribution) group(i int) analyticsGroup {
	g := analyticsGroup{QuestionType: d.kind, Incomplete: d.historical > 0}
	n := d.counts[i]
	if i >= d.choices {
		bin := i - d.choices
		g.Label = d.bins[bin]
		if d.kind == questionMultipleResponse {
			g.Selection.Number = bin + 1
		} else {
			g.Selection.Bin = &bin
		}
		g.Metrics = []analyticsMetric{d.count("bin_count", n), d.mean("bin_rate", "percent", n)}
		return g
	}
	row, col := i/d.width, i%d.width
	option := d.options[row]
	g.Metrics = []analyticsMetric{d.count("choices", n), d.mean("choice_rate", "percent", n)}
	g.Label = option.Text
	if d.kind == questionMatchItem {
		g.Selection.LeftID, g.Selection.RightID = option.ID, d.right[col].ID
		g.RightLabel = d.right[col].Text
	} else {
		g.Selection.ID = option.ID
		if d.kind == questionOrder {
			g.Selection.Number = col + 1
			g.Metrics = append(g.Metrics, d.mean("average_position", "position", d.positions[row]))
		}
	}
	return g
}

// Порядок без сортировки следует осям отчёта или границам гистограммы.
// Знаменатель один для всех ячеек, поэтому для долей достаточно сравнить
// целые количества, а для средней позиции — суммы позиций до округления.
func (d *answerDistribution) page(in analyticsRequest) []int {
	total := d.choices + len(d.bins)
	if in.Offset >= total {
		return nil
	}
	page := make([]int, min(in.Limit, total-in.Offset))
	for i := range page {
		page[i] = in.Offset + i
	}
	if in.Sort == nil || d.answered == 0 && analyticsMetricID(in.Sort.Field).isRatio() {
		return page
	}
	desc := in.Sort.Direction == "desc"
	compare := func(a, b int64) int {
		if desc {
			return cmp.Compare(b, a)
		}
		return cmp.Compare(a, b)
	}
	switch in.Sort.Field {
	case "answer":
		if desc {
			for i, k := range page {
				page[i] = total - 1 - k
			}
		}
	case "average_position":
		axis := make([]int, d.width)
		for i := range axis {
			axis[i] = i
		}
		slices.SortStableFunc(axis, func(i, j int) int { return compare(d.positions[i], d.positions[j]) })
		for i, k := range page {
			page[i] = axis[k/d.width]*d.width + k%d.width
		}
	case "choices", "choice_rate", "bin_count", "bin_rate":
		start, end := 0, d.choices
		if in.Sort.Field == "bin_count" || in.Sort.Field == "bin_rate" {
			start, end = d.choices, total
		}
		d.sortCounts(page, start, end, desc)
	}
	return page
}

// Нулевые ячейки идут сплошным блоком в порядке ключа. Находим
// нужный фрагмент по пропускам в списке непустых индексов.
func (d *answerDistribution) sortCounts(page []int, start, end int, desc bool) {
	var filled []int
	for k, n := range d.counts {
		if n > 0 && k >= start && k < end {
			filled = append(filled, k)
		}
	}
	slices.Sort(filled)
	zeros := end - start - len(filled)
	zeroStart, filledStart := 0, zeros
	if desc {
		zeroStart, filledStart = len(filled), 0
	}
	offset, next := page[0], 0
	for i, k := range page {
		switch {
		case k >= end-start:
			// При сортировке по длине набора сами варианты идут после диапазонов.
			if start > 0 {
				page[i] = k - (end - start)
			}
		case k >= zeroStart && k < zeroStart+zeros:
			at := start + k - zeroStart
			for next < len(filled) && filled[next] <= at+next {
				next++
			}
			page[i] = at + next
		}
	}
	slices.SortStableFunc(filled, func(i, j int) int {
		if desc {
			return cmp.Compare(d.counts[j], d.counts[i])
		}
		return cmp.Compare(d.counts[i], d.counts[j])
	})
	for i := range page {
		if k := offset + i - filledStart; k >= 0 && k < len(filled) {
			page[i] = filled[k]
		}
	}
}

// Для перехода сохраняем только UUID распознанной выдачи и числовое
// наблюдение. Тексты, выбранные варианты и решения в страницу не попадают.
type distributionDetails struct {
	in     analyticsRequest
	cell   int
	ids    []pgtype.UUID
	values []int64
	edges  []string
}

func (x *distributionDetails) selectCell(d *answerDistribution) error {
	s := x.in.Selection
	if s == nil {
		return nil
	}
	switch {
	case s.Bin != nil && (d.kind == questionGapFill || d.kind == questionNumerical):
		x.cell = *s.Bin
	case s.Number > 0 && d.kind == questionMultipleResponse && s.ID == "":
		x.cell = d.choices + s.Number - 1
	case s.Value != "" && d.kind == questionGapFill && s.Value == string(x.in.Metric):
		return nil
	case s.LeftID != "" && d.kind == questionMatchItem:
		x.cell = d.index[s.LeftID]*d.width + d.index[s.RightID]
	case s.ID != "" && d.kind == questionOrder:
		x.cell = d.index[s.ID]*d.width + s.Number - 1
	case s.ID != "" && (d.kind == questionMultipleChoice || d.kind == questionMultipleResponse):
		x.cell = d.index[s.ID]
	default:
		return errAnalyticsSelection
	}
	return nil
}

// Изменение счётчика ячейки даёт принадлежность ответа без повторной
// интерпретации пар, позиций, наборов UUID и длины текста.
func (x *distributionDetails) observe(d *answerDistribution, id pgtype.UUID, a *testAnswer, correct *bool) {
	before := d.counts[x.cell]
	var position int64
	if d.kind == questionOrder && x.cell >= 0 && x.cell < d.choices {
		position = d.positions[x.cell/d.width]
	}
	d.add(a, correct)
	include := a != nil
	switch x.in.Metric {
	case "skipped":
		include = a == nil
	case "correct":
		include = include && correct != nil && *correct
	case "incorrect":
		include = include && correct != nil && !*correct
	case "ungraded":
		include = include && correct == nil
	case "average_choices":
		if include {
			x.values = append(x.values, int64(len(a.OptionIDs)))
		}
	case "average_position":
		if include && d.kind == questionOrder && x.cell >= 0 && x.cell < d.choices {
			x.values = append(x.values, d.positions[x.cell/d.width]-position)
		}
	case "choices", "choice_rate", "bin_count", "bin_rate":
		if d.kind != questionNumerical && (!x.in.Metric.isRatio() || x.in.DetailPart == "numerator") {
			include = d.counts[x.cell] > before
		}
	}
	if include {
		x.ids = append(x.ids, id)
	}
}

func (x *distributionDetails) finish(d *answerDistribution, out *analyticsResponse[analyticsGroup]) error {
	in := x.in
	if s := in.Selection; s != nil {
		if s.Value != "" {
			out.Items = []analyticsGroup{{Selection: *s, Metrics: out.Totals}}
		} else {
			if x.cell < 0 || x.cell >= d.choices+len(d.bins) {
				return errAnalyticsSelection
			}
			g := d.group(x.cell)
			if !reflect.DeepEqual(g.Selection, *s) {
				return errAnalyticsSelection
			}
			if in.Metric == "average_choices" && s.Number > 0 {
				g.Metrics = out.Totals
			}
			out.Items = []analyticsGroup{g}
		}
	}
	args := pgx.NamedArgs{"ids": x.ids}
	sql := `WITH answers AS (SELECT id AS answer_id,1 AS observation FROM unnest(@ids::uuid[]) a(id)`
	if len(x.values) > 0 {
		args["observations"] = x.values
		sql = `WITH answers AS (SELECT id AS answer_id,v AS observation
            FROM unnest(@ids::uuid[],@observations::bigint[]) a(id,v)`
	}
	if d.kind == questionNumerical && in.Metric != "skipped" && in.Metric != "answered" {
		args["observations"] = d.numbers
		sql = `WITH answers AS (SELECT id AS answer_id,v*0.000001 AS observation
            FROM unnest(@ids::uuid[],@observations::bigint[]) a(id,v)`
		if in.Selection != nil && (in.Metric == "bin_count" || in.DetailPart == "numerator") {
			bin := x.cell
			if len(in.Filters.NumericBounds) == 0 {
				bin++
			}
			args["bounds"], args["bin"] = x.edges, bin
			sql += ` CROSS JOIN (SELECT @bounds::text[]::numeric[] AS bounds) e
                WHERE CASE WHEN v*0.000001=bounds[cardinality(bounds)] THEN cardinality(bounds)-1
                ELSE width_bucket(v*0.000001,bounds) END=@bin`
		}
	}
	in.detailQuery.source(sql+")", args)
	return nil
}
