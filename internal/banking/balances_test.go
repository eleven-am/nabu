package banking

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
)

func candidate(t *testing.T, id byte, balanceType, day string) BalanceCandidate {
	t.Helper()
	return BalanceCandidate{ID: golem.UUID{id}, Type: balanceType, AsOf: mustDate(day)}
}

func TestPreferredBalanceTakesTheNewestDayThenTheBookedTypeOrder(t *testing.T) {
	cases := []struct {
		name       string
		candidates []BalanceCandidate
		wantID     byte
	}{
		{"interim booked wins on the same day", []BalanceCandidate{
			candidate(t, 1, "CLBD", "2026-12-05"), candidate(t, 2, "ITBD", "2026-12-05"), candidate(t, 3, "OPBD", "2026-12-05"),
		}, 2},
		{"closing booked beats opening booked", []BalanceCandidate{
			candidate(t, 1, "OPBD", "2026-12-05"), candidate(t, 2, "CLBD", "2026-12-05"),
		}, 2},
		{"a newer day beats a better type on an older day", []BalanceCandidate{
			candidate(t, 1, "ITBD", "2026-12-04"), candidate(t, 2, "OPBD", "2026-12-05"),
		}, 2},
		{"a newer available balance beats an older booked balance", []BalanceCandidate{
			candidate(t, 1, "ITAV", "2026-12-05"), candidate(t, 2, "OPBD", "2026-12-01"),
		}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, found := PreferredBalance(c.candidates)
			if !found || got.ID != (golem.UUID{c.wantID}) {
				t.Fatalf("PreferredBalance = %v found=%v, want id %d", got, found, c.wantID)
			}
		})
	}
}

func TestPreferredBalanceUsesTheHighestPriorityTypeOnTheNewestDay(t *testing.T) {
	preferred, found := PreferredBalance([]BalanceCandidate{
		candidate(t, 1, "ITAV", "2026-12-05"),
		candidate(t, 2, "INFO", "2026-12-06"),
		candidate(t, 3, "OTHR", "2026-12-06"),
	})
	if !found || preferred.ID != (golem.UUID{2}) {
		t.Fatalf("PreferredBalance = %v found=%v, want the informational balance on the newest day", preferred, found)
	}
	if _, found := PreferredBalance(nil); found {
		t.Fatal("no candidates must have no preferred balance")
	}
}

func TestPreferredBalancePerDayKeepsOneBookedBalanceEachDayOldestFirst(t *testing.T) {
	days := PreferredBalancePerDay([]BalanceCandidate{
		candidate(t, 1, "CLBD", "2026-12-05"), candidate(t, 2, "ITBD", "2026-12-05"),
		candidate(t, 3, "OPBD", "2026-12-03"), candidate(t, 4, "ITAV", "2026-12-04"),
		candidate(t, 5, "CLBD", "2026-12-04"),
	})
	var ids []byte
	for _, day := range days {
		ids = append(ids, day.ID[0])
	}
	if len(ids) != 3 || ids[0] != 3 || ids[1] != 5 || ids[2] != 2 {
		t.Fatalf("per-day ids = %v, want [3 5 2]", ids)
	}
}

func decimal(t *testing.T, text string) golem.Decimal {
	t.Helper()
	value, err := golem.ParseDecimal(text)
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	return value
}

func TestSumAmountsIsExactAcrossScales(t *testing.T) {
	sum, err := SumAmounts([]golem.Decimal{decimal(t, "0.1"), decimal(t, "0.2"), decimal(t, "-100.005"), decimal(t, "7")})
	if err != nil {
		t.Fatalf("SumAmounts: %v", err)
	}
	if got := sum.String(); got != "-92.705" {
		t.Fatalf("sum = %s, want -92.705", got)
	}
}

func TestSumAmountsOfNothingIsZero(t *testing.T) {
	sum, err := SumAmounts(nil)
	if err != nil || sum.String() != "0" {
		t.Fatalf("sum = %s err = %v, want 0", sum, err)
	}
}

func TestSumAmountsRefusesATotalBeyondTheDecimalRange(t *testing.T) {
	huge := decimal(t, "999999999999999999")
	if _, err := SumAmounts([]golem.Decimal{huge, huge}); err == nil {
		t.Fatal("a total beyond the decimal range must be an error, not a wrapped value")
	}
}

func TestBalanceTypesByPreferenceCoversProviderBalanceSemantics(t *testing.T) {
	types := BalanceTypesByPreference()
	if len(types) != 11 || types[0] != "ITBD" || types[1] != "CLBD" || types[2] != "OPBD" || types[3] != "ITAV" || types[9] != "INFO" || types[10] != "OTHR" {
		t.Fatalf("balance types = %v", types)
	}
}

func balanceRange(t *testing.T, balanceType, lowest, highest string) BalanceRange {
	t.Helper()
	low, err := golem.ParseDecimal(lowest)
	if err != nil {
		t.Fatal(err)
	}
	high, err := golem.ParseDecimal(highest)
	if err != nil {
		t.Fatal(err)
	}
	return BalanceRange{Type: balanceType, Lowest: low, Highest: high}
}

func TestOnlyFillerBalancesSeparatesBankFillerFromRealBalances(t *testing.T) {
	cases := []struct {
		name   string
		ranges []BalanceRange
		want   bool
	}{
		{"zero OTHR balances alone are filler", []BalanceRange{balanceRange(t, "OTHR", "0.000", "0.000")}, true},
		{"a real zero of a known type is a balance", []BalanceRange{balanceRange(t, "ITAV", "0", "0")}, false},
		{"filler beside a real balance is a balance", []BalanceRange{balanceRange(t, "OTHR", "0", "0"), balanceRange(t, "CLBD", "12.50", "40.00")}, false},
		{"a non-zero OTHR balance is a balance", []BalanceRange{balanceRange(t, "OTHR", "0", "15.20")}, false},
		{"a negative OTHR balance is a balance", []BalanceRange{balanceRange(t, "OTHR", "-3.10", "0")}, false},
		{"no balances at all are not filler", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := OnlyFillerBalances(tc.ranges); got != tc.want {
				t.Fatalf("OnlyFillerBalances = %v, want %v", got, tc.want)
			}
		})
	}
}
