package banking

import (
	"strings"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

func TestIsUsableCurrency(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"EUR", true},
		{"gbp", true},
		{"", false},
		{"XXX", false},
		{"xxx", false},
		{"  ", false},
	}
	for _, tt := range tests {
		if got := IsUsableCurrency(tt.in); got != tt.want {
			t.Errorf("IsUsableCurrency(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestAccountKeys(t *testing.T) {
	revolutIBAN := "FR7628233000010246813579072"
	amex := func(name, accountType, otherID string) AccountIdentity {
		return AccountIdentity{BankName: "Amex", BankCountry: "FR", Name: name, AccountType: accountType, OtherID: otherID}
	}

	keys := AccountKeys([]AccountIdentity{
		{IBAN: revolutIBAN + " ", Currency: "EUR"},
		{IBAN: "fr7640618800000135792468028", Currency: "XXX"},
		{IBAN: "DE89", Currency: "EUR"},
		{IBAN: "de89", Currency: "usd"},
		amex("LEO MOREL", "CARD", ""),
		amex("Leo Morel", "CARD", ""),
		amex("LEO MOREL", "CARD", "BBAN:1"),
	})

	assert.Equal(t, "iban:"+revolutIBAN, keys[0], "a unique IBAN ignores its currency")
	assert.Equal(t, "iban:FR7640618800000135792468028", keys[1])
	assert.Equal(t, []string{"iban:DE89:EUR", "iban:DE89:USD"}, keys[2:4], "a shared IBAN is told apart by currency")
	assert.Equal(t, "named:", keys[4][:len("named:")])
	assert.NotEqual(t, keys[4], keys[5], "case tells otherwise equal names apart")
	assert.Equal(t, "other:", keys[6][:len("other:")])
}

func TestAccountKeysWithoutIBANDependOnTheBank(t *testing.T) {
	at := func(bank, country string) AccountIdentity {
		return AccountIdentity{BankName: bank, BankCountry: country, Name: " Leo Morel ", AccountType: "CARD"}
	}

	keys := AccountKeys([]AccountIdentity{at("Amex", "FR"), at("Revolut", "FR"), at("Amex", "GB"), at("Amex", "fr")})

	assert.NotEqual(t, keys[0], keys[1])
	assert.NotEqual(t, keys[0], keys[2])
	assert.Equal(t, keys[0], keys[3])
}

func TestAccountKeysIgnoreTheCaseAndSpacingOfTheBankName(t *testing.T) {
	at := func(bank, country string) AccountIdentity {
		return AccountIdentity{BankName: bank, BankCountry: country, Name: "Leo Morel", AccountType: "CARD"}
	}

	keys := AccountKeys([]AccountIdentity{at("American Express", "FR"), at(" AMERICAN  express ", " fr ")})

	assert.Equal(t, keys[0], keys[1])
}

func TestAStoredAccountMayBeRelinkedOnlyAsTheSameAccountAtTheSameBank(t *testing.T) {
	stored := AccountIdentity{BankName: "American Express", BankCountry: "FR", Currency: "EUR"}
	linking := AccountIdentity{BankName: " american  EXPRESS", BankCountry: "fr", Currency: "eur", OtherID: "BBAN:1"}
	withOther := func(identity AccountIdentity, otherID string) AccountIdentity {
		identity.OtherID = otherID
		return identity
	}
	withCurrency := func(identity AccountIdentity, currency string) AccountIdentity {
		identity.Currency = currency
		return identity
	}
	atBank := func(identity AccountIdentity, bank string) AccountIdentity {
		identity.BankName = bank
		return identity
	}

	assert.True(t, stored.MayBeRelinkedAs(linking), "the bank name differs only by case and spacing")
	assert.True(t, withOther(stored, "BBAN:1").MayBeRelinkedAs(linking))
	assert.False(t, withOther(stored, "BBAN:2").MayBeRelinkedAs(linking), "another identifier is another account")
	assert.False(t, withCurrency(stored, "USD").MayBeRelinkedAs(linking), "another currency is another account")
	assert.True(t, withCurrency(stored, "").MayBeRelinkedAs(linking), "an unknown currency does not tell accounts apart")
	assert.False(t, atBank(stored, "Revolut").MayBeRelinkedAs(linking))
}

func TestAccountKeysTreatTheSameIBANAndCurrencyTwiceAsOneAccount(t *testing.T) {
	keys := AccountKeys([]AccountIdentity{{IBAN: "FR761", Currency: "EUR"}, {IBAN: "FR761", Currency: "eur"}})

	assert.Equal(t, []string{"iban:FR761", "iban:FR761"}, keys)
}

func TestAccountKeys_EmptyInput(t *testing.T) {
	assert.Empty(t, AccountKeys(nil))
}

func TestSupersededAccountKeys(t *testing.T) {
	named := AccountIdentity{BankName: "Amex", BankCountry: "FR", Name: " Leo Morel ", AccountType: "CARD"}
	withOther := named
	withOther.OtherID = "BBAN:1"

	assert.Equal(t, []string{"iban:FR761", "iban:FR761:EUR"}, SupersededAccountKeys(AccountIdentity{IBAN: "fr761", Currency: "eur"}))
	assert.Equal(t, []string{"name:Leo Morel:CARD"}, SupersededAccountKeys(named))
	assert.Equal(t, []string{AccountKeys([]AccountIdentity{named})[0], "name:Leo Morel:CARD"}, SupersededAccountKeys(withOther))
}

func identityTestRecord(t *testing.T, entryReference, transactionID string) MappedRecord {
	t.Helper()
	record, err := MapRecord(enablebanking.TransactionEntry{
		EntryReference:       entryReference,
		TransactionID:        transactionID,
		BookingDate:          "2026-03-10",
		TransactionAmount:    enablebanking.Amount{Amount: "3.50", Currency: "EUR"},
		CreditDebitIndicator: "DBIT",
		Creditor:             &enablebanking.Party{Name: "Coffee"},
		RemittanceLines:      enablebanking.RemittanceLines{"CARTE COFFEE"},
	})
	if err != nil {
		t.Fatalf("map record: %v", err)
	}
	return record
}

func identityKeys(records []IdentifiedRecord) []string {
	keys := make([]string, len(records))
	for i, record := range records {
		keys[i] = record.IdentityKey
	}
	return keys
}

func TestIdentifyRecords_PrefersTheEntryReferenceThenTheTransactionIDThenAFingerprint(t *testing.T) {
	identified := IdentifyRecords([]MappedRecord{
		identityTestRecord(t, "ER-1", "TX-1"),
		identityTestRecord(t, "", "TX-2"),
		identityTestRecord(t, "", ""),
	}).Records

	if got := identified[0].IdentityKey; got != "ref:ER-1" {
		t.Errorf("entry reference key = %q", got)
	}
	if got := identified[1].IdentityKey; got != "txn:TX-2" {
		t.Errorf("transaction id key = %q", got)
	}
	if got := identified[2].IdentityKey; !strings.HasPrefix(got, "fp:") || !strings.HasSuffix(got, ":1") {
		t.Errorf("fingerprint key = %q", got)
	}
	if identified[0].EntryReference != "ER-1" {
		t.Error("identified record lost its mapped fields")
	}
	if identified[0].Fingerprint == "" || identified[0].Fingerprint != identified[1].Fingerprint || !strings.HasPrefix(identified[2].IdentityKey, "fp:"+identified[0].Fingerprint+":") {
		t.Errorf("fingerprints = %q, %q, key %q, want every line fingerprinted alike", identified[0].Fingerprint, identified[1].Fingerprint, identified[2].IdentityKey)
	}
}

func TestIdentifyRecords_CountsIdenticalSameDayLinesAndKeepsTheirCountersOnTheNextFetch(t *testing.T) {
	coffee := identityTestRecord(t, "", "")
	otherDay := identityTestRecord(t, "", "")
	otherDay.BookingDate.Value, _ = golem.ParseDate("2026-03-11")
	otherDay.EffectiveDate = otherDay.BookingDate.Value
	tea := identityTestRecord(t, "", "")
	tea.CreditorName = "Tea"

	first := identityKeys(IdentifyRecords([]MappedRecord{coffee, otherDay, coffee}).Records)
	second := identityKeys(IdentifyRecords([]MappedRecord{coffee, tea, otherDay, coffee}).Records)

	if !strings.HasSuffix(first[0], ":1") || !strings.HasSuffix(first[2], ":2") || strings.TrimSuffix(first[0], ":1") != strings.TrimSuffix(first[2], ":2") {
		t.Errorf("two identical same-day lines = %q and %q, want one fingerprint counted 1 and 2", first[0], first[2])
	}
	if !strings.HasSuffix(first[1], ":1") || first[1] == first[0] {
		t.Errorf("the same line on another day = %q, want its own fingerprint", first[1])
	}
	if second[0] != first[0] || second[3] != first[2] || second[2] != first[1] {
		t.Errorf("second fetch keys = %q, want the first fetch's %q kept", second, first)
	}
	if second[1] == first[0] {
		t.Error("a different line shares the coffee fingerprint")
	}
}

func TestIdentifyRecords_KeepsOneLinePerBankIDWhicheverOrderTheBankSendsThem(t *testing.T) {
	pending := identityTestRecord(t, "ER-1", "")
	pending.Status = RecordPending
	pending.Raw = `{"entry_reference":"ER-1","status":"PDNG","z":1}`
	booked := identityTestRecord(t, "ER-1", "")
	booked.Raw = `{"entry_reference":"ER-1","status":"BOOK"}`
	older := identityTestRecord(t, "", "TX-1")
	older.Raw = `{"transaction_id":"TX-1","a":1}`
	newer := identityTestRecord(t, "", "TX-1")
	newer.Raw = `{"transaction_id":"TX-1","b":1}`

	forward := IdentifyRecords([]MappedRecord{pending, older, booked, newer})
	backward := IdentifyRecords([]MappedRecord{newer, booked, older, pending})

	for _, fetch := range []IdentifiedFetch{forward, backward} {
		if fetch.Duplicates != 2 || len(fetch.Records) != 2 {
			t.Fatalf("fetch = %d records and %d duplicates, want 2 and 2", len(fetch.Records), fetch.Duplicates)
		}
		kept := map[string]string{fetch.Records[0].IdentityKey: fetch.Records[0].Raw, fetch.Records[1].IdentityKey: fetch.Records[1].Raw}
		if kept["ref:ER-1"] != booked.Raw || kept["txn:TX-1"] != newer.Raw {
			t.Fatalf("kept %v, want the booked line and the greatest raw line", kept)
		}
	}
}

func TestIdentifyRecords_NumbersSameFingerprintLinesByTheirRawBytesNotTheirOrder(t *testing.T) {
	first := identityTestRecord(t, "", "")
	first.Raw = `{"balance_after_transaction":{"amount":"10"}}`
	second := identityTestRecord(t, "", "")
	second.Raw = `{"balance_after_transaction":{"amount":"6"}}`

	forward := IdentifyRecords([]MappedRecord{first, second}).Records
	backward := IdentifyRecords([]MappedRecord{second, first}).Records

	keyOf := func(records []IdentifiedRecord, raw string) string {
		for _, record := range records {
			if record.Raw == raw {
				return record.IdentityKey
			}
		}
		return ""
	}
	if keyOf(forward, first.Raw) != keyOf(backward, first.Raw) || keyOf(forward, second.Raw) != keyOf(backward, second.Raw) {
		t.Fatalf("keys moved with the order: %q vs %q", identityKeys(forward), identityKeys(backward))
	}
	if keyOf(forward, first.Raw) == keyOf(forward, second.Raw) {
		t.Fatal("two lines share one key")
	}
}
