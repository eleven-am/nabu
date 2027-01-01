package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	createCategoryOperation = "createCategory"
	updateCategoryOperation = "updateCategory"
	deleteCategoryOperation = "deleteCategory"

	maxCategoryNameLength   = 60
	categoryConflictRetries = 3
	maxPayeesPerAssignment  = 50
	maxSimilarPayeesFiled   = 500
)

// EnsureBuiltinCategories makes sure userID has one category row for every built-in
// category the user has not deleted. Missing rows are created inside tx; categories the
// user retired earlier are not recreated. It is called by the System when a user is set
// up and returns any storage error.
func EnsureBuiltinCategories(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	_, err := ensuredBuiltinIDs(ctx, tx, userID)
	return err
}

func ensuredBuiltinIDs(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (map[string]golem.UUID, error) {
	existing, err := existingBuiltinIDs(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	retired, err := retiredBuiltinKeys(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	ids := map[string]golem.UUID{}
	for _, builtin := range categories.Categories() {
		if retired[builtin.Key] {
			continue
		}
		if id, present := existing[builtin.Key]; present {
			ids[builtin.Key] = id
			continue
		}
		created, err := tx.Categories.Create(ctx, Categories.Create(
			Categories.UserID.Create(userID),
			Categories.Name.Create(builtin.Name),
			Categories.Color.Create(CategoryColor(builtin.Color)),
			Categories.BuiltinKey.Create(builtin.Key),
		), Categories.Select(Categories.ID))
		if err != nil {
			return nil, err
		}
		if ids[builtin.Key], err = selectedValue(created, Categories.ID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func existingBuiltinIDs(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (map[string]golem.UUID, error) {
	rows, err := tx.Categories.FindMany(ctx,
		Categories.Where(golem.And(Categories.UserID.Eq(userID), Categories.BuiltinKey.IsNotNull())),
		Categories.Select(Categories.ID, Categories.BuiltinKey))
	if err != nil {
		return nil, err
	}
	ids := make(map[string]golem.UUID, len(rows))
	for _, row := range rows {
		key, err := selectedValue(row, Categories.BuiltinKey)
		if err != nil {
			return nil, err
		}
		if ids[key], err = selectedValue(row, Categories.ID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func retiredBuiltinKeys(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (map[string]bool, error) {
	rows, err := tx.DeletedBuiltinCategories.FindMany(ctx,
		DeletedBuiltinCategories.Where(DeletedBuiltinCategories.UserID.Eq(userID)),
		DeletedBuiltinCategories.Select(DeletedBuiltinCategories.BuiltinKey))
	if err != nil {
		return nil, err
	}
	retired := make(map[string]bool, len(rows))
	for _, row := range rows {
		key, err := selectedValue(row, DeletedBuiltinCategories.BuiltinKey)
		if err != nil {
			return nil, err
		}
		retired[key] = true
	}
	return retired, nil
}

func retireBuiltin(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, builtinKey string) error {
	retired, err := retiredBuiltinKeys(ctx, tx, userID)
	if err != nil || retired[builtinKey] {
		return err
	}
	_, err = tx.DeletedBuiltinCategories.Create(ctx, DeletedBuiltinCategories.Create(
		DeletedBuiltinCategories.UserID.Create(userID),
		DeletedBuiltinCategories.BuiltinKey.Create(builtinKey),
	))
	return err
}

func categoryReturned() golem.Projection[Category] {
	return Categories.Select(Categories.ID, Categories.Name, Categories.Color, Categories.BuiltinKey, Categories.CreatedAt, Categories.UpdatedAt)
}

func refuseInvalidCategoryName(operation string) error {
	return refusal{"INVALID_CATEGORY_NAME", operation, "name", "name must be 1 to 60 characters"}.err(nil)
}

func refuseDuplicateCategoryName(operation string) error {
	return refusal{"CATEGORY_NAME_TAKEN", operation, "name", "a category with this name already exists"}.err(nil)
}

func refuseNullField(operation, field string) error {
	return refusal{"INVALID_VALUE", operation, field, field + " cannot be null"}.err(nil)
}

func validatedCategoryName(operation, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if length := utf8.RuneCountInString(name); length == 0 || length > maxCategoryNameLength {
		return "", refuseInvalidCategoryName(operation)
	}
	return name, nil
}

func requireFreeCategoryName(ctx context.Context, tx *CallerTx[Principal], operation, name string, renaming golem.Null[golem.UUID]) error {
	rows, err := tx.Categories.FindMany(ctx, Categories.Where(golem.All[Category]()), Categories.Select(Categories.ID, Categories.Name))
	if err != nil {
		return err
	}
	for _, row := range rows {
		id, err := selectedValue(row, Categories.ID)
		if err != nil {
			return err
		}
		existing, err := selectedValue(row, Categories.Name)
		if err != nil {
			return err
		}
		renamingItself := renaming.Valid && renaming.Value == id
		if strings.EqualFold(existing, name) && !renamingItself {
			return refuseDuplicateCategoryName(operation)
		}
	}
	return nil
}

func lockCategoryNames(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
	return tx.LockKeys(ctx, golem.MustLockKey("category-names", userID.String()))
}

// CreateCategory adds a category with args.Name and args.Color for the calling user and
// returns the created row. It needs a read_write credential. The name is trimmed and
// must be 1 to 60 characters (INVALID_CATEGORY_NAME), must differ from the user's other
// category names ignoring case (CATEGORY_NAME_TAKEN), and the user must be under the
// category limit. Rows written: one category, under a per-user name lock with conflict
// retries.
func CreateCategory(ctx context.Context, caller *Caller[Principal], args CreateCategoryArgs) (golem.Row[Category], error) {
	if err := requireWritable(ctx, createCategoryOperation); err != nil {
		return golem.Row[Category]{}, err
	}
	name, err := validatedCategoryName(createCategoryOperation, args.Name)
	if err != nil {
		return golem.Row[Category]{}, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var created golem.Row[Category]
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		var err error
		created, err = insertCategory(ctx, tx, userID, name, args.Color)
		return err
	}, golem.RetryConflicts(categoryConflictRetries))
	return created, err
}

func insertCategory(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, name string, color CategoryColor) (golem.Row[Category], error) {
	if err := lockCategoryNames(ctx, tx, userID); err != nil {
		return golem.Row[Category]{}, err
	}
	if err := requireFreeCategoryName(ctx, tx, createCategoryOperation, name, golem.Null[golem.UUID]{}); err != nil {
		return golem.Row[Category]{}, err
	}
	if err := requireCategorySlot(ctx, tx, userID); err != nil {
		return golem.Row[Category]{}, err
	}
	return tx.Categories.Create(ctx, Categories.Create(
		Categories.UserID.Create(userID),
		Categories.Name.Create(name),
		Categories.Color.Create(color),
	), categoryReturned())
}

// UpdateCategory renames and/or recolours the category args.ID for the calling user and
// returns the row. Only fields that are given change; a null name or colour is refused
// (INVALID_VALUE), a new name is validated as in CreateCategory, and with no changes the
// current row is returned unchanged. It needs a read_write credential. Rows written: the
// one category.
func UpdateCategory(ctx context.Context, caller *Caller[Principal], args UpdateCategoryArgs) (golem.Row[Category], error) {
	if err := requireWritable(ctx, updateCategoryOperation); err != nil {
		return golem.Row[Category]{}, err
	}
	changes, err := categoryChanges(args)
	if err != nil {
		return golem.Row[Category]{}, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var updated golem.Row[Category]
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		if err := lockCategoryNames(ctx, tx, userID); err != nil {
			return err
		}
		if changes.renamed {
			err := requireFreeCategoryName(ctx, tx, updateCategoryOperation, changes.name, golem.Null[golem.UUID]{Value: args.ID, Valid: true})
			if err != nil {
				return err
			}
		}
		if len(changes.values) == 0 {
			var findErr error
			updated, findErr = tx.Categories.FindUnique(ctx, Categories.ByID.Value(args.ID), categoryReturned())
			return findErr
		}
		var updateErr error
		updated, updateErr = tx.Categories.Update(ctx, Categories.ByID.Value(args.ID), Categories.Update(changes.values[0], changes.values[1:]...), categoryReturned())
		return updateErr
	}, golem.RetryConflicts(categoryConflictRetries))
	return updated, err
}

type categoryChangeSet struct {
	renamed bool
	name    string
	values  []golem.UpdateValue[Category]
}

func categoryChanges(args UpdateCategoryArgs) (categoryChangeSet, error) {
	var changes categoryChangeSet
	if args.Name.IsNull() {
		return changes, refuseNullField(updateCategoryOperation, "name")
	}
	if args.Color.IsNull() {
		return changes, refuseNullField(updateCategoryOperation, "color")
	}
	if raw, given := args.Name.Get(); given {
		name, err := validatedCategoryName(updateCategoryOperation, raw)
		if err != nil {
			return changes, err
		}
		changes.renamed, changes.name = true, name
		changes.values = append(changes.values, Categories.Name.Set(name))
	}
	if color, given := args.Color.Get(); given {
		changes.values = append(changes.values, Categories.Color.Set(color))
	}
	return changes, nil
}

// DeleteCategory removes the category args.ID of the calling user, then queues and runs
// a ledger regroup so events lose the category. Deleting a built-in category records it
// as retired so EnsureBuiltinCategories never brings it back. It returns true on
// success, even when the regroup after the commit fails; that failure is only logged. It
// needs a read_write credential.
func DeleteCategory(ctx context.Context, caller *Caller[Principal], args DeleteCategoryArgs) (bool, error) {
	return correctLedger(ctx, caller, deleteCategoryOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		if err := retireCategory(ctx, tx, userID, args.ID); err != nil {
			return err
		}
		_, err := tx.Categories.Delete(ctx, Categories.ByID.Value(args.ID))
		return err
	})
}

func retireCategory(ctx context.Context, tx *CallerTx[Principal], userID, categoryID golem.UUID) error {
	category, err := tx.Categories.FindUnique(ctx, Categories.ByID.Value(categoryID), Categories.Select(Categories.BuiltinKey))
	if err != nil {
		return err
	}
	if builtinKey, builtin := golem.Value(category, Categories.BuiltinKey).Get(); builtin {
		return retireBuiltin(ctx, SystemEscape(tx), userID, builtinKey)
	}
	return nil
}

func knownPayeeKey(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, operation, field, key string) (string, error) {
	resolved, paid, err := paidPayeeKey(ctx, tx, userID, key)
	if err != nil {
		return "", err
	}
	if !paid {
		return "", refuseUnknownPayee(operation, field)
	}
	return resolved, nil
}

func refuseUnknownPayee(operation, field string) error {
	return refusal{"UNKNOWN_PAYEE", operation, field, "no payment goes to this payee"}.err(nil)
}

func refuseAmbiguousPayee(operation, field string) error {
	return refusal{"AMBIGUOUS_PAYEE", operation, field, "several payees share this name; name the one you mean by its payee key"}.err(nil)
}

func paidPayeeKey(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, key string) (string, bool, error) {
	resolved, err := resolvedPayeeKey(ctx, tx.PayeeRules, userID, key)
	if err != nil {
		return "", false, err
	}
	paid, err := tx.Events.Count(ctx, Events.Where(Events.PayeeKey.Eq(resolved)))
	return resolved, paid > 0, err
}

// PayeeNamedArgs asks PayeeKeyNamed to find the payee called Name on behalf of the
// operation named Operation, which labels any refusal.
type PayeeNamedArgs struct {
	Operation string
	Name      string
	Field     string
}

// PayeeKeyNamed resolves a payee's display name to the payee key of the one payee the
// caller has paid with that name. Names are compared ignoring ASCII case, against stored
// identities and the name's own derived key. No paid match returns UNKNOWN_PAYEE; several
// distinct matches return AMBIGUOUS_PAYEE. It reads only and is for the Principal caller.
func PayeeKeyNamed(ctx context.Context, caller *Caller[Principal], args PayeeNamedArgs) (string, error) {
	userID := golem.ActorFrom[Actor](ctx).UserID
	var found string
	err := caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		var err error
		found, err = payeeKeyNamedIn(ctx, tx, userID, args)
		return err
	})
	return found, err
}

func resolvePayeeLinkIn(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, args LinkPayeeByNameArgs) (SamePayeeArgs, error) {
	payee, err := payeeKeyNamedIn(ctx, tx, userID, PayeeNamedArgs{Operation: linkPayeeFields.operation, Name: args.Payee, Field: linkPayeeFields.source})
	if err != nil {
		return SamePayeeArgs{}, err
	}
	target, err := payeeKeyNamedIn(ctx, tx, userID, PayeeNamedArgs{Operation: linkPayeeFields.operation, Name: args.SameAs, Field: linkPayeeFields.target})
	if err != nil {
		return SamePayeeArgs{}, err
	}
	return SamePayeeArgs{PayeeKey: payee, SameAs: target}, nil
}

func payeeKeyNamedIn(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, args PayeeNamedArgs) (string, error) {
	if args.Field == "" {
		return "", errors.New("payee name resolution requires an input field")
	}
	candidates, err := payeeKeyCandidates(ctx, tx, args.Name)
	if err != nil {
		return "", err
	}
	var paidKeys []string
	for _, candidate := range candidates {
		resolved, paid, err := paidPayeeKey(ctx, tx, userID, candidate)
		if err != nil {
			return "", err
		}
		if paid && !slices.Contains(paidKeys, resolved) {
			paidKeys = append(paidKeys, resolved)
		}
	}
	switch len(paidKeys) {
	case 0:
		return "", refuseUnknownPayee(args.Operation, args.Field)
	case 1:
		return paidKeys[0], nil
	default:
		return "", refuseAmbiguousPayee(args.Operation, args.Field)
	}
}

func payeeKeyCandidates(ctx context.Context, tx *CallerTx[Principal], name string) ([]string, error) {
	rows, err := tx.PayeeIdentities.FindMany(ctx,
		PayeeIdentities.Where(PayeeIdentities.DisplayName.Compare(golem.ASCIIInsensitive()).Eq(strings.TrimSpace(name))),
		PayeeIdentities.OrderBy(PayeeIdentities.PayeeKey.Asc()),
		PayeeIdentities.Take(maxNamedPayees),
		PayeeIdentities.Select(PayeeIdentities.PayeeKey))
	if err != nil {
		return nil, err
	}
	candidates := make([]string, 0, len(rows)+1)
	for _, row := range rows {
		key, err := selectedValue(row, PayeeIdentities.PayeeKey)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, key)
	}
	if key := ledger.NameKey(name); key != "" {
		candidates = append(candidates, key)
	}
	return candidates, nil
}
