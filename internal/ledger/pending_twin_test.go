package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func pendingLine(t *testing.T, id, account, amount, booked, text string) ledger.Record {
	t.Helper()
	record := line(t, id, account, debit, amount, booked, text)
	record.Status, record.EntryReference = ledger.Pending, ""
	return record
}

func bookedTotal(events []ledger.Event) ledger.Amount {
	var total ledger.Amount
	for _, event := range events {
		if event.Status == ledger.Booked {
			total += event.Amount
		}
	}
	return total
}

func TestAPendingCardLineFoldsIntoItsBookedTwinOnTheCardAccount(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "150.00", "2026-11-26", "CARTE 24/11/26 DSR BARBER")
	events := groupOwn([]ledger.Record{pending, card})
	event := requireTogether(t, events, "card", "pending")
	if len(events) != 1 || event.Status != ledger.Booked || event.Amount != card.Amount || event.Kind != ledger.Purchase {
		t.Fatalf("events = %+v, want one booked purchase of the card line", events)
	}
}

func TestAPendingLineFoldsIntoTheCardCopyPairThatBookedIt(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER")
	accountCopy := line(t, "copy", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER CB*9012")
	booked := groupOwn([]ledger.Record{card, accountCopy})
	events := groupOwn([]ledger.Record{pending, card, accountCopy})
	event := requireTogether(t, events, "card", "copy", "pending")
	if len(events) != 1 || event.Status != ledger.Booked || event.GroupedBy != ledger.ByCardCopy {
		t.Fatalf("events = %+v, want the card copy pair to absorb the pending line", events)
	}
	if bookedTotal(events) != bookedTotal(booked) {
		t.Errorf("booked total = %d, want %d as before the pending line", bookedTotal(events), bookedTotal(booked))
	}
}

func TestAPendingLineFoldsIntoItsBookedTwinOnTheSameAccount(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	accountCopy := line(t, "copy", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER CB*9012")
	events := groupOwn([]ledger.Record{pending, accountCopy})
	if event := requireTogether(t, events, "copy", "pending"); len(events) != 1 || event.Status != ledger.Booked {
		t.Fatalf("events = %+v, want one booked event", events)
	}
}

func TestAPendingLineWithTwoEquallyCloseTwinsStaysAlone(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	first := line(t, "first", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER CB*9012")
	second := line(t, "second", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 25/11/26 DSR BARBER CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{pending, first, second}), "pending", "first", "second")
}

func TestTwoPendingLinesClaimingOneTwinStayAlone(t *testing.T) {
	early := pendingLine(t, "early", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	late := pendingLine(t, "late", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	accountCopy := line(t, "copy", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER CB*9012")
	requireAlone(t, groupOwn([]ledger.Record{early, late, accountCopy}), "early", "late", "copy")
}

func TestAPendingLineOfAnotherAmountStaysAlone(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "15.00", "2026-11-26", "CARTE 24/11/26 DSR BARBER")
	requireAlone(t, groupOwn([]ledger.Record{pending, card}), "pending", "card")
}

func TestAPendingLineBookedSixDaysLaterStaysAlone(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "150.00", "2026-11-30", "CARTE 24/11/26 DSR BARBER")
	requireAlone(t, groupOwn([]ledger.Record{pending, card}), "pending", "card")
}

func TestAPendingLineNeverFoldsIntoAnEarlierBookedLine(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-26", `DSR BARBER\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "150.00", "2026-11-24", "CARTE 24/11/26 DSR BARBER")
	requireAlone(t, groupOwn([]ledger.Record{pending, card}), "pending", "card")
}

func TestAPendingLineFoldsIntoATwinWhoseBankTruncatedThePayeeName(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "28.05", "2026-08-01", `EPICERIE SVBR FOOD\LYON\ FR`)
	card := line(t, "card", boursoCard, debit, "28.05", "2026-08-03", "CARTE 01/08/26 EPICERIE SVBR F04217")
	accountCopy := line(t, "copy", boursoCurrent, debit, "28.05", "2026-08-03", "CARTE 01/08/26 EPICERIE SVBR F04 CB*9012")
	events := groupOwn([]ledger.Record{pending, card, accountCopy})
	if event := requireTogether(t, events, "card", "copy", "pending"); len(events) != 1 || event.Status != ledger.Booked {
		t.Fatalf("events = %+v, want the pending line folded into the card copy pair", events)
	}
}

func TestACorrectedPendingLineStillFoldsIntoItsBookedTwin(t *testing.T) {
	pending := pendingLine(t, "pending", boursoCurrent, "150.00", "2026-11-24", `DSR BARBER\LYON\ FR`)
	accountCopy := line(t, "copy", boursoCurrent, debit, "150.00", "2026-11-25", "CARTE 24/11/26 DSR BARBER CB*9012")
	events := groupOwn([]ledger.Record{pending, accountCopy}, func(book *ledger.Ledger) {
		book.Corrections = []ledger.Correction{{RecordID: "pending", Kind: ledger.CorrectNotMove}}
	})
	if event := requireTogether(t, events, "copy", "pending"); len(events) != 1 || event.Status != ledger.Booked {
		t.Fatalf("events = %+v, want one booked event", events)
	}
}
