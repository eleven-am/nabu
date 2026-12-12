package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type pageOf struct {
	Items []json.RawMessage `json:"items"`
	Next  *string           `json:"next"`
}

func everyPageOf(t *testing.T, env *storetest.Env, user storetest.TestUser, query, root string, variables map[string]any) []json.RawMessage {
	t.Helper()
	var items []json.RawMessage
	asked := map[string]any{}
	for name, value := range variables {
		asked[name] = value
	}
	for pages := 0; ; pages++ {
		require.Less(t, pages, 50, "%s never ended", root)
		response := graphQLResponse(t, env, user, query, asked)
		var decoded struct {
			Data   map[string]pageOf `json:"data"`
			Errors []json.RawMessage `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(response), &decoded), response)
		require.Empty(t, decoded.Errors, response)
		page := decoded.Data[root]
		items = append(items, page.Items...)
		if page.Next == nil {
			return items
		}
		asked["after"] = *page.Next
	}
}

func listedKeysOf(t *testing.T, items []json.RawMessage) []string {
	t.Helper()
	ids := make([]string, len(items))
	seen := map[string]bool{}
	for i, raw := range items {
		var item struct {
			ID       string `json:"id"`
			PayeeKey string `json:"payeeKey"`
			Kind     string `json:"kind"`
			Account  *struct {
				ID string `json:"id"`
			} `json:"account"`
		}
		require.NoError(t, json.Unmarshal(raw, &item))
		ids[i] = item.ID + item.PayeeKey
		if item.Account != nil {
			ids[i] = item.Kind + item.Account.ID
		}
		require.False(t, seen[ids[i]], "%s listed twice", ids[i])
		seen[ids[i]] = true
	}
	return ids
}

func TestAlertsScrollPastTheFirstFifty(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	for i := range 55 {
		changedOn, _ := golem.NewDate(2026, 11, 1+i%20)
		_, err := env.System.Alerts.Create(context.Background(), store.Alerts.Create(
			store.Alerts.UserID.Create(alice.ID), store.Alerts.Kind.Create(store.AlertInviteLocked), store.Alerts.SeriesID.CreateNull(),
			store.Alerts.FromAmount.CreateNull(), store.Alerts.ToAmount.CreateNull(), store.Alerts.Currency.CreateNull(),
			store.Alerts.InviteEmail.Create(fmt.Sprintf("guest%d@example.test", i)), store.Alerts.ChangedOn.Create(changedOn)))
		require.NoError(t, err)
	}

	alerts := everyPageOf(t, env, alice, `query Alerts($after: String) { alerts(take: 20, after: $after) { items { id } next } }`, "alerts", nil)

	require.Len(t, listedKeysOf(t, alerts), 55)
}

func TestTheRecurringListScrollsPastTwoHundredSeries(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	amount, _ := golem.ParseDecimal("9.99")
	for i := range 201 {
		lastSeen, _ := golem.NewDate(2026, time.Month(1+i%12), 1+i%28)
		_, err := env.System.RecurringSerieses.Create(context.Background(), store.RecurringSerieses.Create(
			store.RecurringSerieses.UserID.Create(alice.ID), store.RecurringSerieses.PayeeKey.Create(fmt.Sprintf("payee%03d", i)),
			store.RecurringSerieses.Currency.Create("EUR"), store.RecurringSerieses.Amount.Create(amount),
			store.RecurringSerieses.Frequency.Create(store.RecurringMonthly), store.RecurringSerieses.Origin.Create(store.RecurringDetected),
			store.RecurringSerieses.LastSeen.Create(lastSeen), store.RecurringSerieses.Occurrences.Create(3),
			store.RecurringSerieses.AnchorOn.Create(lastSeen), store.RecurringSerieses.AnchorAmount.Create(amount)))
		require.NoError(t, err)
	}

	series := everyPageOf(t, env, alice, `query Series($after: String) { recurringList(take: 100, after: $after) { items { id } next } }`, "recurringList", nil)

	require.Len(t, listedKeysOf(t, series), 201)
}

func TestASeriesShowsItsHundredAndTwentyFirstPayment(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	var dates []string
	for month := range 121 {
		dates = append(dates, fmt.Sprintf("%04d-%02d-05", 2016+(10+month)/12, 1+(10+month)%12))
	}
	ledger.book(t, monthly("gym", "30.00", dates...)...)
	ledger.reconcile(t)
	seriesID := recurringSeriesOf(t, env.Caller(t, alice, store.ScopeRead))[0].id

	payments := everyPageOf(t, env, alice, `query Payments($seriesId: UUID!, $after: String) { recurringPayments(seriesId: $seriesId, take: 100, after: $after) { items { id } next } }`,
		"recurringPayments", map[string]any{"seriesId": seriesID.String()})

	require.Len(t, listedKeysOf(t, payments), 121)
}

func TestReviewListsEveryUncategorisedPayeePastTwoHundred(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	for i := range 201 {
		alice.pay(t, payment{payee: fmt.Sprintf("shop%03d", i), amount: "5.00"})
	}
	alice.regroup(t)

	payees := everyPageOf(t, env, alice.owner, `query Payees($after: String) { uncategorisedPayees(take: 100, after: $after) { items { payeeKey } next } }`, "uncategorisedPayees", nil)

	require.Len(t, listedKeysOf(t, payees), 201)
}

func TestNeedsALookListsEveryDoubtfulPaymentPastAHundred(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ledger.book(t, monthly("shop", "5.00", "2026-11-01")...)
	ctx := context.Background()
	record, _, err := env.System.Records.FindFirst(ctx, store.Records.Where(store.Records.UserID.Eq(alice.ID)), store.Records.Select(store.Records.ID))
	require.NoError(t, err)
	recordID, _ := golem.Value(record, store.Records.ID).Get()
	amount, _ := golem.ParseDecimal("5.00")
	for i := range 101 {
		date, _ := golem.NewDate(2026, time.Month(1+i%12), 1+i%28)
		_, err := env.System.Events.Create(ctx, store.Events.Create(
			store.Events.UserID.Create(alice.ID), store.Events.Kind.Create(store.EventPurchase), store.Events.MoveKind.Create(store.MoveNone),
			store.Events.Date.Create(date), store.Events.Week.Create(date), store.Events.Month.Create(date),
			store.Events.Amount.Create(amount), store.Events.Currency.Create("EUR"), store.Events.Direction.Create(store.DirectionDebit),
			store.Events.AccountID.Create(ledger.account), store.Events.FaceRecordID.Create(recordID), store.Events.CounterLabel.Create(""),
			store.Events.PayeeKey.Create("shop"), store.Events.CategoryReason.Create(store.CategoryReasonNone),
			store.Events.GroupedBy.Create(store.GroupedByOtherMoneyOut), store.Events.Doubt.Create(store.DoubtPossibleDuplicate),
			store.Events.Status.Create(store.RecordBooked), store.Events.Description.Create(fmt.Sprintf("doubt-%d", i)),
			store.Events.Counted.Create(true), store.Events.Spend.Create(amount), store.Events.Received.Create(golem.Decimal{})))
		require.NoError(t, err)
	}

	doubtful := everyPageOf(t, env, alice, `query Doubtful($after: String) { eventsToCheck(take: 60, after: $after) { items { id } next } }`, "eventsToCheck", nil)

	require.Len(t, listedKeysOf(t, doubtful), 101)
}

func TestSimilarPayeesOfferEveryMatchPastFifty(t *testing.T) {
	env := storetest.New(t)
	alice := newCategoryFixture(t, env, "alice")
	keys := make([]string, 52)
	for i := range keys {
		keys[i] = fmt.Sprintf("deliv%02d", i)
	}
	alice.payeesNamed(t, "Deliveroo", keys...)
	alice.regroup(t)

	similar := everyPageOf(t, env, alice.owner, `query Similar($after: String) { similarPayees(payeeKey: "deliv00", take: 20, after: $after) { items { payeeKey } next } }`,
		"similarPayees", nil)

	require.Len(t, listedKeysOf(t, similar), 51)
}

func TestAttentionListsEveryNoticePastTwoHundred(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	ctx := context.Background()
	account, err := env.System.Accounts.FindUnique(ctx, store.Accounts.ByID.Value(ledger.account), store.Accounts.Select(store.Accounts.BankSessionID))
	require.NoError(t, err)
	sessionID, _ := golem.Value(account, store.Accounts.BankSessionID).Get()
	for i := range 201 {
		_, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
			store.Accounts.UserID.Create(alice.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create(fmt.Sprintf("odd-%d", i)),
			store.Accounts.ExternalID.Create(fmt.Sprintf("odd-ext-%d", i)), store.Accounts.IBAN.Create(fmt.Sprintf("FR76ODD%d", i)),
			store.Accounts.Name.Create("Odd"), store.Accounts.Currency.Create("XXX"), store.Accounts.AccountType.Create("CACC")))
		require.NoError(t, err)
	}

	notices := everyPageOf(t, env, alice, `query Attention($after: String) { attention(take: 100, after: $after) { items { kind account { id } } next } }`, "attention", nil)

	unusable := 0
	for _, key := range listedKeysOf(t, notices) {
		if strings.HasPrefix(key, "account_currency_unusable") {
			unusable++
		}
	}
	require.Equal(t, 201, unusable)
}

func TestATransactionListsEveryBankLinePastSix(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	ledger := newRecurringLedger(t, env, alice)
	events := ledger.book(t, monthly("shop", "5.00", "2026-11-01", "2026-11-02", "2026-11-03", "2026-11-04", "2026-11-05", "2026-11-06", "2026-11-07")...)
	_, err := env.System.Records.UpdateMany(context.Background(), store.Records.UserID.Eq(alice.ID), store.Records.UpdateMany(store.Records.EventID.Set(events[0])))
	require.NoError(t, err)

	lines := everyPageOf(t, env, alice, `query Lines($eventId: UUID!, $after: String) { eventRecords(eventId: $eventId, take: 3, after: $after) { items { id } next } }`,
		"eventRecords", map[string]any{"eventId": events[0].String()})

	require.Len(t, listedKeysOf(t, lines), 7)
}

func TestEveryLineIsNamedByItsAccountPastFourHundredAccounts(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	newRecurringLedger(t, env, alice)
	ctx := context.Background()
	session, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(alice.ID), store.BankSessions.ExternalSessionID.Create("many-accounts"),
		store.BankSessions.AspspName.Create("Revolut"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	require.NoError(t, err)
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	var last golem.UUID
	for i := range 401 {
		row, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
			store.Accounts.UserID.Create(alice.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create(fmt.Sprintf("many-%d", i)),
			store.Accounts.ExternalID.Create(fmt.Sprintf("many-ext-%d", i)), store.Accounts.IBAN.Create(fmt.Sprintf("FR76%08d", i)),
			store.Accounts.Name.Create("Leo Morel"), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create("CACC")),
			store.Accounts.Select(store.Accounts.ID))
		require.NoError(t, err)
		last, _ = golem.Value(row, store.Accounts.ID).Get()
	}
	events := (&recurringLedger{env: env, owner: alice, account: last}).book(t, monthly("shop", "5.00", "2026-11-01")...)
	names, err := store.LoadAccountDisplayNames(ctx, []golem.UUID{last}, store.AccountFieldArgs{})
	require.NoError(t, err)
	require.NotEmpty(t, names[last])

	feed := everyPageOf(t, env, alice, `query Feed($event: UUID, $after: String) { transactionFeed(event: $event, after: $after) { items { accountName } next } }`,
		"transactionFeed", map[string]any{"event": events[0].String()})
	lines := everyPageOf(t, env, alice, `query Lines($eventId: UUID!, $after: String) { eventRecords(eventId: $eventId, after: $after) { items { accountName } next } }`,
		"eventRecords", map[string]any{"eventId": events[0].String()})

	for _, listed := range append(feed, lines...) {
		var named struct {
			AccountName string `json:"accountName"`
		}
		require.NoError(t, json.Unmarshal(listed, &named))
		require.Equal(t, names[last], named.AccountName)
	}
	require.Len(t, feed, 1)
	require.Len(t, lines, 1)
}

func TestSettingsListsEveryKeyInviteAndAppPastTwoHundred(t *testing.T) {
	env := storetest.New(t)
	admin := env.AddUser(t, "owner", store.RoleAdmin)
	ctx := context.Background()
	expires := env.Clock.Now().Add(240 * time.Hour)
	for i := range 201 {
		_, err := env.System.ApiKeys.Create(ctx, store.ApiKeys.Create(
			store.ApiKeys.UserID.Create(admin.ID), store.ApiKeys.Name.Create(fmt.Sprintf("key %d", i)), store.ApiKeys.Scope.Create(store.ScopeRead),
			store.ApiKeys.KeyHash.Create(fmt.Sprintf("hash-%d", i)), store.ApiKeys.Prefix.Create(fmt.Sprintf("p%d", i)), store.ApiKeys.ExpiresAt.Create(expires)))
		require.NoError(t, err)
		_, err = env.System.Invites.Create(ctx, store.Invites.Create(
			store.Invites.CreatedBy.Create(admin.ID), store.Invites.CodeHash.Create(fmt.Sprintf("code-%d", i)), store.Invites.Email.CreateNull(),
			store.Invites.ExpiresAt.Create(expires)))
		require.NoError(t, err)
		_, err = env.System.OAuthGrants.Create(ctx, store.OAuthGrants.Create(
			store.OAuthGrants.UserID.Create(admin.ID), store.OAuthGrants.ClientID.Create(fmt.Sprintf("https://app%d.example", i)),
			store.OAuthGrants.ClientName.Create(fmt.Sprintf("App %d", i)), store.OAuthGrants.Scope.Create(store.ScopeRead)))
		require.NoError(t, err)
	}

	for root, query := range map[string]string{
		"activeApiKeys":     `query Keys($after: String) { activeApiKeys(take: 100, after: $after) { items { id } next } }`,
		"openInvites":       `query Invites($after: String) { openInvites(take: 100, after: $after) { items { id } next } }`,
		"activeOAuthGrants": `query Grants($after: String) { activeOAuthGrants(take: 100, after: $after) { items { id } next } }`,
	} {
		require.Len(t, listedKeysOf(t, everyPageOf(t, env, admin, query, root, nil)), 201, root)
	}
}
