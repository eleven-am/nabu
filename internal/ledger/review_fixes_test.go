package ledger_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestCardCopyPairThatLooksInternalMirrorsAsOneUnit(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "210.00", "2026-11-30", "TDF EMIS VIA CB 27/11/26 Revolut**8053*"), "2026-11-27")
	accountCopy := line(t, "copy", boursoCurrent, debit, "210.00", "2026-11-28", "TDF EMIS VIA CB 27/11/26 Revolut CB*9012")
	toppedUp := withCode(line(t, "topped", revolutEUR, credit, "210.00", "2026-11-28", "Apple Pay Top-Up by *7342"), "TOPUP")
	move := requireTogether(t, groupOwn([]ledger.Record{toppedUp, accountCopy, card}), "card", "copy", "topped")
	if move.Kind != ledger.Move || move.MoveKind != ledger.TopUp || move.Doubt != ledger.NoDoubt || move.CounterAccountID != revolutEUR {
		t.Errorf("card top-up seen on card, account and Revolut = %+v, want one top-up move with no doubt", move)
	}

	shop := cardDated(line(t, "card", boursoCard, debit, "50.00", "2026-11-30", "CARTE 27/11/26 FNAC"), "2026-11-27")
	shopCopy := line(t, "copy", boursoCurrent, debit, "50.00", "2026-11-28", "CARTE 27/11/26 FNAC CB*9012")
	pocket := line(t, "pocket", revolutEUR, credit, "50.00", "2026-11-28", "To EUR")
	events := groupOwn([]ledger.Record{shop, shopCopy, pocket})
	requireTogether(t, events, "card", "copy")
	requireKind(t, eventOf(t, events, "card"), ledger.Purchase, ledger.NoDoubt)
}

func TestRefundAndIncomeCorrectionsStopAMove(t *testing.T) {
	pocket := line(t, "in", revolutEUR, credit, "50.00", "2026-08-22", "To EUR")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{pocket}, withCorrections(ledger.Correction{RecordID: "in", Kind: ledger.CorrectRefund})), "in"), ledger.Refund, ledger.NoDoubt)
	topUp := withCode(line(t, "top", revolutEUR, credit, "50.00", "2026-08-22", "Payment from X"), "TOPUP")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{topUp}, withCorrections(ledger.Correction{RecordID: "top", Kind: ledger.CorrectIncome})), "top"), ledger.Income, ledger.NoDoubt)

	out := line(t, "out", revolutVault, debit, "50.00", "2026-08-22", "")
	out.EntryReference, pocket.EntryReference = "shared", "shared"
	events := groupOwn([]ledger.Record{out, pocket}, withCorrections(ledger.Correction{RecordID: "in", Kind: ledger.CorrectIncome}))
	requireAlone(t, events, "out", "in")
	requireKind(t, eventOf(t, events, "in"), ledger.Income, ledger.NoDoubt)
}

func TestTiedChargeAndCancellationOnOneAccountIsAPurchaseNettedToZero(t *testing.T) {
	charge := line(t, "a", boursoCurrent, debit, "30.00", "2026-08-01", "CARTE 01/08/26 FNAC")
	cancelled := line(t, "b", boursoCurrent, credit, "30.00", "2026-08-02", "ANNULATION FNAC")
	event := requireTogether(t, groupOwn([]ledger.Record{charge, cancelled}, withCorrections(ledger.Correction{RecordID: "a", Kind: ledger.CorrectTogether, OtherRecordID: "b"})), "a", "b")
	if event.Kind != ledger.Purchase || event.MoveKind != ledger.NotAMove || event.Amount != 0 || event.Direction != ledger.Debit {
		t.Errorf("tied charge and cancellation = %+v, want a purchase netted to zero", event)
	}

	sent := line(t, "a", boursoCurrent, debit, "30.00", "2026-08-01", "VIR SEPA LEO MOREL")
	arrived := line(t, "b", revolutEUR, credit, "30.00", "2026-08-02", "Payment from Leo")
	move := requireTogether(t, groupOwn([]ledger.Record{sent, arrived}, withCorrections(ledger.Correction{RecordID: "a", Kind: ledger.CorrectTogether, OtherRecordID: "b"})), "a", "b")
	if move.Kind != ledger.Move || move.CounterAccountID != revolutEUR {
		t.Errorf("tied mirror across accounts = %+v, want a move", move)
	}
}

func TestALineKeptApartCanStillBeAOneSidedMove(t *testing.T) {
	out := paidTo(line(t, "out", boursoCurrent, debit, "300.00", "2026-08-22", "VIR SEPA TRADE REPUBLIC"), "Trade Republic")
	events := groupOwn([]ledger.Record{out}, withCorrections(
		ledger.Correction{RecordID: "out", Kind: ledger.CorrectApart},
		ledger.Correction{RecordID: "out", Kind: ledger.CorrectMove}))
	requireKind(t, eventOf(t, events, "out"), ledger.Move, ledger.OtherSideUnknown)
}

func TestWeakEvidenceNeverPairsWithALineNamingAThirdParty(t *testing.T) {
	subscription := paidTo(line(t, "sub", boursoCurrent, debit, "9.99", "2026-08-01", "PRLV SEPA REVOLUT"), "Revolut")
	alice := paidBy(line(t, "pay", revolutEUR, credit, "9.99", "2026-08-02", "Payment from Alice"), "Alice")
	events := groupOwn([]ledger.Record{subscription, alice})
	requireAlone(t, events, "sub", "pay")
	requireKind(t, eventOf(t, events, "sub"), ledger.Purchase, ledger.NoDoubt)
}

func TestProcessorStarFollowedByACodeKeepsTheLeftSide(t *testing.T) {
	cases := map[string]string{
		"AMZN Mktp FR*AB12CD":                     "amznmktpfr",
		"Remitly* R39308934516":                   "remitly",
		"3CPAYMENT*11311451 STAR LONDON":          "starlondon",
		"SumUp *OEUF LA CREPER":                   "oeuflacreper",
		"TDF EMIS VIA CB 27/11/26 Revolut**8053*": "revolut",
	}
	for name, want := range cases {
		if got := ledger.PayeeKeyOf(payment("", name)); got != want {
			t.Errorf("PayeeKeyOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestPossibleDuplicateCardLinesOfferNoPossibleMove(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "15.00", "2026-08-01", "CARTE 01/08/26 FNAC"), "2026-08-01")
	accountCopy := line(t, "copy", boursoCurrent, debit, "15.00", "2026-08-01", "CARTE 01/08/26 DARTY CB*9012")
	back := paidBy(line(t, "back", revolutEUR, credit, "15.00", "2026-08-06", "Payment from Bob"), "Bob")
	events := groupOwn([]ledger.Record{card, accountCopy, back})
	requireKind(t, eventOf(t, events, "card"), ledger.Purchase, ledger.PossibleDuplicate)
	requireKind(t, eventOf(t, events, "back"), ledger.Income, ledger.NoDoubt)
}

func TestCompanyFormsAreDroppedOnlyAtTheEndOfTheName(t *testing.T) {
	cases := map[string]string{
		"ANTHROPIC PBC":             "anthropic",
		"ANTHROPIC IRELAND LIMITED": "anthropicireland",
		"AQUA SPA":                  "aquaspa",
		"AB INBEV":                  "abinbev",
	}
	for name, want := range cases {
		if got := ledger.PayeeKeyOf(payment(name, "")); got != want {
			t.Errorf("PayeeKeyOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func inCurrency(record ledger.Record, currency string) ledger.Record {
	record.Currency = currency
	return record
}

func TestTiedDebitAndCreditInTwoCurrenciesIsAnExchangeKeepingBothAmounts(t *testing.T) {
	sent := line(t, "a", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA LEO MOREL")
	arrived := inCurrency(line(t, "b", revolutUSD, credit, "108.00", "2026-08-02", "Payment from Leo"), "USD")
	events := groupOwn([]ledger.Record{arrived, sent}, withCorrections(ledger.Correction{RecordID: "b", Kind: ledger.CorrectTogether, OtherRecordID: "a"}))
	exchange := requireTogether(t, events, "a", "b")
	sentAmount, _ := ledger.ParseAmount("100.00")
	arrivedAmount, _ := ledger.ParseAmount("108.00")
	if exchange.Kind != ledger.Move || exchange.MoveKind != ledger.Exchange || exchange.Amount != sentAmount || exchange.Currency != "EUR" ||
		exchange.CounterAmount != arrivedAmount || exchange.CounterCurrency != "USD" || exchange.CounterAccountID != revolutUSD {
		t.Errorf("tied €100 debit and $108 credit = %+v, want an exchange of €100 into $108", exchange)
	}
	if slices.ContainsFunc(events, func(event ledger.Event) bool { return event.Kind == ledger.Income }) {
		t.Errorf("tied exchange produced income: %+v", events)
	}
}

func TestTiedLinesInSeveralCurrenciesAreNeverNetted(t *testing.T) {
	sent := line(t, "a", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA LEO MOREL")
	arrived := inCurrency(line(t, "b", revolutUSD, credit, "108.00", "2026-08-02", "Payment from Leo"), "USD")
	fee := line(t, "c", boursoCurrent, debit, "5.00", "2026-08-01", "FRAIS VIREMENT")
	events := groupOwn([]ledger.Record{sent, arrived, fee}, withCorrections(
		ledger.Correction{RecordID: "a", Kind: ledger.CorrectTogether, OtherRecordID: "b"},
		ledger.Correction{RecordID: "c", Kind: ledger.CorrectTogether, OtherRecordID: "a"}))
	requireAlone(t, events, "a", "b", "c")
	if arrivedEvent := eventOf(t, events, "b"); arrivedEvent.Currency != "USD" || arrivedEvent.Amount != arrived.Amount {
		t.Errorf("$108 credit tied across currencies = %+v, want its own amount kept", arrivedEvent)
	}
}
