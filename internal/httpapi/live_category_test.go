package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func TestFilingAnUncategorisedPayeeRefreshesTheFeedInBothTabs(t *testing.T) {
	pause := storetest.NewRegroupPause()
	f := newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithObserver(pause)})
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
	storetest.AwaitPublishedEvents(t, f.env)
	const subscription = `subscription { transactionFeedChanges(category: "none") }`
	firstTab := server.subscribe(t, user, subscription)
	secondTab := server.subscribe(t, user, subscription)

	regrouped := make(chan error, 1)
	pause.Arm()
	defer func() {
		pause.Resume()
		require.NoError(t, <-regrouped)
	}()
	go func() {
		_, err := store.RegroupLedger(t.Context(), f.env.System, user.ID)
		regrouped <- err
	}()
	pause.Await(t)

	mutation := fmt.Sprintf(`mutation { assignCategory(scope: { payeeKey: "shop" }, categoryId: %q) }`, categoryID.String())
	body := f.graphQLBody(mutation)
	answered := make(chan *httptest.ResponseRecorder, 1)
	requestDone := make(chan struct{})
	defer func() {
		pause.Resume()
		<-requestDone
	}()
	go func() {
		defer close(requestDone)
		answered <- f.do(t.Context(), http.MethodPost, "/graphql", credential, body)
	}()
	var response *httptest.ResponseRecorder
	select {
	case response = <-answered:
	case <-time.After(liveMessageWait):
		t.Fatal("assignCategory waited behind the full regroup")
	}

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
