package httpapi_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
)

func TestFilingAnUncategorisedPayeeRefreshesTheFeedInBothTabs(t *testing.T) {
	f := newFixture(t)
	user := syncableUser(t, f)
	ledger := newLiveLedger(t, f, user)
	ledger.book(nil)
	_, err := store.RegroupLedger(t.Context(), f.env.System, user.ID)
	require.NoError(t, err)
	credential := bearer(f.jwtFor(user))
	const uncategorisedFeed = `query { transactionFeed(category: "none") { items { id } } }`
	before := f.feedIDs(t, credential, uncategorisedFeed)
	require.Len(t, before, 1)
	category, found, err := f.env.System.Categories.FindFirst(t.Context(),
		store.Categories.Where(store.Categories.UserID.Eq(user.ID).And(store.Categories.Name.Eq("Entertainment"))),
		store.Categories.Select(store.Categories.ID))
	require.NoError(t, err)
	require.True(t, found, "the fixture has no Entertainment category")
	categoryID, ok := golem.Value(category, store.Categories.ID).Get()
	require.True(t, ok)
	server := startLiveServer(t, f)
	ledger.awaitPublished(server)
	const subscription = `subscription { transactionFeedChanges(category: "none") }`
	firstTab := server.subscribe(t, user, subscription)
	secondTab := server.subscribe(t, user, subscription)

	mutation := fmt.Sprintf(`mutation { assignCategory(scope: { payeeKey: "shop" }, categoryId: %q) }`, categoryID.String())
	response := f.graphQL(credential, mutation)

	requireAnswered(t, response)
	require.Contains(t, response.Body.String(), `"assignCategory":true`)
	firstTab.requireInvalidated("the merchant being categorised")
	secondTab.requireInvalidated("the merchant being categorised in another tab")
	require.NotContains(t, f.feedIDs(t, credential, uncategorisedFeed), before[0])
	assignedFeed := fmt.Sprintf(`query { transactionFeed(category: %q) { items { id } } }`, categoryID.String())
	require.Contains(t, f.feedIDs(t, credential, assignedFeed), before[0])
}

func (f *fixture) feedIDs(t *testing.T, credential, document string) []string {
	t.Helper()
	response := f.graphQL(credential, document)
	requireAnswered(t, response)
	var page struct {
		Data struct {
			TransactionFeed struct {
				Items []struct{ ID string }
			}
		}
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	var ids []string
	for _, event := range page.Data.TransactionFeed.Items {
		ids = append(ids, event.ID)
	}
	return ids
}
