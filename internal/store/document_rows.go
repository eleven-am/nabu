package store

import (
	"context"
	"math/big"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/ledger"
)

// DocumentMoney is an amount with its currency, as printed in documents.
type DocumentMoney struct {
	Amount   golem.Decimal
	Currency string
}

// DocumentCategory is a category as documents show it: name and colour.
type DocumentCategory struct {
	Name  string
	Color CategoryColor
}

// DocumentMove is the two ends of a move between accounts, in the direction the
// money went, and whether the other end is one of the user's connected accounts.
type DocumentMove struct {
	From               string
	To                 string
	OtherSideConnected bool
}

// DocumentRow is one transaction as statements and receipts print it: its day,
// payee, category, account, bank, logo, kind, payment method, amount and
// direction. Original is the foreign amount when the payment was made in another
// currency; Move is set for moves between accounts, which carry no category or
// logo.
type DocumentRow struct {
	EventID   golem.UUID
	Date      golem.Date
	Payee     string
	PayeeKey  string
	Category  *DocumentCategory
	Account   string
	Bank      string
	Logo      *LogoContent
	Kind      EventKind
	MoveKind  MoveKind
	Method    ledger.Method
	Amount    golem.Decimal
	Direction Direction
	Currency  string
	Original  *DocumentMoney
	Move      *DocumentMove
}

// BetweenAccounts reports whether the row is a move between accounts.
func (row DocumentRow) BetweenAccounts() bool {
	return row.Kind == EventMove
}

// cardPayment reports whether the row is a purchase paid by card, as a debit.
func (row DocumentRow) cardPayment() bool {
	return row.Kind == EventPurchase && row.Method == ledger.CardMethod && row.Direction == DirectionDebit
}

// documentEvent is the part of an event the documents need, read from the
// ledger.
type documentEvent struct {
	id               golem.UUID
	userID           golem.UUID
	kind             EventKind
	moveKind         MoveKind
	date             golem.Date
	amount           golem.Decimal
	currency         string
	direction        Direction
	accountID        golem.UUID
	faceRecordID     golem.UUID
	counterAccountID golem.Null[golem.UUID]
	counterLabel     string
	payeeKey         string
	refundOf         golem.Null[golem.UUID]
	categoryID       golem.Null[golem.UUID]
	status           RecordStatus
	description      string
}

// documentEventColumns selects the event columns documentEventOf reads.
func documentEventColumns() golem.Projection[Event] {
	return Events.Select(
		Events.ID, Events.UserID, Events.Kind, Events.MoveKind, Events.Date, Events.Amount, Events.Currency, Events.Direction,
		Events.AccountID, Events.FaceRecordID, Events.CounterAccountID, Events.CounterLabel, Events.PayeeKey, Events.RefundOfEventID,
		Events.CategoryID, Events.Status, Events.Description,
	)
}

// documentEventOf reads a documentEvent from a row selected with
// documentEventColumns, returning errIncompleteRow when a column is missing.
func documentEventOf(row golem.Row[Event]) (documentEvent, error) {
	fields := rowFields[Event]{row: row}
	event := documentEvent{
		id:               required(&fields, Events.ID),
		userID:           required(&fields, Events.UserID),
		kind:             required(&fields, Events.Kind),
		moveKind:         required(&fields, Events.MoveKind),
		date:             required(&fields, Events.Date),
		amount:           required(&fields, Events.Amount),
		currency:         required(&fields, Events.Currency),
		direction:        required(&fields, Events.Direction),
		accountID:        required(&fields, Events.AccountID),
		faceRecordID:     required(&fields, Events.FaceRecordID),
		counterAccountID: optional(&fields, Events.CounterAccountID),
		counterLabel:     required(&fields, Events.CounterLabel),
		payeeKey:         required(&fields, Events.PayeeKey),
		refundOf:         optional(&fields, Events.RefundOfEventID),
		categoryID:       optional(&fields, Events.CategoryID),
		status:           required(&fields, Events.Status),
		description:      required(&fields, Events.Description),
	}
	return event, fields.err
}

// ownDocumentEvents reads every event the caller can see that matches the
// predicate, ordered by ID, page by page.
func ownDocumentEvents(ctx context.Context, caller *Caller[Principal], where golem.Predicate[Event]) ([]documentEvent, error) {
	return readAllPages(
		ledgerPageSize,
		func(after []golem.ReadOption[Event]) ([]documentEvent, error) {
			rows, err := caller.Events.FindMany(ctx, append([]golem.ReadOption[Event]{
				Events.Where(where), Events.OrderBy(Events.ID.Asc()), Events.Take(ledgerPageSize), documentEventColumns(),
			}, after...)...)
			if err != nil {
				return nil, err
			}
			events := make([]documentEvent, len(rows))
			for i, row := range rows {
				if events[i], err = documentEventOf(row); err != nil {
					return nil, err
				}
			}
			return events, nil
		},
		func(event documentEvent) (golem.UUID, error) { return event.id, nil },
		Events.ByID.Value,
	)
}

// documentEventsByID reads the caller's events with the given IDs, keyed by ID.
// IDs the caller cannot see are absent.
func documentEventsByID(ctx context.Context, caller *Caller[Principal], ids []golem.UUID) (map[golem.UUID]documentEvent, error) {
	byID := make(map[golem.UUID]documentEvent, len(ids))
	for chunk := range slices.Chunk(ids, ledgerPageSize) {
		events, err := ownDocumentEvents(ctx, caller, Events.ID.In(chunk...))
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			byID[event.id] = event
		}
	}
	return byID, nil
}

// documentSources holds what documents need to turn events into rows: account
// names, ledger accounts, categories, payee names, logos and the face record of
// each event.
type documentSources struct {
	accounts       map[golem.UUID]AccountName
	ledgerAccounts map[string]ledger.Account
	categories     map[golem.UUID]DocumentCategory
	payees         map[golem.UUID]string
	logos          map[golem.UUID]LogoContent
	faces          map[golem.UUID]loadedRecord
}

// documentSourcesOf gathers the documentSources for the events, which must all
// belong to one user. It returns empty sources for no events.
func documentSourcesOf(ctx context.Context, caller *Caller[Principal], events []documentEvent) (documentSources, error) {
	if len(events) == 0 {
		return documentSources{}, nil
	}
	sources := documentSources{ledgerAccounts: map[string]ledger.Account{}}
	var err error
	if sources.accounts, err = AccountNames(ctx, caller); err != nil {
		return documentSources{}, err
	}
	ledgerAccounts, err := ledgerAccountsOf(ctx, caller.Accounts, caller.BankSessions, events[0].userID)
	if err != nil {
		return documentSources{}, err
	}
	for _, account := range ledgerAccounts {
		sources.ledgerAccounts[account.ID] = account
	}
	if sources.categories, err = documentCategoriesOf(ctx, caller); err != nil {
		return documentSources{}, err
	}
	eventIDs, faceIDs := make([]golem.UUID, len(events)), make([]golem.UUID, len(events))
	for i, event := range events {
		eventIDs[i], faceIDs[i] = event.id, event.faceRecordID
	}
	if sources.payees, err = LoadEventPayeeNames(ctx, eventIDs, PayeeFieldArgs{}); err != nil {
		return documentSources{}, err
	}
	if sources.logos, err = eventLogoImages(ctx, eventIDs); err != nil {
		return documentSources{}, err
	}
	sources.faces, err = faceRecordsOf(ctx, caller.Records, faceIDs)
	return sources, err
}

// documentCategoriesOf reads the caller's categories, keyed by ID.
func documentCategoriesOf(ctx context.Context, caller *Caller[Principal]) (map[golem.UUID]DocumentCategory, error) {
	rows, err := caller.Categories.FindMany(ctx, Categories.Where(golem.All[Category]()), Categories.Select(Categories.ID, Categories.Name, Categories.Color))
	if err != nil {
		return nil, err
	}
	categories := make(map[golem.UUID]DocumentCategory, len(rows))
	for _, row := range rows {
		fields := rowFields[Category]{row: row}
		id := required(&fields, Categories.ID)
		category := DocumentCategory{Name: required(&fields, Categories.Name), Color: required(&fields, Categories.Color)}
		if fields.err != nil {
			return nil, fields.err
		}
		categories[id] = category
	}
	return categories, nil
}

// rowOf builds the DocumentRow of an event. Moves get their two ends; other
// events get their category, logo and, when paid in another currency, the original
// amount.
func (sources documentSources) rowOf(event documentEvent) (DocumentRow, error) {
	face := sources.faces[event.faceRecordID].record
	row := DocumentRow{
		EventID:   event.id,
		Date:      event.date,
		Payee:     sources.payees[event.id],
		PayeeKey:  event.payeeKey,
		Account:   sources.accounts[event.accountID].DisplayName,
		Bank:      sources.accounts[event.accountID].Bank,
		Kind:      event.kind,
		MoveKind:  event.moveKind,
		Method:    ledger.PaymentMethod(sources.ledgerAccounts[event.accountID.String()], face),
		Amount:    event.amount,
		Direction: event.direction,
		Currency:  event.currency,
	}
	if category, categorised := sources.categories[event.categoryID.Value]; event.categoryID.Valid && categorised && event.kind != EventMove {
		row.Category = &category
	}
	if logo, found := sources.logos[event.id]; found && event.kind != EventMove {
		row.Logo = &logo
	}
	if event.kind == EventMove {
		ends := moveEndsOf(sources.accounts, event.accountID, event.direction, event.counterAccountID, event.counterLabel)
		row.Move = &ends
		return row, nil
	}
	original, err := originalMoneyOf(face)
	row.Original = original
	return row, err
}

// moveEndsOf returns the source and destination of a move in the direction the
// money went. The other end is the counter account's display name when it is a
// known account, otherwise the bank's counter label.
func moveEndsOf(names map[golem.UUID]AccountName, accountID golem.UUID, direction Direction, counterAccount golem.Null[golem.UUID], counterLabel string) DocumentMove {
	own := names[accountID].DisplayName
	other, connected := counterLabel, false
	if counter, known := names[counterAccount.Value]; counterAccount.Valid && known {
		other, connected = counter.DisplayName, true
	}
	if direction == DirectionCredit {
		return DocumentMove{From: other, To: own, OtherSideConnected: connected}
	}
	return DocumentMove{From: own, To: other, OtherSideConnected: connected}
}

// originalMoneyOf returns the amount the payment was instructed in when its
// currency differs from the booked currency, read from the record or its
// remittance text. It returns nil when there is none or it matches the booked
// currency.
func originalMoneyOf(face ledger.Record) (*DocumentMoney, error) {
	original := ledger.ForeignAmount{Amount: face.InstructedAmount, Currency: strings.ToUpper(strings.TrimSpace(face.InstructedCurrency))}
	if original.Currency == "" || original.Amount == 0 {
		read, found := ledger.ForeignAmountOf(face.Remittance)
		if !found {
			return nil, nil
		}
		original = read
	}
	if strings.EqualFold(original.Currency, face.Currency) {
		return nil, nil
	}
	amount, err := ledgerAmountDecimal(original.Amount)
	if err != nil {
		return nil, err
	}
	return &DocumentMoney{Amount: amount, Currency: original.Currency}, nil
}

func ledgerAmountDecimal(amount ledger.Amount) (golem.Decimal, error) {
	return golem.NewDecimal(int64(amount), ledger.AmountScale)
}

// compareDays orders two days: negative when a is earlier than b, zero when equal,
// positive when later.
func compareDays(a, b golem.Date) int {
	return strings.Compare(a.String(), b.String())
}

// descriptionLinesOf splits a description into its non-blank, trimmed lines.
func descriptionLinesOf(description string) []string {
	var lines []string
	for line := range strings.SplitSeq(description, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// amountTally adds exact decimal amounts and remembers the greatest scale seen, so
// the total prints with every digit its parts had.
type amountTally struct {
	value *big.Rat
	scale int
}

func newAmountTally() amountTally {
	return amountTally{value: new(big.Rat)}
}

func (tally *amountTally) add(amount golem.Decimal) {
	tally.value.Add(tally.value, banking.AmountRat(amount))
	tally.scale = max(tally.scale, int(amount.Scale()))
}

// addMoved adds a debit as a negative amount and a credit as a positive one.
func (tally *amountTally) addMoved(amount golem.Decimal, direction Direction) {
	if direction == DirectionDebit {
		tally.value.Sub(tally.value, banking.AmountRat(amount))
		tally.scale = max(tally.scale, int(amount.Scale()))
		return
	}
	tally.add(amount)
}

func (tally amountTally) minus(other amountTally) amountTally {
	return amountTally{value: new(big.Rat).Sub(tally.value, other.value), scale: max(tally.scale, other.scale)}
}

// decimal returns the total as a decimal with the greatest scale added.
func (tally amountTally) decimal() (golem.Decimal, error) {
	return golem.ParseDecimal(tally.value.FloatString(tally.scale))
}

func (tally amountTally) isZero() bool {
	return tally.value.Sign() == 0
}
