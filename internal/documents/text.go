package documents

import (
	"strings"
	"unicode/utf8"
)

type run struct {
	style textStyle
	text  string
}

type textLine []run

type word struct {
	style        textStyle
	text         string
	spaced       bool
	breaksBefore int
}

func words(runs []run) []word {
	var result []word
	spaced, breaks := false, 0
	for _, r := range runs {
		for index, segment := range strings.Split(r.text, "\n") {
			if index > 0 {
				breaks++
				spaced = false
			}
			for segment != "" {
				trimmed := strings.TrimLeft(segment, " ")
				spaced = spaced || len(trimmed) < len(segment)
				if trimmed == "" {
					break
				}
				end := strings.IndexByte(trimmed, ' ')
				if end < 0 {
					end = len(trimmed)
				}
				result = append(result, word{style: r.style, text: trimmed[:end], spaced: spaced, breaksBefore: breaks})
				spaced, breaks = false, 0
				segment = trimmed[end:]
			}
		}
	}
	return result
}

type lineBuilder struct {
	lines   []textLine
	current textLine
	used    float64
}

func (b *lineBuilder) add(style textStyle, text string, width float64) {
	if last := len(b.current) - 1; last >= 0 && b.current[last].style == style {
		b.current[last].text += text
	} else {
		b.current = append(b.current, run{style: style, text: text})
	}
	b.used += width
}

func (b *lineBuilder) flush() {
	b.lines = append(b.lines, b.current)
	b.current = nil
	b.used = 0
}

func wrap(c *canvas, runs []run, width float64) []textLine {
	var builder lineBuilder
	for _, w := range words(runs) {
		for range w.breaksBefore {
			builder.flush()
		}
		space := ""
		if w.spaced && len(builder.current) > 0 {
			space = " "
		}
		wordWidth := c.width(w.style, w.text)
		spaceWidth := c.width(w.style, space)
		if len(builder.current) > 0 && builder.used+spaceWidth+wordWidth > width {
			builder.flush()
			space, spaceWidth = "", 0
		}
		if len(builder.current) == 0 && wordWidth > width {
			for _, chunk := range splitToWidth(c, w.style, w.text, width) {
				if len(builder.current) > 0 {
					builder.flush()
				}
				builder.add(w.style, chunk, c.width(w.style, chunk))
			}
		} else {
			builder.add(w.style, space+w.text, spaceWidth+wordWidth)
		}
	}
	if len(builder.current) > 0 {
		builder.flush()
	}
	return builder.lines
}

func splitToWidth(c *canvas, style textStyle, text string, width float64) []string {
	var chunks []string
	for text != "" {
		end := len(text)
		for end > 0 && c.width(style, text[:end]) > width {
			_, size := utf8.DecodeLastRuneInString(text[:end])
			end -= size
		}
		if end == 0 {
			_, end = utf8.DecodeRuneInString(text)
		}
		chunks = append(chunks, text[:end])
		text = text[end:]
	}
	return chunks
}

func plain(style textStyle, text string) []run {
	return []run{{style: style, text: text}}
}

func emphasised(base textStyle, strong textStyle, spans []Span) []run {
	runs := make([]run, 0, len(spans))
	for _, span := range spans {
		style := base
		if span.Strong {
			style = strong
		}
		runs = append(runs, run{style: style, text: span.Text})
	}
	return runs
}

func drawLines(c *canvas, lines []textLine, x, top float64, style textStyle) {
	for index, line := range lines {
		baseline := style.baseline(top + float64(index)*style.lineHeight())
		cursor := x
		for _, r := range line {
			c.text(r.style, cursor, baseline, r.text)
			cursor += c.width(r.style, r.text)
		}
	}
}

func linesHeight(lines []textLine, style textStyle) float64 {
	return float64(len(lines)) * style.lineHeight()
}
