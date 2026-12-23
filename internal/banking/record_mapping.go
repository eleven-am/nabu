package banking

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

// Direction says whether a transaction adds to or takes from the account balance.
type Direction string

const (
	// DirectionCredit marks money coming into the account.
	DirectionCredit Direction = "CRDT"
	// DirectionDebit marks money leaving the account.
	DirectionDebit Direction = "DBIT"
)

// RecordStatus is where a transaction stands: settled, awaiting settlement, or voided.
type RecordStatus string

const (
	// RecordBooked marks a settled transaction.
	RecordBooked RecordStatus = "booked"
	// RecordPending marks a transaction that is reserved or scheduled but not yet settled.
	RecordPending RecordStatus = "pending"
	// RecordCancelled marks a transaction that was cancelled or rejected.
	RecordCancelled RecordStatus = "cancelled"
)

// MappedRecord is one bank transaction in nabu's own terms. Amount is never negative
// and Direction says which way the money moved. References, party names, reference
// number, exchange rate and note are trimmed; currencies, IBANs, BICs and bank codes
// are upper-cased; RemittanceInformation is the bank's remittance lines joined by
// newlines, untrimmed. Absent values are empty or null. EffectiveDate is the booking
// date, else the value date, else the transaction date. Raw is the bank's original
// entry.
type MappedRecord struct {
	EntryReference        string
	TransactionID         string
	Status                RecordStatus
	BookingDate           golem.Null[golem.Date]
	ValueDate             golem.Null[golem.Date]
	TransactionDate       golem.Null[golem.Date]
	EffectiveDate         golem.Date
	Amount                golem.Decimal
	Currency              string
	Direction             Direction
	BalanceAfter          golem.Null[golem.Decimal]
	BalanceAfterCurrency  string
	CreditorName          string
	DebtorName            string
	CreditorIBAN          string
	DebtorIBAN            string
	CreditorAccountOther  string
	DebtorAccountOther    string
	CreditorAgentBIC      string
	CreditorAgentName     string
	DebtorAgentBIC        string
	DebtorAgentName       string
	BankCode              string
	BankSubCode           string
	BankCodeDescription   string
	MerchantCategoryCode  string
	ReferenceNumber       string
	ReferenceNumberSchema string
	RemittanceInformation string
	ExchangeRate          string
	InstructedAmount      golem.Null[golem.Decimal]
	InstructedCurrency    string
	Note                  string
	Raw                   string
}

// MapRecord converts a bank transaction entry into a MappedRecord. It returns an error
// when the credit/debit indicator or status is unsupported, an amount is malformed,
// has more than three decimals, more than fifteen integer digits or no currency, a
// date is malformed, or the entry has none of booking, value or transaction date.
func MapRecord(entry enablebanking.TransactionEntry) (MappedRecord, error) {
	direction, err := parseDirection(entry.CreditDebitIndicator)
	if err != nil {
		return MappedRecord{}, err
	}
	amount, currency, err := parseAmount(entry.TransactionAmount)
	if err != nil {
		return MappedRecord{}, err
	}
	magnitude, err := absolute(amount)
	if err != nil {
		return MappedRecord{}, err
	}
	effectiveDate, err := bookingDateOf(entry)
	if err != nil {
		return MappedRecord{}, err
	}
	dates, err := recordDatesOf(entry)
	if err != nil {
		return MappedRecord{}, err
	}
	status, err := recordStatusOf(entry)
	if err != nil {
		return MappedRecord{}, err
	}
	balanceAfter, balanceAfterCurrency, err := parseOptionalAmount("balance_after_transaction", entry.BalanceAfterTransaction)
	if err != nil {
		return MappedRecord{}, err
	}
	exchange := exchangeOf(entry.ExchangeRate)
	instructedAmount, instructedCurrency, err := parseOptionalAmount("instructed_amount", exchange.InstructedAmount)
	if err != nil {
		return MappedRecord{}, err
	}
	creditorAgent, debtorAgent := agentOf(entry.CreditorAgent), agentOf(entry.DebtorAgent)
	bankCode := bankCodeOf(entry.BankTransactionCode)
	return MappedRecord{
		EntryReference:        strings.TrimSpace(entry.EntryReference),
		TransactionID:         strings.TrimSpace(entry.TransactionID),
		Status:                status,
		BookingDate:           dates.booking,
		ValueDate:             dates.value,
		TransactionDate:       dates.transaction,
		EffectiveDate:         effectiveDate,
		Amount:                magnitude,
		Currency:              currency,
		Direction:             direction,
		BalanceAfter:          balanceAfter,
		BalanceAfterCurrency:  balanceAfterCurrency,
		CreditorName:          strings.TrimSpace(entry.CreditorName()),
		DebtorName:            strings.TrimSpace(entry.DebtorName()),
		CreditorIBAN:          ibanOf(entry.CreditorAccount),
		DebtorIBAN:            ibanOf(entry.DebtorAccount),
		CreditorAccountOther:  otherAccountOf(entry.CreditorAccount, entry.CreditorAccountAdditionalIdentification),
		DebtorAccountOther:    otherAccountOf(entry.DebtorAccount, entry.DebtorAccountAdditionalIdentification),
		CreditorAgentBIC:      creditorAgent.BIC,
		CreditorAgentName:     creditorAgent.Name,
		DebtorAgentBIC:        debtorAgent.BIC,
		DebtorAgentName:       debtorAgent.Name,
		BankCode:              bankCode.Code,
		BankSubCode:           bankCode.SubCode,
		BankCodeDescription:   bankCode.Description,
		MerchantCategoryCode:  NormalizeMerchantCategoryCode(entry.MerchantCategoryCode),
		ReferenceNumber:       strings.TrimSpace(entry.ReferenceNumber),
		ReferenceNumberSchema: normalizeCode(entry.ReferenceNumberSchema),
		RemittanceInformation: strings.Join(entry.RemittanceLines, "\n"),
		ExchangeRate:          strings.TrimSpace(exchange.Rate),
		InstructedAmount:      instructedAmount,
		InstructedCurrency:    instructedCurrency,
		Note:                  strings.TrimSpace(entry.Note),
		Raw:                   string(entry.Raw),
	}, nil
}

// MayBePending reports whether entry could still be a pending line: its status is
// pending, or the status is unrecognised so it cannot be ruled out.
func MayBePending(entry enablebanking.TransactionEntry) bool {
	status, err := recordStatusOf(entry)
	return err != nil || status == RecordPending
}

// recordStatusOf translates the bank's status code into a RecordStatus. An empty status
// counts as booked; unknown codes are an error.
func recordStatusOf(entry enablebanking.TransactionEntry) (RecordStatus, error) {
	switch status := normalizeCode(entry.Status); status {
	case "", "BOOK", "OTHR":
		return RecordBooked, nil
	case "PDNG", "HOLD", "SCHD":
		return RecordPending, nil
	case "CNCL", "RJCT":
		return RecordCancelled, nil
	default:
		return "", fmt.Errorf("unsupported status %q", entry.Status)
	}
}

// recordDates are the optional dates a bank may give for a transaction.
type recordDates struct {
	booking     golem.Null[golem.Date]
	value       golem.Null[golem.Date]
	transaction golem.Null[golem.Date]
}

// recordDatesOf parses the booking, value and transaction dates of an entry, each of
// which may be absent.
func recordDatesOf(entry enablebanking.TransactionEntry) (recordDates, error) {
	booking, err := parseOptionalDate("booking_date", entry.BookingDate)
	if err != nil {
		return recordDates{}, err
	}
	value, err := parseOptionalDate("value_date", entry.ValueDate)
	if err != nil {
		return recordDates{}, err
	}
	transaction, err := parseOptionalDate("transaction_date", entry.TransactionDate)
	if err != nil {
		return recordDates{}, err
	}
	return recordDates{booking: booking, value: value, transaction: transaction}, nil
}

// exchangeOf returns the exchange rate, or an empty one when absent.
func exchangeOf(rate *enablebanking.ExchangeRate) enablebanking.ExchangeRate {
	if rate == nil {
		return enablebanking.ExchangeRate{}
	}
	return *rate
}

// agentOf returns the institution with its BIC normalised and name trimmed, or an empty
// one when absent.
func agentOf(agent *enablebanking.FinancialInstitution) enablebanking.FinancialInstitution {
	if agent == nil {
		return enablebanking.FinancialInstitution{}
	}
	return enablebanking.FinancialInstitution{BIC: normalizeCode(agent.BIC), Name: strings.TrimSpace(agent.Name)}
}

// bankCodeOf returns the bank transaction code normalised, or an empty one when absent.
func bankCodeOf(code *enablebanking.BankTransactionCode) enablebanking.BankTransactionCode {
	if code == nil {
		return enablebanking.BankTransactionCode{}
	}
	return enablebanking.BankTransactionCode{
		Code:        normalizeCode(code.Code),
		SubCode:     normalizeCode(code.SubCode),
		Description: strings.TrimSpace(code.Description),
	}
}

// ibanOf returns the account's IBAN upper-cased and without spaces, or empty when absent.
func ibanOf(account *enablebanking.AccountIdentifier) string {
	if account == nil {
		return ""
	}
	return strings.ReplaceAll(normalizeCode(account.IBAN), " ", "")
}

// otherAccountOf returns the first non-empty non-IBAN identifier of an account, taken from
// its own other identifier then the additional ones, written as scheme:identifier.
// It returns empty when there is none.
func otherAccountOf(account *enablebanking.AccountIdentifier, additional []enablebanking.GenericIdentification) string {
	identifications := additional
	if account != nil && account.Other != nil {
		identifications = append([]enablebanking.GenericIdentification{*account.Other}, additional...)
	}
	for _, identification := range identifications {
		if value := strings.TrimSpace(identification.Identification); value != "" {
			return normalizeCode(identification.SchemeName) + ":" + value
		}
	}
	return ""
}

// bookingDateOf returns the entry's booking date, else its value date, else its
// transaction date. It errors when the first present one is malformed or none exists.
func bookingDateOf(entry enablebanking.TransactionEntry) (golem.Date, error) {
	candidates := []struct {
		field string
		value string
	}{
		{"booking_date", entry.BookingDate},
		{"value_date", entry.ValueDate},
		{"transaction_date", entry.TransactionDate},
	}
	for _, candidate := range candidates {
		if candidate.value == "" {
			continue
		}
		date, err := golem.ParseDate(candidate.value)
		if err != nil {
			return golem.Date{}, fmt.Errorf("invalid %s %q: %w", candidate.field, candidate.value, err)
		}
		return date, nil
	}
	return golem.Date{}, errors.New("transaction has no booking_date, value_date or transaction_date")
}
