package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func withHolder(names ...string) func(*ledger.Ledger) {
	return func(book *ledger.Ledger) {
		for _, name := range names {
			book.HolderNames = append(book.HolderNames, ledger.PersonNameOf(name))
		}
	}
}

var leoMorel = withHolder("Leo Morel")

func groupAsHolder(records ...ledger.Record) []ledger.Event {
	return groupOwn(records, leoMorel)
}

func obaWire(t *testing.T, id, booked, amount, text string) ledger.Record {
	return line(t, id, boursoCurrent, debit, amount, booked, text)
}

func obaTopUp(t *testing.T, id, booked, amount, text string) ledger.Record {
	return paidBy(line(t, id, revolutEUR, credit, amount, booked, text), "LEO MOREL")
}

func sentFromRevolut(t *testing.T, id, booked, amount string) ledger.Record {
	return paidTo(line(t, id, revolutEUR, debit, amount, booked, "Envoyé depuis Revolut  | To Leo Morel"), "Leo Morel")
}

func requireMove(t *testing.T, events []ledger.Event, face string, others ...string) {
	t.Helper()
	if event := requireTogether(t, events, face, others...); event.Kind != ledger.Move || event.Doubt != ledger.NoDoubt {
		t.Errorf("event of %s = %+v, want a move without doubt", face, event)
	}
}

func TestTheHolderNamePairsTransfersBetweenOwnBanks(t *testing.T) {
	cases := map[string][]ledger.Record{
		"oba top-up with its code on both sides": {
			obaWire(t, "sent", "2026-07-23", "800.00", "VIR INST MOREL LEO | OBAEJ7VHR2LQQM58N"),
			obaTopUp(t, "arrived", "2026-07-23", "800.00", "OBAEJ7VHR2LQQM58N | OBA topup from LEO MOREL"),
		},
		"oba top-up with no code on the boursorama side": {
			obaWire(t, "sent", "2026-04-24", "1700.00", "VIR INST MOREL LEO"),
			obaTopUp(t, "arrived", "2026-04-24", "1700.00", "OBA9DLXUBNR31VGQ2 | OBA topup from LEO MOREL"),
		},
		"virement depuis boursobank": {
			obaWire(t, "sent", "2026-08-24", "800.00", "VIR INST MOREL LEO | Virement depuis BoursoBank"),
			obaTopUp(t, "arrived", "2026-08-24", "800.00", "Virement depuis BoursoBank | Payment from Leo Morel"),
		},
		"bare names a day apart": {
			sentFromRevolut(t, "sent", "2026-03-15", "200.00"),
			line(t, "arrived", boursoCurrent, credit, "200.00", "2026-03-16", "VIR INST LEO MOREL"),
		},
		"two days apart": {
			obaTopUp(t, "arrived", "2026-03-07", "399.00", "OBAVM2QGHCZTJELB6 | OBA topup from LEO MOREL"),
			obaWire(t, "sent", "2026-03-09", "399.00", "VIR INST MOREL LEO | OBAVM2QGHCZTJELB6"),
		},
	}
	for name, records := range cases {
		t.Run(name, func(t *testing.T) {
			requireMove(t, groupAsHolder(records...), "sent", "arrived")
		})
	}
}

func TestTheHolderNameWithAnUnconnectedAccountIsAOneSidedMove(t *testing.T) {
	sent := paidTo(withCode(line(t, "sent", revolutEUR, debit, "1050.00", "2026-10-26", "Envoyé depuis Revolut \nTo Leo Morel"), "TRANSFER"), "Leo Morel")
	sent.CreditorIBAN = "LU28 0019 4006 4475 0000"
	received := paidBy(withCode(line(t, "received", revolutEUR, credit, "57.60", "2026-11-15", "Transfert vers Revolut\nPayment from Leo Morel"), "TOPUP"), "LEO MOREL")
	received.DebtorIBAN = "FR76 1000 0000 0000 0000 0007 390"
	for _, record := range []ledger.Record{sent, received} {
		event := eventOf(t, groupAsHolder(record), record.ID)
		requireKind(t, event, ledger.Move, ledger.OtherSideUnknown)
		if event.MoveKind != ledger.Transfer || event.GroupedBy != ledger.ByOneSidedMove {
			t.Errorf("%s = %+v, want a one-sided transfer", record.ID, event)
		}
	}
}

func TestARoundTripNamingItsOwnIBANIsOneMove(t *testing.T) {
	leg := func(id string, direction ledger.Direction) ledger.Record {
		record := paidBy(paidTo(withCode(line(t, id, revolutEUR, direction, "1.35", "2026-12-02", "Balance migration to another region or legal entity"), "TRANSFER"), "Leo Morel"), "Leo Morel")
		record.CreditorIBAN, record.DebtorIBAN = "LT12 1000 0111 0100 1000", "LT12 1000 0111 0100 1000"
		return record
	}
	requireMove(t, groupAsHolder(leg("out", debit), leg("back", credit)), "out", "back")
}

func TestTheHolderNameAloneWithoutAnAccountStaysAPurchase(t *testing.T) {
	cardZero := line(t, "zero", boursoCurrent, debit, "200.00", "2025-12-18", "PRLV SEPA LEO MOREL | PRELEVEMENT CARTE ZERO 12/25 FORY7152038 | 291 | BNK25349QTRWZHNP | RUM 3C1A7E52D04B49F8A6E2B15C9D7F0E41")
	requireKind(t, eventOf(t, groupAsHolder(cardZero), "zero"), ledger.Purchase, ledger.NoDoubt)
}

func TestAHolderNameDebitDoesNotPairWithAnotherMorel(t *testing.T) {
	clement := paidBy(line(t, "arrived", boursoCurrent, credit, "200.00", "2026-03-16", "VIR INST CLEMENT MOREL"), "Clement Morel")
	requireAlone(t, groupAsHolder(sentFromRevolut(t, "sent", "2026-03-15", "200.00"), clement), "sent", "arrived")
}

func TestNotMoveStillSplitsAHolderNamePair(t *testing.T) {
	records := []ledger.Record{
		obaWire(t, "sent", "2026-07-23", "800.00", "VIR INST MOREL LEO | OBAEJ7VHR2LQQM58N"),
		obaTopUp(t, "arrived", "2026-07-23", "800.00", "OBAEJ7VHR2LQQM58N | OBA topup from LEO MOREL"),
	}
	events := groupOwn(records, leoMorel, withCorrections(ledger.Correction{RecordID: "sent", Kind: ledger.CorrectNotMove}))
	requireAlone(t, events, "sent", "arrived")
}

func TestWithoutHolderNamesTheOwnNamePairStaysAPossibleMove(t *testing.T) {
	events := groupOwn([]ledger.Record{
		obaWire(t, "sent", "2026-07-23", "800.00", "VIR INST MOREL LEO | OBAEJ7VHR2LQQM58N"),
		obaTopUp(t, "arrived", "2026-07-23", "800.00", "OBAEJ7VHR2LQQM58N | OBA topup from LEO MOREL"),
	})
	requireAlone(t, events, "sent", "arrived")
	requireKind(t, eventOf(t, events, "sent"), ledger.Purchase, ledger.PossibleMove)
}

func TestARoundTripPayingItselfIsOneMove(t *testing.T) {
	gbp := ledger.Account{ID: "rev-gbp", ConnectionID: "revolut-session", Bank: revolut, Type: ledger.CurrentAccount, Currency: "GBP", IBAN: "LT12 1000 0111 0100 3000"}
	leg := func(id string, direction ledger.Direction) ledger.Record {
		record := paidBy(paidTo(withCode(line(t, id, "rev-gbp", direction, "0.85", "2026-12-02", "Balance migration to another region or legal entity"), "TRANSFER"), "Leo Morel"), "Leo Morel")
		record.Currency = "GBP"
		record.CreditorAccountOther, record.DebtorAccountOther = "BBAN:04007508054185", "BBAN:04007508054185"
		return record
	}
	events := ledger.Group(ledger.Ledger{Records: []ledger.Record{leg("out", debit), leg("back", credit)}, Accounts: append(ownAccounts(), gbp), HolderNames: []ledger.PersonName{ledger.PersonNameOf("Leo Morel")}})
	requireMove(t, events, "out", "back")
}

func TestAHolderNameDirectDebitWithAnUnconnectedIBANStaysAPurchase(t *testing.T) {
	cardZero := line(t, "zero", boursoCurrent, debit, "200.00", "2025-12-18", "PRLV SEPA LEO MOREL | PRELEVEMENT CARTE ZERO 12/25 FORY7152038 | 291 | BNK25349QTRWZHNP | RUM 3C1A7E52D04B49F8A6E2B15C9D7F0E41")
	cardZero.CreditorIBAN = "FR76 3000 4000 0500 0000 0000 077"
	requireKind(t, eventOf(t, groupAsHolder(cardZero), "zero"), ledger.Purchase, ledger.NoDoubt)
}

func TestAHolderNameInsideACompanyNameIsAThirdParty(t *testing.T) {
	cases := map[string]string{
		"company":        "LEO MOREL CONSULTING SARL",
		"another person": "LEO MOREL ET MARIE MOREL",
	}
	for name, payer := range cases {
		t.Run(name, func(t *testing.T) {
			arrived := paidBy(line(t, "arrived", boursoCurrent, credit, "200.00", "2026-03-16", "VIR SEPA "+payer), payer)
			requireAlone(t, groupAsHolder(sentFromRevolut(t, "sent", "2026-03-15", "200.00"), arrived), "sent", "arrived")
		})
	}
}

func TestAHolderNamePairNeedsAUniqueMirror(t *testing.T) {
	events := groupAsHolder(
		sentFromRevolut(t, "sent", "2026-03-15", "200.00"),
		line(t, "first", boursoCurrent, credit, "200.00", "2026-03-16", "VIR INST LEO MOREL"),
		line(t, "second", boursoCurrent, credit, "200.00", "2026-03-17", "VIR INST LEO MOREL"),
	)
	requireAlone(t, events, "sent", "first", "second")
}

func TestEqualPlaceholderIdentifiersDoNotMakeARoundTrip(t *testing.T) {
	dinner := paidTo(line(t, "dinner", revolutEUR, debit, "20.00", "2026-05-02", "Le Bistrot"), "Le Bistrot")
	repaid := paidBy(line(t, "repaid", revolutEUR, credit, "20.00", "2026-05-03", "Payment from Alice Martin"), "Alice Martin")
	for _, record := range []*ledger.Record{&dinner, &repaid} {
		record.CreditorAccountOther, record.DebtorAccountOther = "NOTPROVIDED", "NOTPROVIDED"
	}
	requireAlone(t, groupAsHolder(dinner, repaid), "dinner", "repaid")
}
