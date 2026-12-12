package documents

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"unicode"
	"unicode/utf8"

	"github.com/signintech/gopdf"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const circleSegments = 96

type canvas struct {
	pdf    *gopdf.GoPdf
	buffer sfnt.Buffer
	err    error
}

func newCanvas(compressed bool) (*canvas, error) {
	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{Unit: gopdf.UnitPT, PageSize: gopdf.Rect{W: pageWidth, H: pageHeight}})
	if !compressed {
		pdf.SetNoCompression()
	}
	outlines, err := parsedOutlines()
	if err != nil {
		return nil, fmt.Errorf("documents: read font outlines: %w", err)
	}
	c := &canvas{pdf: pdf}
	for f, typeface := range typefaces {
		if err := pdf.AddTTFFontDataWithOption(typeface.family, typeface.data, gopdf.TtfOption{UseKerning: true}); err != nil {
			return nil, fmt.Errorf("documents: register %s: %w", typeface.family, err)
		}
		if err := pdf.KernOverride(typeface.family, c.pairKerning(outlines[f])); err != nil {
			return nil, fmt.Errorf("documents: kern %s: %w", typeface.family, err)
		}
	}
	return c, nil
}

func (c *canvas) record(err error) {
	if c.err == nil && err != nil {
		c.err = err
	}
}

func (c *canvas) bytes() ([]byte, error) {
	if c.err != nil {
		return nil, c.err
	}
	return c.pdf.GetBytesPdfReturnErr()
}

func (c *canvas) addPage(paper color) {
	c.pdf.AddPage()
	c.rect(0, 0, pageWidth, pageHeight, paper)
}

type segment struct {
	text   string
	figure bool
}

func segments(style textStyle, text string) []segment {
	if !style.tabular {
		return []segment{{text: text}}
	}
	var result []segment
	start := 0
	for index, r := range text {
		if !unicode.IsDigit(r) {
			continue
		}
		if start < index {
			result = append(result, segment{text: text[start:index]})
		}
		end := index + utf8.RuneLen(r)
		result = append(result, segment{text: text[index:end], figure: true})
		start = end
	}
	if start < len(text) {
		result = append(result, segment{text: text[start:]})
	}
	return result
}

func (c *canvas) pairKerning(outline *sfnt.Font) gopdf.FuncKernOverride {
	return func(left, right rune, _, _ uint, _ int16) int16 {
		leftGlyph, leftErr := outline.GlyphIndex(&c.buffer, left)
		rightGlyph, rightErr := outline.GlyphIndex(&c.buffer, right)
		c.record(errors.Join(leftErr, rightErr))
		if leftGlyph == 0 || rightGlyph == 0 {
			return 0
		}
		adjustment, err := outline.Kern(&c.buffer, leftGlyph, rightGlyph, fixed.I(int(outline.UnitsPerEm())), font.HintingNone)
		if err != nil {
			if !errors.Is(err, sfnt.ErrNotFound) {
				c.record(err)
			}
			return 0
		}
		return int16(adjustment.Round())
	}
}

func (c *canvas) naturalWidth(style textStyle, text string) float64 {
	c.record(c.pdf.SetFont(typefaces[style.face].family, "", style.size))
	c.record(c.pdf.SetCharSpacing(0))
	width, err := c.pdf.MeasureTextWidth(text)
	c.record(err)
	return width
}

func (s segment) advance(c *canvas, style textStyle) float64 {
	if s.figure {
		return typefaces[style.face].tabularFigure * style.size
	}
	return c.naturalWidth(style, s.text)
}

func (c *canvas) width(style textStyle, text string) float64 {
	total := float64(utf8.RuneCountInString(text)) * style.tracking * style.size
	for _, s := range segments(style, text) {
		total += s.advance(c, style)
	}
	return total
}

func (c *canvas) text(style textStyle, x, baseline float64, text string) {
	if text == "" {
		return
	}
	spacing := style.tracking * style.size
	for _, s := range segments(style, text) {
		advance := s.advance(c, style)
		offset := 0.0
		if s.figure {
			offset = (advance - c.naturalWidth(style, s.text)) / 2
		}
		c.record(c.pdf.SetCharSpacing(spacing))
		c.pdf.SetTextColor(style.color.r, style.color.g, style.color.b)
		c.pdf.SetXY(x+offset, baseline)
		c.record(c.pdf.Text(s.text))
		x += advance + float64(utf8.RuneCountInString(s.text))*spacing
	}
}

func (c *canvas) textRight(style textStyle, right, baseline float64, text string) {
	c.text(style, right-c.width(style, text), baseline, text)
}

func (c *canvas) fill(points []gopdf.Point, paint color) {
	c.pdf.SetFillColor(paint.r, paint.g, paint.b)
	if paint.alpha < 1 {
		c.record(c.pdf.SetTransparency(gopdf.Transparency{Alpha: paint.alpha, BlendModeType: gopdf.NormalBlendMode}))
	}
	c.pdf.Polygon(points, "F")
	c.pdf.ClearTransparency()
}

func (c *canvas) rect(x, y, width, height float64, paint color) {
	c.fill(rectangle(x, y, width, height), paint)
}

func (c *canvas) rule(x, y, width float64, paint color) {
	c.rect(x, y, width, hairline, paint)
}

func (c *canvas) disc(centerX, centerY, radius float64, paint color) {
	c.fill(circle(centerX, centerY, radius), paint)
}

func (c *canvas) border(x, y, width, height, radius float64, paint color) {
	inset := hairline / 2
	c.pdf.SetStrokeColor(paint.r, paint.g, paint.b)
	c.pdf.SetLineWidth(hairline)
	if paint.alpha < 1 {
		c.record(c.pdf.SetTransparency(gopdf.Transparency{Alpha: paint.alpha, BlendModeType: gopdf.NormalBlendMode}))
	}
	c.record(c.pdf.Rectangle(x+inset, y+inset, x+width-inset, y+height-inset, "D", radius-inset, circleSegments/4))
	c.pdf.ClearTransparency()
}

func (c *canvas) clip(points []gopdf.Point) {
	c.pdf.SaveGraphicsState()
	c.pdf.ClipPolygon(points)
}

func (c *canvas) unclip() {
	c.pdf.RestoreGraphicsState()
}

func (c *canvas) roundPhoto(jpeg []byte, centerX, centerY, radius float64) {
	config, _, err := image.DecodeConfig(bytes.NewReader(jpeg))
	if err != nil {
		c.record(fmt.Errorf("documents: logo is not a readable JPEG: %w", err))
		return
	}
	holder, err := gopdf.ImageHolderByBytes(jpeg)
	if err != nil {
		c.record(err)
		return
	}
	scale := 2 * radius / float64(max(config.Width, config.Height))
	width, height := float64(config.Width)*scale, float64(config.Height)*scale
	c.clip(circle(centerX, centerY, radius))
	c.record(c.pdf.ImageByHolderWithOptions(holder, gopdf.ImageOptions{
		X:    centerX - width/2,
		Y:    centerY - height/2,
		Rect: &gopdf.Rect{W: width, H: height},
	}))
	c.unclip()
}

func rectangle(x, y, width, height float64) []gopdf.Point {
	return []gopdf.Point{{X: x, Y: y}, {X: x + width, Y: y}, {X: x + width, Y: y + height}, {X: x, Y: y + height}}
}

func circle(centerX, centerY, radius float64) []gopdf.Point {
	points := make([]gopdf.Point, circleSegments)
	for index := range points {
		angle := 2 * math.Pi * float64(index) / circleSegments
		points[index] = gopdf.Point{X: centerX + radius*math.Cos(angle), Y: centerY + radius*math.Sin(angle)}
	}
	return points
}
