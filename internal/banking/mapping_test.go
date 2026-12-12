package banking

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

func validEntry() enablebanking.TransactionEntry {
	return enablebanking.TransactionEntry{
		TransactionID:        "tx-1",
		BookingDate:          "2026-03-10",
		ValueDate:            "2026-03-11",
		TransactionAmount:    enablebanking.Amount{Amount: "-12.50", Currency: "eur"},
		CreditDebitIndicator: "DBIT",
		Creditor:             &enablebanking.Party{Name: "Café Du Coin 42"},
		Debtor:               &enablebanking.Party{Name: "Me"},
		RemittanceInfo:       "lunch",
	}
}

func TestMapRecord_AmountIsParsedExactly(t *testing.T) {
	entry := validEntry()
	entry.TransactionAmount.Amount = "0.30"
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.Equal(t, int64(3), mapped.Amount.Coefficient())
	assert.Equal(t, uint8(1), mapped.Amount.Scale())
}

func TestMapRecord_CreditKeepsDirection(t *testing.T) {
	entry := validEntry()
	entry.CreditDebitIndicator = "CRDT"
	entry.TransactionAmount.Amount = "3000.00"
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.Equal(t, DirectionCredit, mapped.Direction)
	assert.Equal(t, "3000", mapped.Amount.String())
}

func TestMapRecord_DateFallback(t *testing.T) {
	tests := []struct {
		name            string
		booking, value  string
		transactionDate string
		want            string
	}{
		{"booking date wins", "2026-03-10", "2026-03-11", "2026-03-12", "2026-03-10"},
		{"value date when booking is missing", "", "2026-03-11", "2026-03-12", "2026-03-11"},
		{"transaction date when both are missing", "", "", "2026-03-12", "2026-03-12"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := validEntry()
			entry.BookingDate, entry.ValueDate, entry.TransactionDate = tt.booking, tt.value, tt.transactionDate
			mapped, err := MapRecord(entry)
			require.NoError(t, err)
			assert.Equal(t, tt.want, mapped.EffectiveDate.String())
		})
	}
}

func TestMapRecord_ValueDateAbsentIsNull(t *testing.T) {
	entry := validEntry()
	entry.ValueDate = ""
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.False(t, mapped.ValueDate.Valid)
}

func TestMapRecord_RejectsUnmappableEntries(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*enablebanking.TransactionEntry)
	}{
		{"no dates at all", func(e *enablebanking.TransactionEntry) { e.BookingDate, e.ValueDate = "", "" }},
		{"malformed booking date", func(e *enablebanking.TransactionEntry) { e.BookingDate = "10/03/2026" }},
		{"malformed value date", func(e *enablebanking.TransactionEntry) { e.ValueDate = "soon" }},
		{"bad indicator", func(e *enablebanking.TransactionEntry) { e.CreditDebitIndicator = "XXXX" }},
		{"empty indicator", func(e *enablebanking.TransactionEntry) { e.CreditDebitIndicator = "" }},
		{"lowercase indicator", func(e *enablebanking.TransactionEntry) { e.CreditDebitIndicator = "dbit" }},
		{"bad amount", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "twelve" }},
		{"empty amount", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "" }},
		{"exponent amount", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "1e3" }},
		{"missing currency", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Currency = " " }},
		{"four decimals", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "1.2345" }},
		{"sixteen integer digits", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "1234567890123456" }},
		{"sixteen integer digits with decimals", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "-1234567890123456.5" }},
		{"more than 18 digits", func(e *enablebanking.TransactionEntry) { e.TransactionAmount.Amount = "1234567890123456789" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := validEntry()
			tt.mutate(&entry)
			_, err := MapRecord(entry)
			assert.Error(t, err)
		})
	}
}

func TestMapBalance_MapsAmountAndAsOf(t *testing.T) {
	mapped, err := MapBalance(enablebanking.BalanceEntry{
		BalanceAmount: enablebanking.Amount{Amount: "-1520.07", Currency: "eur"},
		BalanceType:   "CLBD",
	}, mustDate("2026-06-15"))
	require.NoError(t, err)
	assert.Equal(t, "CLBD", mapped.Type)
	assert.Equal(t, "-1520.07", mapped.Amount.String())
	assert.Equal(t, "EUR", mapped.Currency)
	assert.Equal(t, "2026-06-15", mapped.AsOf.String())
}

func TestMapBalance_RejectsUnmappableEntries(t *testing.T) {
	tests := []struct {
		name  string
		entry enablebanking.BalanceEntry
	}{
		{"unparseable amount", enablebanking.BalanceEntry{BalanceAmount: enablebanking.Amount{Amount: "n/a", Currency: "EUR"}, BalanceType: "CLBD"}},
		{"missing type", enablebanking.BalanceEntry{BalanceAmount: enablebanking.Amount{Amount: "1", Currency: "EUR"}}},
		{"missing currency", enablebanking.BalanceEntry{BalanceAmount: enablebanking.Amount{Amount: "1"}, BalanceType: "CLBD"}},
		{"four decimals", enablebanking.BalanceEntry{BalanceAmount: enablebanking.Amount{Amount: "1.2345", Currency: "EUR"}, BalanceType: "CLBD"}},
		{"sixteen integer digits", enablebanking.BalanceEntry{BalanceAmount: enablebanking.Amount{Amount: "1234567890123456", Currency: "EUR"}, BalanceType: "CLBD"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := MapBalance(tt.entry, mustDate("2026-06-15"))
			assert.Error(t, err)
		})
	}
}

func TestChooseAccountCurrency(t *testing.T) {
	tests := []struct {
		name         string
		balances     []string
		transactions []string
		want         string
		wantOK       bool
	}{
		{"balances win over transactions", []string{"EUR"}, []string{"USD"}, "EUR", true},
		{"skips unusable balance currencies", []string{"", "XXX", "gbp"}, []string{"USD"}, "GBP", true},
		{"falls back to transactions", []string{"XXX"}, []string{"", "usd"}, "USD", true},
		{"nothing usable", []string{"XXX", " "}, []string{""}, "", false},
		{"no input", nil, nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ChooseAccountCurrency(tt.balances, tt.transactions)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantOK, ok)
		})
	}
}

func TestAccountIdentityOf(t *testing.T) {
	account := enablebanking.AccountResponse{
		AccountID:       enablebanking.AccountIdentifier{IBAN: "FR761", Other: &enablebanking.GenericIdentification{Identification: " 0042 ", SchemeName: "bban"}},
		Currency:        "EUR",
		Name:            "Main",
		CashAccountType: "CACC",
	}

	assert.Equal(t, AccountIdentity{
		BankName: "Boursorama", BankCountry: "FR", IBAN: "FR761", Currency: "EUR", Name: "Main", AccountType: "CACC", OtherID: "BBAN:0042",
	}, AccountIdentityOf("Boursorama", "FR", account))
}

func TestMapRecord_AcceptsThreeDecimalCurrency(t *testing.T) {
	entry := validEntry()
	entry.TransactionAmount = enablebanking.Amount{Amount: "-12.345", Currency: "KWD"}
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.Equal(t, "12.345", mapped.Amount.String())
}

func TestMapBalance_AcceptsThreeDecimalCurrencyAndTrimsType(t *testing.T) {
	mapped, err := MapBalance(enablebanking.BalanceEntry{
		BalanceAmount: enablebanking.Amount{Amount: "7.125", Currency: "KWD"},
		BalanceType:   " CLBD ",
	}, mustDate("2026-06-15"))
	require.NoError(t, err)
	assert.Equal(t, "7.125", mapped.Amount.String())
	assert.Equal(t, "CLBD", mapped.Type)
}

func TestMapRecord_AcceptsFifteenIntegerDigitsAtScaleThree(t *testing.T) {
	entry := validEntry()
	entry.TransactionAmount.Amount = "123456789012345.678"
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.Equal(t, "123456789012345.678", mapped.Amount.String())
}

func mustDate(text string) golem.Date {
	date, err := golem.ParseDate(text)
	if err != nil {
		panic(err)
	}
	return date
}

func TestMapRecord_CarriesTheTrimmedMerchantCategoryCode(t *testing.T) {
	entry := validEntry()
	entry.MerchantCategoryCode = " 5812 "
	mapped, err := MapRecord(entry)
	require.NoError(t, err)
	assert.Equal(t, "5812", mapped.MerchantCategoryCode)

	entry.MerchantCategoryCode = ""
	mapped, err = MapRecord(entry)
	require.NoError(t, err)
	assert.Empty(t, mapped.MerchantCategoryCode)
}

func TestMapRecord_DropsAMalformedMerchantCategoryCode(t *testing.T) {
	for _, code := range []string{"58", "58120", "abcd", "+812", "-812", "58 12"} {
		entry := validEntry()
		entry.MerchantCategoryCode = code
		mapped, err := MapRecord(entry)
		require.NoError(t, err)
		assert.Empty(t, mapped.MerchantCategoryCode, code)
	}
}
