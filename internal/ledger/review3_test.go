package ledger_test

import (
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestSameBankIDFromTwoBanksStaysTwoEvents(t *testing.T) {
	bourso := line(t, "bourso", boursoCurrent, debit, "25.00", "2026-11-03", "PRLV SEPA FREE MOBILE")
	revolut := line(t, "revolut", revolutEUR, debit, "25.00", "2026-11-03", "To Netflix")
	bourso.TransactionID, revolut.TransactionID = "1042", "1042"
	requireAlone(t, groupOwn([]ledger.Record{bourso, revolut}), "bourso", "revolut")

	paid := line(t, "paid", boursoCurrent, debit, "25.00", "2026-11-03", "PRLV SEPA FREE MOBILE")
	salary := line(t, "salary", revolutEUR, credit, "25.00", "2026-11-03", "Payment from ACME")
	paid.TransactionID, salary.TransactionID = "1042", "1042"
	events := groupOwn([]ledger.Record{paid, salary})
	requireAlone(t, events, "paid", "salary")
	if event := eventOf(t, events, "salary"); event.Kind == ledger.Move {
		t.Errorf("credit at another bank = %+v, want no transfer", event)
	}
}

func TestSameBankIDFarApartInTimeStaysTwoEvents(t *testing.T) {
	out := line(t, "out", revolutEUR, debit, "4.50", "2026-10-01", "To EUR Holiday Fund")
	in := line(t, "in", revolutVault, credit, "4.50", "2026-12-01", "")
	out.EntryReference, in.EntryReference = "move-1", "move-1"
	requireAlone(t, groupOwn([]ledger.Record{out, in}), "out", "in")
}

func TestReversalLinksOnlyAnEarlierPayment(t *testing.T) {
	returned := line(t, "returned", boursoCurrent, credit, "39.90", "2026-12-02", "ANNULATION Gym Club")
	later := line(t, "later", boursoCurrent, debit, "39.90", "2026-12-03", "CARTE 03/12/26 FNAC")
	requireKind(t, eventOf(t, groupOwn([]ledger.Record{returned, later}), "returned"), ledger.Income, ledger.NoDoubt)

	gym := paidTo(line(t, "gym", boursoCurrent, debit, "39.90", "2026-12-01", "PRLV SEPA Gym Club"), "Gym Club")
	other := line(t, "other", boursoCurrent, debit, "39.90", "2026-12-01", "CARTE 01/12/26 FNAC")
	reversal := eventOf(t, groupOwn([]ledger.Record{gym, other, paidBy(returned, "Gym Club"), later}), "returned")
	if reversal.Kind != ledger.Refund || reversal.RefundOfRecordID != "gym" {
		t.Errorf("reversal = %+v, want a refund of the same payee's earlier payment", reversal)
	}
}

func TestDescriptorTextKeepsOnlyTheMerchantDescriptor(t *testing.T) {
	cases := []struct {
		record ledger.Record
		want   string
	}{
		{payment("", "CARTE 03/12/26 AKWABBA CB*9012"), "AKWABBA"},
		{payment("", "PRLV SEPA FREE MOBILE ECH/031226 ID EMETTEUR/FR12ZZZ123456 MDT/FMM1234567 REF/0099887766"), "FREE MOBILE"},
		{payment("", "PRLV SEPA ORANGE SA REF 8812004417 FR76 3000 1000 0100 0000 0000 001"), "ORANGE SA"},
		{payment("", "PRLV SEPA BOUYGUES TELECOM FR7630004000031234567890143"), "BOUYGUES TELECOM"},
		{payment("", "CARTE 02/12/26 AMZN Mktp FR*AB12C3DE4 CB*9012"), "AMZN Mktp"},
		{payment("Free Mobile", "ECH/031226 REF 0099887766"), "Free Mobile"},
	}
	for _, tc := range cases {
		if got := ledger.DescriptorText(tc.record); got != tc.want {
			t.Errorf("DescriptorText(%q, %q) = %q, want %q", tc.record.CreditorName, tc.record.Remittance, got, tc.want)
		}
	}
}

func TestOnlyCardAndDirectDebitLinesAreDescribable(t *testing.T) {
	card := ledger.Account{Bank: "Amex", Type: ledger.CardAccount}
	current := ledger.Account{Bank: "Boursorama", Type: ledger.CurrentAccount}
	cases := []struct {
		account ledger.Account
		record  ledger.Record
		want    ledger.Method
	}{
		{current, payment("", "CARTE 03/12/26 AKWABBA CB*9012"), ledger.CardMethod},
		{current, payment("", "PRLV SEPA FREE MOBILE"), ledger.DirectDebitMethod},
		{current, payment("XYZ SARL", "VIR SEPA XYZ SARL FACTURE 2026-1187"), ledger.TransferMethod},
		{card, payment("", "KLM LONDON"), ledger.CardMethod},
		{current, payment("", "KLM LONDON"), ledger.UnknownMethod},
	}
	for _, tc := range cases {
		if got := ledger.PaymentMethod(tc.account, tc.record); got != tc.want {
			t.Errorf("PaymentMethod(%s, %q) = %q, want %q", tc.account.Type, tc.record.Remittance, got, tc.want)
		}
	}
}
