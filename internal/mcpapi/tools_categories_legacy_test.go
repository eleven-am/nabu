package mcpapi

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

// categoryView is a spending category; BuiltinKey is set for built-in categories.
type categoryView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Color      string `json:"color"`
	BuiltinKey string `json:"builtin_key,omitempty"`
}

type listCategoriesInput struct{}

type listCategoriesOutput struct {
	Categories []categoryView `json:"categories"`
}

// createCategoryInput is the name and color of a new category.
type createCategoryInput struct {
	Name  string `json:"name" jsonschema:"category name, 1 to 60 characters, unique ignoring case"`
	Color string `json:"color" jsonschema:"color name; list_categories shows the names in use"`
}

// updateCategoryInput identifies a category and the fields to change; omitted fields are kept.
type updateCategoryInput struct {
	ID    string `json:"id" jsonschema:"id of the category, from list_categories"`
	Name  string `json:"name,omitempty" jsonschema:"new name; omit to keep it"`
	Color string `json:"color,omitempty" jsonschema:"new color name; omit to keep it"`
}

type categoryOutput struct {
	Category categoryView `json:"category"`
}

type deleteCategoryInput struct {
	ID string `json:"id" jsonschema:"id of the category, from list_categories"`
}

type deleteCategoryOutput struct {
	Deleted bool `json:"deleted"`
}

// assignCategoryInput names the target (a payee or one transaction) and the category to assign.
type assignCategoryInput struct {
	CategoryID string `json:"category_id,omitempty" jsonschema:"category to assign, from list_categories; required for a payee, omit to leave one transaction with no category"`
	Payee      string `json:"payee,omitempty" jsonschema:"assign to every past and future payment to this payee (its name or payee key); give either payee or event_id"`
	EventID    string `json:"event_id,omitempty" jsonschema:"assign to this one transaction only, by its event_id from list_transactions; give either payee or event_id"`
}

// resetCategoryInput names the target (a payee or one transaction) whose automatic
// categorisation is restored.
type resetCategoryInput struct {
	Payee   string `json:"payee,omitempty" jsonschema:"restore automatic categorisation for this payee (its name or payee key); give either payee or event_id"`
	EventID string `json:"event_id,omitempty" jsonschema:"restore automatic categorisation for this one transaction, by its event_id from list_transactions; give either payee or event_id"`
}

// categorisationOutput reports whether the requested category change committed.
type categorisationOutput struct {
	Applied bool `json:"applied"`
}

// addCategoryTools registers list_categories (read-only) and the write tools
// create_category, update_category, delete_category, assign_category and
// reset_category.
func (s *server) addCategoryTools() {
	register(s, toolSpec{name: "list_categories", description: "List the spending categories with their ids, names and colors."}, listCategories)
	register(s, toolSpec{name: "create_category", description: "Create a spending category. Needs a read_write credential.", write: true}, createCategory)
	register(s, toolSpec{name: "update_category", description: "Rename a spending category or change its color. Needs a read_write credential.", write: true}, updateCategory)
	register(s, toolSpec{name: "delete_category", description: "Delete a spending category; its transactions lose the category and payee rules for it are dropped. Needs a read_write credential.", write: true}, deleteCategory)
	register(s, toolSpec{name: "assign_category", description: "Assign a category to every payment to a payee, or to one transaction. Needs a read_write credential.", write: true}, assignCategory)
	register(s, toolSpec{name: "reset_category", description: "Restore automatic categorisation for a payee or one transaction. Needs a read_write credential.", write: true}, resetCategory)
}

// listCategories is the list_categories tool (read-only): all categories ordered by name.
func listCategories(ctx context.Context, caller *store.Caller[store.Principal], _ listCategoriesInput) (listCategoriesOutput, error) {
	rows, err := caller.Categories.FindMany(ctx,
		store.Categories.Where(golem.All[store.Category]()),
		store.Categories.OrderBy(store.Categories.Name.Asc(), store.Categories.ID.Asc()),
		store.Categories.Select(categoryColumns()...),
	)
	if err != nil {
		return listCategoriesOutput{}, err
	}
	views := make([]categoryView, 0, len(rows))
	for _, row := range rows {
		view, err := categoryViewOf(row)
		if err != nil {
			return listCategoriesOutput{}, err
		}
		views = append(views, view)
	}
	return listCategoriesOutput{Categories: views}, nil
}

// createCategory is the create_category tool (write). Name and color are validated by the store.
func createCategory(ctx context.Context, caller *store.Caller[store.Principal], input createCategoryInput) (categoryOutput, error) {
	row, err := store.Mutate(ctx, caller, store.CreateCategory, store.CreateCategoryArgs{Name: input.Name, Color: store.CategoryColor(input.Color)})
	return categoryOutputOf(row, err)
}

// updateCategory is the update_category tool (write): renames or recolors a
// category, changing only the fields supplied.
func updateCategory(ctx context.Context, caller *store.Caller[store.Principal], input updateCategoryInput) (categoryOutput, error) {
	id, err := parseID("update_category", "id", input.ID)
	if err != nil {
		return categoryOutput{}, err
	}
	args := store.UpdateCategoryArgs{ID: id}
	if input.Name != "" {
		args.Name = golem.InputValueOf(input.Name)
	}
	if input.Color != "" {
		args.Color = golem.InputValueOf(store.CategoryColor(input.Color))
	}
	row, err := store.Mutate(ctx, caller, store.UpdateCategory, args)
	return categoryOutputOf(row, err)
}

// deleteCategory removes a category, clears its references on payee rules and
// schedules a ledger regroup.
func deleteCategory(ctx context.Context, caller *store.Caller[store.Principal], input deleteCategoryInput) (deleteCategoryOutput, error) {
	id, err := parseID("delete_category", "id", input.ID)
	if err != nil {
		return deleteCategoryOutput{}, err
	}
	deleted, err := store.Mutate(ctx, caller, store.DeleteCategory, store.DeleteCategoryArgs{ID: id})
	return deleteCategoryOutput{Deleted: deleted}, err
}

// assignCategory sets a payee rule or an individual transaction's category. The
// rule applies to recent eligible transactions immediately, preserves explicit
// transaction choices, and reaches older history through the queued regroup.
// Omitting the category for an individual transaction leaves it uncategorised.
func assignCategory(ctx context.Context, caller *store.Caller[store.Principal], input assignCategoryInput) (categorisationOutput, error) {
	const tool = "assign_category"
	scope, err := categoryScopeInput(ctx, caller, tool, input.Payee, input.EventID)
	if err != nil {
		return categorisationOutput{}, err
	}
	args := store.AssignCategoryArgs{Scope: scope}
	if input.CategoryID != "" {
		categoryID, err := parseID(tool, "category_id", input.CategoryID)
		if err != nil {
			return categorisationOutput{}, err
		}
		args.CategoryID = golem.InputValueOf(categoryID)
	}
	applied, err := store.Mutate(ctx, caller, store.AssignCategory, args)
	return categorisationOutput{Applied: applied}, err
}

// resetCategory is the reset_category tool (write). It restores automatic
// categorisation for a payee or one transaction.
func resetCategory(ctx context.Context, caller *store.Caller[store.Principal], input resetCategoryInput) (categorisationOutput, error) {
	scope, err := categoryScopeInput(ctx, caller, "reset_category", input.Payee, input.EventID)
	if err != nil {
		return categorisationOutput{}, err
	}
	applied, err := store.Mutate(ctx, caller, store.ResetCategory, store.ResetCategoryArgs{Scope: scope})
	return categorisationOutput{Applied: applied}, err
}

// categoryScopeInput builds the target of a categorisation change from the
// payee name or key (resolved to its payee key through the store) and the event
// id, whichever were supplied; the store rejects an ambiguous or empty choice.
func categoryScopeInput(ctx context.Context, caller *store.Caller[store.Principal], tool, payee, eventID string) (store.CategoryScopeInput, error) {
	var scope store.CategoryScopeInput
	if payee != "" {
		payeeKey, err := store.Query(ctx, caller, store.PayeeKeyNamed, store.PayeeNamedArgs{Operation: tool, Name: payee, Field: "payee"})
		if err != nil {
			return scope, err
		}
		scope.PayeeKey = golem.InputValueOf(payeeKey)
	}
	if eventID != "" {
		id, err := parseID(tool, "event_id", eventID)
		if err != nil {
			return scope, err
		}
		scope.EventID = golem.InputValueOf(id)
	}
	return scope, nil
}

// categoryNames returns the name of every category by id.
func categoryNames(ctx context.Context, caller *store.Caller[store.Principal]) (map[golem.UUID]string, error) {
	rows, err := caller.Categories.FindMany(ctx,
		store.Categories.Where(golem.All[store.Category]()),
		store.Categories.Select(store.Categories.ID, store.Categories.Name),
	)
	if err != nil {
		return nil, err
	}
	names := make(map[golem.UUID]string, len(rows))
	for _, row := range rows {
		reader := readerOf(row)
		names[read(reader, store.Categories.ID)] = read(reader, store.Categories.Name)
		if err := reader.err(); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// categoryColumns lists the category columns a categoryView needs.
func categoryColumns() []golem.Selection[store.Category] {
	return []golem.Selection[store.Category]{
		store.Categories.ID, store.Categories.Name, store.Categories.Color, store.Categories.BuiltinKey,
	}
}

// categoryOutputOf wraps a mutation's category row, or its error, as tool output.
func categoryOutputOf(row golem.Row[store.Category], err error) (categoryOutput, error) {
	if err != nil {
		return categoryOutput{}, err
	}
	view, err := categoryViewOf(row)
	return categoryOutput{Category: view}, err
}

// categoryViewOf converts a category row to a view.
func categoryViewOf(row golem.Row[store.Category]) (categoryView, error) {
	reader := readerOf(row)
	view := categoryView{
		ID:    read(reader, store.Categories.ID).String(),
		Name:  read(reader, store.Categories.Name),
		Color: string(read(reader, store.Categories.Color)),
	}
	view.BuiltinKey, _ = readOptional(reader, store.Categories.BuiltinKey)
	return view, reader.err()
}
