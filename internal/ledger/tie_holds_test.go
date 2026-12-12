package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func tied(recordID, otherRecordID string) ledger.Correction {
	return ledger.Correction{RecordID: recordID, Kind: ledger.CorrectTogether, OtherRecordID: otherRecordID}
}

func TestAMergeIntoAGroupHiddenByAnOlderMixedCurrencyTieIsRefused(t *testing.T) {
	sent := line(t, "a", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA LEO MOREL")
	arrived := inCurrency(line(t, "b", revolutUSD, credit, "108.00", "2026-08-02", "Payment from Leo"), "USD")
	fee := line(t, "c", boursoCurrent, debit, "5.00", "2026-08-01", "FRAIS VIREMENT")
	lunch := line(t, "d", boursoCurrent, debit, "12.00", "2026-08-03", "CARTE 03/08/26 BAKERY")
	book := ledger.Ledger{Records: []ledger.Record{sent, arrived, fee, lunch}, Accounts: ownAccounts(), Corrections: []ledger.Correction{tied("a", "b"), tied("c", "a")}}
	requireAlone(t, ledger.Group(book), "a", "b", "c", "d")

	book.Corrections = append(book.Corrections, tied("d", "a"))

	if ledger.TieHolds(book, "d") {
		t.Fatal("merging a euro line into a group already holding a hidden dollar partner was allowed")
	}
}

func TestATieIgnoresLinesSetApartAndLinesTheLedgerNoLongerHolds(t *testing.T) {
	sent := line(t, "a", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA LEO MOREL")
	arrived := inCurrency(line(t, "b", revolutUSD, credit, "108.00", "2026-08-02", "Payment from Leo"), "USD")
	fee := line(t, "c", boursoCurrent, debit, "5.00", "2026-08-01", "FRAIS VIREMENT")
	corrections := []ledger.Correction{tied("a", "b"), tied("c", "a")}

	apart := ledger.Ledger{Records: []ledger.Record{sent, arrived, fee}, Accounts: ownAccounts(), Corrections: append(corrections, ledger.Correction{RecordID: "b", Kind: ledger.CorrectApart})}
	arrived.Gone = true
	gone := ledger.Ledger{Records: []ledger.Record{sent, arrived, fee}, Accounts: ownAccounts(), Corrections: corrections}
	missing := ledger.Ledger{Records: []ledger.Record{sent, fee}, Accounts: ownAccounts(), Corrections: corrections}

	for name, book := range map[string]ledger.Ledger{"set apart": apart, "gone": gone, "missing": missing} {
		if !ledger.TieHolds(book, "c") {
			t.Errorf("with the dollar line %s, tying the euro fee to the euro debit was refused", name)
		}
		requireTogether(t, ledger.Group(book), "a", "c")
	}
}

func TestACardCopyPairMergedWithADollarCreditIsDecidedByTheTiedLinesAlone(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "15.00", "2026-07-06", "CARTE 03/07/26 SIPARIO 4327213"), "2026-07-03")
	accountCopy := line(t, "copy", boursoCurrent, debit, "15.00", "2026-07-07", "CARTE 03/07/26 SIPARIO 4 CB*9012")
	refund := inCurrency(line(t, "usd", revolutUSD, credit, "16.00", "2026-07-08", "Payment from Sipario"), "USD")
	book := ledger.Ledger{Records: []ledger.Record{card, accountCopy, refund}, Accounts: ownAccounts()}
	requireTogether(t, ledger.Group(book), "card", "copy")

	book.Corrections = []ledger.Correction{tied("usd", "card")}

	if !ledger.TieHolds(book, "usd") {
		t.Fatal("tying a dollar credit to the card line of a card-copy pair was refused")
	}
	if exchange := requireTogether(t, ledger.Group(book), "card", "usd"); exchange.MoveKind != ledger.Exchange {
		t.Errorf("card line tied to a dollar credit = %+v, want an exchange", exchange)
	}
}
