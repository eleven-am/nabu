package mcpapi

import (
	"fmt"

	"github.com/eleven-am/golem/go/golem"
)

// rowReader reads selected columns from a store row and remembers whether any
// column it was asked for was not selected, so a caller can check once at the end.
type rowReader[M any] struct {
	row    golem.Row[M]
	absent error
}

// readerOf starts a rowReader over row.
func readerOf[M any](row golem.Row[M]) *rowReader[M] {
	return &rowReader[M]{row: row}
}

// err returns an error if any read found its column missing from the row.
func (r *rowReader[M]) err() error {
	return r.absent
}

// markAbsent records the first missing column.
func (r *rowReader[M]) markAbsent() {
	if r.absent == nil {
		var model M
		r.absent = fmt.Errorf("a selected %T field is missing from the row", model)
	}
}

// read returns the value of a required column; a missing or null value is
// recorded on the reader and the zero value returned.
func read[M, V any](r *rowReader[M], field golem.ScalarColumn[M, V]) V {
	value, present := golem.Value(r.row, field).Get()
	if !present {
		r.markAbsent()
	}
	return value
}

// readOptional returns the value of a nullable column and whether it is set; a
// column absent from the selection is recorded on the reader.
func readOptional[M, V any](r *rowReader[M], field golem.ScalarColumn[M, V]) (V, bool) {
	cell := golem.Value(r.row, field)
	if !cell.IsSelected() {
		r.markAbsent()
	}
	return cell.Get()
}
