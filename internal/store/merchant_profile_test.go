package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

type describedPayee struct {
	key         string
	name        string
	nameSource  store.PayeeNameSource
	domain      string
	category    string
	subcategory string
}

func (f ledgerFixture) describePayee(t *testing.T, payee describedPayee) {
	t.Helper()
	create := []golem.CreateValue[store.PayeeIdentity]{
		store.PayeeIdentities.UserID.Create(f.user.ID),
		store.PayeeIdentities.PayeeKey.Create(payee.key),
		store.PayeeIdentities.DisplayName.Create(payee.name),
		store.PayeeIdentities.NameSource.Create(payee.nameSource),
		store.PayeeIdentities.Domain.Create(payee.domain),
		store.PayeeIdentities.DomainSource.Create(store.PayeeDomainDescriptor),
	}
	if payee.category != "" {
		create = append(create, store.PayeeIdentities.DescriptorCategory.Create(payee.category))
	}
	if payee.subcategory != "" {
		create = append(create, store.PayeeIdentities.DescriptorSubcategory.Create(payee.subcategory))
	}
	if _, err := f.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(create...)); err != nil {
		t.Fatalf("create payee identity %s: %v", payee.key, err)
	}
}

func (f ledgerFixture) klmGroup(t *testing.T) {
	t.Helper()
	f.bankSends(t, f.current,
		ledgerLine("KLM", "2026-09-01", "300.00", "DBIT", "KLM", "CARTE 01/09/26 KLM"),
		ledgerLine("PAR", "2026-10-01", "250.00", "DBIT", "KLM PARIS", "CARTE 01/10/26 KLM PARIS"),
	)
	f.describePayee(t, describedPayee{key: "klm", name: "Klm", nameSource: store.PayeeNamedByBank, domain: "klm.com"})
	f.describePayee(t, describedPayee{key: "klmparis", name: "KLM", nameSource: store.PayeeNamedByDescriptor, domain: "klm.com", category: "travel", subcategory: "airlines"})
	f.outdatedWebsiteAlias(t, "klmparis", "klm")
	f.regroup(t)
}

func (f ledgerFixture) feedItemOf(t *testing.T, recordID golem.UUID) feedItem {
	t.Helper()
	eventID := f.eventOf(t, recordID).id.String()
	for _, item := range fetchFeedPage(t, f.env, f.user, map[string]any{"take": 100}).Items {
		if item.ID == eventID {
			return item
		}
	}
	t.Fatalf("event %s is not in the feed", eventID)
	return feedItem{}
}

func feedCategoryName(item feedItem) string {
	if item.Category == nil {
		return ""
	}
	return item.Category.Name
}

func TestAMergedPayeeTakesItsMembersAcceptedNameAndCategory(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.klmGroup(t)

	for _, line := range []string{"KLM", "PAR"} {
		item := fixture.feedItemOf(t, fixture.recordID(t, fixture.current, line))
		if feedCategoryName(item) != "Travel" || item.CategoryReason != "descriptorCategory" || item.PayeeName != "KLM" {
			t.Errorf("%s event = %s/%s named %q, want Travel by descriptor category named KLM", line, feedCategoryName(item), item.CategoryReason, item.PayeeName)
		}
	}
}

func TestYourPayeeCategoryAndPaymentChoiceStillWinOverAMembersAnswer(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.klmGroup(t)
	shopping := fixture.categoryNamed(t, "Shopping")
	fixture.payeeCategory(t, "klm", shopping)
	fixture.regroup(t)

	if item := fixture.feedItemOf(t, fixture.recordID(t, fixture.current, "PAR")); feedCategoryName(item) != "Shopping" || item.CategoryReason != "merchantHistory" {
		t.Fatalf("payment under your payee category = %s/%s, want Shopping by merchant history", feedCategoryName(item), item.CategoryReason)
	}

	eventID := fixture.eventOf(t, fixture.recordID(t, fixture.current, "KLM")).id
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.AssignCategory, store.AssignCategoryArgs{Scope: eventScope(eventID)}); err != nil {
		t.Fatalf("leave the payment uncategorised: %v", err)
	}

	if item := fixture.feedItemOf(t, fixture.recordID(t, fixture.current, "KLM")); item.Category != nil || item.CategoryReason != "manual" {
		t.Fatalf("payment you left uncategorised = %s/%s, want no category by your choice", feedCategoryName(item), item.CategoryReason)
	}
}

func TestAMergedPayeeShowsTheProviderNameItsMemberAccepted(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("ANT", "2026-09-01", "20.00", "DBIT", "ANTHROPIC", "CARTE 01/09/26 ANTHROPIC"),
		ledgerLine("IRL", "2026-11-05", "90.00", "DBIT", "ANTHROPIC IRELAND", "CARTE 05/11/26 ANTHROPIC IRELAND"),
	)
	fixture.describePayee(t, describedPayee{key: "anthropic", name: "Anthropic Ireland", nameSource: store.PayeeNamedByBank, domain: "anthropic.com"})
	fixture.describePayee(t, describedPayee{key: "anthropicireland", name: "Anthropic", nameSource: store.PayeeNamedByDescriptor, domain: "anthropic.com"})
	fixture.outdatedWebsiteAlias(t, "anthropicireland", "anthropic")
	fixture.regroup(t)

	for _, line := range []string{"ANT", "IRL"} {
		if item := fixture.feedItemOf(t, fixture.recordID(t, fixture.current, line)); item.PayeeName != "Anthropic" {
			t.Errorf("%s event named %q, want Anthropic", line, item.PayeeName)
		}
	}
}
