package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

func TestCompleteConnectionKeysAccountsWithoutIBANByTheirBankNameAndType(t *testing.T) {
	f := newConnectionFixture(t)

	f.mustConnect(t, callbackCode, bankSession("s1", bankAccount("a1", "", "EUR", " Wallet ")))

	want := banking.AccountKeys([]banking.AccountIdentity{{BankName: "Boursorama", BankCountry: "FR", Name: "Wallet", AccountType: "CACC"}})[0]
	if account, found := f.accounts(t)[want]; !found || account.externalID != "a1" {
		t.Fatalf("accounts %+v, want %s", f.accounts(t), want)
	}
}

func (f connectionFixture) accountIDOf(t *testing.T, externalID string) golem.UUID {
	t.Helper()
	row, found, err := f.env.System.Accounts.FindFirst(context.Background(),
		store.Accounts.Where(store.Accounts.UserID.Eq(f.user.ID).And(store.Accounts.ExternalID.Eq(externalID))), store.Accounts.Select(store.Accounts.ID))
	if err != nil || !found {
		t.Fatalf("find account %s: found=%v err=%v", externalID, found, err)
	}
	id, _ := golem.Value(row, store.Accounts.ID).Get()
	return id
}

func (f connectionFixture) bankSends(t *testing.T, externalID string, lines ...enablebanking.TransactionEntry) {
	t.Helper()
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: f.env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), f.env.System, f.user.ID, f.accountIDOf(t, externalID), fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
}

func TestATransferBetweenOwnAccountsNamedOnlyByTheirOtherIdentifierIsAMove(t *testing.T) {
	f := newConnectionFixture(t)
	wallet := func(uid, other string) enablebanking.AccountResponse {
		account := bankAccount(uid, "", "EUR", "Wallet "+uid)
		account.AccountID.Other = &enablebanking.GenericIdentification{Identification: other, SchemeName: "BBAN"}
		return account
	}
	f.mustConnectAt(t, "Lydia", "code-1", bankSession("s1", wallet("w1", "111"), wallet("w2", "222")))
	out := ledgerLine("OUT", "2026-12-02", "50.00", "DBIT", "Leo", "PAYMENT 4471")
	out.CreditorAccount = &enablebanking.AccountIdentifier{Other: &enablebanking.GenericIdentification{Identification: "222", SchemeName: "BBAN"}}
	in := ledgerLine("IN", "2026-12-02", "50.00", "CRDT", "Leo", "PAYMENT 4471")
	in.DebtorAccount = &enablebanking.AccountIdentifier{Other: &enablebanking.GenericIdentification{Identification: "111", SchemeName: "BBAN"}}
	f.bankSends(t, "w1", out)
	f.bankSends(t, "w2", in)

	if _, err := store.RegroupLedger(context.Background(), f.env.System, f.user.ID); err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}

	events, err := f.env.System.Events.FindMany(context.Background(), store.Events.Where(store.Events.UserID.Eq(f.user.ID)),
		store.Events.Select(store.Events.Kind))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	kinds := make([]store.EventKind, len(events))
	for i, event := range events {
		kinds[i], _ = golem.Value(event, store.Events.Kind).Get()
	}
	if len(kinds) != 1 || kinds[0] != store.EventMove {
		t.Fatalf("events %v, want the two lines as one move between your own wallets", kinds)
	}
}

func (f connectionFixture) storeAccountKey(t *testing.T, externalID, key string) {
	t.Helper()
	if _, err := f.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(f.accountIDOf(t, externalID)),
		store.Accounts.Update(store.Accounts.AccountKey.Set(key))); err != nil {
		t.Fatalf("store key %s on %s: %v", key, externalID, err)
	}
}

func TestAnAccountKeyedByIBANAndCurrencyIsRelinkedWhenItsIBANIsListedOnce(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))
	original := f.accountIDOf(t, "a1")
	f.storeAccountKey(t, "a1", "iban:FR761:EUR")

	f.mustConnect(t, "code-2", bankSession("s2", bankAccount("a9", "FR761", "EUR", "Main")))

	accounts := f.accounts(t)
	if len(accounts) != 1 || accounts["iban:FR761"].externalID != "a9" || f.accountIDOf(t, "a9") != original {
		t.Fatalf("accounts %+v, want the account keyed by IBAN and currency relinked in place", accounts)
	}
}

func TestAnAccountKeyedByIBANAloneIsRelinkedOnlyByItsOwnCurrencyWhenTheIBANGainsAnother(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnect(t, "code-1", bankSession("s1", bankAccount("a1", "FR761", "EUR", "Main")))
	original := f.accountIDOf(t, "a1")

	f.mustConnect(t, "code-2", bankSession("s2", bankAccount("a8", "FR761", "USD", "Dollar"), bankAccount("a9", "FR761", "EUR", "Main")))

	accounts := f.accounts(t)
	if len(accounts) != 2 || accounts["iban:FR761:EUR"].externalID != "a9" || accounts["iban:FR761:USD"].externalID != "a8" || f.accountIDOf(t, "a9") != original {
		t.Fatalf("accounts %+v, want the euro account relinked in place and the dollar one added", accounts)
	}
}

func TestACardWithAnIdentifierDoesNotTakeOverASameNamedCardWithoutOneInTheSameSession(t *testing.T) {
	f := newConnectionFixture(t)
	withOther := bankAccount("c2", "", "EUR", "Leo Morel")
	withOther.AccountID.Other = &enablebanking.GenericIdentification{Identification: "222", SchemeName: "BBAN"}

	f.mustConnectAt(t, "Amex", "code-1", bankSession("s1", bankAccount("c1", "", "EUR", "Leo Morel"), withOther))

	accounts := accountsByExternalID(f.accounts(t))
	if len(accounts) != 2 || accounts["c1"].key == accounts["c2"].key {
		t.Fatalf("accounts %+v, want both cards stored apart", accounts)
	}
}

func TestACardWithAnIdentifierDoesNotTakeOverTheRowOfASameNamedCardLinkedAgain(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "Amex", "code-1", bankSession("s1", bankAccount("c1", "", "EUR", "Leo Morel")))
	plain := f.accountIDOf(t, "c1")
	withOther := bankAccount("c9", "", "EUR", "Leo Morel")
	withOther.AccountID.Other = &enablebanking.GenericIdentification{Identification: "222", SchemeName: "BBAN"}

	f.mustConnectAt(t, "Amex", "code-2", bankSession("s2", withOther, bankAccount("c8", "", "EUR", "Leo Morel")))

	accounts := accountsByExternalID(f.accounts(t))
	if len(accounts) != 2 || f.accountIDOf(t, "c8") != plain || accounts["c9"].key == accounts["c8"].key {
		t.Fatalf("accounts %+v, want the plain card relinked to its own row and the identified card added", accounts)
	}
}

func TestTheCaseAndSpacingOfTheBankNameDoNotSplitAnAccount(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "American Express", "code-1", bankSession("s1", bankAccount("c1", "", "EUR", "Leo Morel")))
	original := f.accountIDOf(t, "c1")

	f.mustConnectAt(t, "AMERICAN  EXPRESS", "code-2", bankSession("s2", bankAccount("c9", "", "EUR", "Leo Morel")))

	if accounts := f.accounts(t); len(accounts) != 1 || f.accountIDOf(t, "c9") != original {
		t.Fatalf("accounts %+v, want the one card relinked", accounts)
	}
}

func TestAnOldNameKeyIsUpgradedByItsOwnBankWrittenInAnotherCase(t *testing.T) {
	f := newConnectionFixture(t)
	f.mustConnectAt(t, "American Express", "code-1", bankSession("s1", bankAccount("c1", "", "EUR", "Leo Morel")))
	original := f.accountIDOf(t, "c1")
	f.storeAccountKey(t, "c1", "name:Leo Morel:CACC")

	f.mustConnectAt(t, "american express", "code-2", bankSession("s2", bankAccount("c9", "", "EUR", "Leo Morel")))

	if accounts := f.accounts(t); len(accounts) != 1 || f.accountIDOf(t, "c9") != original {
		t.Fatalf("accounts %+v, want the old name key upgraded in place", accounts)
	}
}
