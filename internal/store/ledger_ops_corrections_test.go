package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

func correct[A any](t *testing.T, f ledgerFixture, mutation func(context.Context, *store.Caller[store.Principal], A) (bool, error), args A) {
	t.Helper()
	if _, err := store.Mutate(context.Background(), f.env.Caller(t, f.user, store.ScopeReadWrite), mutation, args); err != nil {
		t.Fatalf("correction: %v", err)
	}
}

func (f ledgerFixture) resyncAndRegroup(t *testing.T, account syncAccount, lines ...enablebanking.TransactionEntry) {
	t.Helper()
	f.bankSends(t, account, lines...)
	if again := f.regroup(t); again != (store.LedgerRegroup{}) {
		t.Fatalf("regroup after a re-sync = %+v, want the correction kept with nothing rewritten", again)
	}
}

func (f ledgerFixture) payeeRule(t *testing.T, payeeKey string) (golem.Null[string], store.AliasSource, bool) {
	t.Helper()
	rows, err := f.env.System.PayeeRules.FindMany(context.Background(),
		store.PayeeRules.Where(golem.And(store.PayeeRules.UserID.Eq(f.user.ID), store.PayeeRules.PayeeKey.Eq(payeeKey))),
		store.PayeeRules.Select(store.PayeeRules.SameAs, store.PayeeRules.SameAsSource, store.PayeeRules.OwnAccount))
	if err != nil || len(rows) != 1 {
		t.Fatalf("read payee rule %s: %d rows, %v", payeeKey, len(rows), err)
	}
	var sameAs golem.Null[string]
	sameAs.Value, sameAs.Valid = golem.Value(rows[0], store.PayeeRules.SameAs).Get()
	source, _ := golem.Value(rows[0], store.PayeeRules.SameAsSource).Get()
	ownAccount, _ := golem.Value(rows[0], store.PayeeRules.OwnAccount).Get()
	return sameAs, source, ownAccount
}

func TestMergeRecordsMakesOneEventThatSurvivesRegroupAndResync(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	lines := []enablebanking.TransactionEntry{
		ledgerLine("A", "2026-12-01", "12.00", "DBIT", "Bakery", "CARTE 01/12/26 BAKERY"),
		ledgerLine("B", "2026-12-04", "12.00", "DBIT", "Boulangerie Paul", "CARTE 03/12/26 PAUL"),
	}
	fixture.bankSends(t, fixture.current, lines...)
	fixture.regroup(t)
	first, second := fixture.recordID(t, fixture.current, "A"), fixture.recordID(t, fixture.current, "B")

	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: first, OtherRecordID: second})

	merged := fixture.eventOf(t, first)
	if len(merged.records) != 2 || merged.groupedBy != store.GroupedByCorrection {
		t.Fatalf("merged event = %+v, want both lines grouped by your correction", merged)
	}
	fixture.resyncAndRegroup(t, fixture.current, lines...)
	if again := fixture.eventOf(t, second); again.id != merged.id {
		t.Fatalf("after a re-sync the lines are in %s and %s, want one event", merged.id, again.id)
	}
}

func TestSplitRecordUndoesAMergeAndACardCopy(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	cardLine := ledgerLine("CARD-1", "2026-12-03", "4.20", "DBIT", "VOLTA", "VOLTA")
	cardLine.TransactionDate = "2026-12-01"
	fixture.bankSends(t, fixture.current, ledgerLine("ACC-1", "2026-12-02", "4.20", "DBIT", "VOLTA", "CARTE 01/12/26 VOLTA"))
	fixture.bankSends(t, fixture.card, cardLine)
	fixture.regroup(t)
	card := fixture.recordID(t, fixture.card, "CARD-1")
	if paired := fixture.eventOf(t, card); len(paired.records) != 2 {
		t.Fatalf("card copy = %+v, want two lines", paired)
	}

	correct(t, fixture, store.SplitRecord, store.RecordCorrectionArgs{RecordID: card})

	if apart := fixture.eventOf(t, card); len(apart.records) != 1 {
		t.Fatalf("split card line = %+v, want it alone", apart)
	}
	if events := fixture.events(t); len(events) != 2 {
		t.Fatalf("after a split there are %d events, want 2", len(events))
	}
	fixture.resyncAndRegroup(t, fixture.card, cardLine)

	account := fixture.recordID(t, fixture.current, "ACC-1")
	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: account, OtherRecordID: card})
	if merged := fixture.eventOf(t, card); len(merged.records) != 2 {
		t.Fatalf("merging after a split = %+v, want the two lines together again", merged)
	}
}

func TestMarkMoveForThePayeeMakesEveryLineToItAMove(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("TR-1", "2026-11-02", "500.00", "DBIT", "Trade Republic", "VIR SEPA Trade Republic"),
		ledgerLine("TR-2", "2026-12-02", "500.00", "DBIT", "Trade Republic", "VIR SEPA Trade Republic"),
	)
	fixture.regroup(t)
	first := fixture.recordID(t, fixture.current, "TR-1")
	if before := fixture.eventOf(t, first); before.kind != store.EventPurchase {
		t.Fatalf("wire to Trade Republic = %+v, want a purchase before the correction", before)
	}

	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: first, AlwaysForPayee: true})

	for _, entryReference := range []string{"TR-1", "TR-2"} {
		if event := fixture.eventOf(t, fixture.recordID(t, fixture.current, entryReference)); event.kind != store.EventMove || event.category.Valid {
			t.Errorf("%s = %+v, want an uncategorised move", entryReference, event)
		}
	}
	if _, _, ownAccount := fixture.payeeRule(t, "traderepublic"); !ownAccount {
		t.Fatal("the payee rule does not say Trade Republic is your own account")
	}
}

func TestMarkMoveNamesTheOtherAccount(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("OUT", "2026-12-02", "50.00", "DBIT", "Me", "VIR SEPA Me"))
	fixture.regroup(t)
	out := fixture.recordID(t, fixture.current, "OUT")

	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: out, AccountID: golem.InputValueOf(fixture.savings.id)})

	event := fixture.eventOf(t, out)
	if event.kind != store.EventMove || event.doubt != store.DoubtNone {
		t.Fatalf("marked move = %+v, want a move whose other side is named", event)
	}
}

func TestMarkNotMoveTurnsAnOwnAccountWireIntoAPurchase(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	out := ledgerLine("OUT", "2026-12-02", "50.00", "DBIT", "Me", "VIR SEPA Me")
	out.CreditorAccount = &enablebanking.AccountIdentifier{IBAN: "FR76savings"}
	fixture.bankSends(t, fixture.current, out)
	fixture.regroup(t)
	recordID := fixture.recordID(t, fixture.current, "OUT")
	if before := fixture.eventOf(t, recordID); before.kind != store.EventMove {
		t.Fatalf("wire naming your savings IBAN = %+v, want a move", before)
	}

	correct(t, fixture, store.MarkNotMove, store.RecordCorrectionArgs{RecordID: recordID})

	if after := fixture.eventOf(t, recordID); after.kind != store.EventPurchase {
		t.Fatalf("after Not a move = %+v, want a purchase", after)
	}
	fixture.resyncAndRegroup(t, fixture.current, out)
}

func TestMarkRefundAndMarkIncomeOverrideTheMoneyBackRule(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("PAID", "2026-11-01", "100.00", "DBIT", "Ron Weasley", "VIR SEPA Ron"),
		ledgerLine("BACK", "2026-11-20", "40.00", "CRDT", "Ron Weasley", "VIR SEPA Ron"),
		ledgerLine("GIFT", "2026-11-21", "25.00", "CRDT", "Aunt Muriel", "VIR SEPA Muriel"),
	)
	fixture.regroup(t)
	back, gift := fixture.recordID(t, fixture.current, "BACK"), fixture.recordID(t, fixture.current, "GIFT")
	if fixture.eventOf(t, back).kind != store.EventRefund || fixture.eventOf(t, gift).kind != store.EventIncome {
		t.Fatal("before corrections, want Ron's money back as a refund and the gift as income")
	}

	correct(t, fixture, store.MarkIncome, store.RecordCorrectionArgs{RecordID: back})
	correct(t, fixture, store.MarkRefund, store.RecordCorrectionArgs{RecordID: gift})

	if event := fixture.eventOf(t, back); event.kind != store.EventIncome || event.groupedBy != store.GroupedByCorrection {
		t.Errorf("Ron's money marked income = %+v", event)
	}
	if event := fixture.eventOf(t, gift); event.kind != store.EventRefund || event.groupedBy != store.GroupedByCorrection {
		t.Errorf("gift marked refund = %+v", event)
	}

	correct(t, fixture, store.MarkRefund, store.RecordCorrectionArgs{RecordID: back})
	if event := fixture.eventOf(t, back); event.kind != store.EventRefund {
		t.Errorf("marking refund after income = %+v, want the latest decision to win", event)
	}
}

func TestSamePayeeAndNotSamePayeeRekeyEvents(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("ANT", "2026-11-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/11/26 ANTHROPIC"),
		ledgerLine("CLAUDE", "2026-11-05", "20.00", "DBIT", "CLAUDE.AI SUBSCRIPTION", "CARTE 05/11/26 CLAUDE.AI"),
	)
	fixture.regroup(t)
	claude := fixture.recordID(t, fixture.current, "CLAUDE")
	key := fixture.eventOf(t, claude).payeeKey

	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: key, SameAs: "anthropic"})
	if event := fixture.eventOf(t, claude); event.payeeKey != "anthropic" {
		t.Fatalf("after Same payee the event is keyed %q, want anthropic", event.payeeKey)
	}
	if sameAs, source, _ := fixture.payeeRule(t, key); sameAs.Value != "anthropic" || source != store.AliasUser {
		t.Fatalf("payee rule = %v/%s, want same as anthropic by you", sameAs, source)
	}

	correct(t, fixture, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: key})
	if event := fixture.eventOf(t, claude); event.payeeKey != key {
		t.Fatalf("after Not the same payee the event is keyed %q, want %q", event.payeeKey, key)
	}
}

func TestAnotherUsersSamePayeeAndNotSamePayeeLeaveYourPayeesAlone(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("ANT", "2026-11-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/11/26 ANTHROPIC"),
		ledgerLine("CLAUDE", "2026-11-05", "20.00", "DBIT", "CLAUDE.AI SUBSCRIPTION", "CARTE 05/11/26 CLAUDE.AI"),
	)
	fixture.regroup(t)
	claude := fixture.recordID(t, fixture.current, "CLAUDE")
	key := fixture.eventOf(t, claude).payeeKey
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: key, SameAs: "anthropic"})
	mallory := fixture.env.Caller(t, fixture.env.AddUser(t, "mallory", store.RoleMember), store.ScopeReadWrite)

	_, notSameErr := store.Mutate(context.Background(), mallory, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: key})
	_, sameErr := store.Mutate(context.Background(), mallory, store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropic", SameAs: key})

	if notSameErr != nil || !errors.Is(sameErr, golem.Reason("UNKNOWN_PAYEE")) {
		t.Fatalf("another user's payee corrections: not same %v, same %v, want the first to change nothing and the second refused as UNKNOWN_PAYEE", notSameErr, sameErr)
	}
	if sameAs, source, _ := fixture.payeeRule(t, key); sameAs.Value != "anthropic" || source != store.AliasUser {
		t.Fatalf("your payee rule = %v/%s after another user's corrections, want same as anthropic by you", sameAs, source)
	}
	rules, err := fixture.env.System.PayeeRules.FindMany(context.Background(),
		store.PayeeRules.Where(golem.And(store.PayeeRules.UserID.Eq(fixture.user.ID), store.PayeeRules.PayeeKey.Eq("anthropic"))),
		store.PayeeRules.Select(store.PayeeRules.SameAs))
	if err != nil {
		t.Fatalf("read your anthropic rule: %v", err)
	}
	for _, rule := range rules {
		if sameAs, aliased := golem.Value(rule, store.PayeeRules.SameAs).Get(); aliased {
			t.Fatalf("another user's Same payee aliased your anthropic to %q", sameAs)
		}
	}
	if event := fixture.eventOf(t, claude); event.payeeKey != "anthropic" {
		t.Fatalf("your event is keyed %q after another user's corrections, want anthropic", event.payeeKey)
	}
}

func TestSamePayeeAndNotSamePayeeWriteOnlyThroughTheirOwnOperationGrant(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("ANT", "2026-11-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/11/26 ANTHROPIC"),
		ledgerLine("CLAUDE", "2026-11-05", "20.00", "DBIT", "CLAUDE.AI SUBSCRIPTION", "CARTE 05/11/26 CLAUDE.AI"),
	)
	fixture.regroup(t)
	claude := fixture.eventOf(t, fixture.recordID(t, fixture.current, "CLAUDE")).payeeKey
	ctx := context.Background()
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)

	attempts := map[string]error{
		"same payee":     store.SamePayeeOutsideItsOperation(ctx, caller, fixture.user.ID, store.SamePayeeArgs{PayeeKey: claude, SameAs: "anthropic"}),
		"not same payee": store.NotSamePayeeOutsideItsOperation(ctx, caller, fixture.user.ID, store.NotSamePayeeArgs{PayeeKey: claude}),
	}

	for operation, err := range attempts {
		if !errors.Is(err, golem.CodeForbidden) {
			t.Errorf("%s writing your payee rules without its operation grant: error = %v, want FORBIDDEN", operation, err)
		}
	}
	if found, err := fixture.env.System.PayeeRules.Count(ctx, store.PayeeRules.Where(store.PayeeRules.UserID.Eq(fixture.user.ID))); err != nil || found != 0 {
		t.Fatalf("payee rules written without the operation grant: %d, %v", found, err)
	}
	correct(t, fixture, store.SamePayee, store.SamePayeeArgs{PayeeKey: claude, SameAs: "anthropic"})
	correct(t, fixture, store.NotSamePayee, store.NotSamePayeeArgs{PayeeKey: "anthropic"})
	if sameAs, source, _ := fixture.payeeRule(t, claude); sameAs.Value != "anthropic" || source != store.AliasUser {
		t.Fatalf("your payee rule after Same payee = %v/%s, want same as anthropic by you", sameAs, source)
	}
}

func TestSamePayeeRefusesToAliasAPayeeToItself(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("ANT", "2026-11-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/11/26 ANTHROPIC"))
	fixture.regroup(t)
	_, err := store.Mutate(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeReadWrite), store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropic", SameAs: "anthropic"})
	if err == nil {
		t.Fatal("aliasing a payee to itself was accepted")
	}
}

func TestSamePayeeRefusesAPayeeNoPaymentGoesTo(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("ANT", "2026-11-01", "20.00", "DBIT", "ANTHROPIC PBC", "CARTE 01/11/26 ANTHROPIC"))
	fixture.regroup(t)
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)

	_, unknownSource := store.Mutate(context.Background(), caller, store.SamePayee, store.SamePayeeArgs{PayeeKey: "ghost", SameAs: "anthropic"})
	_, unknownTarget := store.Mutate(context.Background(), caller, store.SamePayee, store.SamePayeeArgs{PayeeKey: "anthropic", SameAs: "ghost"})

	assert.ErrorIs(t, unknownSource, golem.Reason("UNKNOWN_PAYEE"))
	assert.ErrorIs(t, unknownTarget, golem.Reason("UNKNOWN_PAYEE"))
	rules, err := fixture.env.System.PayeeRules.Count(context.Background(), store.PayeeRules.Where(store.PayeeRules.UserID.Eq(fixture.user.ID)))
	require.NoError(t, err)
	assert.Zero(t, rules)
}

func TestANameSharedByTwoPaidPayeesIsRefusedAsAmbiguous(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current,
		ledgerLine("A", "2026-11-01", "3.00", "DBIT", "Bakery", "CARTE 01/11/26 BAKERY"),
		ledgerLine("B", "2026-11-02", "4.00", "DBIT", "Bread Shop", "CARTE 02/11/26 BREAD SHOP"),
	)
	fixture.regroup(t)
	caller := fixture.env.Caller(t, fixture.user, store.ScopeRead)
	named := func(name string) (string, error) {
		return store.Query(context.Background(), caller, store.PayeeKeyNamed, store.PayeeNamedArgs{Operation: "link_payee", Name: name, Field: "payee"})
	}
	key, unique := named("Bakery")
	require.NoError(t, unique)
	breadShop := fixture.eventOf(t, fixture.recordID(t, fixture.current, "B")).payeeKey
	_, err := fixture.env.System.PayeeIdentities.Create(context.Background(), store.PayeeIdentities.Create(
		store.PayeeIdentities.UserID.Create(fixture.user.ID), store.PayeeIdentities.PayeeKey.Create(breadShop),
		store.PayeeIdentities.DisplayName.Create("Bakery"), store.PayeeIdentities.NameSource.Create(store.PayeeNamedByBank),
		store.PayeeIdentities.Domain.Create("")))
	require.NoError(t, err)

	_, shared := named("Bakery")

	assert.Equal(t, fixture.eventOf(t, fixture.recordID(t, fixture.current, "A")).payeeKey, key)
	assert.ErrorIs(t, shared, golem.Reason("AMBIGUOUS_PAYEE"))
	assert.ErrorContains(t, shared, "several payees share this name")
}

func TestLinkPayeeNamesTheRefusedTarget(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("A", "2026-11-01", "3.00", "DBIT", "Bakery", "CARTE 01/11/26 BAKERY"))
	fixture.regroup(t)
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)
	_, err := store.Mutate(t.Context(), caller, store.LinkPayeeByName, store.LinkPayeeByNameArgs{Payee: "Bakery", SameAs: "Unknown target"})
	var inputError *golem.Error
	require.ErrorAs(t, err, &inputError)
	require.Equal(t, "same_as", inputError.InputField)

	_, err = store.Mutate(t.Context(), caller, store.LinkPayeeByName, store.LinkPayeeByNameArgs{Payee: "Bakery", SameAs: "Bakery"})
	require.ErrorAs(t, err, &inputError)
	require.Equal(t, "same_as", inputError.InputField)
	require.Equal(t, "link_payee", inputError.Operation)
}

func TestCorrectionsRefuseAnotherUsersRecord(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	fixture.bankSends(t, fixture.current, ledgerLine("A", "2026-12-01", "12.00", "DBIT", "Bakery", "CARTE 01/12/26 BAKERY"))
	recordID := fixture.recordID(t, fixture.current, "A")
	mallory := fixture.env.AddUser(t, "mallory", store.RoleMember)

	_, err := store.Mutate(context.Background(), fixture.env.Caller(t, mallory, store.ScopeReadWrite), store.SplitRecord, store.RecordCorrectionArgs{RecordID: recordID})

	if err == nil {
		t.Fatal("a correction on another user's record was accepted")
	}
}

func (f ledgerFixture) counterAccountOf(t *testing.T, recordID golem.UUID) golem.Null[golem.UUID] {
	t.Helper()
	row, err := f.env.System.Events.FindUnique(context.Background(), store.Events.ByID.Value(f.eventOf(t, recordID).id),
		store.Events.Select(store.Events.CounterAccountID))
	if err != nil {
		t.Fatalf("read event of %s: %v", recordID, err)
	}
	var counter golem.Null[golem.UUID]
	counter.Value, counter.Valid = golem.Value(row, store.Events.CounterAccountID).Get()
	return counter
}

func TestMarkMoveForThePayeeRemembersTheAccountForEveryLine(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	book := holdingsBook{env: fixture.env, owner: fixture.user, session: fixture.session}
	for ago := 12; ago >= 1; ago-- {
		saved := "0.00"
		switch {
		case ago <= 3:
			saved = "450.00"
		case ago <= 6:
			saved = "300.00"
		case ago <= 9:
			saved = "150.00"
		}
		book.balance(t, fixture.savings.id, "CLBD", gapDay(fixture.env, ago), saved, "EUR")
	}
	references := []string{"FS-1", "FS-2", "FS-3"}
	for i, ago := range []int{9, 6, 3} {
		fixture.bankSends(t, fixture.current, ledgerLine(references[i], gapDay(fixture.env, ago), "150.00", "DBIT", "Holiday Fund", "VIR SEPA Holiday Fund"))
	}
	fixture.regroup(t)
	first := fixture.recordID(t, fixture.current, "FS-1")

	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: first, AccountID: golem.InputValueOf(fixture.savings.id), AlwaysForPayee: true})

	for _, reference := range references {
		recordID := fixture.recordID(t, fixture.current, reference)
		if event, counter := fixture.eventOf(t, recordID), fixture.counterAccountOf(t, recordID); event.kind != store.EventMove || event.doubt != store.DoubtNone || counter.Value != fixture.savings.id {
			t.Errorf("%s = %+v to %v, want a move to the savings account you picked", reference, event, counter)
		}
	}
	requireAttentionKinds(t, attentionOf(t, fixture.env, fixture.user))

	correct(t, fixture, store.MarkMove, store.MarkMoveArgs{RecordID: first, AlwaysForPayee: true})

	second := fixture.recordID(t, fixture.current, "FS-2")
	if event, counter := fixture.eventOf(t, second), fixture.counterAccountOf(t, second); event.doubt != store.DoubtOtherSideUnknown || counter.Valid {
		t.Fatalf("after Always with no account, FS-2 = %+v to %v, want the remembered account cleared", event, counter)
	}
	requireAttentionKinds(t, attentionOf(t, fixture.env, fixture.user), store.AttentionBalanceGap)
}

func TestMarkMoveRefusesTheLinesOwnAccountAndAnAccountYouDoNotHave(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	bobs := newHoldingsBook(t, fixture.env, fixture.env.AddUser(t, "bob", store.RoleMember)).typedAccount(t, "bobsavings", "EUR", "SVGS")
	fixture.bankSends(t, fixture.current, ledgerLine("OUT", "2026-12-02", "50.00", "DBIT", "Me", "VIR SEPA Me"))
	fixture.regroup(t)
	out := fixture.recordID(t, fixture.current, "OUT")
	caller := fixture.env.Caller(t, fixture.user, store.ScopeReadWrite)

	refusals := []struct {
		account golem.UUID
		reason  string
	}{
		{fixture.current.id, "INVALID_ACCOUNT"},
		{bobs, "UNKNOWN_ACCOUNT"},
		{golem.UUID{1}, "UNKNOWN_ACCOUNT"},
	}
	for _, refused := range refusals {
		_, err := store.Mutate(context.Background(), caller, store.MarkMove, store.MarkMoveArgs{RecordID: out, AccountID: golem.InputValueOf(refused.account), AlwaysForPayee: true})
		if !errors.Is(err, golem.Reason(refused.reason)) {
			t.Errorf("marking a move to %s: error = %v, want %s", refused.account, err, refused.reason)
		}
	}
}

func TestMergeRecordsRefusesToMixCurrenciesBeyondOneExchange(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	dollars := fixture.addTypedAccount(t, "dollars", "USD", "CACC")
	arrivedLine := ledgerLine("IN", "2026-12-02", "108.00", "CRDT", "Leo", "Payment from Leo")
	arrivedLine.TransactionAmount.Currency = "USD"
	fixture.bankSends(t, fixture.current,
		ledgerLine("OUT", "2026-12-01", "100.00", "DBIT", "Leo", "VIR SEPA LEO"),
		ledgerLine("FEE", "2026-12-01", "5.00", "DBIT", "Frais", "FRAIS VIREMENT"),
		ledgerLine("CHG", "2026-12-03", "30.00", "DBIT", "Fnac", "CARTE 03/12/26 FNAC"),
		ledgerLine("BACK", "2026-12-05", "12.00", "CRDT", "Fnac", "AVOIR FNAC"))
	fixture.bankSends(t, dollars, arrivedLine)
	fixture.regroup(t)
	out, fee, arrived := fixture.recordID(t, fixture.current, "OUT"), fixture.recordID(t, fixture.current, "FEE"), fixture.recordID(t, dollars, "IN")

	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: arrived, OtherRecordID: out})
	if exchange := fixture.eventOf(t, out); len(exchange.records) != 2 || exchange.kind != store.EventMove || exchange.moveKind != store.MoveExchange || exchange.amount != "100" {
		t.Fatalf("merged €100 debit and $108 credit = %+v, want an exchange of €100", exchange)
	}

	_, err := store.Mutate(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeReadWrite), store.MergeRecords, store.MergeRecordsArgs{RecordID: fee, OtherRecordID: out})
	if !errors.Is(err, golem.Reason("MIXED_CURRENCIES")) {
		t.Fatalf("merging a euro fee into a euro-dollar exchange: error = %v, want MIXED_CURRENCIES", err)
	}
	if exchange := fixture.eventOf(t, out); len(exchange.records) != 2 || exchange.moveKind != store.MoveExchange {
		t.Fatalf("after the refused merge the exchange is %+v, want it unchanged", exchange)
	}

	charge, back := fixture.recordID(t, fixture.current, "CHG"), fixture.recordID(t, fixture.current, "BACK")
	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: charge, OtherRecordID: back})
	if netted := fixture.eventOf(t, charge); len(netted.records) != 2 || netted.kind != store.EventPurchase || netted.amount != "18" || netted.direction != store.DirectionDebit {
		t.Fatalf("merged €30 charge and €12 credit = %+v, want an €18 purchase", netted)
	}
}

func TestMergeRecordsIgnoresAnOlderTieToALineTheBankNoLongerHas(t *testing.T) {
	fixture := newLedgerFixture(t, "alice")
	dollars := fixture.addTypedAccount(t, "dollars", "USD", "CACC")
	arrivedLine := ledgerLine("IN", "2026-12-02", "108.00", "CRDT", "Leo", "Payment from Leo")
	arrivedLine.TransactionAmount.Currency = "USD"
	fixture.bankSends(t, fixture.current,
		ledgerLine("OUT", "2026-12-01", "100.00", "DBIT", "Leo", "VIR SEPA LEO"),
		ledgerLine("FEE", "2026-12-01", "5.00", "DBIT", "Frais", "FRAIS VIREMENT"))
	fixture.bankSends(t, dollars, arrivedLine)
	fixture.regroup(t)
	out, fee, arrived := fixture.recordID(t, fixture.current, "OUT"), fixture.recordID(t, fixture.current, "FEE"), fixture.recordID(t, dollars, "IN")
	correct(t, fixture, store.MergeRecords, store.MergeRecordsArgs{RecordID: arrived, OtherRecordID: out})
	if _, err := fixture.env.System.Records.Update(context.Background(), store.Records.ByID.Value(arrived), store.Records.Update(store.Records.GoneAt.Set(fixture.env.Clock.Now()))); err != nil {
		t.Fatalf("drop the dollar line: %v", err)
	}
	fixture.regroup(t)

	_, err := store.Mutate(context.Background(), fixture.env.Caller(t, fixture.user, store.ScopeReadWrite), store.MergeRecords, store.MergeRecordsArgs{RecordID: fee, OtherRecordID: out})

	if err != nil {
		t.Fatalf("merging a euro fee with a euro debit whose dollar partner is gone: %v", err)
	}
	if merged := fixture.eventOf(t, out); len(merged.records) != 2 || merged.id != fixture.eventOf(t, fee).id {
		t.Fatalf("merged €100 debit and €5 fee = %+v, want one event holding both", merged)
	}
}
