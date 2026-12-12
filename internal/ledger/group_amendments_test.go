package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestReturnedDebitWording(t *testing.T) {
	for _, text := range []string{"REJET DE PRELEVEMENT PAR LA BANQUE", "RETOUR PRELEVEMENT MAIF", "PRELEVEMENT REJETE EDF", "Returned direct debit Netflix"} {
		if !ledger.Meaning(boursorama, ledger.BankCode{}, text).DebitReturned {
			t.Errorf("%q is not read as a returned direct debit", text)
		}
	}
	for _, text := range []string{"PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI", "PRLV SEPA MAIF", "RETOUR COLIS"} {
		if ledger.Meaning(boursorama, ledger.BankCode{}, text).DebitReturned {
			t.Errorf("%q is read as a returned direct debit", text)
		}
	}
}

func TestARejectedAmexBillDebitNetsWithItsPayment(t *testing.T) {
	paid := line(t, "paid", amexCard, credit, "5327.16", "2026-04-24", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	rejected := line(t, "rejected", amexCard, debit, "5327.16", "2026-04-24", "REJET DE PRELEVEMENT PAR LA BANQUE")

	events := groupOwn([]ledger.Record{paid, rejected})

	event := requireTogether(t, events, "paid", "rejected")
	if event.Kind != ledger.Move || event.MoveKind != ledger.ReturnedDebit || event.GroupedBy != ledger.ByReturnedDebit || event.Doubt != ledger.NoDoubt {
		t.Fatalf("rejected bill = %+v, want one returned-debit move", event)
	}
}

func TestAReturnedDirectDebitWithinSevenDaysOnALinkedAccountNets(t *testing.T) {
	paid := paidTo(line(t, "maif", boursoCurrent, debit, "50.00", "2026-05-02", "PRLV SEPA MAIF"), "MAIF")
	back := line(t, "back", boursoCard, credit, "50.00", "2026-05-08", "RETOUR PRELEVEMENT MAIF")

	events := groupOwn([]ledger.Record{paid, back})

	if event := requireTogether(t, events, "maif", "back"); event.MoveKind != ledger.ReturnedDebit {
		t.Fatalf("returned direct debit = %+v, want a returned-debit move", event)
	}
}

func TestAReturnedDirectDebitNeedsTheSameAmountAWeekAndTheSameBank(t *testing.T) {
	cases := map[string]ledger.Record{
		"other amount": paidTo(line(t, "maif", boursoCurrent, debit, "51.00", "2026-05-02", "PRLV SEPA MAIF"), "MAIF"),
		"too late":     paidTo(line(t, "maif", boursoCurrent, debit, "50.00", "2026-04-20", "PRLV SEPA MAIF"), "MAIF"),
		"other bank":   paidTo(line(t, "maif", revolutEUR, debit, "50.00", "2026-05-02", "PRLV SEPA MAIF"), "MAIF"),
	}
	for name, paid := range cases {
		back := line(t, "back", boursoCurrent, credit, "50.00", "2026-05-03", "RETOUR PRELEVEMENT MAIF")
		events := groupOwn([]ledger.Record{paid, back})
		if event := eventOf(t, events, "back"); len(event.RecordIDs) != 1 || event.MoveKind == ledger.ReturnedDebit {
			t.Errorf("%s: return paired as %+v, want it alone", name, event)
		}
	}
}

func TestYourOwnNameAsAnOwnAccountPayeePairsTheTwentyFourthOfAprilWire(t *testing.T) {
	sent := line(t, "sent", boursoCurrent, debit, "1700.00", "2026-04-24", "VIR INST MOREL LEO")
	topUp := paidBy(line(t, "topup", revolutEUR, credit, "1700.00", "2026-04-24", "OBA9DLXUBNR31VGQ2 | OBA topup from LEO MOREL"), "LEO MOREL")
	pocket := line(t, "pocket", revolutEUR, debit, "1700.00", "2026-04-24", "To EUR Holiday Fund")
	records := []ledger.Record{sent, topUp, pocket}

	before := groupOwn(records)
	requireKind(t, eventOf(t, before, "sent"), ledger.Purchase, ledger.PossibleMove)
	requireKind(t, eventOf(t, before, "topup"), ledger.Income, ledger.PossibleMove)

	after := groupOwn(records, withRules(ledger.PayeeRule{PayeeKey: "leomorel", OwnAccount: true}))
	if event := requireTogether(t, after, "sent", "topup"); event.Kind != ledger.Move || event.Doubt != ledger.NoDoubt {
		t.Fatalf("wire to yourself = %+v, want one move", event)
	}
	if event := eventOf(t, after, "pocket"); event.Kind != ledger.Move || len(event.RecordIDs) != 1 {
		t.Fatalf("pocket line = %+v, want its own one-sided move", event)
	}
}

func TestATopUpCodedPaymentFromAnotherCompanyIsIncome(t *testing.T) {
	upkeep := withCode(line(t, "upkeep", revolutEUR, credit, "1977.02", "2026-10-23", "Upkeep | Payment from Delephant Oil And Gas Limited"), "TOPUP")

	requireKind(t, eventOf(t, groupOwn([]ledger.Record{upkeep}), "upkeep"), ledger.Income, ledger.NoDoubt)
}

func TestATopUpCodedLineIsAnInBankMoveOnlyWhenItsWordingOrPayeeSaysSo(t *testing.T) {
	applePay := withCode(line(t, "applepay", revolutEUR, credit, "100.00", "2026-03-23", "Apple Pay Top-Up by *7342"), "TOPUP")
	if event := eventOf(t, groupOwn([]ledger.Record{applePay}), "applepay"); event.Kind != ledger.Move || event.MoveKind != ledger.TopUp {
		t.Errorf("Apple Pay top-up = %+v, want a top-up move", event)
	}
	oba := paidBy(withCode(line(t, "oba", revolutEUR, credit, "400.00", "2026-05-02", "OBA7KQ2WMTZRE8HXP | OBA topup from LEO MOREL"), "TOPUP"), "LEO MOREL")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{oba}), "oba"), ledger.Income, ledger.NoDoubt)
	owned := groupOwn([]ledger.Record{oba}, withRules(ledger.PayeeRule{PayeeKey: "leomorel", OwnAccount: true}))
	if event := eventOf(t, owned, "oba"); event.Kind != ledger.Move {
		t.Errorf("top-up from your own name = %+v, want a move", event)
	}
}

func TestACardPurchaseIsNeverAPossibleMove(t *testing.T) {
	records := []ledger.Record{
		paidTo(line(t, "dribbble1", amexCard, debit, "308.36", "2026-03-15", "DRIBBBLE                DOVER"), "DRIBBBLE"),
		paidBy(line(t, "clement1", revolutEUR, credit, "308.36", "2026-03-15", "From Clement M"), "Clement Morel"),
		paidTo(line(t, "dribbble2", amexCard, debit, "301.99", "2026-03-19", "DRIBBBLE                DOVER"), "DRIBBBLE"),
		paidBy(line(t, "clement2", revolutEUR, credit, "301.99", "2026-03-19", "From Clement M"), "Clement Morel"),
		paidTo(line(t, "pathe", amexCard, debit, "24.40", "2026-07-20", "PATHE LYON            PARIS"), "PATHE LYON"),
		line(t, "hexeko", boursoCurrent, credit, "24.40", "2026-07-23", "VIR SEPA HEXEKO | UPONE ER/73f035c4"),
		withCode(paidTo(line(t, "revcard", revolutEUR, debit, "12.00", "2026-07-25", "Coffee Shop"), "Coffee Shop"), "CARD_PAYMENT"),
		line(t, "boursoin", boursoCurrent, credit, "12.00", "2026-07-25", "VIR SEPA LYDIA"),
	}
	events := groupOwn(records)
	for _, id := range []string{"dribbble1", "dribbble2", "pathe", "revcard"} {
		requireKind(t, eventOf(t, events, id), ledger.Purchase, ledger.NoDoubt)
	}
	for _, id := range []string{"clement1", "clement2", "hexeko", "boursoin"} {
		requireKind(t, eventOf(t, events, id), ledger.Income, ledger.NoDoubt)
	}
}

func TestARefundMatchesAPurchaseUnderTheSamePayeeResolutionAndTruncation(t *testing.T) {
	purchase := paidTo(line(t, "pathe", amexCard, debit, "25.40", "2026-07-30", "PATHE LYON            PARIS"), "PATHE LYON")
	refund := line(t, "back", amexCard, credit, "25.40", "2026-07-31", "PATHE LYON            PARIS")
	hexeko := line(t, "hexeko", boursoCurrent, credit, "25.40", "2026-08-04", "VIR SEPA HEXEKO | UPONE ER/8352c1ac")
	website := withRules(ledger.PayeeRule{PayeeKey: "pathelyon", SameAs: "wwwgielgaumontpatheactionscom"})

	event := eventOf(t, groupOwn([]ledger.Record{purchase, refund, hexeko}, website), "back")

	if event.Kind != ledger.Refund || event.RefundOfRecordID != "pathe" || event.Doubt != ledger.NoDoubt {
		t.Fatalf("Pathé money back = %+v, want a refund of the Pathé purchase", event)
	}
}

func TestAnInProgressNoticeBelongsToNoEventAndTheCardCopiesPair(t *testing.T) {
	notice := line(t, "notice", boursoCurrent, debit, "50.00", "2026-04-02", "Transfert de fond en cours")
	account := line(t, "account", boursoCurrent, debit, "50.00", "2026-04-02", "TDF EMIS VIA CB 01/04/26 REMITLY CB*9012")
	card := line(t, "card", boursoCard, debit, "50.00", "2026-04-02", "TDF EMIS VIA CB 01/04/26 REMITLY* R73160")

	events := groupOwn([]ledger.Record{notice, account, card})

	if len(events) != 1 {
		t.Fatalf("Remitly lines made %d events %+v, want one", len(events), events)
	}
	if event := requireTogether(t, events, "card", "account"); event.Kind != ledger.Purchase || event.Doubt != ledger.NoDoubt {
		t.Fatalf("Remitly lines = %+v, want one purchase of the card and account lines", event)
	}
}

func TestACardFundedTopUpIsOneMoveOfItsCardCopiesAndTheArrival(t *testing.T) {
	records := []ledger.Record{
		line(t, "notice", boursoCurrent, debit, "100.00", "2026-03-23", "Transfert de fond en cours"),
		line(t, "account", boursoCurrent, debit, "100.00", "2026-03-24", "TDF EMIS VIA CB 23/03/26 Revolut CB*9012"),
		line(t, "card", boursoCard, debit, "100.00", "2026-03-24", "TDF EMIS VIA CB 23/03/26 Revolut**8053*"),
		withCode(line(t, "arrived", revolutEUR, credit, "100.00", "2026-03-23", "Apple Pay Top-Up by *7342"), "TOPUP"),
	}

	events := groupOwn(records)

	if len(events) != 1 {
		t.Fatalf("top-up lines made %d events %+v, want one", len(events), events)
	}
	if event := requireTogether(t, events, "card", "account", "arrived"); event.Kind != ledger.Move || event.Doubt != ledger.NoDoubt {
		t.Fatalf("top-up lines = %+v, want one move", event)
	}
}

func TestACardPaymentIsNeverAMoveEvenToABank(t *testing.T) {
	paid := line(t, "paid", boursoCurrent, debit, "30.00", "2026-06-02", "CARTE 01/06/26 REVOLUT")
	arrived := paidBy(line(t, "arrived", revolutEUR, credit, "30.00", "2026-06-02", "Payment from Bob"), "Bob")

	events := groupOwn([]ledger.Record{paid, arrived})

	requireKind(t, eventOf(t, events, "paid"), ledger.Purchase, ledger.NoDoubt)
	requireKind(t, eventOf(t, events, "arrived"), ledger.Income, ledger.NoDoubt)
	corrected := groupOwn([]ledger.Record{paid}, withCorrections(ledger.Correction{RecordID: "paid", Kind: ledger.CorrectMove, AccountID: revolutEUR}))
	if event := eventOf(t, corrected, "paid"); event.Kind != ledger.Move {
		t.Fatalf("card line you marked as a move = %+v, want a move", event)
	}
}

func TestAReturnedDebitRespectsYourCorrections(t *testing.T) {
	paid := line(t, "paid", amexCard, credit, "5327.16", "2026-04-24", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	rejected := line(t, "rejected", amexCard, debit, "5327.16", "2026-04-24", "REJET DE PRELEVEMENT PAR LA BANQUE")
	for _, corrected := range []string{"paid", "rejected"} {
		kind := ledger.CorrectIncome
		if corrected == "rejected" {
			kind = ledger.CorrectNotMove
		}
		events := groupOwn([]ledger.Record{paid, rejected}, withCorrections(ledger.Correction{RecordID: corrected, Kind: kind}))
		if event := eventOf(t, events, "paid"); event.MoveKind == ledger.ReturnedDebit || len(event.RecordIDs) != 1 {
			t.Errorf("with %s corrected: %+v, want no returned-debit move", corrected, event)
		}
	}
}
