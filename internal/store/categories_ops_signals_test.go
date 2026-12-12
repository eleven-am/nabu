package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestAnAcceptedDescriptorAnswerStoresItsCategoryAndProcessorOnTheIdentity(t *testing.T) {
	descriptor := newFakeDescriptor(t, nil)
	descriptor.answer("PAYPAL *NETFLIX", descriptorapi.Result{Normalized: "NETFLIX", Processor: "PayPal", Kind: "purchase", Confidence: .95, Verified: true,
		Merchant: &descriptorapi.Merchant{ID: "mer_1", Name: "Netflix", Website: "https://www.netflix.com", Category: "subscriptions_and_streaming", Subcategory: "video_streaming", MCC: "4899"}})
	descriptor.answer("PROCESSOR *NOBODY", descriptorapi.Result{Normalized: "NOBODY", Processor: "Square", Kind: "purchase", Confidence: 0,
		Merchant: &descriptorapi.Merchant{Name: "Nobody", Category: "shopping"}})
	f := newPayeeFixture(t, descriptor)
	owner := f.addOwner(t)
	f.configureDescriptorKey(t)
	f.addNamedMerchants(t, owner,
		namedMerchant{key: "paypalnetflix", description: "CARTE 01/12/26 PAYPAL *NETFLIX"},
		namedMerchant{key: "nobody", description: "CARTE 01/12/26 PROCESSOR *NOBODY"},
	)
	f.identify(t, owner)

	if got := f.providerSignalsOf(t, owner, "netflix"); got != [3]string{"PayPal", "subscriptions_and_streaming", "video_streaming"} {
		t.Errorf("accepted answer stored %q, want the processor, category and subcategory", got)
	}
	if got := f.descriptorMerchantCodeOf(t, owner, "netflix"); got != "4899" {
		t.Errorf("accepted answer stored merchant code %q, want 4899", got)
	}
	if got := f.providerSignalsOf(t, owner, "nobody"); got != [3]string{"Square", "", ""} {
		t.Errorf("rejected answer stored %q, want the processor only", got)
	}
}

func (f *logoFixture) providerSignalsOf(t *testing.T, user storetest.TestUser, payeeKey string) [3]string {
	t.Helper()
	row, found, err := f.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.PayeeIdentities.Select(store.PayeeIdentities.DescriptorProcessor, store.PayeeIdentities.DescriptorCategory, store.PayeeIdentities.DescriptorSubcategory))
	if err != nil || !found {
		t.Fatalf("read provider signals of %s: found=%t err=%v", payeeKey, found, err)
	}
	processor, _ := golem.Value(row, store.PayeeIdentities.DescriptorProcessor).Get()
	category, _ := golem.Value(row, store.PayeeIdentities.DescriptorCategory).Get()
	subcategory, _ := golem.Value(row, store.PayeeIdentities.DescriptorSubcategory).Get()
	return [3]string{processor, category, subcategory}
}

func (f *logoFixture) descriptorMerchantCodeOf(t *testing.T, user storetest.TestUser, payeeKey string) string {
	t.Helper()
	row, found, err := f.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.PayeeIdentities.Select(store.PayeeIdentities.DescriptorMerchantCategoryCode))
	if err != nil || !found {
		t.Fatalf("read descriptor merchant code of %s: found=%t err=%v", payeeKey, found, err)
	}
	code, _ := golem.Value(row, store.PayeeIdentities.DescriptorMerchantCategoryCode).Get()
	return code
}

func TestEveryWriterOfAnEventCategoryRecordsItsReason(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	ruled := alice.cardSpend(t, "CITY-1", "Carrefour City", groceryStoreCode)
	chosen := alice.cardSpend(t, "CITY-2", "Carrefour City", groceryStoreCode)

	if err := alice.assignPayee(t, "carrefourcity", pets); err != nil {
		t.Fatal(err)
	}
	if got := alice.eventLabel(t, ruled); got != "Pets/merchant_history" {
		t.Errorf("after a payee rule = %s, want Pets/merchant_history", got)
	}
	if err := alice.assignEvent(t, chosen, chosenCategory(alice.categoryID(t, "Travel"))); err != nil {
		t.Fatal(err)
	}
	if got := alice.eventLabel(t, chosen); got != "Travel/manual" {
		t.Errorf("after a one-off choice = %s, want Travel/manual", got)
	}
	if err := alice.reset(t, payeeScope("carrefourcity")); err != nil {
		t.Fatal(err)
	}
	if got := alice.eventLabel(t, ruled); got != "Groceries/card_category" {
		t.Errorf("after resetting the payee = %s, want Groceries/card_category", got)
	}
	if got := alice.eventLabel(t, chosen); got != "Travel/manual" {
		t.Errorf("a one-off choice after a payee reset = %s, want it kept", got)
	}
}

func TestAnEventTakesItsCardMerchantCodeBackAfterAPayeeReset(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	pets := alice.createCategory(t, "Pets")
	line := ledgerLine("MCC", "2026-12-01", "12.50", "DBIT", "Chez Zoe", "CARTE 01/12/26 CHEZ ZOE")
	line.MerchantCategoryCode = "5812"
	event := alice.receive(t, line)
	if got := alice.eventLabel(t, event); got != "Dining/card_category" {
		t.Fatalf("event = %s, want Dining/card_category", got)
	}

	if err := alice.assignPayee(t, "chezzoe", pets); err != nil {
		t.Fatal(err)
	}
	if err := alice.reset(t, payeeScope("chezzoe")); err != nil {
		t.Fatal(err)
	}

	if got := alice.eventLabel(t, event); got != "Dining/card_category" {
		t.Errorf("after a payee reset = %s, want Dining/card_category again", got)
	}
}
