package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (f *logoFixture) eventID(t *testing.T, user storetest.TestUser, payeeKey string) golem.UUID {
	t.Helper()
	row, found, err := f.env.System.Events.FindFirst(context.Background(),
		store.Events.Where(store.Events.UserID.Eq(user.ID).And(store.Events.PayeeKey.Eq(payeeKey))),
		store.Events.Select(store.Events.ID))
	if err != nil || !found {
		t.Fatalf("find event of %s for %s: found=%t err=%v", payeeKey, user.Username, found, err)
	}
	id, _ := golem.Value(row, store.Events.ID).Get()
	return id
}

func (f *logoFixture) seriesWithMerchant(t *testing.T, user storetest.TestUser, merchantKey string) golem.UUID {
	t.Helper()
	amount, _ := golem.ParseDecimal("9.99")
	seen, _ := golem.ParseDate("2026-12-01")
	paid, _ := golem.ParseDecimal("10.00")
	row, err := f.env.System.RecurringSerieses.Create(context.Background(), store.RecurringSerieses.Create(
		store.RecurringSerieses.UserID.Create(user.ID), store.RecurringSerieses.PayeeKey.Create(merchantKey),
		store.RecurringSerieses.Currency.Create("EUR"), store.RecurringSerieses.Amount.Create(amount), store.RecurringSerieses.Frequency.Create(store.RecurringMonthly),
		store.RecurringSerieses.Status.Create(store.RecurringActive), store.RecurringSerieses.Origin.Create(store.RecurringUser),
		store.RecurringSerieses.LastSeen.Create(seen), store.RecurringSerieses.Occurrences.Create(4),
		store.RecurringSerieses.AnchorOn.Create(seen), store.RecurringSerieses.AnchorAmount.Create(paid),
	), store.RecurringSerieses.Select(store.RecurringSerieses.ID))
	if err != nil {
		t.Fatalf("create series for %s: %v", user.Username, err)
	}
	id, _ := golem.Value(row, store.RecurringSerieses.ID).Get()
	return id
}

func logoRefURL(ref *store.MerchantLogoRef) string {
	if ref == nil {
		return ""
	}
	return ref.URL
}

func TestComputedLogosFollowEachUsersOwnWebsiteForTheSameMerchantKey(t *testing.T) {
	f := newLogoFixture(t)
	bob := f.env.AddUser(t, "bob", store.RoleMember)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "netflix", "foodtruck")
	f.addMerchants(t, bob, "netflix")
	if err := f.setWebsite(t, bob, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	runLogoJobs(t, f, f.alice, 2)
	aliceNetflix, aliceFoodtruck, bobNetflix := f.eventID(t, f.alice, "netflix"), f.eventID(t, f.alice, "foodtruck"), f.eventID(t, bob, "netflix")
	missing := golem.UUID{}

	refs, err := store.LoadEventLogos(context.Background(), []golem.UUID{aliceNetflix, aliceFoodtruck, bobNetflix, missing}, store.LogoFieldArgs{})
	if err != nil {
		t.Fatalf("load event logos: %v", err)
	}
	if got := logoRefURL(refs[aliceNetflix]); got != store.LogoPath("netflix.com") {
		t.Errorf("alice's logo = %q, want the netflix route", got)
	}
	if got := logoRefURL(refs[bobNetflix]); got != "" {
		t.Errorf("bob's override has no stored logo yet but was shown %q", got)
	}
	if err := f.runLookup(bob); err != nil {
		t.Fatalf("bob's lookup: %v", err)
	}
	refs, err = store.LoadEventLogos(context.Background(), []golem.UUID{aliceNetflix, aliceFoodtruck, bobNetflix, missing}, store.LogoFieldArgs{})
	if err != nil {
		t.Fatalf("reload event logos: %v", err)
	}
	if got := logoRefURL(refs[aliceNetflix]); got != store.LogoPath("netflix.com") {
		t.Errorf("alice's logo after bob's lookup = %q, want unchanged", got)
	}
	if got := logoRefURL(refs[bobNetflix]); got != store.LogoPath("example.org") {
		t.Errorf("bob's logo = %q, want his own website's", got)
	}
	for name, id := range map[string]golem.UUID{"merchant without a logo": aliceFoodtruck, "vanished event": missing} {
		if ref, present := refs[id]; !present || ref != nil {
			t.Errorf("%s: entry = %v, present=%t; want a nil entry", name, ref, present)
		}
	}
}

func TestComputedSeriesLogosFollowEachUsersOwnWebsiteForTheSameMerchantKey(t *testing.T) {
	f := newLogoFixture(t)
	bob := f.env.AddUser(t, "bob", store.RoleMember)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix")
	if err := f.setWebsite(t, bob, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	aliceSeries, bobSeries := f.seriesWithMerchant(t, f.alice, "netflix"), f.seriesWithMerchant(t, bob, "netflix")

	refs, err := store.LoadRecurringSeriesLogos(context.Background(), []golem.UUID{aliceSeries, bobSeries}, store.LogoFieldArgs{})
	if err != nil {
		t.Fatalf("load series logos: %v", err)
	}
	if got := logoRefURL(refs[aliceSeries]); got != store.LogoPath("netflix.com") {
		t.Errorf("alice's series logo = %q, want the netflix route", got)
	}
	if ref, present := refs[bobSeries]; !present || ref != nil {
		t.Errorf("bob's series entry = %v, present=%t; want a nil entry", ref, present)
	}
}

func TestADocumentRowCarriesItsPayeesStoredLogoOnlyWhenOneWasFound(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix", "foodtruck")
	runLogoJobs(t, f, f.alice, 2)
	caller := f.env.Caller(t, f.alice, store.ScopeRead)
	stored, found := f.imageOf(t, "netflix.com")
	if !found {
		t.Fatal("the netflix logo was not stored")
	}

	withLogo, err := store.Receipt(context.Background(), caller, f.eventID(t, f.alice, "netflix"))
	if err != nil {
		t.Fatalf("netflix receipt: %v", err)
	}
	withoutLogo, err := store.Receipt(context.Background(), caller, f.eventID(t, f.alice, "foodtruck"))
	if err != nil {
		t.Fatalf("foodtruck receipt: %v", err)
	}

	if withLogo.Row.Logo == nil || string(withLogo.Row.Logo.Bytes) != string(stored.image) {
		t.Errorf("the netflix row carries %v, want the stored logo", withLogo.Row.Logo)
	}
	if withoutLogo.Row.Logo != nil {
		t.Errorf("the foodtruck row carries a logo %v, want none", withoutLogo.Row.Logo)
	}
}
