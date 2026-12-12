package store_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/observe"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestRejectedDescriptorRefundKindLeavesMoneyInAsIncome(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answer("PROCESSOR *SHOP", descriptorapi.Result{Merchant: &descriptorapi.Merchant{Name: "Refund Corp"}, Kind: "refund", Confidence: .9})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "shop", description: "CARTE 01/12/26 PROCESSOR *SHOP"},
		namedMerchant{key: "shop", description: "CARTE 05/12/26 PROCESSOR *SHOP", bookedOn: "2026-12-05", direction: "CRDT", amount: "50.00"},
	)
	f.identify(t, owner)

	if identity, _ := f.identityOf(t, owner, "shop"); identity.nameSource != store.PayeeNamedByBank {
		t.Fatalf("identity = %+v, want the unproven answer rejected", identity)
	}
	if kinds := creditKinds(t, f.env, owner, "shop"); len(kinds) != 1 || kinds[0] != store.EventIncome {
		t.Fatalf("money in from the payee = %v, want income because the refund kind came from a rejected answer", kinds)
	}
}

func creditKinds(t *testing.T, env *storetest.Env, user storetest.TestUser, payeeKey string) []store.EventKind {
	t.Helper()
	rows, err := env.System.Events.FindMany(context.Background(),
		store.Events.Where(store.Events.UserID.Eq(user.ID).And(store.Events.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)).And(store.Events.Direction.Eq(store.DirectionCredit))),
		store.Events.Select(store.Events.Kind))
	if err != nil {
		t.Fatalf("read events: %v", err)
	}
	kinds := make([]store.EventKind, len(rows))
	for i, row := range rows {
		kinds[i], _ = golem.Value(row, store.Events.Kind).Get()
	}
	return kinds
}

func (f ledgerFixture) providerNamedPayee(t *testing.T, payeeKey, merchant, domain string) {
	t.Helper()
	_, err := f.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(f.user.ID),
		store.PayeeIdentities.PayeeKey.Create(payeeKey),
		store.PayeeIdentities.DisplayName.Create(merchant),
		store.PayeeIdentities.NameSource.Create(store.PayeeNamedByDescriptor),
		store.PayeeIdentities.Domain.Create(domain),
		store.PayeeIdentities.DomainSource.Create(store.PayeeDomainDescriptor),
	))
	if err != nil {
		t.Fatalf("create payee identity %s: %v", payeeKey, err)
	}
}

func TestUberAndUberEatsOnOneWebsiteStaySeparatePayees(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("RIDE", "2026-09-01", "12.00", "DBIT", "UBER", "CARTE 01/09/26 UBER"),
		ledgerLine("MEAL", "2026-11-05", "25.00", "DBIT", "UBER EATS", "CARTE 05/11/26 UBER EATS"),
	)
	fixture.providerNamedPayee(t, "uber", "Uber", "uber.com")
	fixture.providerNamedPayee(t, "ubereats", "Uber Eats", "www.uber.com")

	if written := fixture.mergeByWebsite(t); written != 0 {
		t.Fatalf("Uber and Uber Eats were merged %d times, want them kept apart", written)
	}
}

func (f ledgerFixture) separateWebsites(t *testing.T) {
	t.Helper()
	_, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		golem.And(store.PayeeIdentities.UserID.Eq(f.user.ID), store.PayeeIdentities.PayeeKey.Eq("anthropicireland")),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.Domain.Set("claude.ai")))
	if err != nil {
		t.Fatalf("change website: %v", err)
	}
	f.mergeByWebsite(t)
	f.regroup(t)
}

func TestACategoryAdoptedThroughAWebsiteMergeGoesWhenTheMergeLapses(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	travel := fixture.categoryNamed(t, "Travel")
	fixture.payeeCategory(t, "anthropicireland", travel)
	fixture.mergeByWebsite(t)
	fixture.regroup(t)
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT")); event.category.Value != travel {
		t.Fatalf("Anthropic event while merged = %+v, want the category of Anthropic Ireland", event)
	}

	fixture.separateWebsites(t)

	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT")); event.category.Value == travel {
		t.Fatalf("Anthropic event = %+v, want the category it only had through Anthropic Ireland gone", event)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.category.Value != travel {
		t.Fatalf("Anthropic Ireland event = %+v, want its own category back", event)
	}
}

func TestYourOwnCategoryOnTheMergeTargetSurvivesTheMergeLapsing(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	software := fixture.categoryNamed(t, "Travel")
	fixture.payeeCategory(t, "anthropic", software)
	fixture.mergeByWebsite(t)

	fixture.separateWebsites(t)

	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT")); event.category.Value != software {
		t.Fatalf("Anthropic event = %+v, want your own category kept", event)
	}
}

func TestACategoryYouClearedOnTheMergeTargetIsNotRefilledByAWebsiteMerge(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.regroup(t)
	travel := fixture.categoryNamed(t, "Travel")
	fixture.payeeCategory(t, "anthropic", travel)
	if _, err := store.Mutate(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeReadWrite), store.ResetCategory, store.ResetCategoryArgs{Scope: payeeScope("anthropic")}); err != nil {
		t.Fatalf("clear category: %v", err)
	}
	fixture.payeeCategory(t, "anthropicireland", travel)

	fixture.mergeByWebsite(t)
	fixture.regroup(t)

	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT")); event.category.Valid && event.category.Value == travel {
		t.Fatalf("Anthropic event = %+v, want the category you cleared to stay cleared", event)
	}
}

type modelReadCounter struct {
	model golem.ModelID
	reads atomic.Int64
}

func (c *modelReadCounter) ObserveGolem(_ context.Context, observation observe.Observation) {
	if observation.Kind() == observe.KindRead && observation.Phase() == observe.PhaseFinish && observation.ModelID() == c.model {
		c.reads.Add(1)
	}
}

func TestAnIdlePayeeRunWithoutProvidersDoesNotRegroupTheLedger(t *testing.T) {
	corrections := &modelReadCounter{model: store.GolemGeneratedCorrectionDescriptor.Metadata().ModelID()}
	f := newPayeeFixture(t, newFakeDescriptor(t, nil), storetest.WithObserver(corrections))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "cornershop", name: "Corner Shop"})
	f.identify(t, owner)

	before := corrections.reads.Load()
	f.identify(t, owner)

	if reads := corrections.reads.Load() - before; reads != 0 {
		t.Fatalf("an idle identification read corrections %d times, want no regroup", reads)
	}
}

func TestOnlyCardAndDirectDebitDescriptorsReachDescriptorAPIAndWithoutReferences(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "xyz", name: "XYZ SARL", description: "VIR SEPA XYZ SARL FACTURE 2026-1187 REF 99812"},
		namedMerchant{key: "akwabba", description: "CARTE 03/12/26 AKWABBA CB*9012"},
		namedMerchant{key: "freemobile", description: "PRLV SEPA FREE MOBILE ECH/031226 ID EMETTEUR/FR12ZZZ123456 MDT/FMM1234567 REF/0099887766"},
	)
	f.identify(t, owner)

	got := map[string]bool{}
	for _, lookup := range descriptor.lookedUp() {
		got[lookup.Descriptor] = true
	}
	if len(got) != 2 || !got["AKWABBA"] || !got["FREE MOBILE"] {
		t.Fatalf("descriptors sent = %v, want only the card and direct debit merchant names", got)
	}
}

type providerNaming struct {
	name       string
	website    string
	verified   bool
	confidence int32
	category   string
}

func (f *logoFixture) nameByProvider(t *testing.T, user storetest.TestUser, payeeKey string, naming providerNaming) {
	t.Helper()
	_, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)),
		store.PayeeIdentities.UpdateMany(
			store.PayeeIdentities.DisplayName.Set(naming.name), store.PayeeIdentities.NameSource.Set(store.PayeeNamedByDescriptor),
			store.PayeeIdentities.DescriptorName.Set(naming.name), store.PayeeIdentities.DescriptorWebsite.Set(naming.website),
			store.PayeeIdentities.DescriptorNormalized.Set(payeeKey), store.PayeeIdentities.DescriptorKind.Set("purchase"),
			store.PayeeIdentities.DescriptorConfidence.Set(naming.confidence), store.PayeeIdentities.DescriptorVerified.Set(naming.verified),
			store.PayeeIdentities.DescriptorCategory.Set(naming.category),
			store.PayeeIdentities.Domain.Set(naming.website), store.PayeeIdentities.DomainSource.Set(store.PayeeDomainDescriptor),
		))
	if err != nil {
		t.Fatalf("name %s by provider: %v", payeeKey, err)
	}
}

func (f *logoFixture) providerCategoryOf(t *testing.T, user storetest.TestUser, payeeKey string) (string, bool) {
	t.Helper()
	row, found, err := f.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.PayeeIdentities.Select(store.PayeeIdentities.DescriptorCategory))
	if err != nil || !found {
		t.Fatalf("read provider category of %s: found=%t err=%v", payeeKey, found, err)
	}
	return golem.Value(row, store.PayeeIdentities.DescriptorCategory).Get()
}

var (
	echoedShop    = providerNaming{name: "Acme Retail Group", website: "acme-retail.com", confidence: 9000, category: "shopping"}
	provenAkwabba = providerNaming{name: "Akwabba", website: "akwabba.fr", confidence: 9000, category: "food_and_drink"}
)

func shopAndAkwabba(t *testing.T, f *logoFixture) storetest.TestUser {
	t.Helper()
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "shop", description: "CARTE 01/12/26 PROCESSOR *SHOP"},
		namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"},
	)
	f.identify(t, owner)
	f.nameByProvider(t, owner, "shop", echoedShop)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)
	return owner
}

func TestAProviderNameOnlyEchoingTheStatementIsRevertedToTheBankName(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := shopAndAkwabba(t, f)

	f.identify(t, owner)

	if shop, _ := f.identityOf(t, owner, "shop"); shop.nameSource != store.PayeeNamedByBank || shop.name != "Shop" || shop.domain != "" || shop.domainSource != store.PayeeDomainNone {
		t.Fatalf("echoed payee = %+v, want the bank name back and the provider website gone", shop)
	}
	if category, kept := f.providerCategoryOf(t, owner, "shop"); kept {
		t.Fatalf("echoed payee kept the provider category %q", category)
	}
	if akwabba, _ := f.identityOf(t, owner, "akwabba"); akwabba.nameSource != store.PayeeNamedByDescriptor || akwabba.name != "Akwabba" || akwabba.domain != "akwabba.fr" {
		t.Fatalf("proven payee = %+v, want its provider name kept", akwabba)
	}
	if category, kept := f.providerCategoryOf(t, owner, "akwabba"); !kept || category != provenAkwabba.category {
		t.Fatalf("proven payee category = %q, %t; want it kept", category, kept)
	}
	if names := f.payeeNames(t, owner); names["CARTE 01/12/26 PROCESSOR *SHOP"] != "Shop" {
		t.Fatalf("payee names = %v, want the ledger regrouped under the bank name", names)
	}
}

func TestRevertingAProviderNameKeepsTheWebsiteYouSet(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := shopAndAkwabba(t, f)
	if err := f.setWebsite(t, owner, "shop", golem.InputValueOf("myshop.fr")); err != nil {
		t.Fatalf("set website: %v", err)
	}

	f.identify(t, owner)

	if shop, _ := f.identityOf(t, owner, "shop"); shop.nameSource != store.PayeeNamedByBank || shop.domain != "myshop.fr" || shop.domainSource != store.PayeeDomainUser {
		t.Fatalf("echoed payee = %+v, want the bank name back and your website kept", shop)
	}
}

func TestAnIdleRunWhoseProviderNamesStillHoldDoesNotRegroupTheLedger(t *testing.T) {
	corrections := &modelReadCounter{model: store.GolemGeneratedCorrectionDescriptor.Metadata().ModelID()}
	f := newPayeeFixture(t, newFakeDescriptor(t, nil), storetest.WithObserver(corrections))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"})
	f.identify(t, owner)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)

	before := corrections.reads.Load()
	f.identify(t, owner)

	if reads := corrections.reads.Load() - before; reads != 0 {
		t.Fatalf("an idle identification read corrections %d times, want no regroup", reads)
	}
	if akwabba, _ := f.identityOf(t, owner, "akwabba"); akwabba.nameSource != store.PayeeNamedByDescriptor {
		t.Fatalf("proven payee = %+v, want its provider name kept", akwabba)
	}
}
