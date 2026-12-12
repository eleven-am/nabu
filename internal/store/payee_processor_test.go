package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type storedAnswerOnly struct {
	name      string
	website   string
	processor string
}

func (f *logoFixture) keepRejectedAnswer(t *testing.T, user storetest.TestUser, payeeKey string, answer storedAnswerOnly) {
	t.Helper()
	kept, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)),
		store.PayeeIdentities.UpdateMany(
			store.PayeeIdentities.NameSource.Set(store.PayeeNamedByBank), store.PayeeIdentities.DescriptorCheckedAt.Set(f.env.Clock.Now()),
			store.PayeeIdentities.DescriptorName.Set(answer.name), store.PayeeIdentities.DescriptorWebsite.Set(answer.website),
			store.PayeeIdentities.DescriptorProcessor.Set(answer.processor), store.PayeeIdentities.DescriptorKind.Set("purchase"),
			store.PayeeIdentities.DescriptorConfidence.Set(9700), store.PayeeIdentities.DescriptorVerified.Set(true),
		))
	if err != nil || kept != 1 {
		t.Fatalf("keep rejected answer of %s: updated %d, err %v", payeeKey, kept, err)
	}
}

func TestAnAnswerTheOldProcessorRuleRejectedIsAskedOnceMoreAndAccepted(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	apple := descriptorapi.Merchant{ID: "provider-apple", Name: "Apple", Website: "https://apple.com", Category: "software"}
	descriptor.answer("APPLE.COM/BILL", descriptorapi.Result{Merchant: &apple, Processor: "Apple", Kind: "purchase", Confidence: .97, Verified: true})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "applecombill", description: "CARTE 15/09/26 APPLE.COM/BILL CB*9012"})
	f.identify(t, owner)
	f.keepRejectedAnswer(t, owner, "applecombill", storedAnswerOnly{name: "Apple", website: "https://apple.com", processor: "Apple"})
	f.configureDescriptorKey(t)

	f.identify(t, owner)

	if lookups := descriptor.lookedUp(); len(lookups) != 1 || lookups[0].Descriptor != "APPLE.COM/BILL" {
		t.Fatalf("lookups = %+v, want the payee rejected under the old rule asked once more", lookups)
	}
	if identity, _ := f.identityOf(t, owner, "applecombill"); identity.name != "Apple" || identity.nameSource != store.PayeeNamedByDescriptor {
		t.Fatalf("identity = %+v, want Apple named by the provider", identity)
	}
	if category, _ := f.providerCategoryOf(t, owner, "applecombill"); category != "software" {
		t.Fatalf("provider category = %q, want the answer's category", category)
	}
	f.env.Clock.Advance(time.Hour)
	f.identify(t, owner)
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups, want the accepted payee not asked again", descriptor.lookupCount())
	}
}

func TestAPayPalAnswerForAGenericPayPalLineStaysTheBankPayeeAndIsNotAskedAgain(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	paypal := descriptorapi.Merchant{ID: "provider-paypal", Name: "PayPal", Website: "https://paypal.com", Category: "financial_services"}
	descriptor.answer("Paypal *morelhenri4", descriptorapi.Result{Merchant: &paypal, Processor: "PayPal", Kind: "purchase", Confidence: .97, Verified: true})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addCardMerchants(t, owner, namedMerchant{key: "paypal", name: "Paypal *morelhenri4", description: "Paypal *morelhenri4"})

	f.identify(t, owner)

	if identity, _ := f.identityOf(t, owner, "paypal"); identity.nameSource != store.PayeeNamedByBank || identity.domain != "" {
		t.Fatalf("identity = %+v, want the generic PayPal payee kept as the bank's payee", identity)
	}
	if _, categorised := f.providerCategoryOf(t, owner, "paypal"); categorised {
		t.Fatalf("the generic PayPal payee took the processor's category")
	}
	f.env.Clock.Advance(time.Hour)
	f.identify(t, owner)
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups, want the rejected PayPal answer not asked again", descriptor.lookupCount())
	}
}

func TestThePayPalFamilyShowsTheProvidersPayPalSpelling(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	paypal := descriptorapi.Merchant{ID: "provider-paypal", Name: "PayPal", Website: "https://paypal.com"}
	descriptor.answer("Paypal *morelhenri4", descriptorapi.Result{Merchant: &paypal, Processor: "PayPal", Kind: "purchase", Confidence: .97, Verified: true})
	descriptor.answer("PayPal Europe S.a.r.l. et Cie", descriptorapi.Result{Merchant: &paypal, Kind: "purchase", Confidence: .97, Verified: true})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addCardMerchants(t, owner, namedMerchant{key: "paypal", name: "Paypal *morelhenri4", description: "Paypal *morelhenri4"})
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "paypaleurope", description: "PRLV SEPA PayPal Europe S.a.r.l. et Cie | 100000839206175 | 1052847390261 | RUM 7KDM4381TB92W"},
	)
	generic, debit := f.seriesWithMerchant(t, owner, "paypal"), f.seriesWithMerchant(t, owner, "paypaleurope")

	f.identify(t, owner)

	names := loadSeriesNames(t, generic, debit)
	if names[generic] != "PayPal" || names[debit] != "PayPal" {
		t.Fatalf("series names = %q and %q, want both spelled PayPal", names[generic], names[debit])
	}
	if name := f.payeeNames(t, owner)["Paypal *morelhenri4"]; name != "PayPal" {
		t.Fatalf("payee name = %q, want the provider's PayPal spelling", name)
	}
}

func TestRealPayPalHistoriesRegroupUnderTheMerchantThePayPalDescriptorNames(t *testing.T) {
	f := newPayeeFixture(t, newFakeDescriptor(t, nil))
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-09-02", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-10-02", amount: "5.00"},
		namedMerchant{name: "MARK PAYPAL PPPL", description: "PAYPAL *CLOUDFLARE      4029357733", bookedOn: "2026-11-02", amount: "5.00"},
		namedMerchant{name: "Paypal *paiement 4x", description: "Paypal *paiement 4x", bookedOn: "2026-03-31", amount: "42.10"},
		namedMerchant{description: "CARTE 23/09/26 PAYPAL *PAIEMENT 4X", bookedOn: "2026-09-24", amount: "42.10"},
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-10-23", amount: "42.10"},
		namedMerchant{name: "PAYPAL", description: "PAYPAL *PAIEMENT 4X     4089674122", bookedOn: "2026-11-23", amount: "42.10"},
	)

	keys := f.eventPayeeKeys(t, owner)

	if !keys["cloudflare"] || !keys["paiement4x"] || keys["markpaypalpppl"] || keys["paypal"] || len(keys) != 2 {
		t.Fatalf("event payees = %v, want only cloudflare and paiement4x", keys)
	}
}

func TestAReaskThatTimesOutIsAskedAgainOnlyAfterTheRecheckWindow(t *testing.T) {
	descriptor := newFakeDescriptor(t, map[string]descriptorapi.Merchant{"APPLE.COM/BILL": {ID: "provider-apple", Name: "Apple"}})
	descriptor.config.Timeout = 50 * time.Millisecond
	descriptor.answerSlowly(300 * time.Millisecond)
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "applecombill", description: "CARTE 15/09/26 APPLE.COM/BILL CB*9012"})
	f.identify(t, owner)
	f.keepRejectedAnswer(t, owner, "applecombill", storedAnswerOnly{name: "Apple", website: "https://apple.com", processor: "Apple"})
	f.configureDescriptorKey(t)

	for range 3 {
		_ = f.runLookup(owner)
		f.env.Clock.Advance(time.Hour)
	}
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups over three hourly scans after a timeout, want one", descriptor.lookupCount())
	}
	f.env.Clock.Advance(90 * 24 * time.Hour)
	_ = f.runLookup(owner)
	if descriptor.lookupCount() != 2 {
		t.Fatalf("%d lookups after the recheck window, want the payee asked again", descriptor.lookupCount())
	}
}

func TestAVerifiedAnswerWithoutAMerchantIDIsNotAskedEveryScan(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answer("APPLE.COM/BILL", descriptorapi.Result{Merchant: &descriptorapi.Merchant{Name: "iTunes Store"}, Processor: "Apple", Kind: "purchase", Confidence: .97, Verified: true})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner, namedMerchant{key: "applecombill", description: "CARTE 15/09/26 APPLE.COM/BILL CB*9012"})

	for range 3 {
		f.identify(t, owner)
		f.env.Clock.Advance(time.Hour)
	}
	if identity, _ := f.identityOf(t, owner, "applecombill"); identity.nameSource != store.PayeeNamedByBank {
		t.Fatalf("identity = %+v, want the unproven answer rejected", identity)
	}
	if descriptor.lookupCount() != 1 {
		t.Fatalf("%d lookups over three hourly scans, want the rejected answer asked once", descriptor.lookupCount())
	}
}
