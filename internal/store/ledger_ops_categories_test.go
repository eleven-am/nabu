package store

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
)

func TestARefundListedBeforeItsPurchaseTakesTheManualCategory(t *testing.T) {
	chosen := golem.UUID{1}
	book := ledgerBook{
		records: map[string]ledger.Record{"purchase": {ID: "purchase", Direction: ledger.Debit, CreditorName: "Bakery"}},
		choices: categoryChoices{byRecord: map[string]golem.Null[golem.UUID]{"purchase": {Value: chosen, Valid: true}}, byPayee: map[string]golem.UUID{}, builtins: map[string]golem.UUID{}},
	}
	events := []ledger.Event{
		{Kind: ledger.Refund, FaceRecordID: "refund", RecordIDs: []string{"refund"}, PayeeKey: "bakery", RefundOfRecordID: "purchase"},
		{Kind: ledger.Purchase, FaceRecordID: "purchase", RecordIDs: []string{"purchase"}, PayeeKey: "bakery"},
	}

	assigned := book.categoriesOf(events)

	if assigned[0].id.Value != chosen || assigned[1].id.Value != chosen || assigned[1].reason != CategoryReasonManual {
		t.Fatalf("categories = %+v, want the purchase's manual choice on both", assigned)
	}
}

func TestABookedEventTakesTheCategoryChosenOnItsFoldedPendingLine(t *testing.T) {
	chosen := golem.UUID{1}
	book := ledgerBook{
		records: map[string]ledger.Record{"copy": {ID: "copy", Direction: ledger.Debit, CreditorName: "Bakery"}},
		choices: categoryChoices{byRecord: map[string]golem.Null[golem.UUID]{"pending": {Value: chosen, Valid: true}}, byPayee: map[string]golem.UUID{}, builtins: map[string]golem.UUID{}},
	}

	assigned := book.categoriesOf([]ledger.Event{{Kind: ledger.Purchase, FaceRecordID: "copy", RecordIDs: []string{"copy", "pending"}}})

	if assigned[0].id.Value != chosen || assigned[0].reason != CategoryReasonManual {
		t.Fatalf("category = %+v, want the choice made on the pending line", assigned[0])
	}
}
