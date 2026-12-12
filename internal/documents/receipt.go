package documents

import (
	"strings"
)

var receiptTheme = theme{
	paper:  receiptPaper,
	margin: mm(16),
	top:    mm(12),
	bottom: mm(12),
	mark:   textStyle{face: light, size: px(22), color: ink, tracking: -0.04, tabular: true},
	stamp:  textStyle{face: regular, size: px(12), color: stone, tabular: true},
	footer: footerStyle{
		text:    textStyle{face: regular, size: px(11.5), leading: 1.6, color: stone, tabular: true},
		gap:     mm(7),
		spacing: mm(10),
	},
}

var (
	receiptEyebrow  = textStyle{face: regular, size: px(11), color: ink2, tracking: 0.22, tabular: true}
	receiptTitle    = textStyle{face: light, size: px(34), leading: 1.1, color: ink, tracking: -0.035, tabular: true}
	receiptSentence = textStyle{face: regular, size: px(14), leading: 1.6, color: ink2, tabular: true}
	receiptStrong   = receiptSentence.as(medium).in(ink)
	heroWhole       = textStyle{face: extraLight, size: px(88), leading: 1, color: ink, tracking: -0.05, tabular: true}
	heroSymbol      = textStyle{face: medium, size: px(23), leading: 2, color: ink2, tabular: true}
	heroFraction    = textStyle{face: extraLight, size: px(42), leading: 1, color: stone, tracking: -0.05, tabular: true}
	factLabel       = textStyle{face: regular, size: px(13), color: stone, tabular: true}
	factValue       = textStyle{face: regular, size: px(14), color: ink, tabular: true}
	factMono        = textStyle{face: mono, size: px(12), leading: 1.55, color: ink2, tabular: true}
)

var (
	sentenceWidth = mm(150)
	factPadding   = px(8)
	factsGap      = mm(8)
	horizonCrop   = 40.0
	factLabelSpan = mm(38) + mm(8)
	headLogoSize  = mm(16)
	categoryDot   = px(6)
	categoryGap   = px(8)
)

func (r Receipt) compose(c *canvas) (flow, error) {
	t := receiptTheme
	units := []unit{
		{masthead{theme: t, day: r.Generated.Day}},
		{horizonBand{before: mm(4), cropTop: horizonCrop}},
		{paragraph{lines: wrap(c, plain(receiptEyebrow, strings.ToUpper(r.Eyebrow)), t.contentWidth()), style: receiptEyebrow, x: t.margin, before: mm(2)}},
		{r.identity(c)},
		{heroAmount{amount: r.Amount, x: t.margin}},
		{paragraph{lines: wrap(c, emphasised(receiptSentence, receiptStrong, r.Sentence), sentenceWidth), style: receiptSentence, x: t.margin, before: px(16)}},
	}
	for index, fact := range r.Facts {
		row, err := newFactRow(c, t, fact)
		if err != nil {
			return flow{}, err
		}
		if index == 0 {
			units = append(units, unit{rule{x: t.margin, width: t.contentWidth(), before: factsGap, paint: line}, row})
			continue
		}
		units = append(units, unit{row})
	}
	return flow{theme: t, generated: r.Generated, context: r.Eyebrow + " · " + r.Title, units: units}, nil
}

func (r Receipt) identity(c *canvas) block {
	if len(r.Logo) > 0 {
		return headLogo{jpeg: r.Logo, x: receiptTheme.margin}
	}
	return paragraph{lines: wrap(c, plain(receiptTitle, r.Title), receiptTheme.contentWidth()), style: receiptTitle, x: receiptTheme.margin, before: px(14)}
}

type headLogo struct {
	jpeg []byte
	x    float64
}

func (h headLogo) height() float64 { return px(14) + headLogoSize }

func (h headLogo) draw(c *canvas, top float64) {
	radius := headLogoSize / 2
	centerX, centerY := h.x+radius, top+px(14)+radius
	c.disc(centerX, centerY, radius+hairline, line)
	c.disc(centerX, centerY, radius, white)
	c.roundPhoto(h.jpeg, centerX, centerY, radius)
}

type heroAmount struct {
	amount Amount
	x      float64
}

func (h heroAmount) height() float64 { return px(28) + heroWhole.lineHeight() }

func (h heroAmount) draw(c *canvas, top float64) {
	top += px(28)
	whole := heroWhole
	if h.amount.Incoming {
		whole = whole.in(moneyIn)
	}
	symbol := h.amount.Sign + h.amount.Symbol
	x := h.x
	if symbol != "" {
		c.text(heroSymbol, x, heroSymbol.baseline(top), symbol)
		x += c.width(heroSymbol, symbol) + px(6)
	}
	baseline := whole.baseline(top)
	c.text(whole, x, baseline, h.amount.Whole)
	x += c.width(whole, h.amount.Whole)
	c.text(heroFraction, x, baseline, h.amount.Fraction)
}

type factRow struct {
	x          float64
	width      float64
	label      []textLine
	value      []textLine
	valueStyle textStyle
	dot        *color
}

func newFactRow(c *canvas, t theme, fact Fact) (factRow, error) {
	row := factRow{x: t.margin, width: t.contentWidth(), valueStyle: factValue}
	if fact.Mono {
		row.valueStyle = factMono
	}
	valueWidth := t.contentWidth() - factLabelSpan
	if fact.DotColor != "" {
		dot, err := parseHexColor(fact.DotColor)
		if err != nil {
			return factRow{}, err
		}
		row.dot = &dot
		valueWidth -= categoryDot + categoryGap
	}
	row.label = wrap(c, plain(factLabel, fact.Label), mm(38))
	row.value = wrap(c, plain(row.valueStyle, fact.Value), valueWidth)
	return row, nil
}

func (f factRow) height() float64 {
	return 2*factPadding + max(linesHeight(f.label, factLabel), linesHeight(f.value, f.valueStyle)) + hairline
}

func (f factRow) draw(c *canvas, top float64) {
	content := top + factPadding
	drawLines(c, f.label, f.x, content, factLabel)
	valueX := f.x + factLabelSpan
	if f.dot != nil {
		c.disc(valueX+categoryDot/2, content+f.valueStyle.lineHeight()/2, categoryDot/2, *f.dot)
		valueX += categoryDot + categoryGap
	}
	drawLines(c, f.value, valueX, content, f.valueStyle)
	c.rule(f.x, top+f.height()-hairline, f.width, lineFaint)
}
