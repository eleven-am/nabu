package documents

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/signintech/gopdf"
)

var ledgerTheme = theme{
	paper:  ledgerPaper,
	margin: mm(18),
	top:    mm(18),
	bottom: mm(12),
	mark:   textStyle{face: regular, size: 15, leading: 1.5, color: ink, tracking: -0.03},
	stamp:  textStyle{face: regular, size: 9, leading: 1.5, color: stone},
	footer: footerStyle{
		text:    textStyle{face: regular, size: 7.8, leading: 1.5, color: ink3},
		gap:     mm(10),
		ruled:   true,
		inset:   mm(3),
		spacing: mm(8),
	},
}

var (
	ledgerEyebrow   = textStyle{face: regular, size: 8.3, leading: 1.5, color: ink2, tracking: 0.22}
	ledgerTitle     = textStyle{face: light, size: 24, leading: 1.05, color: ink, tracking: -0.03}
	ledgerSub       = textStyle{face: regular, size: 10.5, leading: 1.5, color: ink2}
	ledgerSubStrong = ledgerSub.as(medium).in(ink)
	figureLabel     = textStyle{face: regular, size: 8.8, leading: 1.5, color: ink2}
	figureValue     = textStyle{face: regular, size: 13, leading: 1.5, color: ink}
	columnHeading   = textStyle{face: regular, size: 8.3, leading: 1.5, color: ink3, tabular: true}
	cellText        = textStyle{face: regular, size: 10.5, leading: 1.5, color: ink, tabular: true}
	cellDetail      = textStyle{face: regular, size: 8.2, leading: 1.5, color: ink3, tabular: true}
	initialLetter   = textStyle{face: regular, size: 8, leading: 1.5, color: ink2, tabular: true}
	noteText        = textStyle{face: regular, size: 9, leading: 1.5, color: ink2}
	noteStrong      = noteText.as(medium).in(ink)
)

const (
	summaryColumns = 4
	transferGlyph  = 9.0
)

var (
	summaryGap    = mm(6)
	dateWidth     = mm(15)
	numberPadding = mm(4)
	cellPadding   = mm(2.1)
	markSize      = mm(6.5)
	markGap       = mm(3)
)

type boundary struct {
	date    string
	label   string
	out     string
	in      string
	balance string
}

type ledgerDocument struct {
	generated Generated
	eyebrow   string
	title     string
	period    string
	details   []string
	summary   []Figure
	balances  bool
	opening   *boundary
	entries   []BalancedEntry
	closing   *boundary
	note      []Span
}

func (d ledgerDocument) compose(c *canvas) (flow, error) {
	t := ledgerTheme
	width := t.contentWidth()
	units := []unit{
		{masthead{theme: t, day: d.generated.Day}},
		{horizonBand{before: mm(4), after: mm(6)}},
		{paragraph{lines: wrap(c, plain(ledgerEyebrow, strings.ToUpper(d.eyebrow)), width), style: ledgerEyebrow, x: t.margin, after: mm(4)}},
		{paragraph{lines: wrap(c, plain(ledgerTitle, d.title), width), style: ledgerTitle, x: t.margin}},
		{paragraph{lines: wrap(c, emphasised(ledgerSub, ledgerSubStrong, subline(d.period, d.details)), width), style: ledgerSub, x: t.margin, before: mm(2)}},
	}
	if len(d.summary) > 0 {
		units = append(units, unit{summaryGrid{x: t.margin, width: width, figures: d.summary}})
	}
	table := newLedgerTable(c, d, t.margin, width)
	units = append(units, table.units()...)
	if len(d.note) > 0 {
		units = append(units, unit{newNoteBox(c, d.note, t.margin, width)})
	}
	return flow{theme: t, generated: d.generated, context: d.title + " · " + d.period, units: units, continued: table}, nil
}

func subline(period string, details []string) []Span {
	spans := []Span{{Text: period, Strong: true}}
	for _, detail := range details {
		spans = append(spans, Span{Text: " · " + detail})
	}
	return spans
}

type summaryGrid struct {
	x       float64
	width   float64
	figures []Figure
}

func (s summaryGrid) cellHeight() float64 {
	return hairline + mm(2.5) + figureLabel.lineHeight() + figureValue.lineHeight()
}

func (s summaryGrid) rows() int {
	return (len(s.figures) + summaryColumns - 1) / summaryColumns
}

func (s summaryGrid) height() float64 {
	rows := float64(s.rows())
	return mm(9) + rows*s.cellHeight() + (rows-1)*summaryGap + mm(8)
}

func (s summaryGrid) draw(c *canvas, top float64) {
	cellWidth := (s.width - float64(summaryColumns-1)*summaryGap) / float64(summaryColumns)
	for index, figure := range s.figures {
		x := s.x + float64(index%summaryColumns)*(cellWidth+summaryGap)
		cellTop := top + mm(9) + float64(index/summaryColumns)*(s.cellHeight()+summaryGap)
		c.rule(x, cellTop, cellWidth, lineStrong)
		labelTop := cellTop + hairline + mm(2.5)
		c.text(figureLabel, x, figureLabel.baseline(labelTop), figure.Label)
		c.text(figureValue.in(toneColor(figure.Tone)), x, figureValue.baseline(labelTop+figureLabel.lineHeight()), figure.Value)
	}
}

func toneColor(tone Tone) color {
	switch tone {
	case Incoming:
		return moneyIn
	case Muted:
		return ink2
	default:
		return ink
	}
}

type column struct {
	x     float64
	width float64
}

func (c column) right() float64 { return c.x + c.width }

type columns struct {
	date        column
	description column
	out         column
	in          column
	balance     column
	balances    bool
}

type ledgerTable struct {
	columns columns
	heading tableHeading
	rows    []block
}

func newLedgerTable(c *canvas, d ledgerDocument, x, width float64) *ledgerTable {
	cols := measureColumns(c, d, x, width)
	table := &ledgerTable{columns: cols, heading: tableHeading{columns: cols}}
	if d.opening != nil {
		table.rows = append(table.rows, boundaryRow{columns: cols, boundary: *d.opening})
	}
	for _, entry := range d.entries {
		table.rows = append(table.rows, newEntryRow(c, cols, entry))
	}
	if d.closing != nil {
		table.rows = append(table.rows, boundaryRow{columns: cols, boundary: *d.closing, closing: true})
	}
	return table
}

func (t *ledgerTable) units() []unit {
	if len(t.rows) == 0 {
		return []unit{{t.heading}}
	}
	units := []unit{{t.heading, t.rows[0]}}
	for _, row := range t.rows[1:] {
		units = append(units, unit{row})
	}
	return units
}

func (t *ledgerTable) resume(previous, next block) []block {
	switch next.(type) {
	case entryRow, boundaryRow:
	default:
		return nil
	}
	blocks := []block{t.heading}
	if balance := runningBalance(previous); t.columns.balances && balance != "" {
		blocks = append(blocks, boundaryRow{columns: t.columns, boundary: boundary{label: "Carried forward", balance: balance}})
	}
	return blocks
}

func runningBalance(row block) string {
	switch row := row.(type) {
	case entryRow:
		return row.balance
	case boundaryRow:
		return row.balance
	default:
		return ""
	}
}

func measureColumns(c *canvas, d ledgerDocument, x, width float64) columns {
	description := c.width(columnHeading, "Description")
	out := c.width(columnHeading, "Out")
	in := c.width(columnHeading, "In")
	balance := c.width(columnHeading, "Balance")
	for _, b := range []*boundary{d.opening, d.closing} {
		if b == nil {
			continue
		}
		description = math.Max(description, c.width(cellText, b.label))
		out = math.Max(out, c.width(cellText, b.out))
		in = math.Max(in, c.width(cellText, b.in))
		balance = math.Max(balance, c.width(cellText, b.balance))
	}
	for _, entry := range d.entries {
		description = math.Max(description, markSize+markGap+math.Max(c.width(cellText, entry.Name), c.width(cellDetail, entry.Detail)))
		out = math.Max(out, c.width(cellText, entry.Out))
		in = math.Max(in, c.width(cellText, entry.In))
		balance = math.Max(balance, c.width(cellText, entry.Balance))
	}
	numbers := []float64{out + numberPadding, in + numberPadding}
	if d.balances {
		numbers = append(numbers, balance+numberPadding)
	}
	widths := distribute(width-dateWidth, description, numbers)
	cols := columns{balances: d.balances, date: column{x: x, width: dateWidth}}
	cols.description = column{x: cols.date.right(), width: widths[0]}
	cols.out = column{x: cols.description.right(), width: widths[1]}
	cols.in = column{x: cols.out.right(), width: widths[2]}
	if d.balances {
		cols.balance = column{x: cols.in.right(), width: widths[3]}
	}
	return cols
}

func distribute(available, description float64, numbers []float64) []float64 {
	total := description
	for _, number := range numbers {
		total += number
	}
	widths := append([]float64{description}, numbers...)
	if total <= available {
		for index := range widths {
			widths[index] *= available / total
		}
		return widths
	}
	widths[0] = available - (total - description)
	return widths
}

type tableHeading struct {
	columns columns
}

func (h tableHeading) height() float64 {
	return columnHeading.lineHeight() + mm(2) + hairline
}

func (h tableHeading) draw(c *canvas, top float64) {
	baseline := columnHeading.baseline(top)
	c.text(columnHeading, h.columns.date.x, baseline, "Date")
	c.text(columnHeading, h.columns.description.x, baseline, "Description")
	c.textRight(columnHeading, h.columns.out.right(), baseline, "Out")
	c.textRight(columnHeading, h.columns.in.right(), baseline, "In")
	if h.columns.balances {
		c.textRight(columnHeading, h.columns.balance.right(), baseline, "Balance")
	}
	c.rule(h.columns.date.x, top+h.height()-hairline, h.columns.width(), lineStrong)
}

func (c columns) width() float64 {
	if c.balances {
		return c.balance.right() - c.date.x
	}
	return c.in.right() - c.date.x
}

type boundaryRow struct {
	columns columns
	boundary
	closing bool
}

func (b boundaryRow) height() float64 {
	return 2*cellPadding + cellText.lineHeight() + hairline
}

func (b boundaryRow) draw(c *canvas, top float64) {
	style := cellText.in(ink2)
	if b.closing {
		c.rule(b.columns.date.x, top, b.columns.width(), lineStrong)
	} else {
		c.rule(b.columns.date.x, top+b.height()-hairline, b.columns.width(), line)
	}
	contentTop := top + cellPadding
	if b.closing {
		contentTop += hairline
	}
	baseline := style.baseline(contentTop)
	c.text(style, b.columns.date.x, baseline, b.date)
	c.text(style, b.columns.description.x, baseline, b.label)
	c.textRight(style, b.columns.out.right(), baseline, b.out)
	c.textRight(style, b.columns.in.right(), baseline, b.in)
	if b.columns.balances {
		c.textRight(style, b.columns.balance.right(), baseline, b.balance)
	}
}

type rowMark struct {
	logo     []byte
	initial  string
	transfer bool
}

func markFor(entry Entry) rowMark {
	switch {
	case entry.Uncounted:
		return rowMark{transfer: true}
	case len(entry.Logo) > 0:
		return rowMark{logo: entry.Logo}
	case entry.Initial != "":
		return rowMark{initial: entry.Initial}
	default:
		first, _ := utf8.DecodeRuneInString(strings.TrimSpace(entry.Name))
		if first == utf8.RuneError {
			return rowMark{}
		}
		return rowMark{initial: string(unicode.ToUpper(first))}
	}
}

func (m rowMark) draw(c *canvas, x, top float64) {
	radius := markSize / 2
	centerX, centerY := x+radius, top+radius
	if len(m.logo) > 0 {
		c.disc(centerX, centerY, radius+hairline, line)
		c.disc(centerX, centerY, radius, white)
		c.roundPhoto(m.logo, centerX, centerY, radius)
		return
	}
	c.disc(centerX, centerY, radius, tint)
	if m.transfer {
		drawTransferArrows(c, centerX, centerY, transferGlyph, ink3)
		return
	}
	letterTop := top + (markSize-initialLetter.lineHeight())/2
	c.text(initialLetter, centerX-c.width(initialLetter, m.initial)/2, initialLetter.baseline(letterTop), m.initial)
}

func drawTransferArrows(c *canvas, centerX, centerY, size float64, paint color) {
	half, head, gap, stroke := 0.31*size, 0.17*size, 0.13*size, 0.065*size
	upper, lower := centerY-gap, centerY+gap
	right, left := centerX+half, centerX-half
	segments := [][]gopdf.Point{
		{{X: left, Y: upper}, {X: right, Y: upper}},
		{{X: right - head, Y: upper - head}, {X: right, Y: upper}},
		{{X: right - head, Y: upper + head}, {X: right, Y: upper}},
		{{X: right, Y: lower}, {X: left, Y: lower}},
		{{X: left + head, Y: lower - head}, {X: left, Y: lower}},
		{{X: left + head, Y: lower + head}, {X: left, Y: lower}},
	}
	for _, segment := range segments {
		c.fill(strokeOutline(segment, stroke), paint)
	}
}

type entryRow struct {
	columns   columns
	date      string
	mark      rowMark
	name      []textLine
	detail    []textLine
	out       string
	in        string
	balance   string
	uncounted bool
}

func newEntryRow(c *canvas, cols columns, entry BalancedEntry) entryRow {
	name, detail := cellText, cellDetail
	if entry.Uncounted {
		name = name.in(ink3)
	}
	textWidth := cols.description.width - markSize - markGap
	row := entryRow{
		columns:   cols,
		date:      entry.Date,
		mark:      markFor(entry.Entry),
		name:      wrap(c, plain(name, entry.Name), textWidth),
		out:       entry.Out,
		in:        entry.In,
		balance:   entry.Balance,
		uncounted: entry.Uncounted,
	}
	if entry.Detail != "" {
		row.detail = wrap(c, plain(detail, entry.Detail), textWidth)
	}
	return row
}

func (e entryRow) height() float64 {
	text := linesHeight(e.name, cellText) + linesHeight(e.detail, cellDetail)
	return 2*cellPadding + math.Max(markSize, text) + hairline
}

func (e entryRow) draw(c *canvas, top float64) {
	contentTop := top + cellPadding
	baseline := cellText.baseline(contentTop)
	date, out, in, balance := cellText.in(ink2), cellText, cellText.in(moneyIn), cellText
	if e.uncounted {
		date, out, in = date.in(ink3), out.in(ink3), in.in(ink3)
	}
	c.text(date, e.columns.date.x, baseline, e.date)
	e.mark.draw(c, e.columns.description.x, contentTop)
	textX := e.columns.description.x + markSize + markGap
	drawLines(c, e.name, textX, contentTop, cellText)
	drawLines(c, e.detail, textX, contentTop+linesHeight(e.name, cellText), cellDetail)
	c.textRight(out, e.columns.out.right(), baseline, e.out)
	c.textRight(in, e.columns.in.right(), baseline, e.in)
	if e.columns.balances {
		c.textRight(balance, e.columns.balance.right(), baseline, e.balance)
	}
	c.rule(e.columns.date.x, top+e.height()-hairline, e.columns.width(), line)
}

type noteBox struct {
	x      float64
	width  float64
	lines  []textLine
	before float64
}

var (
	notePaddingY = mm(3.5)
	notePaddingX = mm(4)
)

func newNoteBox(c *canvas, note []Span, x, width float64) noteBox {
	inner := width - 2*hairline - 2*notePaddingX
	return noteBox{x: x, width: width, lines: wrap(c, emphasised(noteText, noteStrong, note), inner), before: mm(7)}
}

func (n noteBox) boxHeight() float64 {
	return 2*hairline + 2*notePaddingY + linesHeight(n.lines, noteText)
}

func (n noteBox) height() float64 { return n.before + n.boxHeight() }

func (n noteBox) draw(c *canvas, top float64) {
	boxTop := top + n.before
	c.border(n.x, boxTop, n.width, n.boxHeight(), mm(3), lineStrong)
	drawLines(c, n.lines, n.x+hairline+notePaddingX, boxTop+hairline+notePaddingY, noteText)
}
