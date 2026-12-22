package ledger_test

import (
	"slices"
	"testing"

	"github.com/eleven-am/nabu/internal/ledger"
)

func duplicateCopies(events []ledger.Event) []string {
	var faces []string
	for _, event := range events {
		if event.DuplicateCopy {
			faces = append(faces, event.FaceRecordID)
		}
	}
	slices.Sort(faces)
	return faces
}

func TestOnlyTheAccountSideOfAnUndecidedPairIsADuplicateCopy(t *testing.T) {
	card := cardDated(line(t, "card", boursoCard, debit, "15.80", "2026-07-06", "CARTE 05/07/26 TY VORN 0396620"), "2026-07-05")
	secondCard := cardDated(line(t, "card-2", boursoCard, debit, "15.80", "2026-07-05", "CARTE 05/07/26 TY VORN 0396620"), "2026-07-05")
	accountCopy := line(t, "copy", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 LE BISTROT CB*9012")
	secondCopy := line(t, "copy-2", boursoCurrent, debit, "15.80", "2026-07-07", "CARTE 05/07/26 CHEZ PAUL CB*9012")
	pendingCard := card
	pendingCard.Status = ledger.Pending

	cases := []struct {
		name    string
		records []ledger.Record
		extra   []func(*ledger.Ledger)
		want    []string
	}{
		{"one pair", []ledger.Record{card, accountCopy}, nil, []string{"copy"}},
		{"two cards, one copy", []ledger.Record{card, secondCard, accountCopy}, nil, []string{"copy"}},
		{"one card, two copies", []ledger.Record{card, accountCopy, secondCopy}, nil, []string{"copy"}},
		{"two pairs", []ledger.Record{card, secondCard, accountCopy, secondCopy}, nil, []string{"copy", "copy-2"}},
		{"card still pending", []ledger.Record{pendingCard, accountCopy}, nil, nil},
		{"kept apart", []ledger.Record{card, accountCopy}, []func(*ledger.Ledger){withCorrections(ledger.Correction{RecordID: "copy", Kind: ledger.CorrectApart})}, nil},
		{"card line said to be a move", []ledger.Record{card, accountCopy}, []func(*ledger.Ledger){withCorrections(ledger.Correction{RecordID: "card", Kind: ledger.CorrectMove})}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := duplicateCopies(groupOwn(c.records, c.extra...)); !slices.Equal(got, c.want) {
				t.Errorf("duplicate copies = %v, want %v", got, c.want)
			}
		})
	}
}
