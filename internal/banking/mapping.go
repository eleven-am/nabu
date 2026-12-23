package banking

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

const (
	maxAmountScale         = 3
	maxAmountIntegerDigits = 15
)

type Direction string

const (
	DirectionCredit Direction = "CRDT"
	DirectionDebit  Direction = "DBIT"
)

type RecordStatus string

const (
	RecordBooked    RecordStatus = "booked"
	RecordPending   RecordStatus = "pending"
	RecordCancelled RecordStatus = "cancelled"
)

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

type MappedBalance struct {
	Type     string
	Amount   golem.Decimal
	Currency string
	AsOf     golem.Date
}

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

func MayBePending(entry enablebanking.TransactionEntry) bool {
	status, err := recordStatusOf(entry)
	return err != nil || status == RecordPending
}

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

type recordDates struct {
	booking     golem.Null[golem.Date]
	value       golem.Null[golem.Date]
	transaction golem.Null[golem.Date]
}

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

func parseOptionalAmount(field string, amount *enablebanking.Amount) (golem.Null[golem.Decimal], string, error) {
	if amount == nil {
		return golem.Null[golem.Decimal]{}, "", nil
	}
	value, currency, err := parseAmount(*amount)
	if err != nil {
		return golem.Null[golem.Decimal]{}, "", fmt.Errorf("invalid %s: %w", field, err)
	}
	return golem.Null[golem.Decimal]{Value: value, Valid: true}, currency, nil
}

func exchangeOf(rate *enablebanking.ExchangeRate) enablebanking.ExchangeRate {
	if rate == nil {
		return enablebanking.ExchangeRate{}
	}
	return *rate
}

func agentOf(agent *enablebanking.FinancialInstitution) enablebanking.FinancialInstitution {
	if agent == nil {
		return enablebanking.FinancialInstitution{}
	}
	return enablebanking.FinancialInstitution{BIC: normalizeCode(agent.BIC), Name: strings.TrimSpace(agent.Name)}
}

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

func ibanOf(account *enablebanking.AccountIdentifier) string {
	if account == nil {
		return ""
	}
	return strings.ReplaceAll(normalizeCode(account.IBAN), " ", "")
}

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

func MapBalance(entry enablebanking.BalanceEntry, fetchedOn golem.Date) (MappedBalance, error) {
	balanceType := strings.TrimSpace(entry.BalanceType)
	if balanceType == "" {
		return MappedBalance{}, errors.New("balance has no balance_type")
	}

	amount, currency, err := parseAmount(entry.BalanceAmount)
	if err != nil {
		return MappedBalance{}, err
	}

	return MappedBalance{
		Type:     balanceType,
		Amount:   amount,
		Currency: currency,
		AsOf:     fetchedOn,
	}, nil
}

func ChooseAccountCurrency(balanceCurrencies []string, transactionCurrencies []string) (string, bool) {
	for _, candidates := range [][]string{balanceCurrencies, transactionCurrencies} {
		for _, currency := range candidates {
			if IsUsableCurrency(currency) {
				return normalizeCode(currency), true
			}
		}
	}
	return "", false
}

func AccountIdentityOf(bankName, bankCountry string, account enablebanking.AccountResponse) AccountIdentity {
	return AccountIdentity{
		BankName:    bankName,
		BankCountry: bankCountry,
		IBAN:        account.AccountID.IBAN,
		Currency:    account.Currency,
		Name:        account.Name,
		AccountType: account.CashAccountType,
		OtherID:     otherAccountOf(&account.AccountID, nil),
	}
}

func parseDirection(indicator string) (Direction, error) {
	switch direction := Direction(indicator); direction {
	case DirectionCredit, DirectionDebit:
		return direction, nil
	default:
		return "", fmt.Errorf("unsupported credit_debit_indicator %q", indicator)
	}
}

func parseAmount(amount enablebanking.Amount) (golem.Decimal, string, error) {
	value, err := golem.ParseDecimal(amount.Amount)
	if err != nil {
		return golem.Decimal{}, "", fmt.Errorf("invalid amount %q: %w", amount.Amount, err)
	}

	if value.Scale() > maxAmountScale {
		return golem.Decimal{}, "", fmt.Errorf("amount %q has more than %d decimals", amount.Amount, maxAmountScale)
	}

	if integerDigits(value) > maxAmountIntegerDigits {
		return golem.Decimal{}, "", fmt.Errorf("amount %q has more than %d integer digits", amount.Amount, maxAmountIntegerDigits)
	}

	currency := normalizeCode(amount.Currency)
	if currency == "" {
		return golem.Decimal{}, "", errors.New("amount has no currency")
	}
	return value, currency, nil
}

func integerDigits(value golem.Decimal) int {
	coefficient := value.Coefficient()
	if coefficient < 0 {
		coefficient = -coefficient
	}
	digits := len(strconv.FormatInt(coefficient, 10)) - int(value.Scale())
	return max(digits, 0)
}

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

func parseOptionalDate(field, value string) (golem.Null[golem.Date], error) {
	if value == "" {
		return golem.Null[golem.Date]{}, nil
	}
	date, err := golem.ParseDate(value)
	if err != nil {
		return golem.Null[golem.Date]{}, fmt.Errorf("invalid %s %q: %w", field, value, err)
	}
	return golem.Null[golem.Date]{Value: date, Valid: true}, nil
}

func absolute(value golem.Decimal) (golem.Decimal, error) {
	if value.Coefficient() >= 0 {
		return value, nil
	}
	return golem.NewDecimal(-value.Coefficient(), value.Scale())
}

const merchantCategoryCodeLength = 4

func NormalizeMerchantCategoryCode(code string) string {
	code = strings.TrimSpace(code)
	if len(code) != merchantCategoryCodeLength || strings.ContainsFunc(code, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return code
}
