package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func copyPair(t *testing.T, amount, cardBooked, cardText, copyBooked, copyText string) []ledger.Record {
	t.Helper()
	return []ledger.Record{
		line(t, "card", boursoCard, debit, amount, cardBooked, cardText),
		line(t, "copy", boursoCurrent, debit, amount, copyBooked, copyText),
	}
}

func TestPortedDeduplicationCases(t *testing.T) {
	cases := []struct {
		name    string
		records []ledger.Record
		paired  bool
		doubt   ledger.EventDoubt
	}{
		{"truncated current-account name pairs as a prefix", copyPair(t, "10.68", "2026-12-04", "CARTE 01/12/26 TFL CONTACTLESS CHARGE | 8,90 GBP", "2026-12-04", "CARTE 01/12/26 TFL CONTACTLESS C CB*9012"), true, ledger.NoDoubt},
		{"provider numeric suffix pairs as a prefix", copyPair(t, "13.90", "2026-09-28", "CARTE 27/09/26 PAUL 4142866", "2026-09-28", "CARTE 27/09/26 PAUL 4 CB*9012"), true, ledger.NoDoubt},
		{"different numeric merchants stay apart and are flagged", copyPair(t, "13.90", "2026-09-28", "CARTE 27/09/26 PAUL 5", "2026-09-28", "CARTE 27/09/26 PAUL 4 CB*9012"), false, ledger.PossibleDuplicate},
		{"unrelated merchants stay apart and are flagged", copyPair(t, "15.00", "2026-12-04", "CARTE 04/12/26 BOOKSHOP", "2026-12-04", "CARTE 04/12/26 CAFE CB*9012"), false, ledger.PossibleDuplicate},
		{"account line without card wording is not a copy", copyPair(t, "17.48", "2026-12-04", "CARTE 03/12/26 MARKET PLACE", "2026-12-03", "MARKET PLACE LONDON"), false, ledger.NoDoubt},
		{"account line in pending card format is not a copy", copyPair(t, "17.48", "2026-12-04", "CARTE 03/12/26 MARKET PLACE", "2026-12-03", `MARKET PLACE\LYON\ FR`), false, ledger.NoDoubt},
		{"exact date match on card wording pairs", copyPair(t, "17.48", "2026-12-04", "CARTE 03/12/26 MARKET PLACE", "2026-12-04", "CARTE 03/12/26 MARKET PLACE"), true, ledger.NoDoubt},
		{"card transfer text on both sides pairs", copyPair(t, "210.00", "2026-11-27", "CARTE 27/11/26 TDF EMIS VIA CB 27/11/26 Revolut**8053*", "2026-11-27", "TDF EMIS VIA CB 27/11/26 Revolut CB*9012"), true, ledger.NoDoubt},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := groupOwn(tc.records)
			if tc.paired {
				requireTogether(t, events, "card", "copy")
				return
			}
			requireAlone(t, events, "card", "copy")
			requireKind(t, eventOf(t, events, "copy"), ledger.Purchase, tc.doubt)
		})
	}
}

func TestPortedRepeatedPaymentsWithoutCardWordingStaySeparate(t *testing.T) {
	events := groupOwn([]ledger.Record{
		line(t, "current-1", boursoCurrent, debit, "17.48", "2026-12-04", "AKWABBA CB*9012"),
		line(t, "current-2", boursoCurrent, debit, "17.48", "2026-12-04", "AKWABBA CB*9012"),
		line(t, "card-1", boursoCard, debit, "17.48", "2026-12-04", "AKWABBA"),
		line(t, "card-2", boursoCard, debit, "17.48", "2026-12-04", "AKWABBA"),
	})
	requireAlone(t, events, "current-1", "current-2", "card-1", "card-2")
}

func TestPortedSameAccountAndSavingsCopiesAreNeverCardCopies(t *testing.T) {
	sameAccount := groupOwn([]ledger.Record{
		line(t, "one", boursoCard, debit, "5.00", "2026-12-04", "CARTE 04/12/26 CAFE"),
		line(t, "two", boursoCard, debit, "5.00", "2026-12-04", "CARTE 04/12/26 CAFE"),
	})
	requireAlone(t, sameAccount, "one", "two")
	savings := groupOwn([]ledger.Record{
		line(t, "savings", revolutVault, debit, "25.00", "2026-12-04", "CARTE 04/12/26 CAFE"),
		line(t, "card", boursoCard, debit, "25.00", "2026-12-04", "CARTE 04/12/26 CAFE"),
	})
	requireAlone(t, savings, "savings", "card")
}

func TestPortedDelayedCardBookings(t *testing.T) {
	cases := []struct {
		name   string
		card   ledger.Record
		copy   ledger.Record
		paired bool
	}{
		{"booked a day later", line(t, "card", boursoCard, debit, "262.50", "2026-10-01", "CARTE 30/09/26 HELLO ASSO"), line(t, "copy", boursoCurrent, debit, "262.50", "2026-10-02", "CARTE 30/09/26 HELLO ASSO CB*9012"), true},
		{"different printed purchase dates", line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4"), line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 04/07/26 SIPARIO 4 CB*9012"), false},
		{"booked five days later now pairs on the printed date", line(t, "card", boursoCard, debit, "262.50", "2026-10-01", "CARTE 30/09/26 HELLO ASSO"), line(t, "copy", boursoCurrent, debit, "262.50", "2026-10-06", "CARTE 30/09/26 HELLO ASSO CB*9012"), true},
		{"another card number is no longer read", line(t, "card", boursoCard, debit, "262.50", "2026-10-01", "CARTE 30/09/26 HELLO ASSO"), line(t, "copy", boursoCurrent, debit, "262.50", "2026-10-02", "CARTE 30/09/26 HELLO ASSO CB*7777"), true},
		{"shortened sumup name pairs as a prefix", line(t, "card", boursoCard, debit, "3.90", "2026-07-06", "CARTE 05/07/26 SumUp *OEUF LA CREPER"), line(t, "copy", boursoCurrent, debit, "3.90", "2026-07-07", "CARTE 05/07/26 SumUp *OEUF LA C CB*9012"), true},
		{"shortened sipario name pairs as a prefix", line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4327213"), line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPARIO 4 CB*9012"), true},
		{"shortened ty vorn name pairs as a prefix", line(t, "card", boursoCard, debit, "15.80", "2026-07-06", "CARTE 05/07/26 TY VORN 0396620"), line(t, "copy", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 TY VORN 03 CB*9012"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := groupOwn([]ledger.Record{tc.card, tc.copy})
			if tc.paired {
				requireTogether(t, events, "card", "copy")
			} else {
				requireAlone(t, events, "card", "copy")
			}
		})
	}
}

func TestPortedAmbiguousCardCopiesAreFlaggedNotGuessed(t *testing.T) {
	cases := []struct {
		name    string
		records []ledger.Record
	}{
		{"one copy, two card candidates", []ledger.Record{
			line(t, "copy", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 TY VORN 03 CB*9012"),
			line(t, "card", boursoCard, debit, "15.80", "2026-07-06", "CARTE 05/07/26 TY VORN 03"),
			line(t, "card-2", boursoCard, debit, "15.80", "2026-07-05", "CARTE 05/07/26 TY VORN 03"),
		}},
		{"two shortened copies for one card line", []ledger.Record{
			line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPARIO 4 CB*9012"),
			line(t, "card-2", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPARIO 4 CB*9012"),
			line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4"),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := groupOwn(tc.records)
			requireAlone(t, events, "copy", "card", "card-2")
			requireKind(t, eventOf(t, events, "copy"), ledger.Purchase, ledger.PossibleDuplicate)
		})
	}
}

func TestPortedLinkedCardCopiesOfTwoPurchasesBothPair(t *testing.T) {
	events := groupOwn([]ledger.Record{
		line(t, "copy-monoprix", boursoCurrent, debit, "9.99", "2026-10-03", "CARTE 03/10/26 MONOPRIX CB*9012"),
		line(t, "card-monoprix", boursoCard, debit, "9.99", "2026-10-03", "CARTE 03/10/26 MONOPRIX"),
		line(t, "copy-hello", boursoCurrent, debit, "262.50", "2026-10-02", "CARTE 30/09/26 HELLO ASSO CB*9012"),
		line(t, "card-hello", boursoCard, debit, "262.50", "2026-10-01", "CARTE 30/09/26 HELLO ASSO"),
	})
	requireTogether(t, events, "card-monoprix", "copy-monoprix")
	requireTogether(t, events, "card-hello", "copy-hello")
}

func TestPortedPendingCopiesShareTheirBankID(t *testing.T) {
	pending := func(id, account, reference, text string) ledger.Record {
		record := line(t, id, account, debit, "54.00", "2026-12-05", text)
		record.Status, record.EntryReference = ledger.Pending, reference
		return record
	}
	card := pending("card", boursoCard, "avis-1", `ANTHROPIC IRELAND\+14152360599\ IE`)
	card.CreditorName = "Anthropic Ireland Limited"
	events := groupOwn([]ledger.Record{
		pending("copy", boursoCurrent, "avis-1", "PAIEMENT EN ATTENTE"),
		pending("other", boursoCurrent, "avis-2", "PAIEMENT EN ATTENTE"),
		card,
	})
	purchase := requireTogether(t, events, "card", "copy")
	if purchase.PayeeKey != "anthropicireland" || purchase.Status != ledger.Pending {
		t.Errorf("pending purchase = %+v, want the card copy's own payee", purchase)
	}
	requireAlone(t, events, "other")
}

func TestPortedPendingAndBookedCardLinesAreNamedFromTheirDescription(t *testing.T) {
	cases := map[string]string{
		`ANTHROPIC IRELAND\+14152360599\ IE`:  "anthropicireland",
		`TfL Travel Charge\TFL.gov.uk/CP\ GB`: "tfltravelcharge",
		`LIDL 2645\LYON\ FR`:                  "lidl2645",
	}
	for text, want := range cases {
		for _, status := range []ledger.RecordStatus{ledger.Pending, ledger.Booked} {
			record := line(t, "line", boursoCard, debit, "54.00", "2026-12-05", text)
			record.Status = status
			if got := eventOf(t, groupOwn([]ledger.Record{record}), "line").PayeeKey; got != want {
				t.Errorf("%s %q keyed %q, want %q", status, text, got, want)
			}
		}
	}
}

func TestPortedMovesBetweenOwnAccounts(t *testing.T) {
	toRevolut := func(id, booked string) ledger.Record {
		record := line(t, id, boursoCurrent, debit, "400.00", booked, "VIR SEPA LEO MOREL")
		record.CreditorIBAN = "LT121000011101001000"
		return record
	}
	arriving := func(id, booked string) ledger.Record {
		return line(t, id, revolutEUR, credit, "400.00", booked, "Payment from Leo Morel")
	}
	stranger := line(t, "clement", revolutEUR, debit, "400.00", "2026-11-12", "To Clement M")
	events := groupOwn([]ledger.Record{toRevolut("bourso", "2026-11-12"), arriving("revolut", "2026-11-12"), stranger})
	requireTogether(t, events, "bourso", "revolut")
	requireAlone(t, events, "clement")

	twice := groupOwn([]ledger.Record{toRevolut("bourso", "2026-11-12"), arriving("revolut", "2026-11-12"), toRevolut("bourso-2", "2026-11-12"), arriving("revolut-2", "2026-11-12")})
	requireAlone(t, twice, "bourso", "revolut", "bourso-2", "revolut-2")

	roundTrip := groupOwn([]ledger.Record{toRevolut("bourso", "2026-11-12"), arriving("arrived", "2026-11-12"), line(t, "left", revolutEUR, debit, "400.00", "2026-11-15", "To EUR")})
	requireTogether(t, roundTrip, "bourso", "arrived")
}

func TestPortedSharedIDMoves(t *testing.T) {
	shared := func(id, account string, direction ledger.Direction, amount, booked, reference string) ledger.Record {
		record := line(t, id, account, direction, amount, booked, "")
		record.EntryReference = reference
		return record
	}
	events := groupOwn([]ledger.Record{
		shared("move-out", revolutEUR, debit, "4.50", "2026-12-01", "move"),
		shared("move-in", revolutVault, credit, "4.50", "2026-12-01", "move"),
		shared("other-out", revolutEUR, debit, "4.50", "2026-12-01", "other"),
		shared("other-in", revolutVault, credit, "4.51", "2026-12-01", "other"),
		shared("same-out", revolutEUR, debit, "1.00", "2026-12-01", "same"),
		shared("same-in", revolutEUR, credit, "1.00", "2026-12-01", "same"),
	})
	requireTogether(t, events, "move-out", "move-in")
	requireAlone(t, events, "other-out", "other-in", "same-out", "same-in")

	fourDays := groupOwn([]ledger.Record{shared("out", revolutEUR, debit, "4.50", "2026-12-01", "move"), shared("in", revolutVault, credit, "4.50", "2026-12-05", "move")})
	requireTogether(t, fourDays, "out", "in")

	threeLegs := groupOwn([]ledger.Record{
		shared("out", revolutEUR, debit, "4.50", "2026-12-03", "move"),
		shared("pocket", revolutVault, credit, "4.50", "2026-12-01", "move"),
		shared("savings", boursoCurrent, credit, "4.50", "2026-12-03", "move"),
	})
	requireAlone(t, threeLegs, "out", "pocket", "savings")

	bill := shared("bill", boursoCurrent, debit, "1221.67", "2026-12-29", "bill")
	bill.CreditorName = "American Express Carte-France"
	if move := requireTogether(t, groupOwn([]ledger.Record{bill, shared("credit", amexCard, credit, "1221.67", "2026-12-29", "bill")}), "bill", "credit"); move.MoveKind != ledger.CardBill {
		t.Errorf("shared-id card bill = %+v, want a card bill", move)
	}
}

func TestPortedOwnAccountEvidence(t *testing.T) {
	cases := []struct {
		name   string
		record ledger.Record
		move   bool
	}{
		{"revolut move to a pocket", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "To EUR Holiday Fund"), true},
		{"revolut card top-up", line(t, "r", revolutEUR, credit, "8.00", "2026-12-01", "Apple Pay Top-Up by *7342"), true},
		{"revolut plain top-up", line(t, "r", revolutEUR, credit, "8.00", "2026-12-01", "Top-Up by *1234"), true},
		{"top-up wording on a debit now counts", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "Top-Up by *1234"), true},
		{"revolut move from a pocket", line(t, "r", revolutEUR, credit, "8.00", "2026-12-01", " To EUR | ref"), true},
		{"pocket wording naming someone else now counts", paidBy(line(t, "r", revolutEUR, credit, "8.00", "2026-12-01", "To EUR"), "Bob Stranger"), true},
		{"exchange out", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "Exchanged to USD"), true},
		{"boursorama card transfer to revolut is only weak alone", line(t, "r", boursoCurrent, debit, "8.00", "2026-12-01", "TDF EMIS VIA CB 27/11/26 Revolut**8053*"), false},
		{"card transfer to remitly", line(t, "r", boursoCurrent, debit, "8.00", "2026-12-01", "TDF EMIS VIA CB 01/04/26 REMITLY* R73160"), false},
		{"card transfer text on revolut", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "TDF EMIS VIA CB 27/11/26 Revolut**8053*"), false},
		{"revolut payment to a person", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "To DUPONT MARGAUX"), false},
		{"revolut card payment", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "Anthropic* Claude Sub"), false},
		{"lowercase currency", line(t, "r", revolutEUR, debit, "8.00", "2026-12-01", "To eur"), false},
		{"pocket wording at another bank", line(t, "r", boursoCurrent, debit, "8.00", "2026-12-01", "To EUR"), false},
		{"exchange wording at another bank", line(t, "r", boursoCurrent, debit, "8.00", "2026-12-01", "Exchanged to EUR"), false},
		{"holder name alone is only weak", paidBy(line(t, "r", boursoCurrent, credit, "8.00", "2026-12-01", "VIR INST LEO MOREL"), "M MOREL LEO"), false},
		{"holder name in a boursorama wire alone is only weak", line(t, "r", boursoCurrent, credit, "8.00", "2026-12-01", "VIR INST LEO MOREL"), false},
	}
	for _, tc := range cases {
		event := eventOf(t, groupOwn([]ledger.Record{tc.record}, leoMorel), "r")
		if (event.Kind == ledger.Move) != tc.move {
			t.Errorf("%s: kind %s, want move %t", tc.name, event.Kind, tc.move)
		}
	}
}

func TestPortedRoundTripOnOneAccountWithoutExactEvidenceStaysApart(t *testing.T) {
	out := line(t, "out", revolutEUR, debit, "0.85", "2026-12-02", "To EUR")
	back := line(t, "back", revolutEUR, credit, "0.85", "2026-12-02", "To EUR")
	out.EntryReference, back.EntryReference = "6b0f970d-dc02", "6b0f970d-8100"
	events := groupOwn([]ledger.Record{out, back}, leoMorel)
	requireAlone(t, events, "out", "back")
	requireKind(t, eventOf(t, events, "out"), ledger.Move, ledger.NoDoubt)
}

func TestPortedExchanges(t *testing.T) {
	gbp := ledger.Account{ID: "rev-gbp", ConnectionID: "revolut-session", Bank: revolut, Type: ledger.CurrentAccount, Currency: "GBP"}
	accounts := append(ownAccounts(), gbp)
	leg := func(id, account, currency string, direction ledger.Direction, amount, booked string) ledger.Record {
		record := line(t, id, account, direction, amount, booked, "Exchanged to EUR")
		record.Currency = currency
		return record
	}
	out := leg("out", "rev-gbp", "GBP", debit, "4852.38", "2026-08-31")
	in := leg("in", revolutEUR, "EUR", credit, "5594.00", "2026-08-31")
	group := func(records ...ledger.Record) []ledger.Event {
		return ledger.Group(ledger.Ledger{Records: records, Accounts: accounts})
	}
	requireTogether(t, group(out, in), "out", "in")
	requireAlone(t, group(out, leg("in", revolutEUR, "EUR", credit, "5594.00", "2026-09-01")), "out", "in")
	requireAlone(t, group(out, in, leg("second", revolutEUR, "EUR", credit, "100.00", "2026-08-31")), "out", "in", "second")
}

func TestPortedCardBills(t *testing.T) {
	bill := paidTo(line(t, "bill", boursoCurrent, debit, "1221.67", "2026-12-29", "PRLV SEPA AMERICAN EXPRESS"), "American Express Carte-France")
	arrivedOn := func(id, booked string) ledger.Record {
		return line(t, id, amexCard, credit, "1221.67", booked, "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")
	}
	requireTogether(t, groupOwn([]ledger.Record{bill, arrivedOn("credit", "2026-12-24")}), "bill", "credit")
	requireAlone(t, groupOwn([]ledger.Record{bill, arrivedOn("credit", "2027-01-06")}), "bill", "credit")
	closer := groupOwn([]ledger.Record{bill, arrivedOn("first", "2026-12-24"), arrivedOn("second", "2026-12-26")})
	requireTogether(t, closer, "bill", "second")
	near := groupOwn([]ledger.Record{bill, arrivedOn("near", "2026-12-27"), arrivedOn("far", "2026-12-23")})
	requireTogether(t, near, "bill", "near")

	cases := []struct {
		name   string
		record ledger.Record
	}{
		{"issuer fee on its own card", paidTo(line(t, "r", amexCard, debit, "1221.67", "2026-12-24", "FRAIS"), "American Express Carte-France")},
		{"similarly named merchant", paidTo(line(t, "r", boursoCurrent, debit, "1221.67", "2026-12-24", "U EXPRESS"), "U Express 9230844")},
		{"own bank's card is not another bank", paidTo(line(t, "r", boursoCurrent, debit, "1221.67", "2026-12-24", "BOURSORAMA"), "Boursorama Banque")},
	}
	for _, tc := range cases {
		events := groupOwn([]ledger.Record{tc.record, arrivedOn("credit", "2026-12-25")})
		requireAlone(t, events, "r", "credit")
	}

	unconnected := []ledger.Account{{ID: boursoCurrent, ConnectionID: "bourso-session", Bank: boursorama, Type: ledger.CurrentAccount, Currency: "EUR"}}
	alone := ledger.Group(ledger.Ledger{Records: []ledger.Record{bill}, Accounts: unconnected})
	requireKind(t, eventOf(t, alone, "bill"), ledger.Purchase, ledger.NoDoubt)
}

func TestPortedCardCreditsWithoutTheirOtherSide(t *testing.T) {
	cases := []struct {
		name  string
		lines []ledger.Record
		kind  ledger.EventKind
		doubt ledger.EventDoubt
	}{
		{"automatic debit credit on the card is bill or refund", []ledger.Record{line(t, "r", amexCard, credit, "80.00", "2026-12-10", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI")}, ledger.Income, ledger.BillOrRefund},
		{"merchant credit on the card from a payee never paid is bill or refund", []ledger.Record{line(t, "r", amexCard, credit, "80.00", "2026-12-10", "KLM LONDON")}, ledger.Income, ledger.BillOrRefund},
		{"merchant credit on the card from a payee paid before is a refund", []ledger.Record{line(t, "paid", amexCard, debit, "120.00", "2026-11-10", "KLM LONDON"), line(t, "r", amexCard, credit, "80.00", "2026-12-10", "KLM LONDON")}, ledger.Refund, ledger.NoDoubt},
		{"credit on a current account is plain income", []ledger.Record{line(t, "r", boursoCurrent, credit, "80.00", "2026-12-10", "KLM LONDON")}, ledger.Income, ledger.NoDoubt},
	}
	for _, tc := range cases {
		requireKind(t, eventOf(t, groupOwn(tc.lines), "r"), tc.kind, tc.doubt)
	}
}

func TestPortedBankReversals(t *testing.T) {
	charge := line(t, "charge", boursoCurrent, debit, "39.90", "2026-12-01", "PRLV SEPA Gym Club")
	cases := []struct {
		name     string
		returned ledger.Record
		kind     ledger.EventKind
	}{
		{"rejection the next day", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-02", "REJET DE PRELEVEMENT PAR LA BANQUE"), ledger.Move},
		{"rejection the same day", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-01", "REJET DE PRELEVEMENT"), ledger.Move},
		{"rejection of another amount", line(t, "r", boursoCurrent, credit, "12.00", "2026-12-02", "REJET DE PRELEVEMENT"), ledger.Income},
		{"rejection three days later", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-04", "REJET DE PRELEVEMENT"), ledger.Move},
		{"rejection eight days later", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-09", "REJET DE PRELEVEMENT"), ledger.Income},
		{"money back from the payee without rejection wording", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-02", "Gym Club refund"), ledger.Refund},
		{"money back from someone else", line(t, "r", boursoCurrent, credit, "39.90", "2026-12-02", "Pool refund"), ledger.Income},
	}
	for _, tc := range cases {
		event := eventOf(t, groupOwn([]ledger.Record{charge, tc.returned}), "r")
		nets := event.Kind == ledger.Move && event.MoveKind == ledger.ReturnedDebit && len(event.RecordIDs) == 2
		if event.Kind != tc.kind || (tc.kind == ledger.Move) != nets {
			t.Errorf("%s: %+v, want %s", tc.name, event, tc.kind)
		}
	}
}

func TestPortedRepaymentCeilingAndWindow(t *testing.T) {
	history := []ledger.Record{
		paidTo(line(t, "march", boursoCurrent, debit, "40.00", "2026-03-10", "VIR SEPA HUGO M"), "Hugo M"),
		paidTo(line(t, "june", boursoCurrent, debit, "120.00", "2026-06-02", "VIR SEPA HUGO M"), "Hugo M"),
		paidTo(line(t, "old", boursoCurrent, debit, "900.00", "2025-01-05", "VIR SEPA HUGO M"), "Hugo M"),
	}
	cases := []struct {
		name     string
		amount   string
		date     string
		currency string
		want     ledger.EventKind
	}{
		{"less than the largest payment", "75.00", "2026-07-01", "EUR", ledger.Refund},
		{"equal to the largest payment", "120.00", "2026-07-01", "EUR", ledger.Refund},
		{"more than the largest payment", "120.01", "2026-07-01", "EUR", ledger.Income},
		{"exactly twelve months after the payment", "30.00", "2027-06-02", "EUR", ledger.Refund},
		{"after the twelve month window", "30.00", "2027-06-03", "EUR", ledger.Income},
		{"before any payment in the window", "10.00", "2025-01-04", "EUR", ledger.Income},
		{"another currency", "10.00", "2026-07-01", "GBP", ledger.Income},
		{"a payment older than the window does not raise the ceiling", "500.00", "2026-07-01", "EUR", ledger.Income},
	}
	for _, tc := range cases {
		back := paidBy(line(t, "back", revolutEUR, credit, tc.amount, tc.date, "From Hugo M"), "Hugo M")
		back.Currency = tc.currency
		if got := eventOf(t, groupOwn(append(history, back)), "back").Kind; got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
