package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func ScanRecordIDs(
	ctx context.Context,
	system System[Principal],
	pageSize int,
	filter golem.Predicate[Record],
	beforeNextPage func(previousPage []golem.UUID),
) ([]golem.UUID, error) {
	var previousPage []golem.UUID
	return readAllPages(
		pageSize,
		func(after []golem.ReadOption[Record]) ([]golem.UUID, error) {
			if len(previousPage) > 0 {
				finished := previousPage
				previousPage = nil
				beforeNextPage(finished)
			}
			rows, err := system.Records.FindMany(ctx, append([]golem.ReadOption[Record]{
				Records.Where(filter), Records.OrderBy(Records.ID.Asc()), Records.Take(pageSize),
				Records.Select(Records.ID),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			ids := make([]golem.UUID, 0, len(rows))
			for _, row := range rows {
				id, ok := golem.Value(row, Records.ID).Get()
				if !ok {
					return nil, errIncompleteRow
				}
				ids = append(ids, id)
			}
			previousPage = ids
			return ids, nil
		},
		idItself,
		Records.ByID.Value,
	)
}
