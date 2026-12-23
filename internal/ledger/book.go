package ledger

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

type book struct {
	records         []Record
	facts           []recordFacts
	claimed         []bool
	doubts          []EventDoubt
	heldCopies      []cluster
	doubtfulCopies  []cardCopy
	byMoney         map[money][]int
	byDay           map[string][]int
	accounts        map[string]Account
	accountsInOrder []Account
	corrections     map[string][]Correction
	payeeRules      PayeeRules
	lookupRefunds   map[string]bool
	holderNames     []PersonName
}

type cardCopy struct {
	card        string
	accountCopy string
}

type money struct {
	amount   Amount
	currency string
}

type recordFacts struct {
	meaning        LineMeaning
	method         Method
	payee          payeeKeys
	evidence       internalEvidence
	purchaseDate   time.Time
	datedByBooking bool
	apart          bool
}

type payeeKeys struct {
	resolved string
	clean    string
}

type cluster struct {
	members        []int
	netted         bool
	reason         GroupReason
	move           MoveKind
	counterAccount string
	counterLabel   string
	doubt          EventDoubt
}

func newBook(ledger Ledger) *book {
	book := &book{
		byMoney:       map[money][]int{},
		byDay:         map[string][]int{},
		accounts:      make(map[string]Account, len(ledger.Accounts)),
		corrections:   map[string][]Correction{},
		payeeRules:    PayeeRulesOf(ledger.PayeeRules),
		lookupRefunds: map[string]bool{},
	}
	book.accountsInOrder = slices.SortedFunc(slices.Values(ledger.Accounts), func(a, b Account) int { return strings.Compare(a.ID, b.ID) })
	for _, account := range book.accountsInOrder {
		book.accounts[account.ID] = account
	}
	for _, correction := range ledger.Corrections {
		book.corrections[correction.RecordID] = append(book.corrections[correction.RecordID], correction)
	}
	for _, key := range ledger.LookupRefunds {
		book.lookupRefunds[key] = true
	}
	book.holderNames = ledger.HolderNames
	for _, record := range ledger.Records {
		if record.live() && !Meaning(book.accounts[record.AccountID].Bank, record.BankCode, record.Remittance).Notice {
			book.records = append(book.records, record)
		}
	}
	slices.SortFunc(book.records, func(a, b Record) int {
		return cmp.Or(a.EffectiveDate.Compare(b.EffectiveDate), strings.Compare(a.AccountID, b.AccountID), strings.Compare(a.ID, b.ID))
	})
	book.claimed = make([]bool, len(book.records))
	book.doubts = make([]EventDoubt, len(book.records))
	book.facts = make([]recordFacts, len(book.records))
	for i, record := range book.records {
		book.facts[i] = book.factsOf(record)
		book.byMoney[moneyOf(record)] = append(book.byMoney[moneyOf(record)], i)
		book.byDay[dayOf(record)] = append(book.byDay[dayOf(record)], i)
	}
	return book
}

func (book *book) factsOf(record Record) recordFacts {
	meaning := Meaning(book.accounts[record.AccountID].Bank, record.BankCode, record.Remittance)
	cleanKey := PayeeKeyOf(record)
	key := book.payeeRules.Resolve(cleanKey)
	method := paymentMethod(book.accounts[record.AccountID], record, meaning)
	facts := recordFacts{
		meaning:  meaning,
		payee:    payeeKeys{resolved: key, clean: cleanKey},
		evidence: book.looksInternal(record, meaning, method, key),
		apart:    book.corrected(record.ID, CorrectApart),
		method:   method,
	}
	switch {
	case !record.TransactionDate.IsZero():
		facts.purchaseDate = record.TransactionDate
	case !meaning.PrintedDate.IsZero():
		facts.purchaseDate = meaning.PrintedDate
	default:
		facts.purchaseDate, facts.datedByBooking = record.EffectiveDate, true
	}
	return facts
}

func moneyOf(record Record) money {
	return money{amount: record.Amount, currency: strings.ToUpper(strings.TrimSpace(record.Currency))}
}

func (book *book) sameMoneyAs(i int) []int {
	return book.byMoney[moneyOf(book.records[i])]
}

func (book *book) sameDayAs(i int) []int {
	return book.byDay[dayOf(book.records[i])]
}

func dayOf(record Record) string {
	return record.EffectiveDate.Format(time.DateOnly)
}

func (book *book) claim(c cluster) cluster {
	for _, i := range c.members {
		book.claimed[i] = true
	}
	if c.doubt == "" {
		c.doubt = NoDoubt
	}
	return c
}

func (book *book) open(i int) bool {
	return !book.claimed[i] && !book.facts[i].apart
}

func (book *book) refusesMove(i int) bool {
	id := book.records[i].ID
	return book.forbidsMove(id) || (book.facts[i].method == CardMethod && !book.corrected(id, CorrectMove))
}

func (book *book) forbidsMove(recordID string) bool {
	return slices.ContainsFunc([]CorrectionKind{CorrectNotMove, CorrectRefund, CorrectIncome}, func(kind CorrectionKind) bool {
		return book.corrected(recordID, kind)
	})
}

func (book *book) flagDoubt(i int, doubt EventDoubt) {
	if book.doubts[i] != PossibleDuplicate {
		book.doubts[i] = doubt
	}
}

func (book *book) corrected(recordID string, kind CorrectionKind) bool {
	_, found := book.correction(recordID, kind)
	return found
}

func (book *book) correction(recordID string, kind CorrectionKind) (Correction, bool) {
	for _, correction := range book.corrections[recordID] {
		if correction.Kind == kind {
			return correction, true
		}
	}
	return Correction{}, false
}

func (book *book) accountType(i int) AccountType {
	return book.accounts[book.records[i].AccountID].Type
}

func (book *book) debitAndCredit(i, j int) (int, int) {
	if book.records[i].Direction == Credit {
		return j, i
	}
	return i, j
}

func faceFirst(group []int, face int) []int {
	return append([]int{face}, slices.DeleteFunc(slices.Clone(group), func(i int) bool { return i == face })...)
}

func daysApart(a, b time.Time) int {
	days := int(a.Sub(b).Hours() / 24)
	if days < 0 {
		return -days
	}
	return days
}

// PaymentMethod returns how the record was paid, reading the bank's own code and wording and treating an unclassified debit on a card account as a card payment.
func PaymentMethod(account Account, record Record) Method {
	return paymentMethod(account, record, Meaning(account.Bank, record.BankCode, record.Remittance))
}

func paymentMethod(account Account, record Record, meaning LineMeaning) Method {
	if meaning.Method == UnknownMethod && record.Direction == Debit && account.Type == CardAccount {
		return CardMethod
	}
	return meaning.Method
}

func (book *book) sameConnection(i, j int) bool {
	a, b := book.accounts[book.records[i].AccountID], book.accounts[book.records[j].AccountID]
	return a.ID == b.ID || (a.ConnectionID != "" && a.ConnectionID == b.ConnectionID)
}
