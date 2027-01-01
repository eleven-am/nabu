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
	linkPayeeOperation    = "link_payee"
	notSamePayeeOperation = "notSamePayee"

	maxPayeeKeyLength = 255
)

// replacedByMarking lists, for each kind of marking, the corrections a new marking
// of that kind replaces on the same record.
var replacedByMarking = map[CorrectionKind][]CorrectionKind{
	CorrectionMove:    {CorrectionMove, CorrectionNotMove, CorrectionRefund, CorrectionIncome},
	CorrectionNotMove: {CorrectionMove, CorrectionNotMove},
	CorrectionRefund:  {CorrectionMove, CorrectionRefund, CorrectionIncome},
	CorrectionIncome:  {CorrectionMove, CorrectionRefund, CorrectionIncome},
}

// MergeRecords makes the caller's two bank lines one transaction, replacing any
// earlier decision to keep them apart. It needs a read_write credential. It
// refuses with INVALID_RECORD for a line merged with itself, UNKNOWN_RECORD when
// either line is not the caller's and MIXED_CURRENCIES when the lines are in
// different currencies and are not one debit and one credit. The change queues a
// regroup and the ledger is regrouped before it returns; a failure of that
// regroup is logged and the queued job finishes it. It returns true once the
// correction is saved.
func MergeRecords(ctx context.Context, caller *Caller[Principal], args MergeRecordsArgs) (bool, error) {
	if args.RecordID == args.OtherRecordID {
		return false, refusal{"INVALID_RECORD", mergeRecordsOperation, "otherRecordId", "a line cannot be merged with itself"}.err(nil)
	}
	return correctLedger(ctx, caller, mergeRecordsOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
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

// requireTieHolds refuses with MIXED_CURRENCIES unless the merge of the record
// holds for the user's ledger, checked as it stands inside the transaction.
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

// SplitRecord keeps the caller's bank line apart from any other line it was
// merged with, replacing earlier merges of it. It needs a read_write credential,
// refuses with UNKNOWN_RECORD for a line that is not the caller's and regroups
// like MergeRecords. It returns true once saved.
func SplitRecord(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return correctLedger(ctx, caller, splitRecordOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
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

// MarkMove marks the caller's bank line as a move between their own accounts,
// optionally naming the other account, which must exist, belong to the caller and
// differ from the line's account. With AlwaysForPayee it also records that the
// line's payee is an own account, with the same other account when one is named.
// It needs a read_write credential and refuses with UNKNOWN_RECORD,
// INVALID_ACCOUNT, UNKNOWN_ACCOUNT or UNKNOWN_PAYEE. It regroups like MergeRecords
// and returns true once saved.
func MarkMove(ctx context.Context, caller *Caller[Principal], args MarkMoveArgs) (bool, error) {
	return correctLedger(ctx, caller, markMoveOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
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

// MarkNotMove marks the caller's bank line as not a move between own accounts. It
// needs a read_write credential, refuses with UNKNOWN_RECORD, regroups like
// MergeRecords and returns true once saved.
func MarkNotMove(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markNotMoveOperation, args.RecordID, CorrectionNotMove)
}

// MarkRefund marks the caller's bank line as a refund. It needs a read_write
// credential, refuses with UNKNOWN_RECORD, regroups like MergeRecords and returns
// true once saved.
func MarkRefund(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markRefundOperation, args.RecordID, CorrectionRefund)
}

// MarkIncome marks the caller's bank line as income. It needs a read_write
// credential, refuses with UNKNOWN_RECORD, regroups like MergeRecords and returns
// true once saved.
func MarkIncome(ctx context.Context, caller *Caller[Principal], args RecordCorrectionArgs) (bool, error) {
	return markRecordAs(ctx, caller, markIncomeOperation, args.RecordID, CorrectionIncome)
}

// ledgerChange is a change to one user's corrections or payee rules, applied
// inside a caller transaction by correctLedger.
type ledgerChange func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error

type payeeLinkFields struct {
	operation string
	source    string
	target    string
}

var (
	samePayeeFields = payeeLinkFields{operation: samePayeeOperation, source: "payeeKey", target: "sameAs"}
	linkPayeeFields = payeeLinkFields{operation: linkPayeeOperation, source: "payee", target: "same_as"}
)

// SamePayee tells nabu that two payees are the same, so their transactions are
// grouped under the target. It needs a read_write credential and refuses with
// INVALID_PAYEE for malformed keys or a payee equated with itself, and with
// UNKNOWN_PAYEE for a key no payment of the caller goes to. It regroups like
// MergeRecords and returns true once saved.
func SamePayee(ctx context.Context, caller *Caller[Principal], args SamePayeeArgs) (bool, error) {
	change, err := samePayeeChange(args)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, samePayeeOperation, change)
}

// LinkPayeeByNameArgs identifies two caller-owned payees by display name or key.
type LinkPayeeByNameArgs struct {
	// Payee identifies the payee whose payments should be refiled.
	Payee string
	// SameAs identifies the payee that should receive those payments.
	SameAs string `golem:"graphql=same_as"`
}

// LinkPayeeByName resolves both payees and files payments under the target
// inside the same caller transaction. It requires a read_write credential.
func LinkPayeeByName(ctx context.Context, caller *Caller[Principal], args LinkPayeeByNameArgs) (bool, error) {
	return correctLedger(ctx, caller, linkPayeeOperation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		keys, err := resolvePayeeLinkIn(ctx, tx, userID, args)
		if err != nil {
			return err
		}
		if err := validateSamePayeeKeys(keys, linkPayeeFields); err != nil {
			return err
		}
		return savePayeeLink(ctx, tx, userID, keys, linkPayeeFields)
	})
}

// samePayeeChange validates the keys and returns the change that merges the
// payee into the target as a user decision.
func samePayeeChange(args SamePayeeArgs) (ledgerChange, error) {
	if err := validateSamePayeeKeys(args, samePayeeFields); err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		if _, err := knownPayeeKey(ctx, tx, userID, samePayeeFields.operation, samePayeeFields.source, args.PayeeKey); err != nil {
			return err
		}
		target, err := knownPayeeKey(ctx, tx, userID, samePayeeFields.operation, samePayeeFields.target, args.SameAs)
		if err != nil {
			return err
		}
		return savePayeeLink(ctx, tx, userID, SamePayeeArgs{PayeeKey: args.PayeeKey, SameAs: target}, samePayeeFields)
	}, nil
}

func validateSamePayeeKeys(args SamePayeeArgs, fields payeeLinkFields) error {
	if _, err := validatedPayeeKey(fields.operation, fields.source, args.PayeeKey); err != nil {
		return err
	}
	_, err := validatedPayeeKey(fields.operation, fields.target, args.SameAs)
	return err
}

func savePayeeLink(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, args SamePayeeArgs, fields payeeLinkFields) error {
	if args.SameAs == args.PayeeKey {
		return refusal{"INVALID_PAYEE", fields.operation, fields.target, "a payee cannot be the same as itself"}.err(nil)
	}
	return aliasPayee(ctx, tx.PayeeRules, userID, args.PayeeKey, args.SameAs, AliasUser)
}

// NotSamePayee records the user's decision that a payee is its own payee and not
// to be merged into another. It needs a read_write credential, refuses with
// INVALID_PAYEE for a malformed key, regroups like MergeRecords and returns true
// once saved.
func NotSamePayee(ctx context.Context, caller *Caller[Principal], args NotSamePayeeArgs) (bool, error) {
	change, err := notSamePayeeChange(args)
	if err != nil {
		return false, err
	}
	return correctLedger(ctx, caller, notSamePayeeOperation, change)
}

// notSamePayeeChange validates the key and returns the change that makes the
// payee its own target as a user decision.
func notSamePayeeChange(args NotSamePayeeArgs) (ledgerChange, error) {
	key, err := validatedPayeeKey(notSamePayeeOperation, "payeeKey", args.PayeeKey)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		return aliasPayee(ctx, tx.PayeeRules, userID, key, key, AliasUser)
	}, nil
}

// correctLedger runs a change to the caller's corrections or payee rules in one
// transaction together with queueing a regroup job. The queue owns eventual
// regrouping. A standalone caller may finish the same revision inline after
// commit. A joined call leaves it to the queue after the outer commit.
func correctLedger(ctx context.Context, caller *Caller[Principal], operation string, change ledgerChange) (bool, error) {
	userID, err := writableLedgerUser(ctx, operation)
	if err != nil {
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
	revision, joined, err := commitLedgerChange(ctx, caller, userID, change)
	if err != nil {
		return false, err
	}
	if joined {
		return true, nil
	}
	_, err = regroupAtRevision(ctx, system, userID, prepareRegroup, revision)
	reportCommittedRecountFailure(ctx, deps, operation, userID, err)
	return true, nil
}

func writableLedgerUser(ctx context.Context, operation string) (golem.UUID, error) {
	if err := requireWritable(ctx, operation); err != nil {
		return golem.UUID{}, err
	}
	return golem.ActorFrom[Actor](ctx).UserID, nil
}

func commitLedgerChange(ctx context.Context, caller *Caller[Principal], userID golem.UUID, change ledgerChange) (int64, bool, error) {
	var revision int64
	joined, err := runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		if err := change(ctx, tx, userID); err != nil {
			return err
		}
		var err error
		revision, err = advanceLedgerRevision(ctx, SystemEscape(tx), userID)
		if err != nil {
			return err
		}
		return enqueueRegroup(ctx, tx, userID, revision)
	}, golem.RetryConflicts(categoryConflictRetries))
	return revision, joined, err
}

// markRecordAs marks one of the caller's bank lines with the correction kind and
// regroups the ledger.
func markRecordAs(ctx context.Context, caller *Caller[Principal], operation string, recordID golem.UUID, kind CorrectionKind) (bool, error) {
	return correctLedger(ctx, caller, operation, func(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID) error {
		if err := requireOwnedRecords(ctx, tx, operation, recordID); err != nil {
			return err
		}
		return markRecord(ctx, tx, userID, recordID, kind)
	})
}

// markRecord replaces the line's earlier markings the new kind overrides and
// creates the new correction.
func markRecord(ctx context.Context, tx *CallerTx[Principal], userID, recordID golem.UUID, kind CorrectionKind, values ...golem.CreateValue[Correction]) error {
	if _, err := tx.Corrections.DeleteMany(ctx, Corrections.RecordID.Eq(recordID).And(Corrections.Kind.In(replacedByMarking[kind]...))); err != nil {
		return err
	}
	return createCorrection(ctx, tx, userID, recordID, kind, values...)
}

// createCorrection stores one correction of the kind on the record, with extra
// column values.
func createCorrection(ctx context.Context, tx *CallerTx[Principal], userID, recordID golem.UUID, kind CorrectionKind, values ...golem.CreateValue[Correction]) error {
	_, err := tx.Corrections.Create(ctx, Corrections.Create(append([]golem.CreateValue[Correction]{
		Corrections.UserID.Create(userID),
		Corrections.RecordID.Create(recordID),
		Corrections.Kind.Create(kind),
	}, values...)...))
	return err
}

// requireOwnedRecords refuses with UNKNOWN_RECORD unless every record is visible
// to the transaction's caller.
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

// ownedLedgerRecord returns the caller's record as the ledger reads it, refusing
// with UNKNOWN_RECORD when it is not theirs.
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

// requireOtherOwnedAccount refuses with INVALID_ACCOUNT when the account is the
// record's own account and UNKNOWN_ACCOUNT when the caller has no such account.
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

// markOwnAccountPayee records on the payee rule of the record's payee that it is
// one of the user's own accounts, with the other account when one is named. It
// refuses with UNKNOWN_PAYEE when the line names no payee.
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

// validatedPayeeKey returns the key when it is already in payee key form: lower
// case letters and digits, at most 255 characters. It refuses with INVALID_PAYEE
// naming the field otherwise.
func validatedPayeeKey(operation, field, raw string) (string, error) {
	key := ledger.NameKey(raw)
	if key == "" || key != raw || utf8.RuneCountInString(key) > maxPayeeKeyLength {
		return "", refusal{"INVALID_PAYEE", operation, field, field + " must be a payee key of lower-case letters and digits"}.err(nil)
	}
	return key, nil
}
