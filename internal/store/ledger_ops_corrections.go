package store

import (
	"context"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	mergeRecordsOperation = "mergeRecords"
	splitRecordOperation  = "splitRecord"
	markMoveOperation     = "markMove"
	markNotMoveOperation  = "markNotMove"
	markRefundOperation   = "markRefund"
	markIncomeOperation   = "markIncome"
	samePayeeOperation    = "samePayee"
	notSamePayeeOperation = "notSamePayee"

	maxPayeeKeyLength = 255
)

var replacedByMarking = map[CorrectionKind][]CorrectionKind{
	CorrectionMove:    {CorrectionMove, CorrectionNotMove, CorrectionRefund, CorrectionIncome},
	CorrectionNotMove: {CorrectionMove, CorrectionNotMove},
	CorrectionRefund:  {CorrectionMove, CorrectionRefund, CorrectionIncome},
	CorrectionIncome:  {CorrectionMove, CorrectionRefund, CorrectionIncome},
}

func MergeRecords(ctx context.Context, caller *Caller[Principal], args MergeRecordsArgs) (bool, error) {
	if args.RecordID == args.OtherRecordID {
		return false, refusal{"INVALID_RECORD", mergeRecordsOperation, "otherRecordId", "a line cannot be merged with itself"}.err(nil)
	}
	return correctLedger(ctx, caller, mergeRecordsOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		pair := []golem.UUID{args.RecordID, args.OtherRecordID}
		if err := requireOwnedRecords(ctx, tx, mergeRecordsOperation, pair...); err != nil {
			return err
		}
		if _, err := tx.Corrections.DeleteMany(ctx, golem.Or(
			Corrections.RecordID.In(pair...).And(Corrections.Kind.Eq(CorrectionApart)),
			Corrections.RecordID.In(pair...).And(Corrections.OtherRecordID.In(pair...)),
		)); err != nil {
			return err
		}
		if err := createCorrection(ctx, tx, userID, args.RecordID, CorrectionTogether, Corrections.OtherRecordID.Create(args.OtherRecordID)); err != nil {
			return err
		}
		return requireTieHolds(ctx, tx, userID, args.RecordID)
	})
}

func requireTieHolds(ctx context.Context, tx *CallerTx[Principal], userID, recordID golem.UUID) error {
	accounts, err := ledgerAccountsOf(ctx, tx.Accounts, tx.BankSessions, userID)
	if err != nil {
		return err
	}
	corrections, err := correctionsOf(ctx, tx.Corrections, userID)
	if err != nil {
		return err
	}
	var records []ledger.Record
	if err := forEachLedgerRecord(ctx, tx.Records, userID, func(loaded loadedRecord) { records = append(records, loaded.record) }); err != nil {
		return err
	}
	if !ledger.TieHolds(ledger.Ledger{Records: records, Accounts: accounts, Corrections: corrections.ledger}, recordID.String()) {
		return refusal{"MIXED_CURRENCIES", mergeRecordsOperation, "otherRecordId", "lines in different currencies can only be merged as one debit and one credit"}.err(nil)
	}
	return nil
}

func SplitRecord(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return correctLedger(ctx, caller, splitRecordOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedRecords(ctx, tx, splitRecordOperation, args.RecordID); err != nil {
			return err
		}
		if _, err := tx.Corrections.DeleteMany(ctx, golem.Or(
			Corrections.RecordID.Eq(args.RecordID).And(Corrections.Kind.In(CorrectionTogether, CorrectionApart)),
			Corrections.OtherRecordID.Eq(args.RecordID),
		)); err != nil {
			return err
		}
		return createCorrection(ctx, tx, userID, args.RecordID, CorrectionApart)
	})
}

func MarkMove(ctx context.Context, caller *Caller[Principal], args MarkMoveArgs) (bool, error) {
	return correctLedger(ctx, caller, markMoveOperation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		record, err := ownedLedgerRecord(ctx, tx, markMoveOperation, args.RecordID)
		if err != nil {
			return err
		}
		var other []golem.CreateValue[Correction]
		if accountID, named := args.AccountID.Get(); named {
			if err := requireOtherOwnedAccount(ctx, tx, record, accountID); err != nil {
				return err
			}
			other = append(other, Corrections.AccountID.Create(accountID))
		}
		if err := markRecord(ctx, tx, userID, args.RecordID, CorrectionMove, other...); err != nil {
			return err
		}
		if !args.AlwaysForPayee {
			return nil
		}
		return markOwnAccountPayee(ctx, tx, userID, record, args.AccountID)
	})
}

func MarkNotMove(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markNotMoveOperation, args.RecordID, CorrectionNotMove)
}

func MarkRefund(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markRefundOperation, args.RecordID, CorrectionRefund)
}

func MarkIncome(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markIncomeOperation, args.RecordID, CorrectionIncome)
}

type ledgerChange func(tx *CallerTx[Principal], userID golem.UUID) error

func SamePayee(ctx context.Context, caller *Caller[Principal], args SamePayeeArgs) (bool, error) {
	change, err := samePayeeChange(ctx, args)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, samePayeeOperation, change)
}

func samePayeeChange(ctx context.Context, args SamePayeeArgs) (ledgerChange, error) {
	key, err := validatedPayeeKey(samePayeeOperation, "payeeKey", args.PayeeKey)
	if err != nil {
		return nil, err
	}
	sameAs, err := validatedPayeeKey(samePayeeOperation, "sameAs", args.SameAs)
	if err != nil {
		return nil, err
	}
	return func(tx *CallerTx[Principal], userID golem.UUID) error {
		target, err := resolvedPayeeKey(ctx, tx.PayeeRules, userID, sameAs)
		if err != nil {
			return err
		}
		if target == key {
			return refusal{"INVALID_PAYEE", samePayeeOperation, "sameAs", "a payee cannot be the same as itself"}.err(nil)
		}
		return aliasPayee(ctx, tx.PayeeRules, userID, key, target, AliasUser)
	}, nil
}

func NotSamePayee(ctx context.Context, caller *Caller[Principal], args NotSamePayeeArgs) (bool, error) {
	change, err := notSamePayeeChange(ctx, args)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, notSamePayeeOperation, change)
}

func notSamePayeeChange(ctx context.Context, args NotSamePayeeArgs) (ledgerChange, error) {
	key, err := validatedPayeeKey(notSamePayeeOperation, "payeeKey", args.PayeeKey)
	if err != nil {
		return nil, err
	}
	return func(tx *CallerTx[Principal], userID golem.UUID) error {
		return aliasPayee(ctx, tx.PayeeRules, userID, key, key, AliasUser)
	}, nil
}

func correctLedger(ctx context.Context, caller *Caller[Principal], operation string, change ledgerChange) (bool, error) {
	if err := requireWritable(ctx, operation); err != nil {
		return false, err
	}
	deps, err := installed()
	if err != nil {
		return false, err
	}
	system, err := boundSystem()
	if err != nil {
		return false, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		if err := change(tx, userID); err != nil {
			return err
		}
		return enqueueRegroup(ctx, tx, userID)
	}, golem.RetryConflicts(categoryConflictRetries))
	if err != nil {
		return false, err
	}
	if _, err := RegroupLedger(ctx, system, userID); err != nil {
		deps.Log.WarnContext(ctx, "regroup after a correction failed, the queued regroup job will finish it",
			"operation", operation, "user_id", userID.String(), "error", err.Error())
	}
	return true, nil
}

func markRecordAs(ctx context.Context, caller *Caller[Principal], operation string, recordID golem.UUID, kind CorrectionKind) (bool, error) {
	return correctLedger(ctx, caller, operation, func(tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedRecords(ctx, tx, operation, recordID); err != nil {
			return err
		}
		return markRecord(ctx, tx, userID, recordID, kind)
	})
}

func markRecord(ctx context.Context, tx *CallerTx[Principal], userID, recordID golem.UUID, kind CorrectionKind, values ...golem.CreateValue[Correction]) error {
	if _, err := tx.Corrections.DeleteMany(ctx, Corrections.RecordID.Eq(recordID).And(Corrections.Kind.In(replacedByMarking[kind]...))); err != nil {
		return err
	}
	return createCorrection(ctx, tx, userID, recordID, kind, values...)
}

func createCorrection(ctx context.Context, tx *CallerTx[Principal], userID, recordID golem.UUID, kind CorrectionKind, values ...golem.CreateValue[Correction]) error {
	_, err := tx.Corrections.Create(ctx, Corrections.Create(append([]golem.CreateValue[Correction]{
		Corrections.UserID.Create(userID),
		Corrections.RecordID.Create(recordID),
		Corrections.Kind.Create(kind),
	}, values...)...))
	return err
}

func requireOwnedRecords(ctx context.Context, tx *CallerTx[Principal], operation string, recordIDs ...golem.UUID) error {
	found, err := tx.Records.Count(ctx, Records.Where(Records.ID.In(recordIDs...)))
	if err != nil {
		return err
	}
	if found != int64(len(recordIDs)) {
		return refusal{"UNKNOWN_RECORD", operation, "recordId", "the bank line does not exist"}.err(nil)
	}
	return nil
}

func ownedLedgerRecord(ctx context.Context, tx *CallerTx[Principal], operation string, recordID golem.UUID) (ledger.Record, error) {
	if err := requireOwnedRecords(ctx, tx, operation, recordID); err != nil {
		return ledger.Record{}, err
	}
	row, err := tx.Records.FindUnique(ctx, Records.ByID.Value(recordID), Records.Select(ledgerRecordColumns...))
	if err != nil {
		return ledger.Record{}, err
	}
	loaded, err := loadedRecordOf(row)
	return loaded.record, err
}

func requireOtherOwnedAccount(ctx context.Context, tx *CallerTx[Principal], record ledger.Record, accountID golem.UUID) error {
	if accountID.String() == record.AccountID {
		return refusal{"INVALID_ACCOUNT", markMoveOperation, "accountId", "the other account must differ from the line's own account"}.err(nil)
	}
	found, err := tx.Accounts.Count(ctx, Accounts.Where(Accounts.ID.Eq(accountID)))
	if err != nil {
		return err
	}
	if found != 1 {
		return refusal{"UNKNOWN_ACCOUNT", markMoveOperation, "accountId", "the account does not exist"}.err(nil)
	}
	return nil
}

func markOwnAccountPayee(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, record ledger.Record, otherAccount golem.InputValue[golem.UUID]) error {
	key, err := resolvedPayeeKey(ctx, tx.PayeeRules, userID, ledger.PayeeKeyOf(record))
	if err != nil {
		return err
	}
	if key == "" {
		return refusal{"UNKNOWN_PAYEE", markMoveOperation, "alwaysForPayee", "the bank line names no payee"}.err(nil)
	}
	createAccount, setAccount := PayeeRules.AccountID.CreateNull(), PayeeRules.AccountID.Null()
	if accountID, named := otherAccount.Get(); named {
		createAccount, setAccount = PayeeRules.AccountID.Create(accountID), PayeeRules.AccountID.Set(accountID)
	}
	_, err = tx.PayeeRules.Upsert(ctx, PayeeRules.UserID_PayeeKey.Value(userID, key),
		PayeeRules.Create(PayeeRules.UserID.Create(userID), PayeeRules.PayeeKey.Create(key), PayeeRules.OwnAccount.Create(true), createAccount),
		PayeeRules.Update(PayeeRules.OwnAccount.Set(true), setAccount))
	return err
}

func validatedPayeeKey(operation, field, raw string) (string, error) {
	key := ledger.NameKey(raw)
	if key == "" || key != raw || utf8.RuneCountInString(key) > maxPayeeKeyLength {
		return "", refusal{"INVALID_PAYEE", operation, field, field + " must be a payee key of lower-case letters and digits"}.err(nil)
	}
	return key, nil
}
