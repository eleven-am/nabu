package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// CategoryPageArgs requests a page of categories visible to the caller.
type CategoryPageArgs struct{}

var categoriesByName = rowKeyset[Category, string]{
	operation: "categoryPage",
	leading:   Categories.Name,
	id:        Categories.ID,
	order:     Categories.OrderBy(Categories.Name.Asc(), Categories.ID.Asc()),
	text: valueText[string]{
		format: func(name string) string { return name },
		parse:  func(name string) (string, error) { return name, nil },
	},
}

// CategoryPage lists the caller's categories in name and ID order with a continuation.
func CategoryPage(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[CategoryPageArgs]) (golem.PageBatch[golem.Row[Category]], error) {
	return categoriesByName.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[Category]) ([]golem.Row[Category], error) {
		return caller.Categories.FindMany(ctx, append(options,
			Categories.Where(golem.All[Category]()),
			Categories.Select(Categories.ID, Categories.Name, Categories.Color, Categories.BuiltinKey),
		)...)
	})
}
