package main

import (
	"context"
	_ "embed"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/signintech/gopdf"
)

// Open Sans 3.003, SIL OFL 1.1. Происхождение и контрольная сумма в NOTICE.
//
//go:embed assets/fonts/OpenSans-Regular.ttf
var analyticsFont []byte

// Размеры в типографских пунктах. Область текста не включает колонтитулы.
const (
	pdfMaxPages = 200
	pdfMargin   = 30
	pdfTop      = 58
	pdfBottom   = 46
	pdfBody     = 8.5
	pdfLine     = 13
	pdfPad      = 4
)

type pdfColor struct{ r, g, b uint8 }

var (
	pdfInk   = pdfColor{27, 51, 78}
	pdfBlue  = pdfColor{35, 76, 128}
	pdfTeal  = pdfColor{12, 127, 113}
	pdfPale  = pdfColor{239, 245, 250}
	pdfWhite = pdfColor{255, 255, 255}
)

type pdfLayout struct {
	doc    gopdf.GoPdf
	ctx    context.Context
	title  string
	widths map[rune]float64
	size   *gopdf.Rect
	page   int
	y      float64
	err    error
}

func (p *pdfLayout) start() error {
	p.doc.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	if err := p.doc.AddTTFFontData("OpenSans", analyticsFont); err != nil {
		return err
	}
	p.widths = make(map[rune]float64)
	return p.doc.SetFont("OpenSans", "", pdfBody)
}

func (p *pdfLayout) text(x, y, size float64, color pdfColor, s string) {
	if p.err != nil || s == "" {
		return
	}
	p.doc.SetXY(x, y)
	p.doc.SetTextColor(color.r, color.g, color.b)
	if p.err = p.doc.SetFontSize(size); p.err == nil {
		p.err = p.doc.Text(s)
	}
}

func (p *pdfLayout) fill(x, y, w, h float64, color pdfColor) {
	if p.err == nil && w > 0 && h > 0 {
		p.doc.SetFillColor(color.r, color.g, color.b)
		p.doc.RectFromUpperLeftWithStyle(x, y, w, h, "F")
	}
}

func (p *pdfLayout) newPage(size *gopdf.Rect) {
	if p.err != nil {
		return
	}
	if p.err = p.ctx.Err(); p.err != nil {
		return
	}
	if p.page >= pdfMaxPages {
		p.err = errExportLimit
		return
	}
	p.page++
	p.size, p.y = size, pdfTop
	p.doc.AddPageWithOption(gopdf.PageOption{PageSize: size})
	p.fill(pdfMargin, 24, 4, 20, pdfTeal)
	p.text(pdfMargin+13, 40, 16, pdfInk, p.title)
	p.fill(pdfMargin, size.H-36, size.W-2*pdfMargin, 1, pdfPale)
	p.text(pdfMargin, size.H-21, 8, pdfBlue, "Corporate LMS   /   Аналитика тестирования")
	p.text(size.W-100, size.H-21, 8, pdfInk, fmt.Sprintf("Страница %d", p.page))
}

// Кернинг выключен. Ширина строки равна сумме ширин глифов одного кегля.
// Отсутствующий глиф gopdf по умолчанию заменяет пробелом. Вместо этого
// печатаем код Unicode, чтобы сохранить различия между значениями.
func (p *pdfLayout) width(r rune) float64 {
	if w, ok := p.widths[r]; ok {
		return w
	}
	if p.err != nil {
		return 0
	}
	ok, err := p.doc.IsCurrFontContainGlyph(r)
	if err != nil || !ok {
		p.err = err
		return -1
	}
	var w float64
	if p.err = p.doc.SetFontSize(pdfBody); p.err == nil {
		w, p.err = p.doc.MeasureTextWidth(string(r))
	}
	p.widths[r] = w
	return w
}

func (p *pdfLayout) wrap(s string, width float64) []string {
	var lines []string
	var line []rune
	var used float64
	var space int
	flush := func(n int) {
		lines = append(lines, string(line[:n]))
		line = line[:copy(line, line[n:])]
		used, space = 0, 0
		for _, r := range line {
			used += p.width(r)
		}
	}
	add := func(r rune) {
		w := p.width(r)
		for used+w > width && len(line) != 0 {
			if space == 0 {
				space = len(line)
			}
			flush(space)
		}
		line = append(line, r)
		used += w
		if r == ' ' {
			space = len(line)
		}
	}
	for _, r := range strings.ReplaceAll(s, "\r\n", "\n") {
		if p.err != nil {
			return nil
		}
		if len(lines) > pdfMaxPages*int(gopdf.PageSizeA4.H/pdfLine) {
			p.err = errExportLimit
			return nil
		}
		switch {
		case r == '\n' || r == '\r':
			flush(len(line))
		case r == '\t':
			add(' ')
			add(' ')
		case p.width(r) < 0:
			for _, code := range fmt.Sprintf("[%U]", r) {
				add(code)
			}
		default:
			add(r)
		}
	}
	flush(len(line))
	return lines
}

type pdfColumn struct {
	key, title string
	width      float64
	// Положительная шкала только у колонки печатной диаграммы.
	scale float64
}

type pdfBand struct {
	columns []pdfColumn
	width   float64
}

// На каждой полосе повторяем идентификаторы. Границы колонок одинаковы
// для всей таблицы, в том числе при переходах на следующую страницу.
func (p *pdfLayout) table(title string, keys, fields []pdfColumn, rows []exportRow) {
	if len(rows) == 0 || p.err != nil {
		return
	}
	var pinned float64
	for _, c := range keys {
		pinned += c.width
	}
	bands := []pdfBand{{slices.Clone(keys), pinned}}
	for _, c := range fields {
		// Предпочитаем переносить заголовки по словам.
		for _, word := range strings.Fields(c.title) {
			w := float64(2 * pdfPad)
			for _, r := range word {
				w += p.width(r)
			}
			c.width = max(c.width, math.Ceil(w))
		}
		b := &bands[len(bands)-1]
		if b.width+c.width > gopdf.PageSizeA4Landscape.W-2*pdfMargin {
			bands = append(bands, pdfBand{slices.Clone(keys), pinned})
			b = &bands[len(bands)-1]
		}
		b.columns = append(b.columns, c)
		b.width += c.width
	}
	size := gopdf.PageSizeA4
	if len(bands) > 1 || bands[0].width > size.W-2*pdfMargin || p.size == gopdf.PageSizeA4Landscape {
		size = gopdf.PageSizeA4Landscape
	}
	for i, b := range bands {
		name := title
		if len(bands) > 1 {
			name += fmt.Sprintf("   /   Столбцы %d из %d", i+1, len(bands))
		}
		p.band(name, b, size, rows)
	}
}

func (p *pdfLayout) band(title string, b pdfBand, size *gopdf.Rect, rows []exportRow) {
	header := make([][]string, len(b.columns))
	height := 1
	stretch := (size.W - 2*pdfMargin) / b.width
	for i, c := range b.columns {
		b.columns[i].width *= stretch
		header[i] = p.wrap(c.title, b.columns[i].width-2*pdfPad)
		height = max(height, len(header[i]))
	}
	start := func() {
		p.text(pdfMargin, p.y+12, 12, pdfBlue, title)
		p.y += 20
		p.draw(b.columns, header, nil, 0, height, pdfBlue)
	}
	bottom := size.H - pdfBottom
	head := float64(20 + 2*pdfPad + height*pdfLine)
	capacity := int((bottom - pdfTop - head - 2*pdfPad) / pdfLine)
	for i, row := range rows {
		if p.err != nil {
			return
		}
		if p.err = p.ctx.Err(); p.err != nil {
			return
		}
		cells := make([][]string, len(b.columns))
		count := 1
		for j, c := range b.columns {
			if c.scale > 0 {
				continue
			}
			s := row[c.key]
			if s == "" {
				s = "—"
			}
			cells[j] = p.wrap(s, c.width-2*pdfPad)
			count = max(count, len(cells[j]))
		}
		// По возможности переносим строку целиком. Для строки выше листа
		// продолжаем каждую ячейку с первой ещё не напечатанной строки.
		need := float64(min(count, capacity)*pdfLine + 2*pdfPad)
		if i == 0 {
			need += head
		}
		fresh := p.size != size || p.y+need > bottom
		if fresh {
			p.newPage(size)
		}
		if i == 0 || fresh {
			start()
		}
		bg := pdfWhite
		if i%2 == 1 {
			bg = pdfPale
		}
		for offset := 0; offset < count && p.err == nil; {
			n := min(count-offset, int((bottom-p.y-2*pdfPad)/pdfLine))
			if n <= 0 {
				p.err = errExportLimit
				return
			}
			p.draw(b.columns, cells, row, offset, n, bg)
			offset += n
			if offset < count {
				p.newPage(size)
				start()
			}
		}
	}
	p.y += 15
}

func (p *pdfLayout) draw(cols []pdfColumn, cells [][]string, row exportRow, offset, n int, bg pdfColor) {
	if p.err != nil {
		return
	}
	h := float64(n*pdfLine + 2*pdfPad)
	p.fill(pdfMargin, p.y, p.size.W-2*pdfMargin, h, bg)
	x, fg := float64(pdfMargin), pdfInk
	if row == nil {
		fg = pdfWhite
	}
	for i, c := range cols {
		if row != nil && c.scale > 0 {
			if v := row[c.key]; v != "" && offset == 0 {
				ratio := pdfAmount(v) / c.scale
				p.fill(x+pdfPad, p.y+5, math.Max(1, (c.width-2*pdfPad)*ratio), 11, pdfTeal)
			}
		} else {
			for j := offset; j < min(len(cells[i]), offset+n); j++ {
				p.text(x+pdfPad, p.y+pdfPad+10+float64((j-offset)*pdfLine), pdfBody, fg, cells[i][j])
			}
		}
		x += c.width
	}
	p.y += h
}
