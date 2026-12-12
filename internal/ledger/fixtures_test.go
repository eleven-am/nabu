package ledger_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	boursoCurrent = "bourso"
	boursoCard    = "visa"
	amexCard      = "amex"
	revolutEUR    = "rev-eur"
	revolutUSD    = "rev-usd"
	revolutVault  = "vault"
)

func ownAccounts() []ledger.Account {
	return []ledger.Account{
		{ID: boursoCurrent, ConnectionID: "bourso-session", Bank: boursorama, Type: ledger.CurrentAccount, Currency: "EUR", IBAN: "FR76 3000 1000 0100 0000 0000 001"},
		{ID: boursoCard, ConnectionID: "bourso-session", Bank: boursorama, Type: ledger.CardAccount, Currency: "EUR"},
		{ID: amexCard, ConnectionID: "amex-session", Bank: amex, Type: ledger.CardAccount, Currency: "EUR", OtherID: "XXXX-1001"},
		{ID: revolutEUR, ConnectionID: "revolut-session", Bank: revolut, Type: ledger.CurrentAccount, Currency: "EUR", IBAN: "LT12 1000 0111 0100 1000"},
		{ID: revolutUSD, ConnectionID: "revolut-session", Bank: revolut, Type: ledger.CurrentAccount, Currency: "USD", IBAN: "LT12 1000 0111 0100 2000"},
		{ID: revolutVault, ConnectionID: "revolut-session", Bank: revolut, Type: ledger.SavingsAccount, Currency: "EUR", Name: "Holiday Fund"},
	}
}

func line(t *testing.T, id, account string, direction ledger.Direction, amount, booked, text string) ledger.Record {
	t.Helper()
	value, err := ledger.ParseAmount(amount)
	if err != nil {
		t.Fatal(err)
	}
	date := day(booked)
	return ledger.Record{ID: id, AccountID: account, Status: ledger.Booked, EntryReference: id, EffectiveDate: date, Amount: value, Currency: "EUR", Direction: direction, Remittance: text}
}

func groupOwn(records []ledger.Record, extra ...func(*ledger.Ledger)) []ledger.Event {
	book := ledger.Ledger{Records: records, Accounts: ownAccounts()}
	for _, apply := range extra {
		apply(&book)
	}
	return ledger.Group(book)
}

func eventOf(t *testing.T, events []ledger.Event, recordID string) ledger.Event {
	t.Helper()
	for _, event := range events {
		if slices.Contains(event.RecordIDs, recordID) {
			return event
		}
	}
	t.Fatalf("record %s is in no event of %+v", recordID, events)
	return ledger.Event{}
}

func requireTogether(t *testing.T, events []ledger.Event, face string, others ...string) ledger.Event {
	t.Helper()
	event := eventOf(t, events, face)
	want := append([]string{face}, others...)
	if !slices.Equal(event.RecordIDs, want) || event.FaceRecordID != face {
		t.Fatalf("event of %s = %+v, want records %v with %s as face", face, event, want, face)
	}
	return event
}

func requireAlone(t *testing.T, events []ledger.Event, recordIDs ...string) {
	t.Helper()
	for _, id := range recordIDs {
		if event := eventOf(t, events, id); len(event.RecordIDs) != 1 {
			t.Errorf("record %s grouped as %+v, want it alone", id, event)
		}
	}
}

func requireKind(t *testing.T, event ledger.Event, kind ledger.EventKind, doubt ledger.EventDoubt) {
	t.Helper()
	if event.Kind != kind || event.Doubt != doubt {
		t.Errorf("event %+v is %s with doubt %s, want %s with doubt %s", event, event.Kind, event.Doubt, kind, doubt)
	}
}

func cardDated(record ledger.Record, used string) ledger.Record {
	record.TransactionDate = day(used)
	return record
}

func withCode(record ledger.Record, code string) ledger.Record {
	record.BankCode = ledger.BankCode{Code: code}
	return record
}

func paidTo(record ledger.Record, name string) ledger.Record {
	record.CreditorName = name
	return record
}

func paidBy(record ledger.Record, name string) ledger.Record {
	record.DebtorName = name
	return record
}

func withCorrections(corrections ...ledger.Correction) func(*ledger.Ledger) {
	return func(book *ledger.Ledger) { book.Corrections = append(book.Corrections, corrections...) }
}

func withRules(rules ...ledger.PayeeRule) func(*ledger.Ledger) {
	return func(book *ledger.Ledger) { book.PayeeRules = append(book.PayeeRules, rules...) }
}
