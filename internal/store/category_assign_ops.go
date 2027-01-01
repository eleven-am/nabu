package store

import (
	"context"
	"fmt"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
)

const (
	assignCategoryOperation = "assignCategory"
	assignPayeesOperation   = "assignCategoryToPayees"
	assignSimilarOperation  = "assignCategoryToSimilarPayees"
	resetCategoryOperation  = "resetCategory"
)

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
// (NOT_CATEGORISABLE). The transaction sheet waits for this mutation and shows a
// live feed. Its response follows the commit of the decision and the category change
// on the selected event or newest matching events. The durable regroup job updates
// older history and reconciles dependent projections. It needs a read_write credential.
func AssignCategory(ctx context.Context, caller *Caller[Principal], args AssignCategoryArgs) (bool, error) {
	scope, err := categoryScopeOf(assignCategoryOperation, args.Scope)
	if err != nil {
		return false, err
	}
	chosen := golem.Null[golem.UUID]{}
	chosen.Value, chosen.Valid = args.CategoryID.Get()

	if err := validateCategoryAssignment(scope, chosen); err != nil {
		return false, err
	}
	userID, err := writableLedgerUser(ctx, assignCategoryOperation)
	if err != nil {
		return false, err
	}
	_, _, err = commitLedgerChange(ctx, caller, userID, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		return assignCategoryAndProject(ctx, tx, userID, scope, chosen)
	})
	return err == nil, err
}

func validateCategoryAssignment(scope categoryScope, chosen golem.Null[golem.UUID]) error {
	if !scope.eventID.Valid && !chosen.Valid {
		return refusal{"INVALID_SCOPE", assignCategoryOperation, "categoryId", "a payee is filed under a category; leave one payment uncategorised instead"}.err(nil)
	}
	return nil
}

func assignCategoryAndProject(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, scope categoryScope, chosen golem.Null[golem.UUID]) error {
	if err := requireOwnedCategory(ctx, tx, chosen); err != nil {
		return err
	}
	if scope.eventID.Valid {
		return chooseEventCategory(ctx, tx, userID, scope.eventID.Value, chosen)
	}
	payeeKey, err := filePayee(ctx, tx, userID, assignCategoryOperation, scope.payeeKey, chosen.Value)
	if err != nil {
		return err
	}
	return projectPayeeCategory(ctx, tx, payeeKey, categoryChoice{Made: true, Category: chosen})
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
	return correctLedger(ctx, caller, assignPayeesOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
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
	_, err := correctLedger(ctx, caller, assignSimilarOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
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
		return nil, refusal{"TOO_MANY_PAYEES", operation, "payeeKeys", fmt.Sprintf("payeeKeys can name at most %d payees", maxPayeesPerAssignment)}.err(nil)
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
		if _, err := filePayee(ctx, tx, userID, operation, named, categoryID); err != nil {
			return err
		}
	}
	return nil
}

func filePayee(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, operation, named string, categoryID golem.UUID) (string, error) {
	payeeKey, err := knownPayeeKey(ctx, tx, userID, operation, "payeeKey", named)
	if err != nil {
		return "", err
	}
	_, err = tx.PayeeRules.Upsert(ctx, PayeeRules.UserID_PayeeKey.Value(userID, payeeKey),
		PayeeRules.Create(PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(payeeKey), PayeeRules.CategoryID.Create(categoryID)),
		PayeeRules.Update(PayeeRules.CategoryID.Set(categoryID)))
	return payeeKey, err
}

var refuseMoveCategory = refusal{"NOT_CATEGORISABLE", assignCategoryOperation, "eventId", "a move between your own accounts has no category"}.err

func chooseEventCategory(ctx context.Context, tx *CallerTx[Principal], userID, eventID golem.UUID, chosen golem.Null[golem.UUID]) error {
	event, err := readCategoryEvent(ctx, tx, eventID)
	if err != nil {
		return err
	}
	decision, _ := categories.DecideUserChoice(event.kind, categoryChoice{Made: true, Category: chosen}, categoryChoice{})
	if decision.Reason != categories.ReasonManual {
		return refuseMoveCategory(nil)
	}
	members, err := categoryEventMembers(ctx, tx, eventID)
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
	if err := createCorrection(ctx, tx, userID, event.face, CorrectionCategory, category...); err != nil {
		return err
	}
	return projectEventCategories(ctx, tx, []golem.UUID{eventID}, chosenEventCategory(decision))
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
// payee must have been paid (UNKNOWN_PAYEE). A ledger regroup follows. A failure
// after the commit is logged. It returns true on success and needs a read_write credential.
func ResetCategory(ctx context.Context, caller *Caller[Principal], args ResetCategoryArgs) (bool, error) {
	scope, err := categoryScopeOf(resetCategoryOperation, args.Scope)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, resetCategoryOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		return resetScopedCategory(ctx, tx, userID, scope)
	})
}

func resetScopedCategory(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, scope categoryScope) error {
	if scope.eventID.Valid {
		if _, err := readCategoryEvent(ctx, tx, scope.eventID.Value); err != nil {
			return err
		}
		members, err := categoryEventMembers(ctx, tx, scope.eventID.Value)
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
}
