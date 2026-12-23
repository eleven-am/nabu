package ledger

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Direction says whether a record takes money out or puts it in.
type Direction string

var (
	ibanShape = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bbanShape = regexp.MustCompile(`^BBAN:[A-Z0-9]{6,}$`)
)

const (
	// Debit is money leaving the account.
	Debit Direction = "DBIT"
	// Credit is money entering the account.
	Credit Direction = "CRDT"
)

// RecordStatus is where a record stands with the bank.
type RecordStatus string

const (
	// Booked is a record the bank has settled.
	Booked RecordStatus = "booked"
	// Pending is a record the bank has announced but not settled.
	Pending RecordStatus = "pending"
	// Cancelled is a record the bank withdrew.
	Cancelled RecordStatus = "cancelled"
)

// AccountType is the kind of account, using the bank's ISO codes.
type AccountType string

const (
	// CurrentAccount is an everyday account.
	CurrentAccount AccountType = "CACC"
	// CardAccount is a card account.
	CardAccount AccountType = "CARD"
	// SavingsAccount is a savings account.
	SavingsAccount AccountType = "SVGS"
)

// Amount is a money value in thousandths of a currency unit.
type Amount int64

// AmountScale is the number of decimals an Amount holds.
const AmountScale = 3

// ParseAmount reads a decimal such as "12.5". It fails when the text is not a decimal or has more than AmountScale decimals.
func ParseAmount(text string) (Amount, error) {
	whole, fraction, _ := strings.Cut(strings.TrimSpace(text), ".")
	if len(fraction) > AmountScale {
		return 0, fmt.Errorf("amount %q has more than %d decimals", text, AmountScale)
	}
	units, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", AmountScale-len(fraction)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q is not a decimal: %w", text, err)
	}
	return Amount(units), nil
}

// BankCode is the code and sub-code a bank attaches to a record.
type BankCode struct {
	Code    string
	SubCode string
}

// Record is one line reported by a bank.
type Record struct {
	ID                   string
	AccountID            string
	Status               RecordStatus
	Gone                 bool
	EntryReference       string
	TransactionID        string
	TransactionDate      time.Time
	EffectiveDate        time.Time
	Amount               Amount
	Currency             string
	Direction            Direction
	CreditorName         string
	DebtorName           string
	CreditorIBAN         string
	DebtorIBAN           string
	CreditorAccountOther string
	DebtorAccountOther   string
	BankCode             BankCode
	Remittance           string
	InstructedAmount     Amount
	InstructedCurrency   string
}

// Account is a bank account the user holds. Accounts with one ConnectionID come from one bank connection.
type Account struct {
	ID           string
	ConnectionID string
	Bank         string
	Type         AccountType
	Currency     string
	IBAN         string
	OtherID      string
	Name         string
}

// CorrectionKind is what a user correction says about a record.
type CorrectionKind string

const (
	// CorrectTogether ties the record to OtherRecordID as one event.
	CorrectTogether CorrectionKind = "together"
	// CorrectApart keeps the record out of every automatic grouping.
	CorrectApart CorrectionKind = "apart"
	// CorrectMove says the record is a move, optionally naming the other account.
	CorrectMove CorrectionKind = "move"
	// CorrectNotMove says the record is not a move.
	CorrectNotMove CorrectionKind = "notMove"
	// CorrectRefund says the record is a refund.
	CorrectRefund CorrectionKind = "refund"
	// CorrectIncome says the record is income.
	CorrectIncome CorrectionKind = "income"
)

// Correction is a user decision about one record.
type Correction struct {
	RecordID      string
	Kind          CorrectionKind
	OtherRecordID string
	AccountID     string
}

// PayeeRule is a user decision about a payee key: that it is the same payee as another, or that it is one of the user's own accounts.
type PayeeRule struct {
	PayeeKey   string
	SameAs     string
	OwnAccount bool
	AccountID  string
}

// Ledger is everything Group needs: the records, the accounts they belong to, and the user's decisions.
type Ledger struct {
	Records       []Record
	Accounts      []Account
	Corrections   []Correction
	PayeeRules    []PayeeRule
	LookupRefunds []string
	HolderNames   []PersonName
}

func (record Record) live() bool {
	return !record.Gone && record.Status != Cancelled
}

func (record Record) counterpartyName() string {
	if record.Direction == Credit {
		return strings.TrimSpace(record.DebtorName)
	}
	return strings.TrimSpace(record.CreditorName)
}

func (record Record) counterpartyAccounts() []string {
	if record.Direction == Credit {
		return []string{normalizedIBAN(record.DebtorIBAN), strings.TrimSpace(record.DebtorAccountOther)}
	}
	return []string{normalizedIBAN(record.CreditorIBAN), strings.TrimSpace(record.CreditorAccountOther)}
}

// CounterpartyIBAN returns the other party's IBAN, or empty when the record has none that is well formed.
func (record Record) CounterpartyIBAN() string {
	if iban := record.counterpartyAccounts()[0]; ibanShape.MatchString(iban) {
		return iban
	}
	return ""
}

func (record Record) holderAccounts() []string {
	if record.Direction == Credit {
		return []string{normalizedIBAN(record.CreditorIBAN), strings.TrimSpace(record.CreditorAccountOther)}
	}
	return []string{normalizedIBAN(record.DebtorIBAN), strings.TrimSpace(record.DebtorAccountOther)}
}

func (record Record) paysItself() bool {
	holder := record.holderAccounts()
	return slices.ContainsFunc(record.counterpartyAccounts(), func(identifier string) bool {
		return namesAnAccount(identifier) && slices.Contains(holder, identifier)
	})
}

func namesAnAccount(identifier string) bool {
	return ibanShape.MatchString(identifier) || bbanShape.MatchString(identifier)
}

func normalizedIBAN(iban string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(iban), " ", ""))
}
