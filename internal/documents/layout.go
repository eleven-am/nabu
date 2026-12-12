package documents

import (
	"errors"
	"fmt"
)

type block interface {
	height() float64
	draw(c *canvas, top float64)
}

type unit []block

func (u unit) height() float64 {
	total := 0.0
	for _, b := range u {
		total += b.height()
	}
	return total
}

type continuation interface {
	resume(previous, next block) []block
}

type flow struct {
	theme     theme
	generated Generated
	context   string
	units     []unit
	continued continuation
}

type placement struct {
	block block
	top   float64
}

type page []placement

func (p *page) place(blocks []block, top float64) float64 {
	for _, b := range blocks {
		*p = append(*p, placement{block: b, top: top})
		top += b.height()
	}
	return top
}

const maxLayoutPasses = 4

func (f flow) print(c *canvas) ([]byte, error) {
	if len(f.generated.Banks) == 0 {
		return nil, errors.New("documents: a document needs the banks its data came from")
	}
	pages, foot, err := f.layout(c)
	if err != nil {
		return nil, err
	}
	for index, placements := range pages {
		c.addPage(f.theme.paper)
		for _, placed := range placements {
			placed.block.draw(c, placed.top)
		}
		foot.draw(c, index+1)
	}
	return c.bytes()
}

func (f flow) layout(c *canvas) ([]page, footer, error) {
	count := 1
	for range maxLayoutPasses {
		foot := newFooter(c, f.theme, f.generated, count)
		pages, err := f.paginate(foot.contentLimit())
		if err != nil {
			return nil, footer{}, err
		}
		if len(pages) == count {
			return pages, foot, nil
		}
		count = len(pages)
	}
	return nil, footer{}, errors.New("documents: the page count did not settle")
}

func (f flow) paginate(limit float64) ([]page, error) {
	pages := []page{nil}
	top := f.theme.top
	var previous block
	for _, u := range f.units {
		current := &pages[len(pages)-1]
		if top+u.height() > limit && len(*current) > 0 {
			pages = append(pages, nil)
			current = &pages[len(pages)-1]
			top = current.place(f.opening(previous, u[0]), f.theme.top)
			if top+u.height() > limit {
				return nil, fmt.Errorf("documents: a row %.0fpt tall does not fit on a page", u.height())
			}
		}
		top = current.place(u, top)
		previous = u[len(u)-1]
	}
	return pages, nil
}

func (f flow) opening(previous, next block) []block {
	blocks := []block{runningHead{theme: f.theme, context: f.context}}
	if f.continued != nil {
		blocks = append(blocks, f.continued.resume(previous, next)...)
	}
	return blocks
}

type paragraph struct {
	lines  []textLine
	style  textStyle
	x      float64
	before float64
	after  float64
}

func (p paragraph) height() float64 {
	return p.before + linesHeight(p.lines, p.style) + p.after
}

func (p paragraph) draw(c *canvas, top float64) {
	drawLines(c, p.lines, p.x, top+p.before, p.style)
}

type rule struct {
	x      float64
	width  float64
	before float64
	paint  color
}

func (r rule) height() float64 { return r.before + hairline }

func (r rule) draw(c *canvas, top float64) {
	c.rule(r.x, top+r.before, r.width, r.paint)
}
