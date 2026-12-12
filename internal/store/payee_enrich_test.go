package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func (f *logoFixture) guessWebsite(t *testing.T, user storetest.TestUser, payeeKey, domain string) {
	t.Helper()
	guessed, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.Domain.Set(domain), store.PayeeIdentities.DomainSource.Set(store.PayeeDomainSearch),
			store.PayeeIdentities.SearchCheckedAt.Set(f.env.Clock.Now())))
	if err != nil || guessed != 1 {
		t.Fatalf("guess website of %s: updated %d, err %v", payeeKey, guessed, err)
	}
}

func TestAPayeeNamedByTheProviderButNeverCheckedIsAskedOnceAndNeverAgain(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"AKWABBA": {ID: "provider-akwabba", Name: "Akwabba", Website: "https://akwabba.fr"},
	})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"})
	f.identify(t, owner)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)
	f.configureDescriptorKey(t)

	f.identify(t, owner)

	if lookups := descriptor.lookedUp(); len(lookups) != 1 || lookups[0].Descriptor != "AKWABBA" {
		t.Fatalf("lookups = %+v, want the provider-named, never-checked payee asked once", lookups)
	}
	if identity, _ := f.identityOf(t, owner, "akwabba"); !identity.descriptorCheckedAt.Valid || identity.name != "Akwabba" || identity.nameSource != store.PayeeNamedByDescriptor {
		t.Fatalf("identity after the lookup = %+v, want the provider's answer saved with its check", identity)
	}
	f.env.Clock.Advance(91 * 24 * time.Hour)
	f.identify(t, owner)
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups after the check was saved, want the accepted payee never asked again", descriptor.lookupCount())
	}
}

func TestBankFeesAreNeitherAskedNorSearchedAndLoseTheirGuessedWebsite(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "fraisboursoprotectmonoopt", description: "*FRAIS BOURSO PROTECT MONO + OPT"},
		namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"},
		namedMerchant{key: "swile", name: "Swile", description: "Swile"},
	)
	f.addCardMerchants(t, owner, namedMerchant{key: "fraisretarddepaiement", description: "FRAIS RETARD DE PAIEMENT"})
	f.identify(t, owner)
	f.guessWebsite(t, owner, "fraisboursoprotectmonoopt", "ffra.fr")
	f.nameByProvider(t, owner, "swile", providerNaming{name: "Swile", website: "swile.co", confidence: 9000, category: "shopping"})
	if err := f.setWebsite(t, owner, "akwabba", golem.InputValueOf("akwabba.fr")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	f.configureKeys(t)
	f.fake.autoMatch = true

	f.identify(t, owner)

	for _, lookup := range descriptor.lookedUp() {
		if strings.Contains(lookup.Descriptor, "FRAIS") {
			t.Errorf("a bank fee was sent to DescriptorAPI: %+v", lookup)
		}
	}
	for _, query := range f.fake.searchedFor() {
		if strings.Contains(strings.ToLower(query), "frais") {
			t.Errorf("a bank fee was searched on logo.dev: %q", query)
		}
	}
	if fee, _ := f.identityOf(t, owner, "fraisboursoprotectmonoopt"); fee.domain != "" || fee.domainSource != store.PayeeDomainNone {
		t.Errorf("fee identity = %+v, want its guessed website gone", fee)
	}
	if shop, _ := f.identityOf(t, owner, "akwabba"); shop.domain != "akwabba.fr" || shop.domainSource != store.PayeeDomainUser {
		t.Errorf("shop identity = %+v, want the website you set kept", shop)
	}
	if provided, _ := f.identityOf(t, owner, "swile"); provided.domain != "swile.co" || provided.domainSource != store.PayeeDomainDescriptor {
		t.Errorf("provider-named identity = %+v, want a provider website on a line that is no bank fee kept", provided)
	}
}

func TestFeesSharingAGuessedWebsiteNoLongerMergeIntoOnePayee(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	fees := map[string]string{
		"fraisboursoprotectmonoopt": "*FRAIS BOURSO PROTECT MONO + OPT",
		"fraisretarddepaiement":     "FRAIS RETARD DE PAIEMENT",
		"fraisderejetdeprelevement": "FRAIS DE REJET DE PRELEVEMENT",
	}
	f.addNamedMerchants(t, owner, namedMerchant{key: "fraisboursoprotectmonoopt", description: fees["fraisboursoprotectmonoopt"], bookedOn: "2026-10-01"})
	f.addCardMerchants(t, owner,
		namedMerchant{key: "fraisretarddepaiement", description: fees["fraisretarddepaiement"], bookedOn: "2026-11-01"},
		namedMerchant{key: "fraisderejetdeprelevement", description: fees["fraisderejetdeprelevement"], bookedOn: "2026-11-02"},
	)
	f.identify(t, owner)
	for key := range fees {
		f.guessWebsite(t, owner, key, "ffra.fr")
	}
	if _, err := store.MergePayeesByWebsite(context.Background(), f.env.System, owner.ID); err != nil {
		t.Fatalf("merge payees by website: %v", err)
	}
	if _, err := store.RegroupLedger(context.Background(), f.env.System, owner.ID); err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}
	if keys := f.eventPayeeKeys(t, owner); len(keys) != 1 {
		t.Fatalf("fee events before identification are filed under %v, want the guessed website to have merged them", keys)
	}

	f.identify(t, owner)

	if keys := f.eventPayeeKeys(t, owner); len(keys) != len(fees) {
		t.Fatalf("fee events are filed under %v, want each fee its own payee once the guessed website is gone", keys)
	}
}

func (f *logoFixture) eventPayeeKeys(t *testing.T, user storetest.TestUser) map[string]bool {
	t.Helper()
	rows, err := f.env.System.Events.FindMany(context.Background(), store.Events.Where(store.Events.UserID.Eq(user.ID)), store.Events.Select(store.Events.PayeeKey))
	if err != nil {
		t.Fatalf("read event payees: %v", err)
	}
	keys := map[string]bool{}
	for _, row := range rows {
		key, _ := golem.Value(row, store.Events.PayeeKey).Get()
		keys[key] = true
	}
	return keys
}

func TestAProviderNamedUncheckedPayeeWhoseLookupTimesOutKeepsItsNameAndIsAskedAgain(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{
		"AKWABBA": {ID: "provider-akwabba", Name: "Akwabba", Website: "https://akwabba.fr"},
	})
	descriptor.config.Timeout = 50 * time.Millisecond
	descriptor.answerSlowly(300 * time.Millisecond)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"})
	f.identify(t, owner)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)
	f.configureDescriptorKey(t)

	err := f.runLookup(owner)

	if err == nil || queue.Classify(err).Resolution != queue.ResolutionRetry {
		t.Fatalf("error = %v, want a retryable timeout", err)
	}
	if identity, _ := f.identityOf(t, owner, "akwabba"); identity.nameSource != store.PayeeNamedByDescriptor || identity.name != "Akwabba" ||
		identity.domain != "akwabba.fr" || identity.domainSource != store.PayeeDomainDescriptor || identity.descriptorCheckedAt.Valid {
		t.Fatalf("identity after a timeout = %+v, want its name and website kept and the check still due", identity)
	}
	descriptor.answerSlowly(0)
	f.identify(t, owner)
	if descriptor.lookupCount() != 2 {
		t.Fatalf("%d lookups, want the timed-out payee asked again on the next run", descriptor.lookupCount())
	}
	if identity, _ := f.identityOf(t, owner, "akwabba"); !identity.descriptorCheckedAt.Valid || identity.nameSource != store.PayeeNamedByDescriptor {
		t.Fatalf("identity after the retry = %+v, want the answer saved with its check", identity)
	}
}

func TestAProviderNamedUncheckedPayeeWhoseRealAnswerIsRejectedRevertsToTheBankName(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answer("AKWABBA", descriptorapi.Result{Merchant: &descriptorapi.Merchant{Name: "Somebody Else"}, Kind: "purchase", Confidence: .85})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"})
	f.identify(t, owner)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)
	f.configureDescriptorKey(t)

	f.identify(t, owner)

	if identity, _ := f.identityOf(t, owner, "akwabba"); identity.nameSource != store.PayeeNamedByBank || identity.domain != "" ||
		identity.domainSource != store.PayeeDomainNone || !identity.descriptorCheckedAt.Valid {
		t.Fatalf("identity after a rejected answer = %+v, want the bank name back, the provider website gone and the check saved", identity)
	}
}

func TestAProviderNamedUncheckedPayeeWhoseAnswerIsForAnotherDescriptorIsCheckedOnceAndKeepsItsName(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answerEchoing("AKWABBA", "SOMEWHERE ELSE", verifiedResult(descriptorapi.Merchant{ID: "provider-elsewhere", Name: "Somewhere Else"}))
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "akwabba", description: "CARTE 01/12/26 AKWABBA CB*9012"})
	f.identify(t, owner)
	f.nameByProvider(t, owner, "akwabba", provenAkwabba)
	f.configureDescriptorKey(t)

	f.identify(t, owner)

	if identity, _ := f.identityOf(t, owner, "akwabba"); identity.nameSource != store.PayeeNamedByDescriptor || identity.name != "Akwabba" ||
		identity.domain != "akwabba.fr" || !identity.descriptorCheckedAt.Valid {
		t.Fatalf("identity after an answer for another descriptor = %+v, want its name and website kept and the check saved", identity)
	}
	f.env.Clock.Advance(time.Hour)
	f.identify(t, owner)
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups, want the payee not sent again on the next scan", descriptor.lookupCount())
	}
}

func TestABankFeeNamedByTheProviderGetsItsBankNameBackButKeepsYourWebsite(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "fraisboursoprotectmonoopt", description: "*FRAIS BOURSO PROTECT MONO + OPT"})
	f.addCardMerchants(t, owner, namedMerchant{key: "fraisretarddepaiement", description: "FRAIS RETARD DE PAIEMENT"})
	f.identify(t, owner)
	ffra := providerNaming{name: "FFRA", website: "ffra.fr", verified: true, confidence: 9500, category: "sports"}
	f.nameByProvider(t, owner, "fraisretarddepaiement", ffra)
	f.nameByProvider(t, owner, "fraisboursoprotectmonoopt", ffra)
	if err := f.setWebsite(t, owner, "fraisboursoprotectmonoopt", golem.InputValueOf("boursorama.com")); err != nil {
		t.Fatalf("set website: %v", err)
	}

	f.identify(t, owner)

	if fee, _ := f.identityOf(t, owner, "fraisretarddepaiement"); fee.nameSource != store.PayeeNamedByBank || fee.name != "Frais Retard De Paiement" ||
		fee.domain != "" || fee.domainSource != store.PayeeDomainNone {
		t.Errorf("fee identity = %+v, want the bank name back and the provider website gone", fee)
	}
	if category, kept := f.providerCategoryOf(t, owner, "fraisretarddepaiement"); kept {
		t.Errorf("fee kept the provider category %q", category)
	}
	if fee, _ := f.identityOf(t, owner, "fraisboursoprotectmonoopt"); fee.nameSource != store.PayeeNamedByBank ||
		fee.domain != "boursorama.com" || fee.domainSource != store.PayeeDomainUser {
		t.Errorf("fee with your website = %+v, want the bank name back and your website kept", fee)
	}
}

func TestYourCategoryOnTheMergeTargetStaysWithAMemberWhenTheWebsiteMergeLapses(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	travel := fixture.categoryNamed(t, "Travel")
	fixture.payeeCategory(t, "anthropic", travel)
	fixture.mergeByWebsite(t)
	fixture.regroup(t)
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.category.Value != travel {
		t.Fatalf("Anthropic Ireland event while merged = %+v, want the category you set on Anthropic", event)
	}

	fixture.separateWebsites(t)

	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.category.Value != travel {
		t.Fatalf("Anthropic Ireland event = %+v, want the category you chose kept after the merge lapsed", event)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT")); event.category.Value != travel {
		t.Fatalf("Anthropic event = %+v, want your own category kept", event)
	}
}
