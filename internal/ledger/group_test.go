package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	debit  = ledger.Debit
	credit = ledger.Credit
)

func TestG1GoneAndCancelledRecordsBelongToNoEvent(t *testing.T) {
	gone := line(t, "gone", boursoCard, debit, "54.00", "2026-12-05", "ANTHROPIC IRELAND")
	gone.Status, gone.Gone = ledger.Pending, true
	cancelled := line(t, "cancelled", boursoCard, debit, "12.00", "2026-12-05", "KLM")
	cancelled.Status = ledger.Cancelled
	kept := line(t, "kept", boursoCard, debit, "54.00", "2026-12-06", "CARTE 05/12/26 ANTHROPIC IRELAND")
	events := groupOwn([]ledger.Record{gone, cancelled, kept})
	if len(events) != 1 || events[0].FaceRecordID != "kept" {
		t.Fatalf("events = %+v, want only the live record", events)
	}
}

func TestG2RecordsTiedTogetherAreOneEvent(t *testing.T) {
	card := line(t, "card", boursoCard, debit, "39.99", "2026-08-02", "CARTE 01/08/26 APPLE.COM/BILL")
	other := line(t, "other", boursoCurrent, debit, "39.99", "2026-08-20", "PRLV SEPA ITUNES")
	events := groupOwn([]ledger.Record{card, other}, withCorrections(ledger.Correction{RecordID: "other", Kind: ledger.CorrectTogether, OtherRecordID: "card"}))
	event := requireTogether(t, events, "card", "other")
	if event.GroupedBy != ledger.ByCorrection || event.Kind != ledger.Purchase {
		t.Errorf("tied event = %+v, want a purchase grouped by your correction", event)
	}
}

func TestG2ARecordSetApartStandsAlone(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4327213"), "2026-07-03")
	accountCopy := line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPARIO 4 CB*9012")
	tie := ledger.Correction{RecordID: "copy", Kind: ledger.CorrectTogether, OtherRecordID: "card"}
	apart := ledger.Correction{RecordID: "copy", Kind: ledger.CorrectApart}
	requireAlone(t, groupOwn([]ledger.Record{card, accountCopy}, withCorrections(apart)), "card", "copy")
	requireAlone(t, groupOwn([]ledger.Record{card, accountCopy}, withCorrections(tie, apart)), "card", "copy")
}

func TestG2AMoveCorrectionMakesAMoveAndCanNameTheAccount(t *testing.T) {
	wire := paidTo(line(t, "wire", boursoCurrent, debit, "500.00", "2026-10-01", "VIR SEPA TRADE REPUBLIC"), "Trade Republic")
	unnamed := groupOwn([]ledger.Record{wire}, withCorrections(ledger.Correction{RecordID: "wire", Kind: ledger.CorrectMove}))
	requireKind(t, eventOf(t, unnamed, "wire"), ledger.Move, ledger.OtherSideUnknown)
	named := groupOwn([]ledger.Record{wire}, withCorrections(ledger.Correction{RecordID: "wire", Kind: ledger.CorrectMove, AccountID: revolutEUR}))
	if event := eventOf(t, named, "wire"); event.Kind != ledger.Move || event.CounterAccountID != revolutEUR || event.Doubt != ledger.NoDoubt {
		t.Errorf("named move = %+v, want a move to the account you picked", event)
	}
	always := groupOwn([]ledger.Record{wire}, withRules(ledger.PayeeRule{PayeeKey: "traderepublic", OwnAccount: true}))
	requireKind(t, eventOf(t, always, "wire"), ledger.Move, ledger.OtherSideUnknown)
}

func TestG2NotAMoveBeatsEveryMoveRule(t *testing.T) {
	out := line(t, "out", revolutEUR, debit, "200.00", "2026-09-07", "To EUR Holiday Fund")
	in := line(t, "in", revolutVault, credit, "200.00", "2026-09-07", "")
	in.EntryReference = "out"
	events := groupOwn([]ledger.Record{out, in}, withCorrections(ledger.Correction{RecordID: "out", Kind: ledger.CorrectNotMove}))
	requireAlone(t, events, "out", "in")
	requireKind(t, eventOf(t, events, "out"), ledger.Purchase, ledger.NoDoubt)
	requireKind(t, eventOf(t, events, "in"), ledger.Income, ledger.NoDoubt)
}

func TestG2RefundAndIncomeCorrectionsDecideMoneyIn(t *testing.T) {
	sent := paidTo(line(t, "sent", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA HUGO M"), "Hugo M")
	back := paidBy(line(t, "back", revolutEUR, credit, "40.00", "2026-08-22", "From Hugo M"), "Hugo M")
	gift := paidBy(line(t, "gift", revolutEUR, credit, "500.00", "2026-08-23", "From Hugo M"), "Hugo M")
	events := groupOwn([]ledger.Record{sent, back, gift}, withCorrections(
		ledger.Correction{RecordID: "back", Kind: ledger.CorrectIncome},
		ledger.Correction{RecordID: "gift", Kind: ledger.CorrectRefund},
	))
	requireKind(t, eventOf(t, events, "back"), ledger.Income, ledger.NoDoubt)
	requireKind(t, eventOf(t, events, "gift"), ledger.Refund, ledger.NoDoubt)
}

func TestG3SameBankIDInTwoAccounts(t *testing.T) {
	cardCopy := line(t, "card", boursoCard, debit, "54.00", "2026-12-05", `ANTHROPIC IRELAND\+14152360599\ IE`)
	accountCopy := line(t, "account", boursoCurrent, debit, "54.00", "2026-12-05", "PAIEMENT EN ATTENTE")
	cardCopy.Status, accountCopy.Status = ledger.Pending, ledger.Pending
	cardCopy.EntryReference, accountCopy.EntryReference = "avis-1", "avis-1"
	purchase := requireTogether(t, groupOwn([]ledger.Record{accountCopy, cardCopy}), "card", "account")
	if purchase.Kind != ledger.Purchase || purchase.GroupedBy != ledger.BySameBankID || purchase.Status != ledger.Pending || purchase.PayeeKey != "anthropicireland" {
		t.Errorf("pending copies = %+v, want one pending purchase named by the card copy", purchase)
	}

	out := line(t, "out", revolutEUR, debit, "4.50", "2026-12-01", "To EUR Holiday Fund")
	in := line(t, "in", revolutVault, credit, "4.50", "2026-12-01", "")
	out.EntryReference, in.EntryReference = "move-1", "move-1"
	move := requireTogether(t, groupOwn([]ledger.Record{in, out}), "out", "in")
	if move.Kind != ledger.Move || move.GroupedBy != ledger.BySameBankID || move.CounterAccountID != revolutVault || move.PayeeKey != "" {
		t.Errorf("pocket move = %+v, want one move to the vault", move)
	}

	differs := line(t, "in", revolutVault, credit, "4.51", "2026-12-01", "")
	differs.EntryReference = "move-1"
	events := groupOwn([]ledger.Record{out, differs})
	if event := eventOf(t, events, "in"); len(event.RecordIDs) != 1 {
		t.Errorf("amounts differ but grouped: %+v", event)
	}
}

func TestG4CardLineAndAccountLinePairOnTheCardUseDate(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "12.40", "2026-08-02", "CARTE 01/08/26 VOLTA LYON 47 4489848"), "2026-08-01")
	accountCopy := line(t, "copy", boursoCurrent, debit, "12.40", "2026-08-04", "CARTE 01/08/26 VOLTA LYON 47 CB*9012")
	event := requireTogether(t, groupOwn([]ledger.Record{accountCopy, card}), "card", "copy")
	if event.Kind != ledger.Purchase || event.GroupedBy != ledger.ByCardCopy || event.PayeeKey != "voltalyon47" {
		t.Errorf("card accountCopy = %+v, want one purchase at Volta Lyon 47", event)
	}

	otherDay := line(t, "copy", boursoCurrent, debit, "12.40", "2026-08-04", "CARTE 02/08/26 VOLTA LYON 47 CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{otherDay, card}), "card", "copy")
}

func TestG4BookingDateWithinThreeDaysWhenOneSideHasNoPurchaseDate(t *testing.T) {
	card := line(t, "card", boursoCard, debit, "42.00", "2026-11-30", "AMAZON MKTPLACE")
	accountCopy := line(t, "copy", boursoCurrent, debit, "42.00", "2026-12-01", "CARTE 27/11/26 AMAZON MKTPLACE CB*9012")
	requireTogether(t, groupOwn([]ledger.Record{accountCopy, card}), "card", "copy")

	late := line(t, "copy", boursoCurrent, debit, "42.00", "2026-12-01", "CARTE 26/11/26 AMAZON MKTPLACE CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{late, card}), "card", "copy")
}

func TestG4EqualNumbersOfIdenticalLinesPairOffInDateOrder(t *testing.T) {
	records := []ledger.Record{
		cardDated(line(t, "card-1", boursoCard, debit, "17.48", "2026-12-04", "AKWABBA"), "2026-12-03"),
		cardDated(line(t, "card-2", boursoCard, debit, "17.48", "2026-12-04", "AKWABBA"), "2026-12-03"),
		line(t, "copy-1", boursoCurrent, debit, "17.48", "2026-12-05", "CARTE 03/12/26 AKWABBA CB*9012"),
		line(t, "copy-2", boursoCurrent, debit, "17.48", "2026-12-05", "CARTE 03/12/26 AKWABBA CB*9012"),
	}
	events := groupOwn(records)
	requireTogether(t, events, "card-1", "copy-1")
	requireTogether(t, events, "card-2", "copy-2")
}

func TestG4UndecidableCopiesAreLeftAsPossibleDuplicates(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "15.80", "2026-07-06", "CARTE 05/07/26 TY VORN 0396620"), "2026-07-05")
	secondCard := cardDated(line(t, "card-2", boursoCard, debit, "15.80", "2026-07-05", "CARTE 05/07/26 TY VORN 0396620"), "2026-07-05")
	accountCopy := line(t, "copy", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 TY VORN 03 CB*9012")
	unequal := groupOwn([]ledger.Record{card, secondCard, accountCopy})
	for _, id := range []string{"card", "card-2", "copy"} {
		requireKind(t, eventOf(t, unequal, id), ledger.Purchase, ledger.PossibleDuplicate)
	}
	requireAlone(t, unequal, "card", "card-2", "copy")

	otherPayee := line(t, "copy", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 LE BISTROT CB*9012")
	different := groupOwn([]ledger.Record{card, otherPayee})
	requireAlone(t, different, "card", "copy")
	requireKind(t, eventOf(t, different, "copy"), ledger.Purchase, ledger.PossibleDuplicate)
}

func TestG4NeedsBothSidesOfOneBankConnectionAndACardLineOnTheAccount(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "9.99", "2026-10-03", "CARTE 03/10/26 MONOPRIX"), "2026-10-03")
	wire := line(t, "wire", boursoCurrent, debit, "9.99", "2026-10-03", "VIR SEPA MONOPRIX")
	requireAlone(t, groupOwn([]ledger.Record{card, wire}), "card", "wire")
	amexLine := cardDated(line(t, "amex-line", amexCard, debit, "9.99", "2026-10-03", "MONOPRIX"), "2026-10-03")
	accountCopy := line(t, "copy", boursoCurrent, debit, "9.99", "2026-10-03", "CARTE 03/10/26 MONOPRIX CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{amexLine, accountCopy}), "amex-line", "copy")
}

func TestG5MirroredRecordsWithInternalEvidenceAreOneMove(t *testing.T) {
	sent := line(t, "sent", boursoCurrent, debit, "210.00", "2026-11-27", "TDF EMIS VIA CB 27/11/26 Revolut**8053*")
	toppedUp := withCode(line(t, "topped", revolutEUR, credit, "210.00", "2026-11-28", "Apple Pay Top-Up by *7342"), "TOPUP")
	move := requireTogether(t, groupOwn([]ledger.Record{toppedUp, sent}), "sent", "topped")
	if move.Kind != ledger.Move || move.MoveKind != ledger.TopUp || move.GroupedBy != ledger.ByMirroredMove || move.CounterAccountID != revolutEUR {
		t.Errorf("top-up = %+v, want one top-up move", move)
	}
}

func TestG5CardBillNamingTheCardsBankPairsWithinSevenDays(t *testing.T) {
	bill := paidTo(line(t, "bill", boursoCurrent, debit, "1221.67", "2026-12-29", "PRLV SEPA AMERICAN EXPRESS CARTE-FRANCE"), "American Express Carte-France")
	arrived := line(t, "arrived", amexCard, credit, "1221.67", "2026-12-23", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	move := requireTogether(t, groupOwn([]ledger.Record{bill, arrived}), "bill", "arrived")
	if move.Kind != ledger.Move || move.MoveKind != ledger.CardBill {
		t.Errorf("card bill = %+v, want a card-bill move", move)
	}
	late := line(t, "arrived", amexCard, credit, "1221.67", "2026-12-21", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	requireAlone(t, groupOwn([]ledger.Record{bill, late}), "bill", "arrived")
}

func TestG5TwoEquallyCloseCandidatesAreLeft(t *testing.T) {
	sent := line(t, "sent", boursoCurrent, debit, "400.00", "2026-11-12", "VIR SEPA REVOLUT")
	first := line(t, "first", revolutEUR, credit, "400.00", "2026-11-11", "Payment from Leo")
	second := line(t, "second", revolutVault, credit, "400.00", "2026-11-13", "")
	events := groupOwn([]ledger.Record{sent, first, second})
	requireAlone(t, events, "sent", "first", "second")
}

func TestG5ClosestInTimeWins(t *testing.T) {
	sent := line(t, "sent", boursoCurrent, debit, "400.00", "2026-11-12", "VIR SEPA REVOLUT")
	near := line(t, "near", revolutEUR, credit, "400.00", "2026-11-12", "Payment from Leo")
	far := line(t, "far", revolutVault, credit, "400.00", "2026-11-14", "")
	events := groupOwn([]ledger.Record{far, sent, near})
	requireTogether(t, events, "sent", "near")
	requireAlone(t, events, "far")
}

func TestG5MirrorWithoutEvidenceIsAPossibleMove(t *testing.T) {
	rent := paidTo(line(t, "rent", boursoCurrent, debit, "760.00", "2026-10-01", "VIR SEPA MARCHAND ELOISE"), "Marchand Eloise")
	salary := paidBy(line(t, "salary", revolutEUR, credit, "760.00", "2026-10-01", "Salary"), "Employer SAS")
	events := groupOwn([]ledger.Record{rent, salary})
	requireAlone(t, events, "rent", "salary")
	requireKind(t, eventOf(t, events, "rent"), ledger.Purchase, ledger.PossibleMove)
	requireKind(t, eventOf(t, events, "salary"), ledger.Income, ledger.PossibleMove)
}

func TestCounterpartyIBANOfAnotherOwnAccountMakesAMoveAndNamesTheAccount(t *testing.T) {
	sent := line(t, "sent", revolutEUR, debit, "300.00", "2026-10-02", "To Leo Morel")
	sent.CreditorIBAN = "FR7630001000010000000000001"
	decoy := line(t, "decoy", revolutVault, credit, "300.00", "2026-10-02", "")
	arrived := line(t, "arrived", boursoCurrent, credit, "300.00", "2026-10-04", "VIR SEPA LEO MOREL")
	events := groupOwn([]ledger.Record{sent, decoy, arrived})
	move := requireTogether(t, events, "sent", "arrived")
	if move.Kind != ledger.Move || move.CounterAccountID != boursoCurrent {
		t.Errorf("IBAN move = %+v, want the Boursorama account as the other side", move)
	}

	alone := groupOwn([]ledger.Record{sent})
	if event := eventOf(t, alone, "sent"); event.Kind != ledger.Move || event.CounterAccountID != boursoCurrent || event.Doubt != ledger.NoDoubt {
		t.Errorf("one-sided IBAN move = %+v, want the account known", event)
	}

	ownIBAN := line(t, "self", revolutEUR, debit, "300.00", "2026-10-02", "To Marin D")
	ownIBAN.CreditorIBAN = "LT121000011101001000"
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{ownIBAN}), "self"), ledger.Purchase, ledger.NoDoubt)
}

func TestExactIdentifierBeatsWording(t *testing.T) {
	coded := withCode(line(t, "card", revolutEUR, debit, "12.00", "2026-10-02", "To EUR Holiday Fund"), "CARD_PAYMENT")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{coded}), "card"), ledger.Purchase, ledger.NoDoubt)
	uncoded := line(t, "pocket", revolutEUR, debit, "12.00", "2026-10-02", "To EUR Holiday Fund")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{uncoded}), "pocket"), ledger.Move, ledger.NoDoubt)
}

func TestG6ExchangeTiedByTheInstructedAmount(t *testing.T) {
	out := line(t, "out", revolutEUR, debit, "100.00", "2026-08-31", "Exchanged to USD")
	in := line(t, "in", revolutUSD, credit, "108.00", "2026-08-31", "Exchanged to USD")
	in.Currency = "USD"
	out.InstructedAmount, out.InstructedCurrency = in.Amount, "USD"
	decoy := line(t, "decoy", revolutUSD, credit, "50.00", "2026-08-31", "Payment from Alex")
	decoy.Currency = "USD"
	move := requireTogether(t, groupOwn([]ledger.Record{in, decoy, out}), "out", "in")
	if move.MoveKind != ledger.Exchange || move.CounterAmount != in.Amount || move.CounterCurrency != "USD" || move.CounterAccountID != revolutUSD {
		t.Errorf("exchange = %+v, want −100 EUR and +108 USD", move)
	}
}

func TestG6ExchangeTiedByWordingWhenNoExchangeDetailsAreSent(t *testing.T) {
	out := line(t, "out", revolutEUR, debit, "100.00", "2026-08-31", "Exchanged to USD")
	in := line(t, "in", revolutUSD, credit, "108.00", "2026-08-31", "Exchanged to USD")
	in.Currency = "USD"
	requireTogether(t, groupOwn([]ledger.Record{in, out}), "out", "in")

	second := line(t, "second", revolutUSD, credit, "20.00", "2026-08-31", "Exchanged to USD")
	second.Currency = "USD"
	events := groupOwn([]ledger.Record{in, out, second})
	requireAlone(t, events, "out", "in", "second")
	requireKind(t, eventOf(t, events, "out"), ledger.Move, ledger.NoDoubt)

	onlyOne := groupOwn([]ledger.Record{out})
	if event := eventOf(t, onlyOne, "out"); event.MoveKind != ledger.Exchange || event.GroupedBy != ledger.ByOneSidedMove || event.CounterAccountID != revolutUSD {
		t.Errorf("one-sided exchange = %+v, want G7 to name the USD account", event)
	}
}

func TestG7OneSidedMoveFindsTheOnlySavingsPocket(t *testing.T) {
	fromVault := line(t, "from-vault", revolutEUR, credit, "200.00", "2026-09-07", "To EUR")
	event := eventOf(t, groupOwn([]ledger.Record{fromVault}), "from-vault")
	if event.Kind != ledger.Move || event.GroupedBy != ledger.ByOneSidedMove || event.CounterAccountID != revolutVault || event.Doubt != ledger.NoDoubt {
		t.Errorf("vault move = %+v, want a one-sided move from the vault", event)
	}
	named := eventOf(t, groupOwn([]ledger.Record{line(t, "to-pocket", revolutEUR, debit, "8.00", "2026-09-07", "To EUR Holiday Fund")}), "to-pocket")
	if named.CounterAccountID != revolutVault || named.CounterLabel != "Holiday Fund" {
		t.Errorf("named pocket move = %+v, want the pocket found by name", named)
	}

	twoPockets := append(ownAccounts(), ledger.Account{ID: "vault-2", ConnectionID: "revolut-session", Bank: revolut, Type: ledger.SavingsAccount, Currency: "EUR", Name: "Holidays"})
	events := ledger.Group(ledger.Ledger{Records: []ledger.Record{fromVault}, Accounts: twoPockets})
	unknown := eventOf(t, events, "from-vault")
	if unknown.Kind != ledger.Move || unknown.CounterAccountID != "" || unknown.Doubt != ledger.OtherSideUnknown {
		t.Errorf("ambiguous pocket = %+v, want a move whose other side is unknown", unknown)
	}
	unconnected := eventOf(t, groupOwn([]ledger.Record{line(t, "to-trip", revolutEUR, debit, "8.00", "2026-09-07", "To EUR Trip")}), "to-trip")
	if unconnected.Kind != ledger.Move || unconnected.CounterLabel != "Trip" || unconnected.Doubt != ledger.OtherSideUnknown {
		t.Errorf("unconnected pocket = %+v, want a labelled move with the account unknown", unconnected)
	}
}

func TestG8MoneyBackFromAPayeeYouPaidIsARefund(t *testing.T) {
	sent := paidTo(line(t, "sent", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA HUGO M"), "Hugo M")
	back := paidBy(line(t, "back", revolutEUR, credit, "40.00", "2026-08-22", "From Hugo M"), "Hugo M")
	gift := paidBy(line(t, "gift", revolutEUR, credit, "100.01", "2026-08-23", "From Hugo M"), "Hugo M")
	events := groupOwn([]ledger.Record{sent, back, gift})
	refund := eventOf(t, events, "back")
	if refund.Kind != ledger.Refund || refund.PayeeKey != "hugom" || refund.RefundOfRecordID != "" || refund.GroupedBy != ledger.ByMoneyBack {
		t.Errorf("Ron's repayment = %+v, want a refund against the payee only", refund)
	}
	requireKind(t, eventOf(t, events, "gift"), ledger.Income, ledger.NoDoubt)

	exact := paidBy(line(t, "exact", revolutEUR, credit, "100.00", "2026-08-22", "From Hugo M"), "Hugo M")
	if linked := eventOf(t, groupOwn([]ledger.Record{sent, exact}), "exact"); linked.RefundOfRecordID != "sent" {
		t.Errorf("exact repayment = %+v, want it linked to the payment", linked)
	}
}

func TestG8TwelveMonthWindow(t *testing.T) {
	paid := paidTo(line(t, "paid", boursoCurrent, debit, "120.00", "2026-06-02", "VIR SEPA SNCF"), "SNCF")
	cases := map[string]ledger.EventKind{"2027-06-02": ledger.Refund, "2027-06-03": ledger.Income, "2026-06-01": ledger.Income}
	for date, want := range cases {
		back := paidBy(line(t, "back", boursoCurrent, credit, "30.00", date, "VIR SEPA SNCF"), "SNCF")
		if got := eventOf(t, groupOwn([]ledger.Record{paid, back}), "back").Kind; got != want {
			t.Errorf("money back on %s is %s, want %s", date, got, want)
		}
	}
}

func TestG8LookupRefundAndReversal(t *testing.T) {
	refund := paidBy(line(t, "refund", boursoCurrent, credit, "300.00", "2026-10-01", "VIR SEPA SNCF VOYAGEURS"), "SNCF Voyageurs")
	events := groupOwn([]ledger.Record{refund}, func(book *ledger.Ledger) { book.LookupRefunds = []string{"sncfvoyageurs"} })
	requireKind(t, eventOf(t, events, "refund"), ledger.Refund, ledger.NoDoubt)

	charge := line(t, "charge", boursoCurrent, debit, "39.90", "2026-12-01", "PRLV SEPA Gym Club")
	returned := line(t, "returned", boursoCurrent, credit, "39.90", "2026-12-02", "ANNULATION Gym Club")
	reversal := eventOf(t, groupOwn([]ledger.Record{charge, returned}), "returned")
	if reversal.Kind != ledger.Refund || reversal.RefundOfRecordID != "charge" {
		t.Errorf("reversal = %+v, want a refund of the charge", reversal)
	}
	tooLate := line(t, "returned", boursoCurrent, credit, "39.90", "2026-12-04", "ANNULATION Gym Club")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{charge, tooLate}), "returned"), ledger.Income, ledger.NoDoubt)
}

func TestG8CardCreditFromAPayeeNeverPaidIsBillOrRefund(t *testing.T) {
	credit := line(t, "credit", amexCard, credit, "1221.67", "2026-12-24", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{credit}), "credit"), ledger.Income, ledger.BillOrRefund)
	paid := line(t, "paid", amexCard, debit, "80.00", "2026-12-01", "KLM LONDON")
	back := line(t, "back", amexCard, ledger.Credit, "80.00", "2026-12-10", "KLM LONDON")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{paid, back}), "back"), ledger.Refund, ledger.NoDoubt)
}

func TestG9AnyOtherMoneyInIsIncome(t *testing.T) {
	salary := paidBy(line(t, "salary", boursoCurrent, credit, "3100.00", "2026-10-28", "VIR SEPA EMPLOYER"), "Employer SAS")
	event := eventOf(t, groupOwn([]ledger.Record{salary}), "salary")
	if event.Kind != ledger.Income || event.GroupedBy != ledger.ByOtherMoneyIn || event.PayeeKey != "employer" {
		t.Errorf("salary = %+v, want income from Employer", event)
	}
}

func TestG10AnyOtherMoneyOutIsAPurchase(t *testing.T) {
	cases := []ledger.Record{
		line(t, "maif", boursoCurrent, debit, "42.10", "2026-01-05", "PRLV SEPA MAIF 79038 NIORT CEDEX"),
		withCode(line(t, "loan", revolutEUR, debit, "281.48", "2026-09-28", "repayment"), "LOAN_PAYMENT"),
		line(t, "cash", boursoCurrent, debit, "40.00", "2026-09-28", "RETRAIT DAB 28/09/26"),
		withCode(line(t, "remitly", revolutEUR, debit, "50.00", "2026-09-28", "Remitly* R39308934516"), "CARD_PAYMENT"),
	}
	events := groupOwn(cases)
	for _, record := range cases {
		event := eventOf(t, events, record.ID)
		if event.Kind != ledger.Purchase || event.GroupedBy != ledger.ByOtherMoneyOut || len(event.RecordIDs) != 1 {
			t.Errorf("%s = %+v, want a purchase of one record", record.ID, event)
		}
	}
}

func TestSameAsRuleGivesOnePayeeKey(t *testing.T) {
	pbc := paidTo(line(t, "pbc", amexCard, debit, "216.00", "2026-09-01", "ANTHROPIC PBC"), "ANTHROPIC PBC")
	ireland := paidTo(line(t, "ireland", boursoCard, debit, "21.60", "2026-09-03", "CARTE 03/09/26 ANTHROPIC IRELAND"), "Anthropic Ireland Limited")
	events := groupOwn([]ledger.Record{pbc, ireland}, withRules(ledger.PayeeRule{PayeeKey: "anthropicireland", SameAs: "anthropic"}))
	for _, id := range []string{"pbc", "ireland"} {
		if key := eventOf(t, events, id).PayeeKey; key != "anthropic" {
			t.Errorf("%s keyed %q, want anthropic", id, key)
		}
	}
}

func TestAppleCoincidenceOnTwoBanksIsNotGrouped(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "39.99", "2026-08-03", "CARTE 02/08/26 APPLE.COM/BILL"), "2026-08-02")
	revolutLine := withCode(line(t, "revolut", revolutEUR, debit, "39.99", "2026-08-02", "apple.com/bill"), "CARD_PAYMENT")
	requireAlone(t, groupOwn([]ledger.Record{card, revolutLine}), "card", "revolut")
}

func TestTransferCodedPocketLineIsAMoveButACardCodedOneIsNot(t *testing.T) {
	pocket := withCode(line(t, "pocket", revolutEUR, debit, "8.00", "2026-09-07", "To EUR Holiday Fund"), "TRANSFER")
	move := eventOf(t, groupOwn([]ledger.Record{pocket}), "pocket")
	if move.Kind != ledger.Move || move.CounterAccountID != revolutVault || move.Doubt != ledger.NoDoubt {
		t.Errorf("TRANSFER pocket line = %+v, want a move to the vault", move)
	}
	card := withCode(line(t, "card", revolutEUR, debit, "8.00", "2026-09-07", "To EUR"), "CARD_PAYMENT")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{card}), "card"), ledger.Purchase, ledger.NoDoubt)
}

func TestG4BankTruncatedNamesPairAsPrefixes(t *testing.T) {
	cases := []struct{ amount, card, accountCopy string }{
		{"15.00", "CARTE 03/07/26 SIPARIO 4327213", "CARTE 03/07/26 SIPARIO 4 CB*9012"},
		{"15.80", "CARTE 05/07/26 TY VORN 0396620", "CARTE 05/07/26 TY VORN 03 CB*9012"},
		{"3.90", "CARTE 05/07/26 SumUp *OEUF LA CREPER", "CARTE 05/07/26 SumUp *OEUF LA C CB*9012"},
	}
	for _, tc := range cases {
		card := line(t, "card", boursoCard, debit, tc.amount, "2026-07-06", tc.card)
		accountCopy := line(t, "copy", boursoCurrent, debit, tc.amount, "2026-07-07", tc.accountCopy)
		requireTogether(t, groupOwn([]ledger.Record{accountCopy, card}), "card", "copy")
	}
	card := line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4327213")
	other := line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPRA BAR CB*9012")
	events := groupOwn([]ledger.Record{card, other})
	requireAlone(t, events, "card", "copy")
	requireKind(t, eventOf(t, events, "copy"), ledger.Purchase, ledger.PossibleDuplicate)
	short := line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIP CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{card, short}), "card", "copy")
}

func TestG8RefundFromAPayeePaidOnAnyAccountComesBeforeBillOrRefund(t *testing.T) {
	paidOnVisa := line(t, "paid", boursoCard, debit, "120.00", "2026-11-10", "CARTE 10/11/26 KLM LONDON")
	back := line(t, "back", amexCard, credit, "80.00", "2026-12-10", "KLM LONDON")
	refund := eventOf(t, groupOwn([]ledger.Record{paidOnVisa, back}), "back")
	if refund.Kind != ledger.Refund || refund.Doubt != ledger.NoDoubt || refund.PayeeKey != "klmlondon" {
		t.Errorf("KLM credit after a KLM payment on another card = %+v, want an automatic refund", refund)
	}
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{back}), "back"), ledger.Income, ledger.BillOrRefund)
}

func TestG2AnOwnAccountPayeeRuleThatNamesTheAccountGivesEveryLineItsOtherSide(t *testing.T) {
	accounts := ownAccounts()
	for i := range accounts {
		if accounts[i].ID == revolutVault {
			accounts[i].Name = "School fees"
		}
	}
	records := []ledger.Record{
		line(t, "june", revolutEUR, debit, "150.00", "2026-06-05", "To EUR Holiday Fund"),
		line(t, "july", revolutEUR, debit, "150.00", "2026-07-05", "To EUR Holiday Fund"),
		line(t, "august", revolutEUR, debit, "150.00", "2026-08-05", "To EUR Holiday Fund"),
	}
	payeeKey := ledger.PayeeKeyOf(records[0])
	vaultRule := ledger.PayeeRule{PayeeKey: payeeKey, OwnAccount: true, AccountID: revolutVault}

	before := ledger.Group(ledger.Ledger{Records: records, Accounts: accounts})
	requireKind(t, eventOf(t, before, "june"), ledger.Move, ledger.OtherSideUnknown)

	events := ledger.Group(ledger.Ledger{Records: records, Accounts: accounts, PayeeRules: []ledger.PayeeRule{vaultRule}})
	for _, id := range []string{"june", "july", "august"} {
		if event := eventOf(t, events, id); event.Kind != ledger.Move || event.CounterAccountID != revolutVault || event.Doubt != ledger.NoDoubt {
			t.Errorf("%s = %+v, want a move to the vault the payee rule names", id, event)
		}
	}

	corrected := ledger.Group(ledger.Ledger{Records: records, Accounts: accounts, PayeeRules: []ledger.PayeeRule{vaultRule},
		Corrections: []ledger.Correction{{RecordID: "july", Kind: ledger.CorrectMove, AccountID: revolutUSD}, {RecordID: "august", Kind: ledger.CorrectMove}}})
	if event := eventOf(t, corrected, "july"); event.CounterAccountID != revolutUSD {
		t.Errorf("line you moved to another account = %+v, want your account to win over the payee rule", event)
	}
	for _, id := range []string{"june", "august"} {
		if event := eventOf(t, corrected, id); event.CounterAccountID != revolutVault || event.Doubt != ledger.NoDoubt {
			t.Errorf("%s = %+v, want the payee rule's vault when no account was picked for the line", id, event)
		}
	}
}

func TestG2AnOwnAccountPayeeRuleNeverPointsALineAtItsOwnAccount(t *testing.T) {
	accounts := ownAccounts()
	for i := range accounts {
		if accounts[i].ID == revolutVault {
			accounts[i].Name = "School fees"
		}
	}
	records := []ledger.Record{
		line(t, "august", revolutEUR, debit, "150.00", "2026-08-05", "To EUR Holiday Fund"),
		line(t, "september", revolutEUR, debit, "150.00", "2026-09-15", "To EUR Holiday Fund"),
		line(t, "september-in", revolutVault, credit, "150.00", "2026-09-15", "To EUR Holiday Fund"),
		line(t, "october", revolutEUR, debit, "90.00", "2026-10-15", "To EUR Holiday Fund"),
		line(t, "october-in", revolutVault, credit, "90.00", "2026-10-15", "To EUR Holiday Fund"),
	}
	payeeKey := ledger.PayeeKeyOf(records[0])
	if ledger.PayeeKeyOf(records[2]) != payeeKey {
		t.Fatalf("the vault's credit is keyed %q, want the debit's %q", ledger.PayeeKeyOf(records[2]), payeeKey)
	}
	vaultRule := ledger.PayeeRule{PayeeKey: payeeKey, OwnAccount: true, AccountID: revolutVault}

	events := ledger.Group(ledger.Ledger{Records: records, Accounts: accounts, PayeeRules: []ledger.PayeeRule{vaultRule},
		Corrections: []ledger.Correction{{RecordID: "october-in", Kind: ledger.CorrectMove, AccountID: revolutVault}}})

	for _, pair := range [][2]string{{"september", "september-in"}, {"october", "october-in"}} {
		if event := requireTogether(t, events, pair[0], pair[1]); event.Kind != ledger.Move || event.CounterAccountID != revolutVault || event.Doubt != ledger.NoDoubt {
			t.Errorf("%s = %+v, want the debit and the vault's credit paired as one move", pair[0], event)
		}
	}
	if event := eventOf(t, events, "august"); event.CounterAccountID != revolutVault || event.Doubt != ledger.NoDoubt {
		t.Errorf("unpaired debit = %+v, want a move to the vault", event)
	}
}
