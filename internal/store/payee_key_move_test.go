package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type storedSeries struct {
	payeeKey string
	origin   store.RecurringOrigin
	status   store.RecurringStatus
	lastSeen string
}

func seriesRowsOf(t *testing.T, env *storetest.Env, user storetest.TestUser) []storedSeries {
	t.Helper()
	rows, err := env.System.RecurringSerieses.FindMany(context.Background(), store.RecurringSerieses.Where(store.RecurringSerieses.UserID.Eq(user.ID)),
		store.RecurringSerieses.Select(store.RecurringSerieses.PayeeKey, store.RecurringSerieses.Origin, store.RecurringSerieses.Status, store.RecurringSerieses.LastSeen))
	if err != nil {
		t.Fatalf("read series: %v", err)
	}
	series := make([]storedSeries, len(rows))
	for i, row := range rows {
		series[i].payeeKey, _ = golem.Value(row, store.RecurringSerieses.PayeeKey).Get()
		series[i].origin, _ = golem.Value(row, store.RecurringSerieses.Origin).Get()
		series[i].status, _ = golem.Value(row, store.RecurringSerieses.Status).Get()
		lastSeen, _ := golem.Value(row, store.RecurringSerieses.LastSeen).Get()
		series[i].lastSeen = lastSeen.String()
	}
	return series
}

func ruleCategoriesOf(t *testing.T, env *storetest.Env, user storetest.TestUser) map[string]golem.Null[golem.UUID] {
	t.Helper()
	rows, err := env.System.PayeeRules.FindMany(context.Background(), store.PayeeRules.Where(store.PayeeRules.UserID.Eq(user.ID)),
		store.PayeeRules.Select(store.PayeeRules.PayeeKey, store.PayeeRules.CategoryID))
	if err != nil {
		t.Fatalf("read payee rules: %v", err)
	}
	rules := map[string]golem.Null[golem.UUID]{}
	for _, row := range rows {
		key, _ := golem.Value(row, store.PayeeRules.PayeeKey).Get()
		category, _ := golem.Value(row, store.PayeeRules.CategoryID).Get()
		rules[key] = golem.Null[golem.UUID]{Value: category, Valid: category != golem.UUID{}}
	}
	return rules
}

func (f *logoFixture) rekeyEvents(t *testing.T, user storetest.TestUser, from, to string) {
	t.Helper()
	moved, err := f.env.System.Events.UpdateMany(context.Background(),
		store.Events.UserID.Eq(user.ID).And(store.Events.PayeeKey.Compare(golem.DefaultComparison()).Eq(from)),
		store.Events.UpdateMany(store.Events.PayeeKey.Set(to)))
	if err != nil || moved == 0 {
		t.Fatalf("rekey events %s to %s: moved %d, err %v", from, to, moved, err)
	}
}

func TestYourRulesAndSeriesFollowAPayeeWhoseKeyChanged(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-08-24", amount: "42.10"},
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-09-23", amount: "42.10"},
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-10-23", amount: "42.10"},
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-11-23", amount: "42.10"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-08-03", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-09-02", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-10-02", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-11-02", amount: "5.00"},
	)
	ctx, system := context.Background(), f.env.System
	f.rekeyEvents(t, owner, "paiement4x", "paypal")
	f.rekeyEvents(t, owner, "cloudflare", "markpaypalpppl")
	if _, err := system.RecurringSerieses.DeleteMany(ctx, store.RecurringSerieses.UserID.Eq(owner.ID)); err != nil {
		t.Fatalf("clear detected series: %v", err)
	}
	anchor, _ := golem.ParseDate("2026-09-23")
	payInFour, _ := golem.ParseDecimal("42.10")
	cloudflareAnchor, _ := golem.ParseDate("2026-09-02")
	cloudflare, _ := golem.ParseDecimal("5.00")
	for _, series := range []store.RecurringSeriesCreateInput{
		store.RecurringSerieses.Create(store.RecurringSerieses.UserID.Create(owner.ID), store.RecurringSerieses.PayeeKey.Create("paypal"),
			store.RecurringSerieses.Currency.Create("EUR"), store.RecurringSerieses.Amount.Create(payInFour), store.RecurringSerieses.Frequency.Create(store.RecurringMonthly),
			store.RecurringSerieses.Origin.Create(store.RecurringUser), store.RecurringSerieses.LastSeen.Create(anchor), store.RecurringSerieses.Occurrences.Create(2),
			store.RecurringSerieses.AnchorOn.Create(anchor), store.RecurringSerieses.AnchorAmount.Create(payInFour)),
		store.RecurringSerieses.Create(store.RecurringSerieses.UserID.Create(owner.ID), store.RecurringSerieses.PayeeKey.Create("markpaypalpppl"),
			store.RecurringSerieses.Currency.Create("EUR"), store.RecurringSerieses.Amount.Create(cloudflare), store.RecurringSerieses.Frequency.Create(store.RecurringMonthly),
			store.RecurringSerieses.Origin.Create(store.RecurringDetected), store.RecurringSerieses.Status.Create(store.RecurringDismissed),
			store.RecurringSerieses.LastSeen.Create(cloudflareAnchor), store.RecurringSerieses.Occurrences.Create(2),
			store.RecurringSerieses.AnchorOn.Create(cloudflareAnchor), store.RecurringSerieses.AnchorAmount.Create(cloudflare)),
	} {
		if _, err := system.RecurringSerieses.Create(ctx, series); err != nil {
			t.Fatalf("create series: %v", err)
		}
	}
	category, err := system.Categories.Create(ctx, store.Categories.Create(
		store.Categories.UserID.Create(owner.ID), store.Categories.Name.Create("Pay in 4"), store.Categories.Color.Create(store.ColorAsh)),
		store.Categories.Select(store.Categories.ID))
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	categoryID, _ := golem.Value(category, store.Categories.ID).Get()
	if _, err := system.PayeeRules.Create(ctx, store.PayeeRules.Create(store.PayeeRules.UserID.Create(owner.ID),
		store.PayeeRules.PayeeKey.Create("paypal"), store.PayeeRules.CategoryID.Create(categoryID))); err != nil {
		t.Fatalf("create category rule: %v", err)
	}

	regroupAtStartup(t, f.env)

	rules := ruleCategoriesOf(t, f.env, owner)
	if _, stale := rules["paypal"]; stale || rules["paiement4x"].Value != categoryID {
		t.Errorf("payee rules = %v, want the category rule moved from paypal to paiement4x", rules)
	}
	var marked, dismissed int
	for _, series := range seriesRowsOf(t, f.env, owner) {
		switch {
		case series.payeeKey == "paiement4x" && series.origin == store.RecurringUser:
			marked++
			if series.lastSeen != "2026-11-23" {
				t.Errorf("marked series last seen %s, want it following its payments to 2026-11-23", series.lastSeen)
			}
		case series.payeeKey == "cloudflare" && series.status == store.RecurringDismissed:
			dismissed++
		case series.payeeKey == "paiement4x" || series.payeeKey == "cloudflare":
			t.Errorf("unexpected series %+v beside the followed ones", series)
		default:
			t.Errorf("series %+v left on an old payee key", series)
		}
	}
	if marked != 1 || dismissed != 1 {
		t.Fatalf("marked %d and dismissed %d series followed, want one of each", marked, dismissed)
	}
}

func TestMergingTwoPayeesLinesLeavesEachPayeesSettingsWhereTheyAre(t *testing.T) {
	for _, ruled := range []string{"akwabba", "lidl"} {
		t.Run(ruled, func(t *testing.T) {
			fixture := newLedgerFixture(t, "alice")
			fixture.bankSends(t, fixture.current,
				ledgerLine("A", "2026-12-01", "12.00", "DBIT", "", "CARTE 01/12/26 AKWABBA"),
				ledgerLine("B", "2026-12-02", "12.00", "DBIT", "", "CARTE 02/12/26 LIDL"),
			)
			fixture.regroup(t)
			ctx, system := context.Background(), fixture.env.System
			category, err := system.Categories.Create(ctx, store.Categories.Create(
				store.Categories.UserID.Create(fixture.user.ID), store.Categories.Name.Create("Restaurants"), store.Categories.Color.Create(store.ColorAsh)),
				store.Categories.Select(store.Categories.ID))
			if err != nil {
				t.Fatalf("create category: %v", err)
			}
			categoryID, _ := golem.Value(category, store.Categories.ID).Get()
			if _, err := system.PayeeRules.Create(ctx, store.PayeeRules.Create(store.PayeeRules.UserID.Create(fixture.user.ID),
				store.PayeeRules.PayeeKey.Create(ruled), store.PayeeRules.CategoryID.Create(categoryID))); err != nil {
				t.Fatalf("create category rule: %v", err)
			}
			akwabba, lidl := fixture.recordID(t, fixture.current, "A"), fixture.recordID(t, fixture.current, "B")

			correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: lidl, OtherRecordID: akwabba})
			regroupAtStartup(t, fixture.env)

			rules := ruleCategoriesOf(t, fixture.env, fixture.user)
			if len(rules) != 1 || rules[ruled].Value != categoryID {
				t.Fatalf("payee rules = %v, want the category rule to stay on %s after merging the lines", rules, ruled)
			}
		})
	}
}

func regroupAtStartup(t *testing.T, env *storetest.Env) {
	t.Helper()
	if _, _, err := store.RegroupEveryUser(context.Background(), env.System); err != nil {
		t.Fatalf("startup regroup: %v", err)
	}
}

func (f *logoFixture) setUserWebsite(t *testing.T, user storetest.TestUser, payeeKey, domain string) {
	t.Helper()
	setUserWebsite(t, f.env, user, payeeKey, domain)
}

func setUserWebsite(t *testing.T, env *storetest.Env, user storetest.TestUser, payeeKey, domain string) {
	t.Helper()
	_, err := env.System.PayeeIdentities.Upsert(context.Background(), store.PayeeIdentities.UserID_PayeeKey.Value(user.ID, payeeKey),
		store.PayeeIdentities.Create(store.PayeeIdentities.UserID.Create(user.ID), store.PayeeIdentities.PayeeKey.Create(payeeKey),
			store.PayeeIdentities.DisplayName.Create(payeeKey), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
			store.PayeeIdentities.Domain.Create(domain), store.PayeeIdentities.DomainSource.Create(store.PayeeDomainUser)),
		store.PayeeIdentities.Update(store.PayeeIdentities.Domain.Set(domain), store.PayeeIdentities.DomainSource.Set(store.PayeeDomainUser)))
	if err != nil {
		t.Fatalf("set website of %s: %v", payeeKey, err)
	}
}

func cloudflareMovedFromItsPayPalKey(t *testing.T) (*logoFixture, storetest.TestUser) {
	t.Helper()
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-10-02", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-11-02", amount: "5.00"},
	)
	f.rekeyEvents(t, owner, "cloudflare", "markpaypalpppl")
	return f, owner
}

func TestKeepingAPayeeApartFollowsItsKeyChange(t *testing.T) {
	f, owner := cloudflareMovedFromItsPayPalKey(t)
	if _, err := f.env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(store.PayeeRules.UserID.Create(owner.ID),
		store.PayeeRules.PayeeKey.Create("markpaypalpppl"), store.PayeeRules.SameAs.Create("markpaypalpppl"), store.PayeeRules.SameAsSource.Create(store.AliasUser))); err != nil {
		t.Fatalf("keep apart: %v", err)
	}

	regroupAtStartup(t, f.env)

	rows, err := f.env.System.PayeeRules.FindMany(context.Background(), store.PayeeRules.Where(store.PayeeRules.UserID.Eq(owner.ID)),
		store.PayeeRules.Select(store.PayeeRules.PayeeKey, store.PayeeRules.SameAs, store.PayeeRules.SameAsSource))
	if err != nil || len(rows) != 1 {
		t.Fatalf("payee rules: %d rows, %v; want the one kept-apart rule", len(rows), err)
	}
	key, _ := golem.Value(rows[0], store.PayeeRules.PayeeKey).Get()
	sameAs, _ := golem.Value(rows[0], store.PayeeRules.SameAs).Get()
	source, _ := golem.Value(rows[0], store.PayeeRules.SameAsSource).Get()
	if key != "cloudflare" || sameAs != "cloudflare" || source != store.AliasUser {
		t.Fatalf("rule = {%s, sameAs %s, %s}, want cloudflare kept apart by you", key, sameAs, source)
	}
}

func TestYourWebsiteFollowsAPayeeKeyChangeUnlessTheNewKeyHasItsOwn(t *testing.T) {
	for _, tc := range []struct {
		name          string
		newKeyWebsite string
		wantNew       string
		wantOld       string
	}{
		{"moves to the new key", "", "cloudflare.com", ""},
		{"leaves both when the new key has your own website", "cloudflare.net", "cloudflare.net", "cloudflare.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, owner := cloudflareMovedFromItsPayPalKey(t)
			f.setUserWebsite(t, owner, "markpaypalpppl", "cloudflare.com")
			if tc.newKeyWebsite != "" {
				f.setUserWebsite(t, owner, "cloudflare", tc.newKeyWebsite)
			}

			regroupAtStartup(t, f.env)

			moved, _ := f.identityOf(t, owner, "cloudflare")
			if moved.domain != tc.wantNew || moved.domainSource != store.PayeeDomainUser {
				t.Errorf("cloudflare website = %q (%s), want your %q", moved.domain, moved.domainSource, tc.wantNew)
			}
			if old, _ := f.identityOf(t, owner, "markpaypalpppl"); old.domain != tc.wantOld {
				t.Errorf("old key website = %q, want %q", old.domain, tc.wantOld)
			}
		})
	}
}

func TestUndoingASamePayeeLeavesTheWebsiteOfItsTarget(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("A", "2026-12-01", "12.00", "DBIT", "", "CARTE 01/12/26 AKWABBA"),
		ledgerLine("B", "2026-12-02", "30.00", "DBIT", "", "CARTE 02/12/26 LIDL"),
	)
	fixture.regroup(t)
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: "akwabba", SameAs: "lidl"})
	setUserWebsite(t, fixture.env, fixture.user, "lidl", "lidl.fr")

	correct(t, fixture, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: "akwabba"})

	var identity struct{ domain string }
	row, found, err := fixture.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(fixture.user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq("lidl"))),
		store.PayeeIdentities.Select(store.PayeeIdentities.Domain))
	if err != nil || !found {
		t.Fatalf("read lidl identity: found %t, %v", found, err)
	}
	identity.domain, _ = golem.Value(row, store.PayeeIdentities.Domain).Get()
	if identity.domain != "lidl.fr" {
		t.Fatalf("lidl website = %q after undoing the same-payee correction, want your website left on lidl", identity.domain)
	}
}

func (f *logoFixture) rekeyEventsDescribed(t *testing.T, user storetest.TestUser, prefix, to string) {
	t.Helper()
	moved, err := f.env.System.Events.UpdateMany(context.Background(),
		store.Events.UserID.Eq(user.ID).And(store.Events.Description.StartsWith(prefix)),
		store.Events.UpdateMany(store.Events.PayeeKey.Set(to)))
	if err != nil || moved == 0 {
		t.Fatalf("rekey events %q to %s: moved %d, err %v", prefix, to, moved, err)
	}
}

func (f *logoFixture) answeredBefore(t *testing.T, user storetest.TestUser, payeeKey string, naming providerNaming, checkedAt time.Time) {
	t.Helper()
	setUserWebsite(t, f.env, user, payeeKey, "")
	f.nameByProvider(t, user, payeeKey, naming)
	if _, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.DescriptorCheckedAt.Set(checkedAt))); err != nil {
		t.Fatalf("check %s: %v", payeeKey, err)
	}
}

func eventCategoryKeys(t *testing.T, env *storetest.Env, user storetest.TestUser, payeeKey string) []string {
	t.Helper()
	ctx := context.Background()
	builtins, err := env.System.Categories.FindMany(ctx, store.Categories.Where(store.Categories.UserID.Eq(user.ID)),
		store.Categories.Select(store.Categories.ID, store.Categories.BuiltinKey))
	if err != nil {
		t.Fatalf("read categories: %v", err)
	}
	keyOf := map[golem.UUID]string{}
	for _, row := range builtins {
		id, _ := golem.Value(row, store.Categories.ID).Get()
		keyOf[id], _ = golem.Value(row, store.Categories.BuiltinKey).Get()
	}
	rows, err := env.System.Events.FindMany(ctx,
		store.Events.Where(store.Events.UserID.Eq(user.ID).And(store.Events.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.Events.Select(store.Events.CategoryID))
	if err != nil {
		t.Fatalf("read events of %s: %v", payeeKey, err)
	}
	keys := make([]string, len(rows))
	for i, row := range rows {
		category, _ := golem.Value(row, store.Events.CategoryID).Get()
		keys[i] = keyOf[category]
	}
	return keys
}

const (
	paypalEuropeCi  = "PRLV SEPA PayPal (Europe) S.a r.l. et Ci | 1093715280463 PAYPAL | IDFSDD260224030108KMW4FR29074615832 | RUM 7KDM4381TB92W"
	paypalEuropeCie = "PRLV SEPA PayPal Europe S.a.r.l. et Cie | 100000839206175 | 1052847390261 | RUM 7KDM4381TB92W"
)

func TestTheProvidersAnswerFollowsAPayeeKeyChangeAndKeepsItsCategory(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{description: paypalEuropeCie, bookedOn: "2026-10-05", amount: "42.10"},
		namedMerchant{description: paypalEuropeCie, bookedOn: "2026-11-05", amount: "42.10"},
	)
	f.rekeyEvents(t, owner, "paypaleurope", "paypaleuropesarletcie")
	f.answeredBefore(t, owner, "paypaleuropesarletcie", providerNaming{name: "PayPal", website: "paypal.com", verified: true, confidence: 9700, category: "transfers"}, f.env.Clock.Now())

	regroupAtStartup(t, f.env)

	if identity, _ := f.identityOf(t, owner, "paypaleurope"); identity.name != "PayPal" || identity.nameSource != store.PayeeNamedByDescriptor || identity.domain != "paypal.com" {
		t.Fatalf("paypaleurope identity = %+v, want the provider's PayPal answer moved over", identity)
	}
	if category, _ := f.providerCategoryOf(t, owner, "paypaleurope"); category != "transfers" {
		t.Fatalf("provider category = %q, want transfers", category)
	}
	for _, key := range eventCategoryKeys(t, f.env, owner, "paypaleurope") {
		if key != "transfers" {
			t.Fatalf("event categories = %v, want every PayPal Europe payment kept in Transfers", eventCategoryKeys(t, f.env, owner, "paypaleurope"))
		}
	}
}

func TestTwoOldKeysMergingIntoOneTakeTheLatestAcceptedAnswer(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{description: paypalEuropeCi, bookedOn: "2026-10-05", amount: "42.10"},
		namedMerchant{description: paypalEuropeCie, bookedOn: "2026-11-05", amount: "42.10"},
	)
	f.rekeyEventsDescribed(t, owner, "PRLV SEPA PayPal (Europe)", "paypaleuropesarletci")
	f.rekeyEventsDescribed(t, owner, "PRLV SEPA PayPal Europe", "paypaleuropesarletcie")
	now := f.env.Clock.Now()
	f.answeredBefore(t, owner, "paypaleuropesarletci", providerNaming{name: "PayPal Europe", website: "paypal.eu", verified: true, confidence: 9700, category: "shopping"}, now.Add(-time.Hour))
	f.answeredBefore(t, owner, "paypaleuropesarletcie", providerNaming{name: "PayPal", website: "paypal.com", verified: true, confidence: 9700, category: "transfers"}, now)

	regroupAtStartup(t, f.env)

	if identity, _ := f.identityOf(t, owner, "paypaleurope"); identity.name != "PayPal" || identity.domain != "paypal.com" {
		t.Fatalf("paypaleurope identity = %+v, want the most recently checked accepted answer", identity)
	}
	if category, _ := f.providerCategoryOf(t, owner, "paypaleurope"); category != "transfers" {
		t.Fatalf("provider category = %q, want the latest answer's transfers", category)
	}
}

func TestAnIdentityTheNewKeyAlreadyHasIsKept(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{description: paypalEuropeCie, bookedOn: "2026-11-05", amount: "42.10"})
	f.rekeyEvents(t, owner, "paypaleurope", "paypaleuropesarletcie")
	now := f.env.Clock.Now()
	f.answeredBefore(t, owner, "paypaleuropesarletcie", providerNaming{name: "PayPal Old", website: "paypal.eu", verified: true, confidence: 9700, category: "shopping"}, now)
	f.answeredBefore(t, owner, "paypaleurope", providerNaming{name: "PayPal", website: "paypal.com", verified: true, confidence: 9700, category: "transfers"}, now.Add(-time.Hour))

	regroupAtStartup(t, f.env)

	if identity, _ := f.identityOf(t, owner, "paypaleurope"); identity.name != "PayPal" || identity.domain != "paypal.com" {
		t.Fatalf("paypaleurope identity = %+v, want its own identity kept", identity)
	}
}

func TestAnIdentityTheNewKeyGainsBeforeTheMoveIsKeptAndTheRegroupGoesOn(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	now := f.env.Clock.Now()
	f.answeredBefore(t, owner, "paypaleuropesarletcie", providerNaming{name: "PayPal Old", website: "paypal.eu", verified: true, confidence: 9700, category: "shopping"}, now)
	f.answeredBefore(t, owner, "paypaleurope", providerNaming{name: "PayPal", website: "paypal.com", verified: true, confidence: 9700, category: "transfers"}, now)

	moved, err := store.MovePayeeIdentityNow(context.Background(), f.env.System, owner.ID, "paypaleuropesarletcie", "paypaleurope")

	if err != nil || moved {
		t.Fatalf("move = %t, %v; want the new key's own identity kept without an error", moved, err)
	}
	if identity, _ := f.identityOf(t, owner, "paypaleurope"); identity.name != "PayPal" || identity.domain != "paypal.com" {
		t.Fatalf("paypaleurope identity = %+v, want its own identity kept", identity)
	}
}
