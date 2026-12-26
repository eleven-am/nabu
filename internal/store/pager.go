package store

import (
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// pageSource bundles what forEachPage needs to read pages: the page size, the query, the row ID and
// the cursor anchor for a row ID.
type pageSource[M, T any] struct {
	size     int
	fetch    func(after []golem.ReadOption[M]) ([]T, error)
	idOf     func(T) (golem.UUID, error)
	anchorAt func(golem.UUID) golem.UniqueSelectorValue[M]
}

// readAllPages reads every page with forEachPage and returns all rows in order.
func readAllPages[M, T any](
	pageSize int,
	fetch func(after []golem.ReadOption[M]) ([]T, error),
	idOf func(T) (golem.UUID, error),
	anchorAt func(golem.UUID) golem.UniqueSelectorValue[M],
) ([]T, error) {
	var all []T
	err := forEachPage(pageSize, fetch, idOf, anchorAt, func(page []T) error {
		all = append(all, page...)
		return nil
	})
	return all, err
}

// forEachPage reads rows page by page and calls handle for each non-empty page, stopping at the first
// error. fetch is called without options for the first page and with a cursor option for each later
// one. A page shorter than pageSize is the last. The next page starts after the last row of the page,
// and when nothing follows it the search is repeated from earlier rows of the page, skipping rows
// already handled.
func forEachPage[M, T any](
	pageSize int,
	fetch func(after []golem.ReadOption[M]) ([]T, error),
	idOf func(T) (golem.UUID, error),
	anchorAt func(golem.UUID) golem.UniqueSelectorValue[M],
	handle func(page []T) error,
) error {
	source := pageSource[M, T]{size: pageSize, fetch: fetch, idOf: idOf, anchorAt: anchorAt}
	rows, err := fetch(nil)
	if err != nil {
		return err
	}
	step := pageStep[T]{rows: rows, more: len(rows) >= pageSize}
	for len(step.rows) > 0 {
		if err := handle(step.rows); err != nil {
			return err
		}
		if !step.more {
			return nil
		}
		if step, err = source.nextAfter(step.rows); err != nil {
			return err
		}
	}
	return nil
}

type pageStep[T any] struct {
	rows []T
	more bool
}

// nextAfter fetches the page that follows page. It starts after the last row and, when that returns
// nothing, retries after each earlier row in turn, keeping only rows not already in page.
func (s pageSource[M, T]) nextAfter(page []T) (pageStep[T], error) {
	ids, err := s.idsOf(page)
	if err != nil {
		return pageStep[T]{}, err
	}
	for tail := len(ids) - 1; tail >= 0; tail-- {
		continuation, err := s.fetch([]golem.ReadOption[M]{golem.Cursor(s.anchorAt(ids[tail]))})
		if err != nil {
			return pageStep[T]{}, err
		}
		if len(continuation) == 0 {
			continue
		}
		fresh, err := s.unseen(continuation, ids[tail:])
		return pageStep[T]{rows: fresh, more: len(continuation) >= s.size}, err
	}
	return pageStep[T]{}, nil
}

// unseen returns the rows of continuation whose IDs are not in seen.
func (s pageSource[M, T]) unseen(continuation []T, seen []golem.UUID) ([]T, error) {
	var fresh []T
	for _, row := range continuation {
		id, err := s.idOf(row)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(seen, id) {
			fresh = append(fresh, row)
		}
	}
	return fresh, nil
}

// idsOf returns the IDs of the rows of page, in order.
func (s pageSource[M, T]) idsOf(page []T) ([]golem.UUID, error) {
	ids := make([]golem.UUID, len(page))
	for i, row := range page {
		id, err := s.idOf(row)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

// idItself is the ID function for rows that are IDs.
func idItself(id golem.UUID) (golem.UUID, error) {
	return id, nil
}
