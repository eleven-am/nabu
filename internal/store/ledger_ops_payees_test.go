package store_test

import (
	"context"
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func (f ledgerFixture) payeeWebsite(t *testing.T, payeeKey, displayName, domain string) {
	t.Helper()
	_, err := f.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(f.user.ID),
		store.PayeeIdentities.PayeeKey.Create(payeeKey),
		store.PayeeIdentities.DisplayName.Create(displayName),
		store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
		store.PayeeIdentities.Domain.Create(domain),
		store.PayeeIdentities.DomainSource.Create(store.PayeeDomainDescriptor),
	))
	if err != nil {
		t.Fatalf("create payee identity %s: %v", payeeKey, err)
	}
}

func (f ledgerFixture) payeeDescribedAt(t *testing.T, payeeKey, descriptorWebsite string) {
	t.Helper()
	_, err := f.env.System.PayeeIdentities.UpdateMany(context.Background(),
		store.PayeeIdentities.UserID.Eq(f.user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey)),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.DescriptorWebsite.Set(descriptorWebsite)))
	if err != nil {
		t.Fatalf("describe %s at %s: %v", payeeKey, descriptorWebsite, err)
	}
}

func (f ledgerFixture) payeeCategory(t *testing.T, payeeKey string, categoryID golem.UUID) {
	t.Helper()
	_, err := f.env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(f.user.ID),
		store.PayeeRules.PayeeKey.Create(payeeKey),
		store.PayeeRules.CategoryID.Create(categoryID),
	))
	if err != nil {
		t.Fatalf("create payee rule %s: %v", payeeKey, err)
	}
}

func (f ledgerFixture) mergeByWebsite(t *testing.T) int {
	t.Helper()
	written, err := store.MergePayeesByWebsite(context.Background(), f.env.System, f.user.ID)
	if err != nil {
		t.Fatalf("merge payees by website: %v", err)
	}
	return written
}

func (f ledgerFixture) categoryNamed(t *testing.T, name string) golem.UUID {
	t.Helper()
	ctx := context.Background()
	if err := f.env.System.Transaction(ctx, func(tx *store.SystemTx[store.Principal]) error {
		return store.EnsureBuiltinCategories(ctx, tx, f.user.ID)
	}); err != nil {
		t.Fatalf("ensure categories: %v", err)
	}
	row, err := f.env.System.Categories.FindMany(ctx,
		store.Categories.Where(golem.And(store.Categories.UserID.Eq(f.user.ID), store.Categories.Name.Eq(name))),
		store.Categories.Select(store.Categories.ID))
	if err != nil || len(row) != 1 {
		t.Fatalf("find category %s: %v", name, err)
	}
	id, _ := golem.Value(row[0], store.Categories.ID).Get()
	return id
}

func (f ledgerFixture) anthropicEntities(t *testing.T) {
	t.Helper()
	f.bankSends(t, f.current,
		ledgerLine("ANT", "2026-09-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/09/26 ANTHROPIC"),
		ledgerLine("IRL", "2026-11-05", "90.00", "DBIT", "ANTHROPIC IRELAND", "CARTE 05/11/26 ANTHROPIC IRELAND"),
	)
	f.payeeWebsite(t, "anthropic", "Anthropic", "anthropic.com")
	f.payeeWebsite(t, "anthropicireland", "Anthropic Ireland", "www.anthropic.com")
}

func (f ledgerFixture) claudeAIPayee(t *testing.T) string {
	t.Helper()
	f.bankSends(t, f.current, ledgerLine("CLAUDE", "2026-11-06", "20.00", "DBIT", "CLAUDE.AI SUBSCRIPTION", "CARTE 06/11/26 CLAUDE.AI"))
	f.regroup(t)
	return f.eventOf(t, f.recordID(t, f.current, "CLAUDE")).payeeKey
}

func TestWebsiteMergeIsWrittenOnceToTheNewerPayee(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)

	first := fixture.mergeByWebsite(t)
	again := fixture.mergeByWebsite(t)

	if first != 1 || again != 0 {
		t.Fatalf("merges written %d then %d, want 1 then 0", first, again)
	}
	if sameAs, source, _ := fixture.payeeRule(t, "anthropicireland"); sameAs.Value != "anthropic" || source != store.AliasWebsite {
		t.Fatalf("Anthropic Ireland rule = %v/%s, want same as anthropic by website", sameAs, source)
	}
	fixture.regroup(t)
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.payeeKey != "anthropic" {
		t.Fatalf("Anthropic Ireland event keyed %q, want anthropic", event.payeeKey)
	}
}

func TestWebsiteMergeJoinsAPayeeWhoseDescriptorWebsiteIsTheMerchants(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.bankSends(t, fixture.current, ledgerLine("SUB", "2026-10-24", "216.00", "DBIT", "CLAUDE SUB", "CARTE 24/10/26 CLAUDE SUB"))
	fixture.payeeWebsite(t, "claudesub", "Claude", "claude.ai")
	fixture.payeeDescribedAt(t, "claudesub", "https://anthropic.com")

	fixture.mergeByWebsite(t)

	if sameAs, source, _ := fixture.payeeRule(t, "claudesub"); sameAs.Value != "anthropic" || source != store.AliasWebsite {
		t.Fatalf("Claude subscription rule = %v/%s, want same as anthropic by website", sameAs, source)
	}
}

func TestWebsiteMergeNeverRootsOnAPayeeWithoutLedgerRecords(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.payeeWebsite(t, "anthropicusage", "Anthropic Usage", "anthropic.com")

	fixture.mergeByWebsite(t)

	if sameAs, source, _ := fixture.payeeRule(t, "anthropicusage"); sameAs.Value != "anthropic" || source != store.AliasWebsite {
		t.Fatalf("Anthropic Usage rule = %v/%s, want same as anthropic by website", sameAs, source)
	}
	if sameAs, _, _ := fixture.payeeRule(t, "anthropicireland"); sameAs.Value != "anthropic" {
		t.Fatalf("Anthropic Ireland rule = %v, want same as anthropic", sameAs)
	}
}

func TestWebsiteMergeHandsTheCategoryRuleToATargetWithout(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	subscriptions := fixture.categoryNamed(t, "Subscriptions")
	fixture.payeeCategory(t, "anthropicireland", subscriptions)

	fixture.mergeByWebsite(t)
	fixture.regroup(t)

	event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "ANT"))
	if event.category.Value != subscriptions || event.reason != store.CategoryReasonMerchantHistory {
		t.Fatalf("Anthropic event = %+v, want the adopted payee category", event)
	}
}

func TestWebsiteMergeSkipsSharedProcessorWebsites(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.payeeWebsite(t, "shopone", "Shop One", "paypal.com")
	fixture.payeeWebsite(t, "shoptwo", "Shop Two", "paypal.com")

	if written := fixture.mergeByWebsite(t); written != 0 {
		t.Fatalf("payees sharing paypal.com were merged %d times", written)
	}
}

func TestUndoneWebsiteMergeIsNeverReapplied(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.mergeByWebsite(t)

	correct(t, fixture, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: "anthropicireland"})
	written := fixture.mergeByWebsite(t)

	if sameAs, source, _ := fixture.payeeRule(t, "anthropicireland"); written != 0 || sameAs.Value != "anthropicireland" || source != store.AliasUser {
		t.Fatalf("after undo and another merge pass: %d written, rule %v/%s, want the payee kept apart", written, sameAs, source)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.payeeKey != "anthropicireland" {
		t.Fatalf("Anthropic Ireland event keyed %q after undo", event.payeeKey)
	}
}

func TestAWebsiteYouSetMergesThePayeeAtOnce(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("ANT", "2026-09-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/09/26 ANTHROPIC"),
		ledgerLine("IRL", "2026-11-05", "90.00", "DBIT", "ANTHROPIC IRELAND", "CARTE 05/11/26 ANTHROPIC IRELAND"),
	)
	fixture.payeeWebsite(t, "anthropic", "Anthropic", "anthropic.com")
	fixture.regroup(t)

	correct(t, fixture, store.SetMerchantWebsite, store.SetMerchantWebsiteArgs{MerchantKey: "anthropicireland", Domain: golem.InputValueOf("anthropic.com")})

	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.payeeKey != "anthropic" {
		t.Fatalf("after you set its website, Anthropic Ireland is keyed %q, want anthropic", event.payeeKey)
	}
}

func TestAWebsiteMergeThatNoLongerHoldsIsDropped(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.mergeByWebsite(t)
	_, err := fixture.env.System.PayeeIdentities.UpdateMany(context.Background(),
		golem.And(store.PayeeIdentities.UserID.Eq(fixture.user.ID), store.PayeeIdentities.PayeeKey.Eq("anthropicireland")),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.Domain.Set("claude.ai")))
	if err != nil {
		t.Fatalf("change website: %v", err)
	}

	written := fixture.mergeByWebsite(t)

	if sameAs, source, _ := fixture.payeeRule(t, "anthropicireland"); written != 1 || sameAs.Valid || source != store.AliasNone {
		t.Fatalf("after the websites diverged: %d written, rule %v/%s, want the website merge dropped", written, sameAs, source)
	}
}

func TestDroppingWebsiteMergesLeavesYourOwnRules(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	claude := fixture.claudeAIPayee(t)
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: claude, SameAs: "anthropic"})

	fixture.mergeByWebsite(t)

	if sameAs, source, _ := fixture.payeeRule(t, claude); sameAs.Value != "anthropic" || source != store.AliasUser {
		t.Fatalf("your rule became %v/%s", sameAs, source)
	}
}

func (f ledgerFixture) outdatedWebsiteAlias(t *testing.T, payeeKey, sameAs string) {
	t.Helper()
	_, err := f.env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(f.user.ID),
		store.PayeeRules.PayeeKey.Create(payeeKey),
		store.PayeeRules.SameAs.Create(sameAs),
		store.PayeeRules.SameAsSource.Create(store.AliasWebsite),
	))
	if err != nil {
		t.Fatalf("create outdated website alias %s: %v", payeeKey, err)
	}
}

func (f ledgerFixture) regroupEveryUser(t *testing.T) {
	t.Helper()
	if _, _, err := store.RegroupEveryUser(context.Background(), f.env.System); err != nil {
		t.Fatalf("regroup every user: %v", err)
	}
}

func TestRegroupingEveryUserReappliesWebsiteMergesToOutdatedAliases(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.bankSends(t, fixture.current, ledgerLine("SUB", "2026-10-24", "216.00", "DBIT", "CLAUDE SUB", "CARTE 24/10/26 CLAUDE SUB"))
	fixture.payeeWebsite(t, "claudesub", "Claude", "claude.ai")
	fixture.payeeDescribedAt(t, "claudesub", "https://anthropic.com")
	fixture.outdatedWebsiteAlias(t, "claudesub", "anthropicireland")
	fixture.regroup(t)

	fixture.regroupEveryUser(t)

	for _, key := range []string{"anthropicireland", "claudesub"} {
		if sameAs, source, _ := fixture.payeeRule(t, key); sameAs.Value != "anthropic" || source != store.AliasWebsite {
			t.Fatalf("%s rule = %v/%s after startup, want same as anthropic by website", key, sameAs, source)
		}
	}
	for _, reference := range []string{"ANT", "IRL", "SUB"} {
		if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, reference)); event.payeeKey != "anthropic" {
			t.Fatalf("%s event keyed %q after startup, want anthropic", reference, event.payeeKey)
		}
	}
}

func TestRegroupingEveryUserLeavesYourOwnAliases(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.anthropicEntities(t)
	fixture.regroup(t)
	claude := fixture.claudeAIPayee(t)
	correct(t, fixture, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: "anthropicireland"})
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: claude, SameAs: "anthropic"})

	fixture.regroupEveryUser(t)

	if sameAs, source, _ := fixture.payeeRule(t, "anthropicireland"); sameAs.Value != "anthropicireland" || source != store.AliasUser {
		t.Fatalf("your kept-apart rule became %v/%s", sameAs, source)
	}
	if sameAs, source, _ := fixture.payeeRule(t, claude); sameAs.Value != "anthropic" || source != store.AliasUser {
		t.Fatalf("your same-payee rule became %v/%s", sameAs, source)
	}
	if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, "IRL")); event.payeeKey != "anthropicireland" {
		t.Fatalf("Anthropic Ireland event keyed %q after startup, want kept apart", event.payeeKey)
	}
}
