package banking

import (
	"encoding/json"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

const fullBankLine = `{
  "entry_reference": " ER-1 ",
  "transaction_id": "TX-1",
  "status": "BOOK",
  "booking_date": "2026-03-10",
  "value_date": "2026-03-11",
  "transaction_date": "2026-03-09",
  "transaction_amount": {"amount": "-12.50", "currency": "eur"},
  "credit_debit_indicator": "DBIT",
  "balance_after_transaction": {"amount": "987.50", "currency": "eur"},
  "creditor": {"name": " Cafe "},
  "creditor_account": {"iban": "fr76 3000 4000"},
  "creditor_agent": {"bic_fi": "bnpafrpp", "name": " BNP "},
  "debtor": {"name": "Me"},
  "debtor_account_additional_identification": [{"identification": "POCKET-1", "scheme_name": "OTHI"}],
  "debtor_agent": {"bic_fi": "REVOLT21", "name": "Revolut"},
  "bank_transaction_code": {"code": " ccrd ", "sub_code": "posd", "description": " Card payment "},
  "merchant_category_code": "5812",
  "reference_number": " RF18539007547034 ",
  "reference_number_schema": "BERF",
  "remittance_information": ["CARTE 09/03", "CAFE PARIS"],
  "exchange_rate": {"unit_currency": "USD", "exchange_rate": "1.0832", "instructed_amount": {"amount": "13.54", "currency": "usd"}},
  "note": " team lunch "
}`

func decodedLine(t *testing.T, line string) enablebanking.TransactionEntry {
	t.Helper()
	var entry enablebanking.TransactionEntry
	require.NoError(t, json.Unmarshal([]byte(line), &entry))
	return entry
}

func presentDate(t *testing.T, value string) golem.Null[golem.Date] {
	t.Helper()
	parsed, err := golem.ParseDate(value)
	require.NoError(t, err)
	return golem.Null[golem.Date]{Value: parsed, Valid: true}
}

func presentDecimal(t *testing.T, value string) golem.Null[golem.Decimal] {
	t.Helper()
	return golem.Null[golem.Decimal]{Value: decimal(t, value), Valid: true}
}

func TestMapRecord_KeepsEveryBankFieldOfAFullLine(t *testing.T) {
	record, err := MapRecord(decodedLine(t, fullBankLine))

	require.NoError(t, err)
	assert.Equal(t, "ER-1", record.EntryReference)
	assert.Equal(t, "TX-1", record.TransactionID)
	assert.Equal(t, RecordBooked, record.Status)
	assert.Equal(t, presentDate(t, "2026-03-10"), record.BookingDate)
	assert.Equal(t, presentDate(t, "2026-03-11"), record.ValueDate)
	assert.Equal(t, presentDate(t, "2026-03-09"), record.TransactionDate)
	assert.Equal(t, "2026-03-10", record.EffectiveDate.String())
	assert.Equal(t, "12.5", record.Amount.String())
	assert.Equal(t, "EUR", record.Currency)
	assert.Equal(t, DirectionDebit, record.Direction)
	assert.Equal(t, presentDecimal(t, "987.50"), record.BalanceAfter)
	assert.Equal(t, "EUR", record.BalanceAfterCurrency)
	assert.Equal(t, "Cafe", record.CreditorName)
	assert.Equal(t, "Me", record.DebtorName)
	assert.Equal(t, "FR7630004000", record.CreditorIBAN)
	assert.Empty(t, record.DebtorIBAN)
	assert.Empty(t, record.CreditorAccountOther)
	assert.Equal(t, "OTHI:POCKET-1", record.DebtorAccountOther)
	assert.Equal(t, "BNPAFRPP", record.CreditorAgentBIC)
	assert.Equal(t, "BNP", record.CreditorAgentName)
	assert.Equal(t, "REVOLT21", record.DebtorAgentBIC)
	assert.Equal(t, "Revolut", record.DebtorAgentName)
	assert.Equal(t, "CCRD", record.BankCode)
	assert.Equal(t, "POSD", record.BankSubCode)
	assert.Equal(t, "Card payment", record.BankCodeDescription)
	assert.Equal(t, "5812", record.MerchantCategoryCode)
	assert.Equal(t, "RF18539007547034", record.ReferenceNumber)
	assert.Equal(t, "BERF", record.ReferenceNumberSchema)
	assert.Equal(t, "CARTE 09/03\nCAFE PARIS", record.RemittanceInformation)
	assert.Equal(t, "1.0832", record.ExchangeRate)
	assert.Equal(t, presentDecimal(t, "13.54"), record.InstructedAmount)
	assert.Equal(t, "USD", record.InstructedCurrency)
	assert.Equal(t, "team lunch", record.Note)
	assert.Equal(t, fullBankLine, record.Raw)
}

func TestMapRecord_LeavesEveryOptionalColumnEmptyOnAMinimalLine(t *testing.T) {
	line := `{"status":"PDNG","booking_date":"2026-03-10","transaction_amount":{"amount":"3.20","currency":"EUR"},"credit_debit_indicator":"CRDT"}`

	record, err := MapRecord(decodedLine(t, line))

	require.NoError(t, err)
	assert.Equal(t, RecordPending, record.Status)
	assert.Equal(t, "3.2", record.Amount.String())
	assert.Equal(t, DirectionCredit, record.Direction)
	assert.Equal(t, "2026-03-10", record.EffectiveDate.String())
	assert.Equal(t, line, record.Raw)
	assert.Equal(t, MappedRecord{
		Status:        RecordPending,
		BookingDate:   record.BookingDate,
		EffectiveDate: record.EffectiveDate,
		Amount:        record.Amount,
		Currency:      "EUR",
		Direction:     DirectionCredit,
		Raw:           line,
	}, record)
}

func TestMapRecord_TakesTheEffectiveDateFromTheFirstDateTheBankSent(t *testing.T) {
	line := `{"transaction_date":"2026-03-09","value_date":"2026-03-11","transaction_amount":{"amount":"1","currency":"EUR"},"credit_debit_indicator":"DBIT"}`

	record, err := MapRecord(decodedLine(t, line))

	require.NoError(t, err)
	assert.False(t, record.BookingDate.Valid)
	assert.Equal(t, "2026-03-11", record.EffectiveDate.String())
}

func TestMapRecord_RefusesALineItCannotListOrCount(t *testing.T) {
	tests := map[string]string{
		"no amount":    `{"booking_date":"2026-03-10","credit_debit_indicator":"DBIT"}`,
		"no direction": `{"booking_date":"2026-03-10","transaction_amount":{"amount":"1","currency":"EUR"}}`,
		"no date":      `{"transaction_amount":{"amount":"1","currency":"EUR"},"credit_debit_indicator":"DBIT"}`,
		"bad balance":  `{"booking_date":"2026-03-10","transaction_amount":{"amount":"1","currency":"EUR"},"credit_debit_indicator":"DBIT","balance_after_transaction":{"amount":"x","currency":"EUR"}}`,
	}
	for name, line := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := MapRecord(decodedLine(t, line))

			require.Error(t, err)
		})
	}
}

func TestMapRecord_ReadsTheBanksStatusAsBookedPendingOrCancelled(t *testing.T) {
	tests := map[string]RecordStatus{
		"BOOK": RecordBooked,
		"OTHR": RecordBooked,
		"":     RecordBooked,
		"PDNG": RecordPending,
		"HOLD": RecordPending,
		"SCHD": RecordPending,
		"CNCL": RecordCancelled,
		"RJCT": RecordCancelled,
	}
	for status, want := range tests {
		t.Run(status, func(t *testing.T) {
			line := `{"status":"` + status + `","booking_date":"2026-03-10","transaction_amount":{"amount":"1","currency":"EUR"},"credit_debit_indicator":"DBIT"}`

			record, err := MapRecord(decodedLine(t, line))

			require.NoError(t, err)
			assert.Equal(t, want, record.Status)
		})
	}
}

func TestMapRecord_RefusesAStatusTheBankDoesNotDefine(t *testing.T) {
	line := `{"status":"LOST","booking_date":"2026-03-10","transaction_amount":{"amount":"1","currency":"EUR"},"credit_debit_indicator":"DBIT"}`

	_, err := MapRecord(decodedLine(t, line))

	require.Error(t, err)
}
