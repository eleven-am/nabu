package ledger_test

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func mixedLedger(t *testing.T) ledger.Ledger {
	t.Helper()
	pendingCard := line(t, "pending-card", boursoCard, debit, "54.00", "2026-12-05", "ANTHROPIC IRELAND")
	pendingCopy := line(t, "pending-copy", boursoCurrent, debit, "54.00", "2026-12-05", "PAIEMENT EN ATTENTE")
	pendingCard.EntryReference, pendingCopy.EntryReference = "avis-1", "avis-1"
	exchangeIn := line(t, "exchange-in", revolutUSD, credit, "108.00", "2026-08-31", "Exchanged to USD")
	exchangeIn.Currency = "USD"
	records := []ledger.Record{
		pendingCard, pendingCopy,
		cardDated(line(t, "coffee-1", boursoCard, debit, "3.50", "2026-12-04", "CARTE 03/12/26 AKWABBA"), "2026-12-03"),
		cardDated(line(t, "coffee-2", boursoCard, debit, "3.50", "2026-12-04", "CARTE 03/12/26 AKWABBA"), "2026-12-03"),
		line(t, "coffee-copy-1", boursoCurrent, debit, "3.50", "2026-12-05", "CARTE 03/12/26 AKWABBA CB*9012"),
		line(t, "coffee-copy-2", boursoCurrent, debit, "3.50", "2026-12-05", "CARTE 03/12/26 AKWABBA CB*9012"),
		line(t, "tdf", boursoCurrent, debit, "210.00", "2026-11-27", "TDF EMIS VIA CB 27/11/26 Revolut**8053*"),
		withCode(line(t, "top-up", revolutEUR, credit, "210.00", "2026-11-28", "Apple Pay Top-Up by *7342"), "TOPUP"),
		line(t, "exchange-out", revolutEUR, debit, "100.00", "2026-08-31", "Exchanged to USD"),
		exchangeIn,
		line(t, "from-vault", revolutEUR, credit, "200.00", "2026-09-07", "To EUR"),
		paidTo(line(t, "to-ron", boursoCurrent, debit, "100.00", "2026-08-01", "VIR SEPA HUGO M"), "Hugo M"),
		paidBy(line(t, "from-ron", revolutEUR, credit, "40.00", "2026-08-22", "From Hugo M"), "Hugo M"),
		paidTo(line(t, "rent", boursoCurrent, debit, "760.00", "2026-10-01", "VIR SEPA MARCHAND ELOISE"), "Marchand Eloise"),
		paidBy(line(t, "salary", revolutEUR, credit, "760.00", "2026-10-01", "Salary"), "Employer SAS"),
		line(t, "amex-credit", amexCard, credit, "1221.67", "2026-12-24", "PRELEVEMENT AUTOMATIQUE ENREGISTRE-MERCI"),
		line(t, "tied-a", boursoCurrent, debit, "9.00", "2026-07-01", "PRLV SEPA ONE"),
		line(t, "tied-b", revolutEUR, debit, "9.00", "2026-07-02", "Two"),
	}
	return ledger.Ledger{
		Records:     records,
		Accounts:    ownAccounts(),
		Corrections: []ledger.Correction{{RecordID: "tied-b", Kind: ledger.CorrectTogether, OtherRecordID: "tied-a"}},
	}
}

func TestGroupingTwiceGivesEqualEvents(t *testing.T) {
	first := ledger.Group(mixedLedger(t))
	second := ledger.Group(mixedLedger(t))
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second grouping differs:\n%+v\n%+v", first, second)
	}
}

func TestInputOrderDoesNotMatter(t *testing.T) {
	want := ledger.Group(mixedLedger(t))
	random := rand.New(rand.NewPCG(1, 2))
	for range 25 {
		shuffled := mixedLedger(t)
		random.Shuffle(len(shuffled.Records), func(i, j int) {
			shuffled.Records[i], shuffled.Records[j] = shuffled.Records[j], shuffled.Records[i]
		})
		random.Shuffle(len(shuffled.Accounts), func(i, j int) {
			shuffled.Accounts[i], shuffled.Accounts[j] = shuffled.Accounts[j], shuffled.Accounts[i]
		})
		if got := ledger.Group(shuffled); !reflect.DeepEqual(got, want) {
			t.Fatalf("shuffled input grouped differently:\n%+v\nwant\n%+v", got, want)
		}
	}
}

func TestEveryLiveRecordBelongsToExactlyOneEvent(t *testing.T) {
	input := mixedLedger(t)
	var grouped []string
	for _, event := range ledger.Group(input) {
		grouped = append(grouped, event.RecordIDs...)
	}
	var live []string
	for _, record := range input.Records {
		live = append(live, record.ID)
	}
	slices.Sort(grouped)
	slices.Sort(live)
	if !slices.Equal(grouped, live) {
		t.Fatalf("grouped records %v, want each of %v once", grouped, live)
	}
}
