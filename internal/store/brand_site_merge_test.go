package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func TestStartupMergesOneBrandOnTwoCountrySitesUnderTheMostPaidWebsite(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("NZ", "2026-01-05", "6.50", "DBIT", "", "CARTE 05/01/26 STARBUCKS UK RLBG S"),
		ledgerLine("US1", "2026-02-05", "4.20", "DBIT", "", "CARTE 05/02/26 STARBUCKS"),
		ledgerLine("US2", "2026-03-05", "4.30", "DBIT", "", "CARTE 05/03/26 STARBUCKS"),
	)
	fixture.regroup(t)
	fixture.payeeWebsite(t, "starbucksukrlbgs", "Starbucks Uk Rlbg S", "starbucks.co.nz")
	fixture.payeeWebsite(t, "starbucks", "Starbucks", "starbucks.com")

	fixture.regroupEveryUser(t)

	if sameAs, source, _ := fixture.payeeRule(t, "starbucksukrlbgs"); sameAs.Value != "starbucks" || source != store.AliasWebsite {
		t.Fatalf("Starbucks Uk rule = %v/%s, want same as starbucks, the most-paid member's website", sameAs, source)
	}
	for _, reference := range []string{"NZ", "US1", "US2"} {
		if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, reference)); event.payeeKey != "starbucks" {
			t.Fatalf("%s event keyed %q, want starbucks", reference, event.payeeKey)
		}
	}
}

func TestABrandMergeNeverRewritesYourOwnMergeAndLapsesBackToYourChoice(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("MKTP", "2026-01-05", "12.00", "DBIT", "", "CARTE 05/01/26 AMAZON MKTP"),
		ledgerLine("FR", "2026-02-05", "30.00", "DBIT", "", "CARTE 05/02/26 AMAZON"),
		ledgerLine("UK1", "2026-03-05", "40.00", "DBIT", "", "CARTE 05/03/26 AMAZON UK"),
		ledgerLine("UK2", "2026-04-05", "45.00", "DBIT", "", "CARTE 05/04/26 AMAZON UK"),
	)
	fixture.regroup(t)
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: "amazonmktp", SameAs: "amazon"})
	fixture.payeeWebsite(t, "amazon", "Amazon", "amazon.fr")
	fixture.payeeWebsite(t, "amazonuk", "Amazon UK", "amazon.co.uk")

	fixture.regroupEveryUser(t)

	if sameAs, source, _ := fixture.payeeRule(t, "amazon"); sameAs.Value != "amazonuk" || source != store.AliasWebsite {
		t.Fatalf("Amazon rule = %v/%s, want the brand merge into amazonuk", sameAs, source)
	}
	if sameAs, source, _ := fixture.payeeRule(t, "amazonmktp"); sameAs.Value != "amazon" || source != store.AliasUser {
		t.Fatalf("your Amazon Mktp rule became %v/%s, want it still same as amazon", sameAs, source)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "MKTP")); event.payeeKey != "amazonuk" {
		t.Fatalf("while the brand merge holds, Amazon Mktp is keyed %q, want amazonuk through amazon", event.payeeKey)
	}

	_, err := fixture.env.System.PayeeIdentities.UpdateMany(context.Background(),
		golem.And(store.PayeeIdentities.UserID.Eq(fixture.user.ID), store.PayeeIdentities.PayeeKey.Eq("amazon")),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.Domain.Set("lafnac.example")))
	if err != nil {
		t.Fatalf("change website: %v", err)
	}
	fixture.regroupEveryUser(t)

	if sameAs, source, _ := fixture.payeeRule(t, "amazon"); sameAs.Valid || source != store.AliasNone {
		t.Fatalf("after the brand merge lapsed, Amazon rule = %v/%s, want none", sameAs, source)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "MKTP")); event.payeeKey != "amazon" {
		t.Fatalf("after the brand merge lapsed, Amazon Mktp is keyed %q, want amazon, your own choice", event.payeeKey)
	}
}
