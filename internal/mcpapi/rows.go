package mcpapi

import (
	"fmt"

	"github.com/eleven-am/golem/go/golem"
)

type rowReader[M any] struct {
	row    golem.Row[M]
	absent error
}

func readerOf[M any](row golem.Row[M]) *rowReader[M] {
	return &rowReader[M]{row: row}
}

func (r *rowReader[M]) err() error {
	return r.absent
}

func (r *rowReader[M]) markAbsent() {
	if r.absent == nil {
		var model M
		r.absent = fmt.Errorf("a selected %T field is missing from the row", model)
	}
}

func read[M, V any](r *rowReader[M], field golem.ScalarColumn[M, V]) V {
	value, present := golem.Value(r.row, field).Get()
	if !present {
		r.markAbsent()
	}
	return value
}

func readOptional[M, V any](r *rowReader[M], field golem.ScalarColumn[M, V]) (V, bool) {
	cell := golem.Value(r.row, field)
	if !cell.IsSelected() {
		r.markAbsent()
	}
	return cell.Get()
}
