package store_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

const newerPaymentsThanOneFeedPage = 101

func (f ledgerFixture) profileOf(t *testing.T, payeeKey string) store.PayeeProfileView {
	t.Helper()
	profile, err := store.Query(context.Background(), f.env.Caller(t, f.user, store.ScopeRead), store.PayeeProfile, store.PayeeProfileArgs{PayeeKey: payeeKey})
	require.NoError(t, err)
	return profile
}

func (f ledgerFixture) categoryOfProfile(t *testing.T, profile store.PayeeProfileView) golem.UUID {
	t.Helper()
	require.NotNil(t, profile.Category)
	id, found := golem.Value(*profile.Category, store.Categories.ID).Get()
	require.True(t, found)
	return id
}

func TestPayeeProfileFindsAnAliasSeenOnlyInAnOldPayment(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "OLD", "2024-01-05", "20.00", "Anthropic Ireland")
	lines := make([]enablebanking.TransactionEntry, newerPaymentsThanOneFeedPage)
	for index := range lines {
		lines[index] = ledgerLine(fmt.Sprintf("NEW%03d", index), fmt.Sprintf("2026-%02d-%02d", 1+index/28, 1+index%28), "20.00", "DBIT", "Anthropic", "Anthropic")
	}
	fixture.bankSends(t, fixture.current, lines...)
	fixture.regroup(t)
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropicireland", SameAs: "anthropic"})

	profile := fixture.profileOf(t, "anthropic")

	assert.Equal(t, []store.PayeeMerge{{PayeeKey: "anthropicireland", Name: "Anthropic Ireland", Source: store.AliasUser}}, profile.Aliases)
}

func TestPayeeProfileHasNoAliasesForAPayeeNothingWasMergedInto(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "20.00", "Anthropic")
	fixture.regroup(t)

	assert.Empty(t, fixture.profileOf(t, "anthropic").Aliases)
}

func TestPayeeProfileIsAnOwnAccountOnlyWhenEveryLineIsAMove(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "50.00", "Livret A")
	fixture.spendOn(t, fixture.current, "B", "2026-11-02", "60.00", "Livret A")
	fixture.regroup(t)
	assert.False(t, fixture.profileOf(t, "livreta").OwnAccount)

	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: fixture.recordID(t, fixture.current, "A"), AlwaysForPayee: true})

	assert.True(t, fixture.profileOf(t, "livreta").OwnAccount)
	assert.False(t, fixture.profileOf(t, "nobody").OwnAccount)
}

func TestPayeeProfileUsesTheFiledCategoryBeforeTheLatestPayment(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	groceries := ledgerLine("A", "2026-11-09", "2.00", "DBIT", "Carrefour City", "CARTE 09/11/26 CARREFOUR CITY")
	groceries.MerchantCategoryCode = groceryStoreCode
	fixture.bankSends(t, fixture.current, groceries)
	fixture.regroup(t)
	assert.Equal(t, fixture.categoryCalled(t, "Groceries"), fixture.categoryOfProfile(t, fixture.profileOf(t, "carrefourcity")))

	shopping := fixture.categoryCalled(t, "Shopping")
	correct(t, fixture, store.AssignCategory, store.AssignCategoryArgs{
		Scope:      store.CategoryScopeInput{PayeeKey: golem.InputValueOf("carrefourcity")},
		CategoryID: golem.InputValueOf(shopping),
	})

	assert.Equal(t, shopping, fixture.categoryOfProfile(t, fixture.profileOf(t, "carrefourcity")))
}

func TestPayeeProfileRefusesSomethingThatIsNotAPayeeKey(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")

	_, err := store.Query(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead), store.PayeeProfile, store.PayeeProfileArgs{PayeeKey: "Not A Key"})

	require.Error(t, err)
}
