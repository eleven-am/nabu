package ledger

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Direction string

var (
	ibanShape = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bbanShape = regexp.MustCompile(`^BBAN:[A-Z0-9]{6,}$`)
)

const (
	Debit  Direction = "DBIT"
	Credit Direction = "CRDT"
)

type RecordStatus string

const (
	Booked    RecordStatus = "booked"
	Pending   RecordStatus = "pending"
	Cancelled RecordStatus = "cancelled"
)

type AccountType string

const (
	CurrentAccount AccountType = "CACC"
	CardAccount    AccountType = "CARD"
	SavingsAccount AccountType = "SVGS"
)

type Amount int64

const AmountScale = 3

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

type BankCode struct {
	Code    string
	SubCode string
}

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

type CorrectionKind string

const (
	CorrectTogether CorrectionKind = "together"
	CorrectApart    CorrectionKind = "apart"
	CorrectMove     CorrectionKind = "move"
	CorrectNotMove  CorrectionKind = "notMove"
	CorrectRefund   CorrectionKind = "refund"
	CorrectIncome   CorrectionKind = "income"
)

type Correction struct {
	RecordID      string
	Kind          CorrectionKind
	OtherRecordID string
	AccountID     string
}

type PayeeRule struct {
	PayeeKey   string
	SameAs     string
	OwnAccount bool
	AccountID  string
}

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
