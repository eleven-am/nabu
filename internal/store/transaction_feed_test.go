package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const feedQuery = `query Feed($take: Int, $after: String, $account: UUID, $direction: Direction, $from: Date, $to: Date, $min: Decimal, $max: Decimal, $text: String, $category: String, $payee: String, $event: UUID) {
  transactionFeed(take: $take, after: $after, account: $account, direction: $direction, from: $from, to: $to, min: $min, max: $max, text: $text, category: $category, payee: $payee, event: $event) {
    items {
      id date kind moveKind amount direction accountID accountName counterAccountID counterAccount { id name } payeeKey payeeName categoryReason groupedBy doubt description
      shownDirection(account: $account) { direction }
      category { name }
      payeeMerge { payeeKey name source }
      records(take: 6) { id accountID effectiveDate amount currency direction remittanceInformation }
      _count { records }
    }
    next
  }
}`

type feedRecord struct {
	ID                    string `json:"id"`
	AccountID             string `json:"accountID"`
	EffectiveDate         string `json:"effectiveDate"`
	Amount                string `json:"amount"`
	Currency              string `json:"currency"`
	Direction             string `json:"direction"`
	RemittanceInformation string `json:"remittanceInformation"`
}

type feedItem struct {
	ID               string  `json:"id"`
	Date             string  `json:"date"`
	Kind             string  `json:"kind"`
	MoveKind         string  `json:"moveKind"`
	Amount           string  `json:"amount"`
	Direction        string  `json:"direction"`
	AccountID        string  `json:"accountID"`
	AccountName      string  `json:"accountName"`
	CounterAccountID *string `json:"counterAccountID"`
	CounterAccount   *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"counterAccount"`
	ShownDirection *struct {
		Direction string `json:"direction"`
	} `json:"shownDirection"`
	PayeeKey       string `json:"payeeKey"`
	PayeeName      string `json:"payeeName"`
	CategoryReason string `json:"categoryReason"`
	GroupedBy      string `json:"groupedBy"`
	Doubt          string `json:"doubt"`
	Description    string `json:"description"`
	Category       *struct {
		Name string `json:"name"`
	} `json:"category"`
	PayeeMerge *struct {
		PayeeKey string `json:"payeeKey"`
		Name     string `json:"name"`
		Source   string `json:"source"`
	} `json:"payeeMerge"`
	Records []feedRecord `json:"records"`
	Count   struct {
		Records int `json:"records"`
	} `json:"_count"`
}

type feedPage struct {
	Items []feedItem
	Next  *string
}

func fetchFeedPage(t *testing.T, env *storetest.Env, user storetest.TestUser, variables map[string]any) feedPage {
	t.Helper()
	response := graphQLResponse(t, env, user, feedQuery, variables)
	var decoded struct {
		Data struct {
			TransactionFeed struct {
				Items []feedItem `json:"items"`
				Next  *string    `json:"next"`
			} `json:"transactionFeed"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(response), &decoded), response)
	require.Empty(t, decoded.Errors, response)
	return feedPage{Items: decoded.Data.TransactionFeed.Items, Next: decoded.Data.TransactionFeed.Next}
}

func feedDescriptions(page feedPage) []string {
	descriptions := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		descriptions = append(descriptions, item.Description)
	}
	return descriptions
}

func (f ledgerFixture) feed(t *testing.T, filters map[string]any) []string {
	t.Helper()
	variables := map[string]any{"take": 60}
	for name, value := range filters {
		variables[name] = value
	}
	descriptions := feedDescriptions(fetchFeedPage(t, f.env, f.user, variables))
	slices.Sort(descriptions)
	return descriptions
}

func (f ledgerFixture) categoryCalled(t *testing.T, name string) golem.UUID {
	t.Helper()
	rows, err := f.env.System.Categories.FindMany(context.Background(),
		store.Categories.Where(golem.And(store.Categories.UserID.Eq(f.user.ID), store.Categories.Name.Eq(name))), store.Categories.Select(store.Categories.ID))
	require.NoError(t, err)
	require.Len(t, rows, 1, "category %s", name)
	id, _ := golem.Value(rows[0], store.Categories.ID).Get()
	return id
}

func (f ledgerFixture) spendOn(t *testing.T, account syncAccount, entryReference, day, amount, remittance string) {
	t.Helper()
	f.bankSends(t, account, ledgerLine(entryReference, day, amount, "DBIT", remittance, remittance))
}

func (f ledgerFixture) cardPurchaseSeenTwice(t *testing.T) {
	t.Helper()
	cardLine := ledgerLine("CARD-1", "2026-12-03", "4.20", "DBIT", "VOLTA", "VOLTA")
	cardLine.TransactionDate = "2026-12-01"
	f.bankSends(t, f.current, ledgerLine("ACC-1", "2026-12-02", "4.20", "DBIT", "VOLTA", "CARTE 01/12/26 VOLTA"))
	f.bankSends(t, f.card, cardLine)
}

func TestTransactionFeedListsOneRowPerEvent(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardPurchaseSeenTwice(t)
	fixture.mixedLedger(t)
	fixture.regroup(t)

	page := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 60})

	rows := map[string]feedItem{}
	for _, item := range page.Items {
		rows[item.Description] = item
	}
	require.Len(t, page.Items, 6, "the card purchase and the move are one row each")
	purchase := rows["VOLTA\nCARTE 01/12/26 VOLTA"]
	assert.Equal(t, "purchase", purchase.Kind)
	assert.Len(t, purchase.Records, 2, "the purchase's sheet shows both bank lines")
	assert.Equal(t, 2, purchase.Count.Records)
	assert.NotEmpty(t, purchase.AccountName)
	assert.Nil(t, purchase.CounterAccount, "a purchase has no account on its other side")
	move := rows["VIR SEPA Epargne"]
	assert.Equal(t, "move", move.Kind)
	assert.Equal(t, fixture.current.id.String(), move.AccountID)
	require.NotNil(t, move.CounterAccountID)
	assert.Equal(t, fixture.savings.id.String(), *move.CounterAccountID)
	require.NotNil(t, move.CounterAccount)
	assert.Equal(t, fixture.savings.id.String(), move.CounterAccount.ID)
	assert.NotEmpty(t, move.CounterAccount.Name)
	assert.Len(t, move.Records, 2)
}

func TestTransactionFeedFiltersByAnyLineOfTheAccount(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardPurchaseSeenTwice(t)
	fixture.mixedLedger(t)
	fixture.regroup(t)

	assert.Equal(t, []string{"VOLTA\nCARTE 01/12/26 VOLTA"}, fixture.feed(t, map[string]any{"account": fixture.card.id.String()}))
	assert.Equal(t, []string{"VIR SEPA Epargne"}, fixture.feed(t, map[string]any{"account": fixture.savings.id.String()}))
	assert.Contains(t, fixture.feed(t, map[string]any{"account": fixture.current.id.String()}), "VOLTA\nCARTE 01/12/26 VOLTA")
}

func TestTransactionFeedDirectionLeavesMovesOutUnlessAnAccountIsChosen(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	assert.Equal(t, []string{"SNCF REMBOURSEMENT", "VIR SEPA SALAIRE"}, fixture.feed(t, map[string]any{"direction": "CRDT"}))
	assert.Equal(t, []string{"CARTE 01/11/26 SNCF", "VIR SEPA Ron"}, fixture.feed(t, map[string]any{"direction": "DBIT"}))
	assert.Equal(t, []string{"VIR SEPA Epargne"}, fixture.feed(t, map[string]any{"direction": "CRDT", "account": fixture.savings.id.String()}))
	assert.Empty(t, fixture.feed(t, map[string]any{"direction": "DBIT", "account": fixture.savings.id.String()}))
}

func TestTransactionFeedFiltersByDateInclusively(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for i, day := range []string{"2026-10-31", "2026-11-01", "2026-11-15", "2026-11-30", "2026-12-01"} {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("D%d", i), day, "5.00", day)
	}
	fixture.regroup(t)

	assert.Equal(t, []string{"2026-11-01", "2026-11-15", "2026-11-30"}, fixture.feed(t, map[string]any{"from": "2026-11-01", "to": "2026-11-30"}))
	assert.Equal(t, []string{"2026-11-30", "2026-12-01"}, fixture.feed(t, map[string]any{"from": "2026-11-30"}))
	assert.Equal(t, []string{"2026-10-31", "2026-11-01"}, fixture.feed(t, map[string]any{"to": "2026-11-01"}))
}

func TestTransactionFeedFiltersByAmountInclusively(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for i, amount := range []string{"4.99", "5", "50", "100", "100.01"} {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("A%d", i), "2026-11-01", amount, "amount "+amount)
	}
	fixture.regroup(t)

	assert.Equal(t, []string{"amount 100", "amount 5", "amount 50"}, fixture.feed(t, map[string]any{"min": "5", "max": "100"}))
	assert.Equal(t, []string{"amount 100", "amount 100.01"}, fixture.feed(t, map[string]any{"min": "100"}))
	assert.Equal(t, []string{"amount 4.99", "amount 5"}, fixture.feed(t, map[string]any{"max": "5"}))
}

func TestTransactionFeedSearchesPayeeNamesAndTheTextOfEveryLine(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardPurchaseSeenTwice(t)
	fixture.bankSends(t, fixture.current,
		ledgerLine("B", "2026-11-01", "1.00", "DBIT", "Boulangerie Dupont", "CARTE 01/11/26 BOULANGERIE"),
		ledgerLine("E", "2026-11-02", "1.00", "CRDT", "DUPONT SARL", "VIR SEPA SALAIRE"),
		ledgerLine("L", "2026-11-03", "1.00", "DBIT", "Landlord", "rent for Dupont flat"),
		ledgerLine("S", "2026-11-04", "1.00", "DBIT", "STAR LONDON", "CARTE 04/11/26 STAR LONDON"),
		ledgerLine("U", "2026-11-05", "1.00", "DBIT", "Unrelated", "Unrelated"),
	)
	fixture.regroup(t)
	_, err := fixture.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(fixture.user.ID), store.PayeeIdentities.PayeeKey.Create("starlondon"),
		store.PayeeIdentities.DisplayName.Create("Starbucks"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByDescriptor),
		store.PayeeIdentities.Domain.Create("")))
	require.NoError(t, err)

	assert.Equal(t, []string{"CARTE 01/11/26 BOULANGERIE", "VIR SEPA SALAIRE", "rent for Dupont flat"}, fixture.feed(t, map[string]any{"text": "  DuPont "}))
	assert.Equal(t, []string{"CARTE 04/11/26 STAR LONDON"}, fixture.feed(t, map[string]any{"text": "starbucks"}))
	assert.Equal(t, []string{"VOLTA\nCARTE 01/12/26 VOLTA"}, fixture.feed(t, map[string]any{"text": "carte 01/12"}))
	assert.Len(t, fixture.feed(t, map[string]any{"text": "   "}), 6)
}

func TestTransactionFeedFiltersByCategoryAndUncategorised(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.spendOn(t, fixture.current, "MYSTERY", "2026-11-20", "1.00", "Mystery")
	fixture.regroup(t)
	people := fixture.categoryCalled(t, "People")

	assert.Equal(t, []string{"VIR SEPA Ron"}, fixture.feed(t, map[string]any{"category": people.String()}))
	assert.Equal(t, []string{"Mystery"}, fixture.feed(t, map[string]any{"category": "none"}), "moves have no category but are not uncategorised")
}

func TestTransactionFeedRejectsAnUnknownCategoryValue(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")

	response := graphQLResponse(t, fixture.env, fixture.user, feedQuery, map[string]any{"category": "groceries"})

	assert.Contains(t, response, "category must be a category id or none")
}

func TestTransactionFeedFiltersByExactlyOnePayeeOfTheCaller(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("N1", "2026-11-01", "9.99", "DBIT", "Netflix", "NETFLIX.COM"),
		ledgerLine("N2", "2026-12-01", "9.99", "DBIT", "Netflix", "NETFLIX.COM 12"),
		ledgerLine("D", "2026-12-02", "4.00", "DBIT", "Netflix Fan Shop", "FAN SHOP NETFLIX"),
	)
	fixture.regroup(t)
	bob := newCategoryFixture(t, fixture.env, "bob")
	bob.pay(t, payment{payee: "Netflix", amount: "9.99"})
	bob.regroup(t)

	assert.Equal(t, []string{"NETFLIX.COM", "NETFLIX.COM 12"}, fixture.feed(t, map[string]any{"payee": "netflix"}))
	assert.Equal(t, []string{"NETFLIX.COM", "NETFLIX.COM 12"}, fixture.feed(t, map[string]any{"payee": "Netflix"}), "by name as well as by key")
	assert.Equal(t, []string{"NETFLIX.COM 12"}, fixture.feed(t, map[string]any{"payee": "netflix", "from": "2026-12-01"}))
	response := graphQLResponse(t, fixture.env, fixture.user, feedQuery, map[string]any{"payee": "nobody"})
	assert.Contains(t, response, "UNKNOWN_PAYEE")
}

func TestTransactionFeedNeverReturnsAnotherUsersEvents(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "1.00", "Alice shop")
	fixture.regroup(t)
	bob := newCategoryFixture(t, fixture.env, "bob")
	bob.pay(t, payment{payee: "Bob shop", amount: "1.00"})
	bob.regroup(t)

	assert.Equal(t, []string{"Alice shop"}, fixture.feed(t, nil))
	assert.Equal(t, []string{"Alice shop"}, fixture.feed(t, map[string]any{"text": "shop"}))
	assert.Equal(t, []string{"Bob shop"}, feedDescriptions(fetchFeedPage(t, fixture.env, bob.owner, map[string]any{})))
}

func TestTransactionFeedReadsOneEventOfTheCallerByItsID(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "1.00", "Alice shop")
	fixture.spendOn(t, fixture.current, "B", "2026-11-02", "2.00", "Alice cafe")
	fixture.regroup(t)
	bob := newCategoryFixture(t, fixture.env, "bob")
	bob.pay(t, payment{payee: "Bob shop", amount: "1.00"})
	bob.regroup(t)
	alicesEvents := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 60})
	cafe := slices.IndexFunc(alicesEvents.Items, func(item feedItem) bool { return item.Description == "Alice cafe" })
	require.GreaterOrEqual(t, cafe, 0)
	cafeID := alicesEvents.Items[cafe].ID
	bobsEvents := fetchFeedPage(t, fixture.env, bob.owner, map[string]any{})
	require.Len(t, bobsEvents.Items, 1)

	assert.Equal(t, []string{"Alice cafe"}, fixture.feed(t, map[string]any{"event": cafeID}))
	assert.Empty(t, fixture.feed(t, map[string]any{"event": bobsEvents.Items[0].ID}), "another user's event is never read by its id")
}

func TestTransactionFeedReturnsEventsNewestFirstWithTheirDisplayFields(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "OLD", "2026-11-01", "1.00", "Older")
	groceries := ledgerLine("NEW", "2026-11-09", "2.00", "DBIT", "Carrefour City", "CARTE 09/11/26 CARREFOUR CITY")
	groceries.MerchantCategoryCode = groceryStoreCode
	fixture.bankSends(t, fixture.current, groceries)
	fixture.regroup(t)

	page := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{})

	require.Len(t, page.Items, 2)
	newest := page.Items[0]
	assert.Equal(t, "2026-11-09", newest.Date)
	assert.Equal(t, "Carrefour City", newest.PayeeName)
	assert.Equal(t, "carrefourcity", newest.PayeeKey)
	require.NotNil(t, newest.Category)
	assert.Equal(t, "Groceries", newest.Category.Name)
	assert.Equal(t, "cardCategory", newest.CategoryReason)
	assert.Equal(t, "otherMoneyOut", newest.GroupedBy)
	require.Len(t, newest.Records, 1)
	assert.Equal(t, "CARTE 09/11/26 CARREFOUR CITY", newest.Records[0].RemittanceInformation)
	assert.Equal(t, "2026-11-09", newest.Records[0].EffectiveDate)
	assert.Nil(t, page.Items[1].Category)
	assert.Nil(t, page.Next)
}

func TestTransactionFeedShowsWhenAPayeeWasMergedAndHow(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "A", "2026-11-01", "20.00", "Anthropic Ireland")
	fixture.spendOn(t, fixture.current, "B", "2026-10-01", "20.00", "Anthropic")
	fixture.regroup(t)
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropicireland", SameAs: "anthropic"})

	page := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{})

	require.Len(t, page.Items, 2)
	assert.Equal(t, "anthropic", page.Items[0].PayeeKey)
	require.NotNil(t, page.Items[0].PayeeMerge)
	assert.Equal(t, "anthropicireland", page.Items[0].PayeeMerge.PayeeKey)
	assert.Equal(t, "Anthropic Ireland", page.Items[0].PayeeMerge.Name)
	assert.Equal(t, "user", page.Items[0].PayeeMerge.Source)
}

func TestTransactionFeedPagesThroughEverythingOnceInStableOrder(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for index := range 11 {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("R%02d", index), fmt.Sprintf("2026-11-%02d", 1+index/3), "1.00", fmt.Sprintf("row-%02d", index))
	}
	fixture.regroup(t)
	whole := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 60})
	require.Len(t, whole.Items, 11)
	require.Nil(t, whole.Next)

	var walked []feedItem
	variables := map[string]any{"take": 4}
	for pages := 0; ; pages++ {
		require.Less(t, pages, 10, "traversal did not end")
		page := fetchFeedPage(t, fixture.env, fixture.user, variables)
		walked = append(walked, page.Items...)
		if page.Next == nil {
			break
		}
		require.Len(t, page.Items, 4)
		variables = map[string]any{"take": 4, "after": *page.Next}
	}

	assert.Equal(t, whole.Items, walked)
	dates := make([]string, len(walked))
	for index, item := range walked {
		dates[index] = item.Date
	}
	assert.True(t, slices.IsSortedFunc(dates, func(left, right string) int { return -compareText(left, right) }))
}

func compareText(left, right string) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}
	return 0
}

func TestTransactionFeedContinuationBreaksTiesOnTheEventID(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for index := range 8 {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("T%d", index), "2026-11-05", "1.00", fmt.Sprintf("row-%d", index))
	}
	fixture.regroup(t)
	whole := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 60})
	var walked []feedItem
	variables := map[string]any{"take": 3}
	for pages := 0; pages < 10; pages++ {
		page := fetchFeedPage(t, fixture.env, fixture.user, variables)
		walked = append(walked, page.Items...)
		if page.Next == nil {
			break
		}
		variables = map[string]any{"take": 3, "after": *page.Next}
	}

	assert.Equal(t, whole.Items, walked)
}

func TestTransactionFeedContinuationKeepsItsFilters(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for index := range 5 {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("C%d", index), "2026-11-05", "1.00", fmt.Sprintf("coffee-%d", index))
		fixture.spendOn(t, fixture.current, fmt.Sprintf("R%d", index), "2026-11-05", "1.00", fmt.Sprintf("rent-%d", index))
	}
	fixture.regroup(t)
	first := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 2, "text": "coffee"})
	require.NotNil(t, first.Next)

	response := graphQLResponse(t, fixture.env, fixture.user, feedQuery, map[string]any{"take": 2, "after": *first.Next, "text": "rent"})

	assert.Contains(t, response, `"errors"`)
}

func TestTransactionFeedContinuationIsUnusableByAnotherUserOrWhenTampered(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for index := range 4 {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("R%d", index), "2026-11-05", "1.00", fmt.Sprintf("row-%d", index))
	}
	fixture.regroup(t)
	bob := fixture.env.AddUser(t, "bob", store.RoleMember)
	first := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 2})
	require.NotNil(t, first.Next)
	token := []byte(*first.Next)
	middle := len(token) / 2
	if token[middle] == 'A' {
		token[middle] = 'B'
	} else {
		token[middle] = 'A'
	}

	assert.Contains(t, graphQLResponse(t, fixture.env, bob, feedQuery, map[string]any{"take": 2, "after": *first.Next}), `"errors"`)
	assert.Contains(t, graphQLResponse(t, fixture.env, fixture.user, feedQuery, map[string]any{"take": 2, "after": string(token)}), `"errors"`)
}

func TestTransactionFeedContinuesAfterTheBoundaryEventIsRemoved(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	for index := range 6 {
		fixture.spendOn(t, fixture.current, fmt.Sprintf("R%02d", index), fmt.Sprintf("2026-11-%02d", 20-index), "1.00", fmt.Sprintf("row-%02d", index))
	}
	fixture.regroup(t)
	first := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 2})
	require.NotNil(t, first.Next)
	require.Equal(t, []string{"row-00", "row-01"}, feedDescriptions(first))
	boundary, err := golem.ParseUUID(first.Items[1].ID)
	require.NoError(t, err)
	_, err = fixture.env.System.Events.Delete(context.Background(), store.Events.ByID.Value(boundary))
	require.NoError(t, err)

	second := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{"take": 2, "after": *first.Next})

	assert.Equal(t, []string{"row-02", "row-03"}, feedDescriptions(second))
	assert.NotNil(t, second.Next)
}

type liveFeed struct {
	fixture ledgerFixture
	stream  golem.InvalidationStream
}

func newLiveFeed(t *testing.T, prepare func(*testing.T, ledgerFixture)) liveFeed {
	t.Helper()
	fixture := newLedgerFixture(t, "alice")
	fixture.spendOn(t, fixture.current, "BAKERY", "2026-11-01", "9.99", "Bakery")
	fixture.regroup(t)
	prepare(t, fixture)
	publishEvents(t, fixture.env)
	stream, err := store.OpenTransactionFeedInvalidations(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeRead))
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })
	return liveFeed{fixture: fixture, stream: stream}
}

func (live liveFeed) requireInvalidated(t *testing.T, change string) {
	t.Helper()
	require.True(t, invalidatedWithin(live.stream, invalidationDeadline), "transactionFeed was not invalidated by %s", change)
}

func TestTransactionFeedIsInvalidatedByANewBankLine(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	live.fixture.spendOn(t, live.fixture.current, "NEW", "2026-11-02", "3.00", "Newsagent")

	live.requireInvalidated(t, "a new bank line")
}

func TestTransactionFeedIsInvalidatedByARegroup(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		fixture.spendOn(t, fixture.current, "NEW", "2026-11-02", "3.00", "Newsagent")
	})

	live.fixture.regroup(t)

	live.requireInvalidated(t, "a regroup writing a new event")
}

func TestTransactionFeedIsInvalidatedByARecategorisation(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})
	food := live.fixture.categoryCalled(t, "Dining")

	_, err := store.Mutate(context.Background(), live.fixture.env.Caller(t, live.fixture.user, store.ScopeReadWrite), store.AssignCategory,
		store.AssignCategoryArgs{Scope: payeeScope("bakery"), CategoryID: golem.InputValueOf(food)})
	require.NoError(t, err)

	live.requireInvalidated(t, "a recategorisation")
}

func TestTransactionFeedIsInvalidatedByAPayeeMerge(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	_, err := live.fixture.env.System.PayeeRules.Create(context.Background(), store.PayeeRules.Create(
		store.PayeeRules.UserID.Create(live.fixture.user.ID), store.PayeeRules.PayeeKey.Create("bakery"),
		store.PayeeRules.SameAs.Create("boulangerie"), store.PayeeRules.SameAsSource.Create(store.AliasWebsite)))
	require.NoError(t, err)

	live.requireInvalidated(t, "a payee merge")
}

func TestTransactionFeedIsInvalidatedByACategoryRename(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})
	category := live.fixture.categoryCalled(t, "Dining")

	_, err := live.fixture.env.System.Categories.Update(context.Background(), store.Categories.ByID.Value(category),
		store.Categories.Update(store.Categories.Name.Set("Food")), store.Categories.Select(store.Categories.ID))
	require.NoError(t, err)

	live.requireInvalidated(t, "a category rename")
}

func TestTransactionFeedIsInvalidatedByAPayeeRename(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		_, err := fixture.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
			store.PayeeIdentities.UserID.Create(fixture.user.ID), store.PayeeIdentities.PayeeKey.Create("bakery"),
			store.PayeeIdentities.DisplayName.Create("Bakery"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
			store.PayeeIdentities.Domain.Create("")))
		require.NoError(t, err)
	})

	_, err := live.fixture.env.System.PayeeIdentities.UpdateMany(context.Background(), store.PayeeIdentities.UserID.Eq(live.fixture.user.ID),
		store.PayeeIdentities.UpdateMany(store.PayeeIdentities.DisplayName.Set("Boulangerie Paul")))
	require.NoError(t, err)

	live.requireInvalidated(t, "a payee rename")
}

func TestTransactionFeedIsInvalidatedByAnAccountRename(t *testing.T) {
	live := newLiveFeed(t, func(*testing.T, ledgerFixture) {})

	_, err := live.fixture.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(live.fixture.current.id),
		store.Accounts.Update(store.Accounts.Name.Set("Joint account")), store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)

	live.requireInvalidated(t, "an account rename")
}

func TestTransactionFeedStaysQuietWithoutChanges(t *testing.T) {
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		newCategoryFixture(t, fixture.env, "bob").pay(t, payment{payee: "Bob shop", amount: "5.00"})
	})

	assert.False(t, invalidatedWithin(live.stream, quietPeriod), "transactionFeed was invalidated with no change after it opened")
}

func TestTransactionFeedIgnoresAnotherUsersChanges(t *testing.T) {
	var bob categoryFixture
	live := newLiveFeed(t, func(t *testing.T, fixture ledgerFixture) {
		bob = newCategoryFixture(t, fixture.env, "bob")
	})

	bob.pay(t, payment{payee: "Bob shop", amount: "5.00"})
	bob.regroup(t)
	_, err := live.fixture.env.System.Accounts.Update(context.Background(), store.Accounts.ByID.Value(bob.accountID),
		store.Accounts.Update(store.Accounts.Name.Set("Bob joint")), store.Accounts.Select(store.Accounts.ID))
	require.NoError(t, err)

	assert.False(t, invalidatedWithin(live.stream, quietPeriod), "transactionFeed was invalidated by another user's changes")
}

func TestEventRowsNameTheirKindsOfMove(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	toSavings := ledgerLine("OUT", "2026-11-03", "200.00", "DBIT", "Me", "VIR SEPA Epargne")
	toSavings.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	fixture.bankSends(t, fixture.current, toSavings)
	fixture.regroup(t)

	page := fetchFeedPage(t, fixture.env, fixture.user, map[string]any{})

	require.Len(t, page.Items, 1)
	assert.Equal(t, "move", page.Items[0].Kind)
	assert.Equal(t, "transfer", page.Items[0].MoveKind)
	assert.Equal(t, "oneSidedMove", page.Items[0].GroupedBy)
}

func (f ledgerFixture) shownDirections(t *testing.T, filters map[string]any) map[string]string {
	t.Helper()
	variables := map[string]any{"take": 60}
	for name, value := range filters {
		variables[name] = value
	}
	shown := map[string]string{}
	for _, item := range fetchFeedPage(t, f.env, f.user, variables).Items {
		shown[item.Description] = "none"
		if item.ShownDirection != nil {
			shown[item.Description] = item.ShownDirection.Direction
		}
	}
	return shown
}

func TestTransactionFeedShowsAOneSidedCreditMoveAsMoneyInOnItsAccount(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.cardRepaidFromCurrentSeenOnlyOnTheCard(t)

	onCard := fixture.shownDirections(t, map[string]any{"account": fixture.card.id.String()})
	everywhere := fixture.shownDirections(t, nil)

	assert.Equal(t, map[string]string{"REMBOURSEMENT CARTE": "CRDT"}, onCard)
	assert.Equal(t, map[string]string{"REMBOURSEMENT CARTE": "none"}, everywhere)
}

func TestTransactionFeedShowsATwoSidedMoveFromTheViewedAccountsSide(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.mixedLedger(t)
	fixture.regroup(t)

	fromCurrent := fixture.shownDirections(t, map[string]any{"account": fixture.current.id.String()})
	fromSavings := fixture.shownDirections(t, map[string]any{"account": fixture.savings.id.String()})

	moved := fixture.eventOf(t, fixture.recordID(t, fixture.savings, "MOVE-IN"))
	require.Equal(t, store.EventMove, moved.kind)
	assert.Equal(t, "DBIT", fromCurrent[moved.description])
	assert.Equal(t, "CRDT", fromSavings[moved.description])
}
