package store

import (
	"encoding/json"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

const (
	listPageDefaultTake   = 50
	listPageMaxTake       = 100
	listPageMaxCandidates = listPageMaxTake + 1
)

type valueText[V any] struct {
	format func(V) string
	parse  func(string) (V, error)
}

var (
	dateText = valueText[golem.Date]{format: golem.Date.String, parse: golem.ParseDate}
	timeText = valueText[time.Time]{
		format: func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) },
		parse:  func(text string) (time.Time, error) { return time.Parse(time.RFC3339Nano, text) },
	}
)

type seekKeysetWire struct {
	Leading string `json:"leading"`
	ID      string `json:"id"`
}

type rowKeyset[M any, V golem.EqualValue] struct {
	operation string
	leading   golem.ScalarColumn[M, V]
	id        golem.ScalarColumn[M, golem.UUID]
	order     golem.ReadOption[M]
	text      valueText[V]
}

type rowFinder[M any] func(options ...golem.ReadOption[M]) ([]golem.Row[M], error)

func (keyset rowKeyset[M, V]) page(state []byte, take int, find rowFinder[M]) (golem.PageBatch[golem.Row[M]], error) {
	rows, err := keyset.rows(state, take, find)
	if err != nil {
		return golem.PageBatch[golem.Row[M]]{}, err
	}
	return pageItemsOf(rows, rows.items), nil
}

func (keyset rowKeyset[M, V]) rows(state []byte, take int, find rowFinder[M]) (listPage[golem.Row[M]], error) {
	options := []golem.ReadOption[M]{keyset.order, golem.Take[M](take + 1)}
	if len(state) > 0 {
		after, err := keyset.seekAfter(state)
		if err != nil {
			return listPage[golem.Row[M]]{}, err
		}
		options = append(options, after)
	}
	rows, err := find(options...)
	if err != nil {
		return listPage[golem.Row[M]]{}, err
	}
	if len(rows) <= take {
		return listPage[golem.Row[M]]{items: rows, consumed: uint32(len(rows))}, nil
	}
	next, err := keyset.checkpointOf(rows[take-1])
	if err != nil {
		return listPage[golem.Row[M]]{}, err
	}
	return listPage[golem.Row[M]]{items: rows[:take], consumed: uint32(len(rows)), next: next}, nil
}

func (keyset rowKeyset[M, V]) checkpointOf(row golem.Row[M]) ([]byte, error) {
	leading, hasLeading := golem.Value(row, keyset.leading).Get()
	id, hasID := golem.Value(row, keyset.id).Get()
	if !hasLeading || !hasID {
		return nil, errIncompleteRow
	}
	return json.Marshal(seekKeysetWire{Leading: keyset.text.format(leading), ID: id.String()})
}

func (keyset rowKeyset[M, V]) seekAfter(state []byte) (golem.ReadOption[M], error) {
	refuse := refuseInvalidPageCursor(keyset.operation)
	var wire seekKeysetWire
	if err := json.Unmarshal(state, &wire); err != nil {
		return nil, refuse(err)
	}
	leading, err := keyset.text.parse(wire.Leading)
	if err != nil {
		return nil, refuse(err)
	}
	id, err := golem.ParseUUID(wire.ID)
	if err != nil {
		return nil, refuse(err)
	}
	return golem.SeekAfter(golem.SeekValue(keyset.leading, leading), golem.SeekValue(keyset.id, id)), nil
}

type sliceKeyset[T, K any] struct {
	operation string
	keyOf     func(T) K
	compare   func(a, b K) int
}

type listPage[T any] struct {
	items    []T
	consumed uint32
	next     []byte
}

func pageItemsOf[T, U any](page listPage[T], items []U) golem.PageBatch[U] {
	return golem.PageItems(items, page.consumed, page.next)
}

func (keyset sliceKeyset[T, K]) page(sorted []T, state []byte, take int) (listPage[T], error) {
	remaining := sorted
	if len(state) > 0 {
		var last K
		if err := json.Unmarshal(state, &last); err != nil {
			return listPage[T]{}, refuseInvalidPageCursor(keyset.operation)(err)
		}
		remaining = keyset.after(sorted, last)
	}
	if len(remaining) <= take {
		return listPage[T]{items: remaining, consumed: uint32(len(remaining))}, nil
	}
	next, err := json.Marshal(keyset.keyOf(remaining[take-1]))
	if err != nil {
		return listPage[T]{}, err
	}
	return listPage[T]{items: remaining[:take], consumed: uint32(take + 1), next: next}, nil
}

func (keyset sliceKeyset[T, K]) after(sorted []T, last K) []T {
	for index, item := range sorted {
		if keyset.compare(keyset.keyOf(item), last) > 0 {
			return sorted[index:]
		}
	}
	return nil
}

func refuseInvalidPageCursor(operation string) func(error) error {
	return refusal{"INVALID_CURSOR", operation, "after", "cursor must be the next cursor of a previous page"}.err
}
