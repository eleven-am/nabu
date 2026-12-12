package documents

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	pointsPerPixel = 0.75
	pointsPerMM    = 72 / 25.4
	hairline       = pointsPerPixel
)

var (
	pageWidth  = mm(210)
	pageHeight = mm(297)
)

func mm(value float64) float64 { return value * pointsPerMM }

func px(value float64) float64 { return value * pointsPerPixel }

type color struct {
	r, g, b uint8
	alpha   float64
}

func opaque(r, g, b uint8) color { return color{r: r, g: g, b: b, alpha: 1} }

func translucent(alpha float64) color { return color{r: 23, g: 22, b: 20, alpha: alpha} }

var (
	ink          = opaque(0x17, 0x16, 0x14)
	ink2         = opaque(0x6b, 0x67, 0x5f)
	ink3         = opaque(0xa8, 0xa3, 0x99)
	stone        = opaque(0x8a, 0x85, 0x7c)
	moneyIn      = opaque(0x3f, 0x7a, 0x55)
	white        = opaque(0xff, 0xff, 0xff)
	ledgerPaper  = opaque(0xfb, 0xfa, 0xf7)
	receiptPaper = opaque(0xf4, 0xf2, 0xed)
	lineStrong   = translucent(0.16)
	line         = translucent(0.08)
	lineFaint    = translucent(0.05)
	tint         = translucent(0.06)
)

func parseHexColor(value string) (color, error) {
	digits, found := strings.CutPrefix(value, "#")
	if !found || len(digits) != 6 {
		return color{}, fmt.Errorf("documents: %q is not a #rrggbb colour", value)
	}
	rgb, err := strconv.ParseUint(digits, 16, 32)
	if err != nil {
		return color{}, fmt.Errorf("documents: %q is not a #rrggbb colour", value)
	}
	return opaque(uint8(rgb>>16), uint8(rgb>>8), uint8(rgb)), nil
}

type textStyle struct {
	face     face
	size     float64
	leading  float64
	color    color
	tracking float64
	tabular  bool
}

func (s textStyle) lineHeight() float64 {
	if s.leading == 0 {
		return ascent(s.size) + descent(s.size)
	}
	return s.size * s.leading
}

func (s textStyle) baseline(top float64) float64 {
	return top + (s.lineHeight()-ascent(s.size)-descent(s.size))/2 + ascent(s.size)
}

func (s textStyle) in(c color) textStyle {
	s.color = c
	return s
}

func (s textStyle) as(f face) textStyle {
	s.face = f
	return s
}
