package store

import (
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

var errCategoryFieldUnselected = errors.New("category row is missing a selected field")

func selectedValue[M, V any](row golem.Row[M], field golem.ScalarColumn[M, V]) (V, error) {
	value, ok := golem.Value(row, field).Get()
	if !ok {
		return value, errors.New("row does not carry a selected field")
	}
	return value, nil
}

func nullableValue[M, V any](row golem.Row[M], field golem.ScalarColumn[M, V]) (golem.Null[V], error) {
	cell := golem.Value(row, field)
	if !cell.IsSelected() {
		return golem.Null[V]{}, errCategoryFieldUnselected
	}
	value, present := cell.Get()
	return golem.Null[V]{Value: value, Valid: present}, nil
}

type rowFields[M any] struct {
	row golem.Row[M]
	err error
}

func required[M, V any](fields *rowFields[M], field golem.ScalarColumn[M, V]) V {
	value, err := selectedValue(fields.row, field)
	if err != nil && fields.err == nil {
		fields.err = err
	}
	return value
}

func optional[M, V any](fields *rowFields[M], field golem.ScalarColumn[M, V]) golem.Null[V] {
	value, err := nullableValue(fields.row, field)
	if err != nil && fields.err == nil {
		fields.err = err
	}
	return value
}

func uuidText(id golem.Null[golem.UUID]) string {
	if !id.Valid {
		return ""
	}
	return id.Value.String()
}

func dayOf(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}
