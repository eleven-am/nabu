package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

var attentionRunCounter int

func attentionSession(t *testing.T, env *storetest.Env, owner storetest.TestUser, status store.SessionStatus, validUntil time.Time) golem.UUID {
	t.Helper()
	return bankConnection(t, env, owner, fmt.Sprintf("Bank %d", attentionRunCounter+1), status, validUntil)
}

func bankConnection(t *testing.T, env *storetest.Env, owner storetest.TestUser, bank string, status store.SessionStatus, validUntil time.Time) golem.UUID {
	t.Helper()
	attentionRunCounter++
	row, err := env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(owner.ID), store.BankSessions.ExternalSessionID.Create(fmt.Sprintf("attention-%s-%d", owner.Username, attentionRunCounter)),
		store.BankSessions.AspspName.Create(bank), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.Status.Create(status), store.BankSessions.ValidUntil.Create(validUntil)), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	id, _ := golem.Value(row, store.BankSessions.ID).Get()
	return id
}

func attentionRun(t *testing.T, env *storetest.Env, owner storetest.TestUser, status store.SyncStatus, finishedAt time.Time) golem.UUID {
	t.Helper()
	attentionRunCounter++
	row, err := env.System.SyncRuns.Create(context.Background(), store.SyncRuns.Create(
		store.SyncRuns.UserID.Create(owner.ID), store.SyncRuns.JobID.Create(fmt.Sprintf("job-%s-%d", owner.Username, attentionRunCounter)),
		store.SyncRuns.Trigger.Create(store.TriggerScheduled), store.SyncRuns.Status.Create(status),
		store.SyncRuns.FinishedAt.Create(finishedAt)), store.SyncRuns.Select(store.SyncRuns.ID))
	if err != nil {
		t.Fatalf("create sync run: %v", err)
	}
	id, _ := golem.Value(row, store.SyncRuns.ID).Get()
	return id
}

func attentionOf(t *testing.T, env *storetest.Env, user storetest.TestUser) []store.AttentionItem {
	t.Helper()
	items, err := store.EveryPage(context.Background(), env.Caller(t, user, store.ScopeRead), store.Attention, store.AttentionArgs{})
	if err != nil {
		t.Fatalf("attention: %v", err)
	}
	return items
}

func attentionKinds(items []store.AttentionItem) []store.AttentionKind {
	kinds := make([]store.AttentionKind, len(items))
	for i, item := range items {
		kinds[i] = item.Kind
	}
	return kinds
}

func requireAttentionKinds(t *testing.T, items []store.AttentionItem, want ...store.AttentionKind) {
	t.Helper()
	got := attentionKinds(items)
	if len(got) != len(want) {
		t.Fatalf("attention kinds = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("attention kinds = %v, want %v", got, want)
		}
	}
}

func TestAttentionFlagsConsentExpiringWithinTheWarningWindowOnly(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	soon := attentionSession(t, env, alice, store.SessionActive, now.Add(48*time.Hour))
	attentionSession(t, env, alice, store.SessionActive, now.Add(10*24*time.Hour))

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionConsentExpiring)
	got, _ := golem.Value(*items[0].BankSession, store.BankSessions.ID).Get()
	if got != soon || !items[0].At.Equal(now.Add(48*time.Hour)) {
		t.Fatalf("item = session %s at %s, want session %s at %s", got, items[0].At, soon, now.Add(48*time.Hour))
	}
}

func TestAttentionFlagsExpiredConsentWhetherOrNotTheStatusWasUpdatedYet(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	attentionSession(t, env, alice, store.SessionExpired, now.Add(-24*time.Hour))
	attentionSession(t, env, alice, store.SessionActive, now.Add(-time.Minute))
	attentionSession(t, env, alice, store.SessionRevoked, now.Add(-time.Hour))
	attentionSession(t, env, alice, store.SessionReplaced, now.Add(-time.Hour))

	requireAttentionKinds(t, attentionOf(t, env, alice), store.AttentionConsentExpired, store.AttentionConsentRevoked, store.AttentionConsentExpired)
}

func TestAttentionReportsOnlyTheLatestFinishedSyncRun(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	attentionRun(t, env, alice, store.SyncFailed, now.Add(-3*time.Hour))
	attentionRun(t, env, alice, store.SyncSucceeded, now.Add(-time.Hour))
	if items := attentionOf(t, env, alice); len(items) != 0 {
		t.Fatalf("a later successful run left %v", attentionKinds(items))
	}

	failed := attentionRun(t, env, alice, store.SyncFailed, now.Add(-time.Minute))
	items := attentionOf(t, env, alice)
	requireAttentionKinds(t, items, store.AttentionSyncFailed)
	if got, _ := golem.Value(*items[0].SyncRun, store.SyncRuns.ID).Get(); got != failed {
		t.Fatalf("item points at run %s, want %s", got, failed)
	}

	attentionRun(t, env, alice, store.SyncPartial, now)
	requireAttentionKinds(t, attentionOf(t, env, alice), store.AttentionSyncPartial)
}

func TestAttentionIgnoresRunsThatHaveNotFinished(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	attentionRun(t, env, alice, store.SyncFailed, env.Clock.Now().Add(-time.Hour))
	if _, err := env.System.SyncRuns.Create(context.Background(), store.SyncRuns.Create(
		store.SyncRuns.UserID.Create(alice.ID), store.SyncRuns.JobID.Create("queued-job"),
		store.SyncRuns.Trigger.Create(store.TriggerManual), store.SyncRuns.Status.Create(store.SyncQueued))); err != nil {
		t.Fatalf("create queued run: %v", err)
	}

	requireAttentionKinds(t, attentionOf(t, env, alice), store.AttentionSyncFailed)
}

func TestAttentionFlagsAccountsWithAnUnusableCurrency(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	book.account(t, "good", "EUR")
	odd := book.account(t, "odd", "XXX")

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionCurrencyUnusable)
	if got, _ := golem.Value(*items[0].Account, store.Accounts.ID).Get(); got != odd {
		t.Fatalf("item points at account %s, want %s", got, odd)
	}
}

func TestAttentionIsOrderedByUrgencyThenTime(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	newHoldingsBook(t, env, alice).account(t, "odd", "")
	attentionRun(t, env, alice, store.SyncPartial, now.Add(-time.Hour))
	attentionSession(t, env, alice, store.SessionActive, now.Add(60*time.Hour))
	attentionSession(t, env, alice, store.SessionActive, now.Add(24*time.Hour))
	attentionSession(t, env, alice, store.SessionExpired, now.Add(-time.Hour))

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items,
		store.AttentionConsentExpired, store.AttentionConsentExpiring, store.AttentionConsentExpiring,
		store.AttentionSyncPartial, store.AttentionCurrencyUnusable)
	if !items[1].At.Before(items[2].At) {
		t.Fatalf("expiring consents are not soonest first: %s then %s", items[1].At, items[2].At)
	}
}

func TestAttentionNeverIncludesAnotherUsersItems(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	now := env.Clock.Now()
	attentionSession(t, env, bob, store.SessionExpired, now.Add(-time.Hour))
	attentionRun(t, env, bob, store.SyncFailed, now)
	newHoldingsBook(t, env, bob).account(t, "odd", "XXX")

	if items := attentionOf(t, env, alice); len(items) != 0 {
		t.Fatalf("alice sees %v from bob", attentionKinds(items))
	}
}

func TestAttentionIgnoresOldConnectionsOfABankThatWasReconnected(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	bankConnection(t, env, alice, "Revolut", store.SessionExpired, now.Add(-180*24*time.Hour))
	bankConnection(t, env, alice, "REVOLUT", store.SessionExpired, now.Add(-90*24*time.Hour))
	bankConnection(t, env, alice, "Revolut", store.SessionActive, now.Add(13*24*time.Hour))

	requireAttentionKinds(t, attentionOf(t, env, alice))
}

func TestAttentionFlagsEachBankOnceByItsCurrentConnection(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	now := env.Clock.Now()
	bankConnection(t, env, alice, "Revolut", store.SessionExpired, now.Add(-90*24*time.Hour))
	current := bankConnection(t, env, alice, "Revolut", store.SessionActive, now.Add(48*time.Hour))
	bankConnection(t, env, alice, "Boursorama", store.SessionExpired, now.Add(-90*24*time.Hour))
	bankConnection(t, env, alice, "Boursorama", store.SessionExpired, now.Add(-time.Hour))

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionConsentExpired, store.AttentionConsentExpiring)
	if got, _ := golem.Value(*items[1].BankSession, store.BankSessions.ID).Get(); got != current {
		t.Fatalf("expiring item is session %s, want the current Revolut connection %s", got, current)
	}
}

func gapDay(env *storetest.Env, daysAgo int) string {
	return env.Clock.Now().UTC().AddDate(0, 0, -daysAgo).Format("2006-01-02")
}

func (b holdingsBook) flatBalances(t *testing.T, account golem.UUID, amount, currency string, fromDaysAgo, toDaysAgo int) {
	t.Helper()
	for ago := fromDaysAgo; ago >= toDaysAgo; ago-- {
		b.balance(t, account, "CLBD", gapDay(b.env, ago), amount, currency)
	}
}

func (b holdingsBook) bankSends(t *testing.T, account golem.UUID, lines ...enablebanking.TransactionEntry) {
	t.Helper()
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: b.env.Clock.Now()}
	if _, err := store.IngestRecords(context.Background(), b.env.System, b.owner.ID, account, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	if _, err := store.RegroupLedger(context.Background(), b.env.System, b.owner.ID); err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}
}

func (b holdingsBook) gapLine(daysAgo int, direction store.Direction, amount, currency, remittance string) enablebanking.TransactionEntry {
	attentionRunCounter++
	line := ledgerLine(fmt.Sprintf("gap-%d", attentionRunCounter), gapDay(b.env, daysAgo), amount, string(direction), "Shop", remittance)
	line.TransactionAmount.Currency = currency
	return line
}

func (b holdingsBook) booked(t *testing.T, account golem.UUID, daysAgo int, direction store.Direction, amount, currency string) {
	t.Helper()
	b.bankSends(t, account, b.gapLine(daysAgo, direction, amount, currency, "SHOP"))
}

func (b holdingsBook) typedAccount(t *testing.T, name, currency, accountType string) golem.UUID {
	t.Helper()
	row, err := b.env.System.Accounts.Create(context.Background(), store.Accounts.Create(
		store.Accounts.UserID.Create(b.owner.ID), store.Accounts.BankSessionID.Create(b.session),
		store.Accounts.AccountKey.Create("key-"+name), store.Accounts.ExternalID.Create("ext-"+b.owner.Username+"-"+name),
		store.Accounts.IBAN.Create("FR76"+name), store.Accounts.Name.Create(name),
		store.Accounts.Currency.Create(currency), store.Accounts.AccountType.Create(accountType)), store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create %s account %s: %v", accountType, name, err)
	}
	id, _ := golem.Value(row, store.Accounts.ID).Get()
	return id
}

func TestAttentionReportsOneBalanceGapPerAccountAfterTheOtherKinds(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	flat := book.account(t, "flat", "GBP")
	twice := book.account(t, "twice", "EUR")
	explained := book.account(t, "explained", "EUR")
	book.flatBalances(t, flat, "100.00", "GBP", 20, 5)
	book.booked(t, flat, 15, store.DirectionCredit, "4852.38", "GBP")
	for ago := 40; ago >= 1; ago-- {
		amount := "500.00"
		if ago <= 30 {
			amount = "300.00"
		}
		if ago <= 10 {
			amount = "400.00"
		}
		book.balance(t, twice, "CLBD", gapDay(env, ago), amount, "EUR")
	}
	book.flatBalances(t, explained, "50.00", "EUR", 20, 5)
	book.balance(t, explained, "CLBD", gapDay(env, 4), "30.00", "EUR")
	book.balance(t, explained, "CLBD", gapDay(env, 3), "30.00", "EUR")
	book.balance(t, explained, "CLBD", gapDay(env, 2), "30.00", "EUR")
	book.balance(t, explained, "CLBD", gapDay(env, 1), "30.00", "EUR")
	book.booked(t, explained, 4, store.DirectionDebit, "20.00", "EUR")
	attentionSession(t, env, alice, store.SessionExpired, env.Clock.Now().Add(-24*time.Hour))

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionConsentExpired, store.AttentionBalanceGap, store.AttentionBalanceGap)
	byAccount := make(map[golem.UUID]store.AttentionItem)
	for _, item := range items[1:] {
		id, _ := golem.Value(*item.Account, store.Accounts.ID).Get()
		byAccount[id] = item
	}
	flatItem := byAccount[flat]
	if flatItem.Gap == nil || flatItem.Gap.Amount.String() != "-4852.38" || flatItem.Gap.Currency != "GBP" || flatItem.Gap.Others != 0 {
		t.Fatalf("flat gap = %+v, want -4852.38 GBP with no others", flatItem.Gap)
	}
	twiceItem := byAccount[twice]
	if twiceItem.Gap == nil || twiceItem.Gap.Amount.String() != "100" || twiceItem.Gap.Others != 1 || twiceItem.Gap.From.String() != gapDay(env, 10) {
		t.Fatalf("twice gap = %+v, want the latest gap +100 from %s with 1 other", twiceItem.Gap, gapDay(env, 10))
	}
	gapStart := env.Clock.Now().UTC().AddDate(0, 0, -10)
	if wantAt := time.Date(gapStart.Year(), gapStart.Month(), gapStart.Day(), 0, 0, 0, 0, time.UTC); !twiceItem.At.Equal(wantAt) {
		t.Fatalf("twice at = %s, want %s", twiceItem.At, wantAt)
	}
	if _, flagged := byAccount[explained]; flagged {
		t.Fatalf("an account whose balance moves match its transactions was flagged")
	}
}

func TestAttentionReconcilesTheCurrentAccountOnItsOwnLinesBesideItsCardCopy(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	current := book.account(t, "current", "EUR")
	card := book.typedAccount(t, "card", "EUR", "CARD")
	for ago := 10; ago >= 1; ago-- {
		amount := "200.00"
		if ago <= 7 {
			amount = "150.00"
		}
		book.balance(t, current, "CLBD", gapDay(env, ago), amount, "EUR")
	}
	purchase := fmt.Sprintf("CARTE %s VOLTA", env.Clock.Now().UTC().AddDate(0, 0, -7).Format("02/01/06"))
	book.bankSends(t, current, book.gapLine(7, store.DirectionDebit, "50.00", "EUR", purchase))
	book.bankSends(t, card, book.gapLine(7, store.DirectionDebit, "50.00", "EUR", purchase))

	requireAttentionKinds(t, attentionOf(t, env, alice))
}

func (b holdingsBook) savingsFilledByAOneSidedMove(t *testing.T, savingsAfter string) {
	t.Helper()
	current := b.account(t, "current", "EUR")
	savings := b.typedAccount(t, "savings", "EUR", "SVGS")
	for ago := 10; ago >= 1; ago-- {
		amount := "100.00"
		if ago <= 6 {
			amount = savingsAfter
		}
		b.balance(t, savings, "CLBD", gapDay(b.env, ago), amount, "EUR")
	}
	toSavings := b.gapLine(6, store.DirectionDebit, "200.00", "EUR", "VIR SEPA Epargne")
	toSavings.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	b.bankSends(t, current, toSavings)
}

func TestAttentionAddsTheStatedMissingSideOfAOneSidedMove(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	newHoldingsBook(t, env, alice).savingsFilledByAOneSidedMove(t, "300.00")

	requireAttentionKinds(t, attentionOf(t, env, alice))
}

func TestAttentionStillReportsARealGapBesideAOneSidedMove(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	newHoldingsBook(t, env, alice).savingsFilledByAOneSidedMove(t, "200.00")

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionBalanceGap)
	if gap := items[0].Gap; gap == nil || gap.Amount.String() != "-100" || gap.From.String() != gapDay(env, 6) {
		t.Fatalf("gap = %+v, want the real missing -100 from %s", gap, gapDay(env, 6))
	}
}

func TestAttentionIgnoresAccountsWhoseOnlyBalancesAreInformational(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	amex := book.account(t, "amex", "EUR")
	for ago := 10; ago >= 1; ago-- {
		amount := "0.00"
		if ago <= 6 {
			amount = "-80.00"
		}
		book.balance(t, amex, "INFO", gapDay(env, ago), amount, "EUR")
	}

	requireAttentionKinds(t, attentionOf(t, env, alice))
}

func TestAttentionReconcilesTheWholeHistoryButReportsOnlyRecentGaps(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "history", "EUR")
	for ago := 130; ago >= 1; ago-- {
		amount := "500.00"
		if ago <= 100 {
			amount = "300.00"
		}
		if ago <= 20 {
			amount = "350.00"
		}
		book.balance(t, account, "CLBD", gapDay(env, ago), amount, "EUR")
	}

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionBalanceGap)
	gap := items[0].Gap
	if gap == nil || gap.Amount.String() != "50" || gap.Others != 0 || gap.From.String() != gapDay(env, 20) {
		t.Fatalf("gap = %+v, want only the recent +50 from %s", gap, gapDay(env, 20))
	}
}

func TestAttentionDoesNotReportAGapThatBeganBeforeTheWindow(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "old", "EUR")
	for ago := 130; ago >= 1; ago-- {
		amount := "500.00"
		if ago <= 100 {
			amount = "300.00"
		}
		book.balance(t, account, "CLBD", gapDay(env, ago), amount, "EUR")
	}

	requireAttentionKinds(t, attentionOf(t, env, alice))
}

func TestAttentionReportsAGapThatStartsOnTheFirstDayOfTheWindow(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "edge", "EUR")
	for ago := 120; ago >= 1; ago-- {
		amount := "500.00"
		if ago <= 89 {
			amount = "420.00"
		}
		book.balance(t, account, "CLBD", gapDay(env, ago), amount, "EUR")
	}

	items := attentionOf(t, env, alice)

	requireAttentionKinds(t, items, store.AttentionBalanceGap)
	if gap := items[0].Gap; gap == nil || gap.Amount.String() != "-80" || gap.From.String() != gapDay(env, 89) {
		t.Fatalf("gap = %+v, want -80 from %s", gap, gapDay(env, 89))
	}
}

func TestAttentionCountsEveryMovementOnceWhenTheHistorySpansSeveralPages(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	book := newHoldingsBook(t, env, alice)
	account := book.account(t, "busy", "EUR")
	book.flatBalances(t, account, "1000.00", "EUR", 20, 5)
	lines := make([]enablebanking.TransactionEntry, 501)
	for i := range lines {
		lines[i] = book.gapLine(4, store.DirectionDebit, "1.00", "EUR", "SHOP")
	}
	book.bankSends(t, account, lines...)
	for ago := 4; ago >= 1; ago-- {
		book.balance(t, account, "CLBD", gapDay(env, ago), "499.00", "EUR")
	}

	items := attentionOf(t, env, alice)

	for _, item := range items {
		if item.Kind == store.AttentionBalanceGap {
			t.Fatalf("gap = %+v, want 501 debits of 1.00 to explain the drop from 1000 to 499 exactly", item.Gap)
		}
	}
}
