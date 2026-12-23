package store

import (
	"context"
	"errors"
	"fmt"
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
	assignCategoryOperation = "assignCategory"
	assignPayeesOperation   = "assignCategoryToPayees"
	assignSimilarOperation  = "assignCategoryToSimilarPayees"
	resetCategoryOperation  = "resetCategory"

	maxCategoryNameLength   = 60
	categoryConflictRetries = 3
	maxPayeesPerAssignment  = 50
	maxSimilarPayeesFiled   = 500
)

var errCategoryFieldUnselected = errors.New("category row is missing a selected field")

func nullableValue[M, V any](row golem.Row[M], field golem.ScalarColumn[M, V]) (golem.Null[V], error) {
	cell := golem.Value(row, field)
	if !cell.IsSelected() {
		return golem.Null[V]{}, errCategoryFieldUnselected
	}
	value, present := cell.Get()
	return golem.Null[V]{Value: value, Valid: present}, nil
}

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
		if ids[builtin.Key], err = bankingValue(created, Categories.ID); err != nil {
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
		key, err := bankingValue(row, Categories.BuiltinKey)
		if err != nil {
			return nil, err
		}
		if ids[key], err = bankingValue(row, Categories.ID); err != nil {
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
		key, err := bankingValue(row, DeletedBuiltinCategories.BuiltinKey)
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
		id, err := bankingValue(row, Categories.ID)
		if err != nil {
			return err
		}
		existing, err := bankingValue(row, Categories.Name)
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
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		if err := lockCategoryNames(ctx, tx, userID); err != nil {
			return err
		}
		if err := requireFreeCategoryName(ctx, tx, createCategoryOperation, name, golem.Null[golem.UUID]{}); err != nil {
			return err
		}
		if err := requireCategorySlot(ctx, tx, userID); err != nil {
			return err
		}
		var createErr error
		created, createErr = tx.Categories.Create(ctx, Categories.Create(
			Categories.UserID.Create(userID),
			Categories.Name.Create(name),
			Categories.Color.Create(args.Color),
		), categoryReturned())
		return createErr
	}, golem.RetryConflicts(categoryConflictRetries))
	return created, err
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
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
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
	return correctLedger(ctx, caller, deleteCategoryOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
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

type categoryScope struct {
	payeeKey string
	eventID  golem.Null[golem.UUID]
}

func categoryScopeOf(operation string, input CategoryScopeInput) (categoryScope, error) {
	payeeKey, byPayee := input.PayeeKey.Get()
	eventID, byEvent := input.EventID.Get()
	if byPayee == byEvent {
		return categoryScope{}, refusal{"INVALID_SCOPE", operation, "scope", "scope needs exactly one of payeeKey and eventId"}.err(nil)
	}
	if byEvent {
		return categoryScope{eventID: golem.Null[golem.UUID]{Value: eventID, Valid: true}}, nil
	}
	key, err := validatedPayeeKey(operation, "payeeKey", payeeKey)
	return categoryScope{payeeKey: key}, err
}

// AssignCategory files one payee or one event under a category. args.Scope must name
// exactly one of a payee key and an event (INVALID_SCOPE otherwise). A payee must be filed
// under a category; an event may be given no category, which records an uncategorised
// correction. A chosen category must belong to the caller. A payee must have been paid
// (UNKNOWN_PAYEE); a move between own accounts cannot be categorised
// (NOT_CATEGORISABLE). Rows written: a payee rule, or a category correction for the event,
// followed by a ledger regroup. It returns true on success, even when the regroup after the
// commit fails; that failure is only logged. It needs a read_write credential.
func AssignCategory(ctx context.Context, caller *Caller[Principal], args AssignCategoryArgs) (bool, error) {
	scope, err := categoryScopeOf(assignCategoryOperation, args.Scope)
	if err != nil {
		return false, err
	}
	chosen := golem.Null[golem.UUID]{}
	chosen.Value, chosen.Valid = args.CategoryID.Get()
	if !scope.eventID.Valid && !chosen.Valid {
		return false, refusal{"INVALID_SCOPE", assignCategoryOperation, "categoryId", "a payee is filed under a category; leave one payment uncategorised instead"}.err(nil)
	}
	return correctLedger(ctx, caller, assignCategoryOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedCategory(ctx, tx, chosen); err != nil {
			return err
		}
		if scope.eventID.Valid {
			return chooseEventCategory(ctx, tx, userID, scope.eventID.Value, chosen)
		}
		return filePayees(ctx, tx, userID, assignCategoryOperation, []string{scope.payeeKey}, chosen.Value)
	})
}

func requireOwnedCategory(ctx context.Context, tx *CallerTx[Principal], chosen golem.Null[golem.UUID]) error {
	if !chosen.Valid {
		return nil
	}
	_, err := tx.Categories.FindUnique(ctx, Categories.ByID.Value(chosen.Value), Categories.Select(Categories.ID))
	return err
}

// AssignCategoryToPayees files up to 50 payees, named by args.PayeeKeys, under
// args.CategoryID in one transaction. It refuses an empty list, more than 50 keys, a
// missing category (INVALID_SCOPE), a category the caller does not own, and any payee the
// user never paid (UNKNOWN_PAYEE). Rows written: one payee rule per payee, followed by a
// ledger regroup. It returns true on success, even when the regroup after the commit fails;
// that failure is only logged. It needs a read_write credential.
func AssignCategoryToPayees(ctx context.Context, caller *Caller[Principal], args AssignCategoryToPayeesArgs) (bool, error) {
	payeeKeys, err := validatedPayeeKeys(assignPayeesOperation, args.PayeeKeys)
	if err != nil {
		return false, err
	}
	chosen, chose := args.CategoryID.Get()
	if !chose {
		return false, refusal{"INVALID_SCOPE", assignPayeesOperation, "categoryId", "payees are filed under a category"}.err(nil)
	}
	return correctLedger(ctx, caller, assignPayeesOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedCategory(ctx, tx, golem.Null[golem.UUID]{Value: chosen, Valid: true}); err != nil {
			return err
		}
		return filePayees(ctx, tx, userID, assignPayeesOperation, payeeKeys, chosen)
	})
}

var refuseTooManySimilarPayees = refusal{"TOO_MANY_PAYEES", assignSimilarOperation, "payeeKey",
	fmt.Sprintf("more than %d payees are similar to this one, too many to file at once", maxSimilarPayeesFiled)}.err

// AssignCategoryToSimilarPayees files every payee similar to args.PayeeKey that is not
// already under args.CategoryID into that category, and returns how many payees were
// filed. More than 500 similar payees is refused (TOO_MANY_PAYEES). Rows written: one
// payee rule per filed payee, followed by a ledger regroup, whose failure after the commit is
// only logged. It needs a read_write credential and a category the caller owns.
func AssignCategoryToSimilarPayees(ctx context.Context, caller *Caller[Principal], args AssignCategoryToSimilarPayeesArgs) (int32, error) {
	chosen := golem.Null[golem.UUID]{Value: args.CategoryID, Valid: true}
	var filed int32
	_, err := correctLedger(ctx, caller, assignSimilarOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedCategory(ctx, tx, chosen); err != nil {
			return err
		}
		similar, err := similarStandings(ctx, tx.Events, tx.PayeeRules, assignSimilarOperation, similarTo{payeeKey: args.PayeeKey, outside: chosen})
		if err != nil {
			return err
		}
		if len(similar) > maxSimilarPayeesFiled {
			return refuseTooManySimilarPayees(nil)
		}
		filed = int32(len(similar))
		return filePayees(ctx, tx, userID, assignSimilarOperation, similar.payeeKeys(), args.CategoryID)
	})
	if err != nil {
		return 0, err
	}
	return filed, nil
}

func validatedPayeeKeys(operation string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, refusal{"INVALID_PAYEE", operation, "payeeKeys", "payeeKeys must name at least one payee"}.err(nil)
	}
	if len(raw) > maxPayeesPerAssignment {
		return nil, refusal{"TOO_MANY_PAYEES", operation, "payeeKeys", "payeeKeys can name at most 50 payees"}.err(nil)
	}
	keys := make([]string, len(raw))
	for i, key := range raw {
		validated, err := validatedPayeeKey(operation, "payeeKeys", key)
		if err != nil {
			return nil, err
		}
		keys[i] = validated
	}
	return slices.Compact(slices.Sorted(slices.Values(keys))), nil
}

func filePayees(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, operation string, payeeKeys []string, categoryID golem.UUID) error {
	for _, named := range payeeKeys {
		payeeKey, err := knownPayeeKey(ctx, tx, userID, operation, "payeeKey", named)
		if err != nil {
			return err
		}
		_, err = tx.PayeeRules.Upsert(ctx, PayeeRules.UserID_PayeeKey.Value(userID, payeeKey),
			PayeeRules.Create(PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(payeeKey), PayeeRules.CategoryID.Create(categoryID)),
			PayeeRules.Update(PayeeRules.CategoryID.Set(categoryID)))
		if err != nil {
			return err
		}
	}
	return nil
}

var refuseMoveCategory = refusal{"NOT_CATEGORISABLE", assignCategoryOperation, "eventId", "a move between your own accounts has no category"}.err

func requireNotAMove(ctx context.Context, tx *CallerTx[Principal], eventID golem.UUID) error {
	event, err := tx.Events.FindUnique(ctx, Events.ByID.Value(eventID), Events.Select(Events.Kind))
	if err != nil {
		return err
	}
	kind, err := bankingValue(event, Events.Kind)
	if err != nil {
		return err
	}
	if kind == EventMove {
		return refuseMoveCategory(nil)
	}
	return nil
}

func chooseEventCategory(ctx context.Context, tx *CallerTx[Principal], userID, eventID golem.UUID, chosen golem.Null[golem.UUID]) error {
	if err := requireNotAMove(ctx, tx, eventID); err != nil {
		return err
	}
	face, members, err := eventRecords(ctx, tx, eventID)
	if err != nil {
		return err
	}
	if err := forgetEventCategory(ctx, tx, members); err != nil {
		return err
	}
	var category []golem.CreateValue[Correction]
	if chosen.Valid {
		category = append(category, Corrections.CategoryID.Create(chosen.Value))
	}
	return createCorrection(ctx, tx, userID, face, CorrectionCategory, category...)
}

func eventRecords(ctx context.Context, tx *CallerTx[Principal], eventID golem.UUID) (golem.UUID, []golem.UUID, error) {
	event, err := tx.Events.FindUnique(ctx, Events.ByID.Value(eventID), Events.Select(Events.FaceRecordID))
	if err != nil {
		return golem.UUID{}, nil, err
	}
	face, err := bankingValue(event, Events.FaceRecordID)
	if err != nil {
		return golem.UUID{}, nil, err
	}
	rows, err := tx.Records.FindMany(ctx, Records.Where(Records.EventID.Eq(eventID)), Records.Select(Records.ID))
	if err != nil {
		return golem.UUID{}, nil, err
	}
	members := make([]golem.UUID, len(rows))
	for i, row := range rows {
		if members[i], err = bankingValue(row, Records.ID); err != nil {
			return golem.UUID{}, nil, err
		}
	}
	return face, members, nil
}

func forgetEventCategory(ctx context.Context, tx *CallerTx[Principal], members []golem.UUID) error {
	if len(members) == 0 {
		return nil
	}
	_, err := tx.Corrections.DeleteMany(ctx, Corrections.RecordID.In(members...).And(Corrections.Kind.Eq(CorrectionCategory)))
	return err
}

// ResetCategory undoes a manual category choice. For an event scope it deletes the
// category corrections of the event's records; for a payee scope it clears the category
// of the payee's rule. args.Scope must name exactly one of the two (INVALID_SCOPE), and a
// payee must have been paid (UNKNOWN_PAYEE). A ledger regroup follows; its failure after
// the commit is only
// logged. It returns true on success and needs a read_write credential.
func ResetCategory(ctx context.Context, caller *Caller[Principal], args ResetCategoryArgs) (bool, error) {
	scope, err := categoryScopeOf(resetCategoryOperation, args.Scope)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, resetCategoryOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if scope.eventID.Valid {
			_, members, err := eventRecords(ctx, tx, scope.eventID.Value)
			if err != nil {
				return err
			}
			return forgetEventCategory(ctx, tx, members)
		}
		payeeKey, err := knownPayeeKey(ctx, tx, userID, resetCategoryOperation, "payeeKey", scope.payeeKey)
		if err != nil {
			return err
		}
		_, err = tx.PayeeRules.UpdateMany(ctx,
			golem.And(PayeeRules.UserID.Eq(userID), PayeeRules.PayeeKey.Eq(payeeKey)),
			PayeeRules.UpdateMany(PayeeRules.CategoryID.Null()))
		return err
	})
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

func refuseAmbiguousPayee(operation string) error {
	return refusal{"AMBIGUOUS_PAYEE", operation, "payee", "several payees share this name; name the one you mean by its payee key"}.err(nil)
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
}

// PayeeKeyNamed resolves a payee's display name to the payee key of the one payee the
// caller has paid with that name. Names are compared ignoring ASCII case, against stored
// identities and the name's own derived key. No paid match returns UNKNOWN_PAYEE; several
// distinct matches return AMBIGUOUS_PAYEE. It reads only and is for the Principal caller.
func PayeeKeyNamed(ctx context.Context, caller *Caller[Principal], args PayeeNamedArgs) (string, error) {
	operation, name := args.Operation, args.Name
	userID := golem.ActorFrom[Actor](ctx).UserID
	var found string
	err := caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		candidates, err := payeeKeyCandidates(ctx, tx, name)
		if err != nil {
			return err
		}
		var paidKeys []string
		for _, candidate := range candidates {
			resolved, paid, err := paidPayeeKey(ctx, tx, userID, candidate)
			if err != nil {
				return err
			}
			if paid && !slices.Contains(paidKeys, resolved) {
				paidKeys = append(paidKeys, resolved)
			}
		}
		switch len(paidKeys) {
		case 0:
			return refuseUnknownPayee(operation, "payee")
		case 1:
			found = paidKeys[0]
			return nil
		}
		return refuseAmbiguousPayee(operation)
	})
	return found, err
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
		key, err := bankingValue(row, PayeeIdentities.PayeeKey)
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
