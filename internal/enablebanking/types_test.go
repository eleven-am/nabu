package enablebanking_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

func TestTransactionEntry_DecodesRemittanceInformation(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{name: "string", json: `"Rent"`, want: "Rent"},
		{name: "array", json: `["Rent","March"]`, want: "Rent | March"},
		{name: "null", json: `null`, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var entry enablebanking.TransactionEntry

			err := json.Unmarshal([]byte(`{"remittance_information":`+tt.json+`}`), &entry)

			require.NoError(t, err)
			assert.Equal(t, enablebanking.FlexString(tt.want), entry.RemittanceInfo)
		})
	}
}

func TestTransactionEntry_RejectsUnparseableRemittanceInformation(t *testing.T) {
	for _, value := range []string{`42`, `{"a":1}`, `[1,2]`, `true`} {
		t.Run(value, func(t *testing.T) {
			var entry enablebanking.TransactionEntry

			err := json.Unmarshal([]byte(`{"remittance_information":`+value+`}`), &entry)

			require.Error(t, err)
		})
	}
}

func TestTransactionEntry_DecodesTransactionDate(t *testing.T) {
	var entry enablebanking.TransactionEntry

	err := json.Unmarshal([]byte(`{"transaction_date":"2026-02-03","value_date":"2026-02-04"}`), &entry)

	require.NoError(t, err)
	assert.Equal(t, "2026-02-03", entry.TransactionDate)
	assert.Equal(t, "2026-02-04", entry.ValueDate)
}

func TestTransactionEntry_DecodesTheStructuredBankTransactionCode(t *testing.T) {
	var entry enablebanking.TransactionEntry

	err := json.Unmarshal([]byte(`{"bank_transaction_code":{"code":"ICDT","sub_code":"ESCT","description":"Transferencia SEPA"}}`), &entry)

	require.NoError(t, err)
	require.NotNil(t, entry.BankTransactionCode)
	assert.Equal(t, "ICDT", entry.BankTransactionCode.Code)
	assert.Equal(t, "ESCT", entry.BankTransactionCode.SubCode)
	assert.Equal(t, "Transferencia SEPA", entry.BankTransactionCode.Description)
}

func TestTransactionEntry_DecodesTheMerchantCategoryCode(t *testing.T) {
	var entry enablebanking.TransactionEntry

	err := json.Unmarshal([]byte(`{"merchant_category_code":"5812"}`), &entry)

	require.NoError(t, err)
	assert.Equal(t, "5812", entry.MerchantCategoryCode)
}

const fullTransactionLine = `{
  "entry_reference": "ER-1",
  "transaction_id": "TX-1",
  "status": "BOOK",
  "booking_date": "2026-03-10",
  "value_date": "2026-03-11",
  "transaction_date": "2026-03-09",
  "transaction_amount": {"amount": "12.50", "currency": "EUR"},
  "credit_debit_indicator": "DBIT",
  "balance_after_transaction": {"amount": "987.50", "currency": "EUR"},
  "creditor": {"name": "Cafe", "postal_address": {"town_name": "Paris"}},
  "creditor_account": {"iban": "fr76 3000 4000"},
  "creditor_account_additional_identification": [{"identification": "ACC-9", "scheme_name": "BBAN"}],
  "creditor_agent": {"bic_fi": "BNPAFRPP", "name": "BNP"},
  "debtor": {"name": "Me"},
  "debtor_account": {"other": {"identification": "POCKET-1", "scheme_name": "OTHI"}},
  "debtor_agent": {"bic_fi": "REVOLT21", "name": "Revolut"},
  "bank_transaction_code": {"code": "CCRD", "sub_code": "POSD", "description": "Card"},
  "merchant_category_code": "5812",
  "reference_number": "RF18539007547034",
  "reference_number_schema": "BERF",
  "remittance_information": ["CARTE 09/03", "CAFE PARIS"],
  "exchange_rate": {"unit_currency": "USD", "exchange_rate": "1.0832", "instructed_amount": {"amount": "13.54", "currency": "USD"}},
  "note": "team lunch"
}`

func TestTransactionEntry_DecodesEveryBankField(t *testing.T) {
	var entry enablebanking.TransactionEntry

	err := json.Unmarshal([]byte(fullTransactionLine), &entry)

	require.NoError(t, err)
	assert.Equal(t, "ER-1", entry.EntryReference)
	assert.Equal(t, "TX-1", entry.TransactionID)
	require.NotNil(t, entry.BalanceAfterTransaction)
	assert.Equal(t, enablebanking.Amount{Amount: "987.50", Currency: "EUR"}, *entry.BalanceAfterTransaction)
	require.NotNil(t, entry.CreditorAccount)
	assert.Equal(t, "fr76 3000 4000", entry.CreditorAccount.IBAN)
	assert.Equal(t, []enablebanking.GenericIdentification{{Identification: "ACC-9", SchemeName: "BBAN"}}, entry.CreditorAccountAdditionalIdentification)
	require.NotNil(t, entry.DebtorAccount)
	require.NotNil(t, entry.DebtorAccount.Other)
	assert.Equal(t, "POCKET-1", entry.DebtorAccount.Other.Identification)
	assert.Equal(t, "OTHI", entry.DebtorAccount.Other.SchemeName)
	assert.Equal(t, &enablebanking.FinancialInstitution{BIC: "BNPAFRPP", Name: "BNP"}, entry.CreditorAgent)
	assert.Equal(t, &enablebanking.FinancialInstitution{BIC: "REVOLT21", Name: "Revolut"}, entry.DebtorAgent)
	assert.Equal(t, "RF18539007547034", entry.ReferenceNumber)
	assert.Equal(t, "BERF", entry.ReferenceNumberSchema)
	assert.Equal(t, enablebanking.RemittanceLines{"CARTE 09/03", "CAFE PARIS"}, entry.RemittanceLines)
	assert.Equal(t, enablebanking.FlexString("CARTE 09/03 | CAFE PARIS"), entry.RemittanceInfo)
	require.NotNil(t, entry.ExchangeRate)
	assert.Equal(t, "USD", entry.ExchangeRate.UnitCurrency)
	assert.Equal(t, "1.0832", entry.ExchangeRate.Rate)
	assert.Equal(t, &enablebanking.Amount{Amount: "13.54", Currency: "USD"}, entry.ExchangeRate.InstructedAmount)
	assert.Equal(t, "team lunch", entry.Note)
	assert.Equal(t, fullTransactionLine, string(entry.Raw))
}

func TestTransactionEntry_LeavesAbsentFieldsEmpty(t *testing.T) {
	line := `{"transaction_amount":{"amount":"1.00","currency":"EUR"},"credit_debit_indicator":"CRDT","status":"PDNG"}`
	var entry enablebanking.TransactionEntry

	err := json.Unmarshal([]byte(line), &entry)

	require.NoError(t, err)
	assert.Empty(t, entry.EntryReference)
	assert.Empty(t, entry.TransactionID)
	assert.Nil(t, entry.BalanceAfterTransaction)
	assert.Nil(t, entry.CreditorAccount)
	assert.Nil(t, entry.DebtorAccount)
	assert.Nil(t, entry.CreditorAccountAdditionalIdentification)
	assert.Nil(t, entry.DebtorAccountAdditionalIdentification)
	assert.Nil(t, entry.CreditorAgent)
	assert.Nil(t, entry.DebtorAgent)
	assert.Empty(t, entry.ReferenceNumber)
	assert.Empty(t, entry.ReferenceNumberSchema)
	assert.Nil(t, entry.RemittanceLines)
	assert.Empty(t, entry.RemittanceInfo)
	assert.Nil(t, entry.ExchangeRate)
	assert.Empty(t, entry.Note)
	assert.Equal(t, line, string(entry.Raw))
}

func TestTransactionsResponse_KeepsEachLinesOwnBytes(t *testing.T) {
	first := `{"transaction_id":"a","credit_debit_indicator":"DBIT"}`
	second := `{ "transaction_id" : "b" }`
	var response enablebanking.TransactionsResponse

	err := json.Unmarshal([]byte(`{"transactions":[`+first+`, `+second+`]}`), &response)

	require.NoError(t, err)
	require.Len(t, response.Transactions, 2)
	assert.Equal(t, first, string(response.Transactions[0].Raw))
	assert.Equal(t, second, string(response.Transactions[1].Raw))
}
