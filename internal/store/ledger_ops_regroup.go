package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	ledgerPageSize    = 500
	ledgerWriteBatch  = 200
	ledgerDeleteBatch = 100
)

type LedgerRegroup struct {
	Inserted int32
	Updated  int32
	Removed  int32
	Relinked int32
	Merged   int32
}

func (r LedgerRegroup) Written() int32 {
	return r.Inserted + r.Updated + r.Removed + r.Relinked
}

func (r *LedgerRegroup) add(other LedgerRegroup) {
	r.Inserted += other.Inserted
	r.Updated += other.Updated
	r.Removed += other.Removed
	r.Relinked += other.Relinked
}

type payeeKeyChanges int

const (
	leavePayeeKeyChanges payeeKeyChanges = iota
	followPayeeKeyChanges
)

func RegroupLedger(ctx context.Context, system System[Principal], userID golem.UUID) (LedgerRegroup, error) {
	return regroupLedger(ctx, system, userID, leavePayeeKeyChanges)
}

func regroupLedger(ctx context.Context, system System[Principal], userID golem.UUID, keyChanges payeeKeyChanges) (LedgerRegroup, error) {
	unlock := lockLedgerOf(userID)
	defer unlock()
	var plan regroupPlan
	var followed payeeKeysFollowed
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		plan, followed, err = planRegroup(ctx, tx, userID, keyChanges)
		return err
	}, golem.RetryConflicts(syncConflictRetries))
	if err != nil {
		return LedgerRegroup{}, err
	}
	followed.log(ctx, userID)
	written, err := plan.write(ctx, system)
	if err != nil {
		return LedgerRegroup{}, err
	}
	return written, system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		return ReconcileRecurring(ctx, tx, userID)
	}, golem.RetryConflicts(syncConflictRetries))
}

func planRegroup(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, keyChanges payeeKeyChanges) (regroupPlan, payeeKeysFollowed, error) {
	stored, err := storedEventsOf(ctx, tx, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	book, planned, err := plannedLedger(ctx, tx, userID)
	if err != nil {
		return regroupPlan{}, payeeKeysFollowed{}, err
	}
	var followed payeeKeysFollowed
	if keyChanges == followPayeeKeyChanges {
		followed.moves, followed.ambiguous = payeeKeyMoves(book, planned, stored)
	}
	if len(followed.moves) > 0 {
		if followed.conflicts, followed.choices, err = followPayeeKeyMoves(ctx, tx, userID, followed.moves); err != nil {
			return regroupPlan{}, payeeKeysFollowed{}, err
		}
		if book, planned, err = plannedLedger(ctx, tx, userID); err != nil {
			return regroupPlan{}, payeeKeysFollowed{}, err
		}
	}
	return regroupPlan{userID: userID, planned: planned, assignment: assignStoredEvents(planned, stored), links: book.links}, followed, nil
}

func plannedLedger(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (ledgerBook, []plannedEvent, error) {
	book, err := loadLedgerBook(ctx, tx, userID)
	if err != nil {
		return ledgerBook{}, nil, err
	}
	planned, err := book.plannedEvents(ledger.Group(book.input))
	return book, planned, err
}

func enqueueRegroup(ctx context.Context, tx jobEnqueuer, userID golem.UUID) error {
	deps, err := installed()
	if err != nil {
		return err
	}
	pending, err := deps.RegroupJob.New(RegroupPayload{UserID: userID.String()})
	if err != nil {
		return err
	}
	_, err = tx.Enqueue(ctx, pending)
	return err
}

func reportCommittedRecountFailure(ctx context.Context, deps Dependencies, operation string, userID golem.UUID, err error) {
	if err == nil {
		return
	}
	deps.Log.WarnContext(ctx, "the change is saved but recounting the ledger failed, the queued job will finish it",
		"operation", operation, "user_id", userID.String(), "error", err.Error())
}

func RunRegroup(ctx context.Context, system System[Principal], job queue.Job[RegroupPayload]) error {
	userID, err := golem.ParseUUID(job.Payload.UserID)
	if err != nil {
		return queue.Terminal(fmt.Errorf("regroup payload has an invalid user id: %w", err))
	}
	_, err = RegroupLedger(ctx, system, userID)
	return err
}

var ledgerLocks sync.Map

func lockLedgerOf(userID golem.UUID) func() {
	lock, _ := ledgerLocks.LoadOrStore(userID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	return mutex.Unlock
}

func RegroupEveryUser(ctx context.Context, system System[Principal]) (int, LedgerRegroup, error) {
	users, err := allUserIDs(ctx, system)
	if err != nil {
		return 0, LedgerRegroup{}, err
	}
	var total LedgerRegroup
	var failures []error
	for _, userID := range users {
		merged, err := mergeRecordsWhoseBankIDMoved(ctx, system, userID)
		if err != nil {
			failures = append(failures, fmt.Errorf("merge the bank lines of user %s stored twice: %w", userID, err))
		}
		total.Merged += merged
		result, err := mergePayeesAndRegroup(ctx, system, userID, followPayeeKeyChanges)
		if err != nil {
			failures = append(failures, fmt.Errorf("regroup the ledger of user %s: %w", userID, err))
			continue
		}
		total.add(result)
	}
	return len(users), total, errors.Join(failures...)
}

type ledgerBook struct {
	input         ledger.Ledger
	accounts      map[string]ledger.Account
	records       map[string]ledger.Record
	merchantCodes map[string]string
	links         map[golem.UUID]golem.Null[golem.UUID]
	choices       categoryChoices
	profiles      merchantProfiles
}

type categoryChoices struct {
	byRecord map[string]golem.Null[golem.UUID]
	byPayee  map[string]golem.UUID
	builtins map[string]golem.UUID
}

func loadLedgerBook(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) (ledgerBook, error) {
	book := ledgerBook{
		accounts:      map[string]ledger.Account{},
		records:       map[string]ledger.Record{},
		merchantCodes: map[string]string{},
		links:         map[golem.UUID]golem.Null[golem.UUID]{},
		choices:       categoryChoices{byRecord: map[string]golem.Null[golem.UUID]{}, byPayee: map[string]golem.UUID{}},
	}
	var err error
	if book.input.Accounts, err = ledgerAccountsOf(ctx, tx.Accounts, tx.BankSessions, userID); err != nil {
		return ledgerBook{}, err
	}
	for _, account := range book.input.Accounts {
		book.accounts[account.ID] = account
	}
	book.input.HolderNames = holderNamesOf(book.input.Accounts)
	if err = book.loadRecords(ctx, tx, userID); err != nil {
		return ledgerBook{}, err
	}
	if err = book.loadCorrections(ctx, tx, userID); err != nil {
		return ledgerBook{}, err
	}
	if err = book.loadPayeeRules(ctx, tx, userID); err != nil {
		return ledgerBook{}, err
	}
	identities, err := payeeIdentitiesOf(ctx, tx.PayeeIdentities, userID, nil)
	if err != nil {
		return ledgerBook{}, err
	}
	book.profiles = newMerchantProfiles(identities, book.input.PayeeRules)
	for key, identity := range identities {
		if identity.callsRefund() {
			book.input.LookupRefunds = append(book.input.LookupRefunds, key)
		}
	}
	book.choices.builtins, err = ensuredBuiltinIDs(ctx, tx, userID)
	return book, err
}

type recordReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[Record]) ([]golem.Row[Record], error)
}

type correctionReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[Correction]) ([]golem.Row[Correction], error)
}

type bankSessionReader interface {
	FindMany(ctx context.Context, options ...golem.ReadOption[BankSession]) ([]golem.Row[BankSession], error)
}

func ledgerAccountsOf(ctx context.Context, accounts accountReader, sessions bankSessionReader, userID golem.UUID) ([]ledger.Account, error) {
	banks, err := bankNamesOf(ctx, sessions, userID)
	if err != nil {
		return nil, err
	}
	rows, err := accounts.FindMany(ctx, Accounts.Where(Accounts.UserID.Eq(userID)),
		Accounts.Select(Accounts.ID, Accounts.BankSessionID, Accounts.AccountType, Accounts.Currency, Accounts.IBAN, Accounts.OtherID, Accounts.Name))
	if err != nil {
		return nil, err
	}
	ledgerAccounts := make([]ledger.Account, 0, len(rows))
	for _, row := range rows {
		fields := rowFields[Account]{row: row}
		session := required(&fields, Accounts.BankSessionID)
		account := ledger.Account{
			ID:           required(&fields, Accounts.ID).String(),
			ConnectionID: session.String(),
			Bank:         banks[session],
			Type:         ledger.AccountType(required(&fields, Accounts.AccountType)),
			Currency:     required(&fields, Accounts.Currency),
			IBAN:         required(&fields, Accounts.IBAN),
			OtherID:      required(&fields, Accounts.OtherID),
			Name:         required(&fields, Accounts.Name),
		}
		if fields.err != nil {
			return nil, fields.err
		}
		ledgerAccounts = append(ledgerAccounts, account)
	}
	return ledgerAccounts, nil
}

func holderNamesOf(accounts []ledger.Account) []ledger.PersonName {
	accountNames := make([]ledger.PersonName, len(accounts))
	for n, account := range accounts {
		accountNames[n] = ledger.PersonNameOf(account.Name)
	}
	var holderNames []ledger.PersonName
	for _, account := range accounts {
		candidate := ledger.HolderCandidateOf(account.Name)
		if candidate != nil && !slices.ContainsFunc(holderNames, candidate.Equal) && banksNaming(accounts, accountNames, candidate) >= 2 {
			holderNames = append(holderNames, candidate)
		}
	}
	return holderNames
}

func banksNaming(accounts []ledger.Account, accountNames []ledger.PersonName, name ledger.PersonName) int {
	banks := map[string]bool{}
	for n, account := range accounts {
		if name.Within(accountNames[n]) {
			banks[account.Bank] = true
		}
	}
	return len(banks)
}

func (book *ledgerBook) loadRecords(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	return forEachLedgerRecord(ctx, tx.Records, userID, func(loaded loadedRecord) {
		book.input.Records = append(book.input.Records, loaded.record)
		book.records[loaded.record.ID] = loaded.record
		book.merchantCodes[loaded.record.ID] = loaded.merchantCode
		book.links[loaded.id] = loaded.eventID
	})
}

func forEachLedgerRecord(ctx context.Context, records recordReader, userID golem.UUID, handle func(loadedRecord)) error {
	return forEachPage(
		ledgerPageSize,
		func(after []golem.ReadOption[Record]) ([]golem.Row[Record], error) {
			return records.FindMany(ctx, append([]golem.ReadOption[Record]{
				Records.Where(Records.UserID.Eq(userID)), Records.OrderBy(Records.ID.Asc()), Records.Take(ledgerPageSize), Records.Select(ledgerRecordColumns...),
			}, after...)...)
		},
		func(row golem.Row[Record]) (golem.UUID, error) { return bankingValue(row, Records.ID) },
		Records.ByID.Value,
		func(page []golem.Row[Record]) error {
			for _, row := range page {
				loaded, err := loadedRecordOf(row)
				if err != nil {
					return err
				}
				handle(loaded)
			}
			return nil
		},
	)
}

var ledgerRecordColumns = []golem.Selection[Record]{
	Records.ID, Records.AccountID, Records.Status, Records.GoneAt, Records.EntryReference, Records.TransactionID,
	Records.TransactionDate, Records.EffectiveDate, Records.Amount, Records.Currency, Records.Direction,
	Records.CreditorName, Records.DebtorName, Records.CreditorIBAN, Records.DebtorIBAN, Records.CreditorAccountOther, Records.DebtorAccountOther,
	Records.BankCode, Records.BankSubCode, Records.RemittanceInformation, Records.InstructedAmount, Records.InstructedCurrency,
	Records.MerchantCategoryCode, Records.EventID,
}

type loadedRecord struct {
	id           golem.UUID
	record       ledger.Record
	merchantCode string
	eventID      golem.Null[golem.UUID]
}

func loadedRecordOf(row golem.Row[Record]) (loadedRecord, error) {
	fields := rowFields[Record]{row: row}
	id := required(&fields, Records.ID)
	transactionDate := optional(&fields, Records.TransactionDate)
	amount := required(&fields, Records.Amount)
	instructed := optional(&fields, Records.InstructedAmount)
	record := ledger.Record{
		ID:                   id.String(),
		AccountID:            required(&fields, Records.AccountID).String(),
		Status:               ledger.RecordStatus(required(&fields, Records.Status)),
		Gone:                 optional(&fields, Records.GoneAt).Valid,
		EntryReference:       required(&fields, Records.EntryReference),
		TransactionID:        required(&fields, Records.TransactionID),
		EffectiveDate:        dayOf(required(&fields, Records.EffectiveDate)),
		Currency:             required(&fields, Records.Currency),
		Direction:            ledger.Direction(required(&fields, Records.Direction)),
		CreditorName:         required(&fields, Records.CreditorName),
		DebtorName:           required(&fields, Records.DebtorName),
		CreditorIBAN:         required(&fields, Records.CreditorIBAN),
		DebtorIBAN:           required(&fields, Records.DebtorIBAN),
		CreditorAccountOther: required(&fields, Records.CreditorAccountOther),
		DebtorAccountOther:   required(&fields, Records.DebtorAccountOther),
		BankCode:             ledger.BankCode{Code: required(&fields, Records.BankCode), SubCode: required(&fields, Records.BankSubCode)},
		Remittance:           required(&fields, Records.RemittanceInformation),
		InstructedCurrency:   required(&fields, Records.InstructedCurrency),
	}
	loaded := loadedRecord{id: id, merchantCode: required(&fields, Records.MerchantCategoryCode), eventID: optional(&fields, Records.EventID)}
	if fields.err != nil {
		return loadedRecord{}, fields.err
	}
	if transactionDate.Valid {
		record.TransactionDate = dayOf(transactionDate.Value)
	}
	var err error
	if record.Amount, err = ledger.ParseAmount(amount.String()); err != nil {
		return loadedRecord{}, err
	}
	if instructed.Valid {
		if record.InstructedAmount, err = ledger.ParseAmount(instructed.Value.String()); err != nil {
			return loadedRecord{}, err
		}
	}
	loaded.record = record
	return loaded, nil
}

func (book *ledgerBook) loadCorrections(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	corrections, err := correctionsOf(ctx, tx.Corrections, userID)
	book.input.Corrections, book.choices.byRecord = corrections.ledger, corrections.categories
	return err
}

type userCorrections struct {
	ledger     []ledger.Correction
	categories map[string]golem.Null[golem.UUID]
}

func correctionsOf(ctx context.Context, reader correctionReader, userID golem.UUID) (userCorrections, error) {
	rows, err := reader.FindMany(ctx, Corrections.Where(Corrections.UserID.Eq(userID)),
		Corrections.OrderBy(Corrections.CreatedAt.Asc(), Corrections.ID.Asc()),
		Corrections.Select(Corrections.RecordID, Corrections.Kind, Corrections.OtherRecordID, Corrections.AccountID, Corrections.CategoryID))
	if err != nil {
		return userCorrections{}, err
	}
	corrections := userCorrections{categories: map[string]golem.Null[golem.UUID]{}}
	for _, row := range rows {
		fields := rowFields[Correction]{row: row}
		recordID := required(&fields, Corrections.RecordID).String()
		kind := required(&fields, Corrections.Kind)
		other := optional(&fields, Corrections.OtherRecordID)
		account := optional(&fields, Corrections.AccountID)
		category := optional(&fields, Corrections.CategoryID)
		if fields.err != nil {
			return userCorrections{}, fields.err
		}
		if kind == CorrectionCategory {
			corrections.categories[recordID] = category
			continue
		}
		corrections.ledger = append(corrections.ledger, ledger.Correction{
			RecordID:      recordID,
			Kind:          ledger.CorrectionKind(kind),
			OtherRecordID: uuidText(other),
			AccountID:     uuidText(account),
		})
	}
	return corrections, nil
}

func (book *ledgerBook) loadPayeeRules(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID) error {
	rows, err := tx.PayeeRules.FindMany(ctx, PayeeRules.Where(PayeeRules.UserID.Eq(userID)),
		PayeeRules.Select(PayeeRules.PayeeKey, PayeeRules.CategoryID, PayeeRules.SameAs, PayeeRules.SameAsSource, PayeeRules.OwnAccount, PayeeRules.AccountID))
	if err != nil {
		return err
	}
	var mergedByWebsite []websiteMergedCategory
	userRuled := map[string]bool{}
	for _, row := range rows {
		fields := rowFields[PayeeRule]{row: row}
		rule := ledger.PayeeRule{
			PayeeKey:   required(&fields, PayeeRules.PayeeKey),
			SameAs:     optional(&fields, PayeeRules.SameAs).Value,
			OwnAccount: required(&fields, PayeeRules.OwnAccount),
			AccountID:  uuidText(optional(&fields, PayeeRules.AccountID)),
		}
		category := optional(&fields, PayeeRules.CategoryID)
		source := required(&fields, PayeeRules.SameAsSource)
		if fields.err != nil {
			return fields.err
		}
		book.input.PayeeRules = append(book.input.PayeeRules, rule)
		if category.Valid {
			book.choices.byPayee[rule.PayeeKey] = category.Value
		}
		if category.Valid || source != AliasWebsite {
			userRuled[rule.PayeeKey] = true
		}
		if category.Valid && source == AliasWebsite && rule.SameAs != "" {
			mergedByWebsite = append(mergedByWebsite, websiteMergedCategory{payeeKey: rule.PayeeKey, target: rule.SameAs, category: category.Value})
		}
	}
	book.choices.adoptWebsiteMergedCategories(mergedByWebsite, userRuled)
	return nil
}

type websiteMergedCategory struct {
	payeeKey string
	target   string
	category golem.UUID
}

func (choices *categoryChoices) adoptWebsiteMergedCategories(merged []websiteMergedCategory, userRuled map[string]bool) {
	slices.SortFunc(merged, func(a, b websiteMergedCategory) int { return strings.Compare(a.payeeKey, b.payeeKey) })
	for _, payee := range merged {
		if _, adopted := choices.byPayee[payee.target]; !adopted && !userRuled[payee.target] {
			choices.byPayee[payee.target] = payee.category
		}
	}
}

func uuidText(id golem.Null[golem.UUID]) string {
	if !id.Valid {
		return ""
	}
	return id.Value.String()
}

func dayOf(date golem.Date) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

type rowFields[M any] struct {
	row golem.Row[M]
	err error
}

func required[M, V any](fields *rowFields[M], field golem.ScalarColumn[M, V]) V {
	value, err := bankingValue(fields.row, field)
	if err != nil && fields.err == nil {
		fields.err = err
	}
	return value
}

func optional[M, V any](fields *rowFields[M], field golem.ScalarColumn[M, V]) golem.Null[V] {
	value, err := nullableValue(fields.row, field)
	if err != nil && fields.err == nil {
		fields.err = err
	}
	return value
}

func bankNamesOf(ctx context.Context, sessions bankSessionReader, userID golem.UUID) (map[golem.UUID]string, error) {
	rows, err := sessions.FindMany(ctx, BankSessions.Where(BankSessions.UserID.Eq(userID)), BankSessions.Select(BankSessions.ID, BankSessions.AspspName))
	if err != nil {
		return nil, err
	}
	banks := make(map[golem.UUID]string, len(rows))
	for _, row := range rows {
		id, hasID := golem.Value(row, BankSessions.ID).Get()
		name, hasName := golem.Value(row, BankSessions.AspspName).Get()
		if !hasID || !hasName {
			return nil, errIncompleteRow
		}
		banks[id] = name
	}
	return banks, nil
}
