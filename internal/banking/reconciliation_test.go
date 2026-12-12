package banking

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

func amount(t *testing.T, text string) golem.Decimal {
	t.Helper()
	value, err := golem.ParseDecimal(text)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func dayOffset(offset int) golem.Date {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	date, err := golem.DateFromTime(start.AddDate(0, 0, offset))
	if err != nil {
		panic(err)
	}
	return date
}

func balancesAt(t *testing.T, offsets []int, amounts ...string) []DailyBalance {
	t.Helper()
	days := make([]DailyBalance, len(offsets))
	for i, offset := range offsets {
		days[i] = DailyBalance{Date: dayOffset(offset), Amount: amount(t, amounts[i])}
	}
	return days
}

func consecutiveDays(t *testing.T, amounts ...string) []DailyBalance {
	t.Helper()
	offsets := make([]int, len(amounts))
	for i := range offsets {
		offsets[i] = i
	}
	return balancesAt(t, offsets, amounts...)
}

func credit(t *testing.T, offset int, text string) BookedMovement {
	t.Helper()
	return BookedMovement{Date: dayOffset(offset), Direction: DirectionCredit, Amount: amount(t, text)}
}

func debit(t *testing.T, offset int, text string) BookedMovement {
	t.Helper()
	return BookedMovement{Date: dayOffset(offset), Direction: DirectionDebit, Amount: amount(t, text)}
}

func requireGaps(t *testing.T, got []BalanceGap, want ...BalanceGap) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("gaps = %v, want %v", got, want)
	}
	for i := range want {
		if got[i].From != want[i].From || got[i].SettledOn != want[i].SettledOn || got[i].Unexplained != want[i].Unexplained {
			t.Fatalf("gap %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func reconciled(t *testing.T, days []DailyBalance, movements ...BookedMovement) []BalanceGap {
	t.Helper()
	gaps, err := ReconcileBalances(days, movements)
	if err != nil {
		t.Fatalf("ReconcileBalances: %v", err)
	}
	return gaps
}

func TestFlatBalanceWhileTransactionsNetUpIsOneGap(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "100.00", "100.00", "100.00", "100.00")
	gaps := reconciled(t, days, credit(t, 1, "5000.00"), debit(t, 1, "147.62"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "-4852.38")})
}

func TestBookingThatReachesTheBalanceTheNextDayIsTiming(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "250.00", "250.00", "250.00", "250.00")

	requireGaps(t, reconciled(t, days, credit(t, 1, "150.00")))
}

func TestBalanceChangeThatReversesAfterFourDaysIsStillFlagged(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "100.00", "100.00", "100.00", "100.00", "250.00")

	gaps := reconciled(t, days, credit(t, 1, "150.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "-150.00")})
}

func TestChangeThatReversesWithinThreeObservationsIsTiming(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "100.00", "100.00", "250.00", "250.00")

	requireGaps(t, reconciled(t, days, credit(t, 1, "150.00")))
}

func TestGapSpansAHoleInTheBalanceHistory(t *testing.T) {
	days := balancesAt(t, []int{0, 1, 2, 14, 15, 16, 17}, "500.00", "500.00", "500.00", "380.00", "380.00", "380.00", "380.00")

	gaps := reconciled(t, days, debit(t, 5, "20.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(14), SettledOn: dayOffset(17), Unexplained: amount(t, "-100.00")})
}

func TestTransactionsDuringAHoleAreCreditedToTheNextObservation(t *testing.T) {
	days := balancesAt(t, []int{0, 1, 14, 15, 16, 17}, "500.00", "500.00", "400.00", "400.00", "400.00", "400.00")

	requireGaps(t, reconciled(t, days, debit(t, 5, "60.00"), debit(t, 9, "40.00")))
}

func TestCreditWithNoBalanceEffectIsReportedAsNegativeGap(t *testing.T) {
	days := consecutiveDays(t, "20.00", "20.00", "20.00", "20.00", "20.00")

	gaps := reconciled(t, days, credit(t, 1, "100.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "-100.00")})
}

func TestBalanceMovingWithoutAnyTransactionIsReportedAsPositiveGap(t *testing.T) {
	days := consecutiveDays(t, "20.00", "20.00", "70.00", "70.00", "70.00", "70.00")

	gaps := reconciled(t, days)

	requireGaps(t, gaps, BalanceGap{From: dayOffset(2), SettledOn: dayOffset(5), Unexplained: amount(t, "50.00")})
}

func TestDriftOfExactlyOneCentIsTolerated(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.01", "100.01", "100.01", "100.01", "100.01")

	requireGaps(t, reconciled(t, days))
}

func TestDriftOfMoreThanOneCentIsReported(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.02", "100.02", "100.02", "100.02")

	requireGaps(t, reconciled(t, days), BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "0.02")})
}

func TestGapWithFewerThanThreeObservationsAfterIsNotYetAnEvent(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "300.00", "300.00", "300.00")

	requireGaps(t, reconciled(t, days))
}

func TestSettledLevelBecomesTheBaseForTheNextGap(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "300.00", "300.00", "300.00", "300.00", "300.00", "100.00", "100.00", "100.00", "100.00")

	gaps := reconciled(t, days)

	requireGaps(t, gaps,
		BalanceGap{From: dayOffset(2), SettledOn: dayOffset(5), Unexplained: amount(t, "200.00")},
		BalanceGap{From: dayOffset(7), SettledOn: dayOffset(10), Unexplained: amount(t, "-200.00")},
	)
}

func TestFewerThanTwoObservationsHaveNothingToReconcile(t *testing.T) {
	requireGaps(t, reconciled(t, consecutiveDays(t, "100.00"), credit(t, 0, "50.00")))
	requireGaps(t, reconciled(t, nil))
}

func TestObservationsAreOrderedBeforeReconciling(t *testing.T) {
	days := consecutiveDays(t, "100.00", "100.00", "100.00", "100.00", "100.00", "100.00")
	days[0], days[5] = days[5], days[0]

	gaps := reconciled(t, days, credit(t, 1, "40.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "-40.00")})
}

func TestReconcilableBalanceTypesAreTheBookedAndAvailableOnes(t *testing.T) {
	for _, balanceType := range []string{"ITBD", "CLBD", "OPBD", "ITAV", "CLAV", "OPAV"} {
		if !ReconcilableBalanceType(balanceType) {
			t.Fatalf("%s must be reconcilable", balanceType)
		}
	}
	for _, balanceType := range []string{"INFO", "OTHR", "XPCD", "PRCD", "FWAV", "UNKNOWN"} {
		if ReconcilableBalanceType(balanceType) {
			t.Fatalf("%s must not be reconcilable", balanceType)
		}
	}
}

func TestGapAmountsStayExactDecimals(t *testing.T) {
	days := consecutiveDays(t, "0.10", "0.10", "0.10", "0.10", "0.10")

	gaps := reconciled(t, days, credit(t, 1, "0.30"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(1), SettledOn: dayOffset(4), Unexplained: amount(t, "-0.30")})
}

func TestBookingThatLeadsTheBalanceByOneDayIsNotAGap(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "500.00", "500.00", "500.00", "300.00", "300.00", "300.00", "300.00", "300.00")

	requireGaps(t, reconciled(t, days, debit(t, 3, "200.00")))
	requireGaps(t, reconciled(t, days, debit(t, 4, "200.00")))
}

func TestBookingThatLeadsTheBalanceByTwoDaysIsNotAGap(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "500.00", "500.00", "500.00", "500.00", "300.00", "300.00", "300.00", "300.00", "300.00")

	requireGaps(t, reconciled(t, days, debit(t, 3, "200.00")))
}

func TestPersistentUnexplainedMoveIsOneGapStartingWhereItBegins(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "500.00", "380.00", "380.00", "380.00", "380.00", "380.00")

	requireGaps(t, reconciled(t, days), BalanceGap{From: dayOffset(3), SettledOn: dayOffset(6), Unexplained: amount(t, "-120.00")})
}

func TestLagSwingAtTheEndOfTheConfirmationWindowDoesNotChangeTheGapAmount(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "380.00", "380.00", "380.00", "380.00", "330.00", "330.00", "330.00", "330.00")

	gaps := reconciled(t, days, debit(t, 5, "50.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(2), SettledOn: dayOffset(5), Unexplained: amount(t, "-120.00")})
}

func TestLagSwingAfterAGapDoesNotCreateAnotherGap(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "380.00", "380.00", "380.00", "380.00", "380.00", "330.00", "330.00", "330.00", "330.00")

	gaps := reconciled(t, days, debit(t, 6, "50.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(2), SettledOn: dayOffset(5), Unexplained: amount(t, "-120.00")})
}

func TestLagSwingAtTheStartOfARealGapDoesNotMoveItsStart(t *testing.T) {
	days := consecutiveDays(t, "500.00", "500.00", "500.00", "500.00", "430.00", "380.00", "380.00", "380.00", "380.00", "380.00")

	gaps := reconciled(t, days, debit(t, 2, "70.00"))

	requireGaps(t, gaps, BalanceGap{From: dayOffset(5), SettledOn: dayOffset(8), Unexplained: amount(t, "-50.00")})
}

const savingsVaultSeries = `
B 2027-09-01 1420200
B 2027-09-02 1420200
B 2027-09-03 1420200
B 2027-09-04 1422000
B 2027-09-05 1422000
B 2027-09-06 1422000
B 2027-09-07 1422000
B 2027-09-20 1099800
B 2027-09-21 1099800
B 2027-09-22 1099800
B 2027-09-23 1099800
B 2027-09-24 87620
B 2027-09-25 87620
B 2027-09-26 87620
B 2027-09-27 107620
B 2027-09-28 107620
B 2027-09-29 107620
B 2027-09-30 107620
B 2027-10-01 107620
B 2027-10-02 107620
B 2027-10-03 108620
B 2027-10-04 128620
B 2027-10-05 128620
B 2027-10-06 128620
B 2027-10-07 128620
B 2027-10-08 128620
B 2027-10-09 128620
B 2027-10-10 108620
B 2027-10-11 108620
B 2027-10-12 108820
B 2027-10-13 108820
B 2027-10-14 78820
B 2027-10-15 66180
B 2027-10-16 26180
B 2027-10-17 26180
B 2027-10-18 26180
B 2027-10-19 26180
B 2027-10-20 26180
B 2027-10-21 26180
B 2027-10-22 26180
B 2027-10-23 0
B 2027-10-24 0
B 2027-10-25 30400
B 2027-10-26 30400
B 2027-10-27 50400
B 2027-10-28 50400
B 2027-10-29 50400
B 2027-10-30 50400
B 2027-10-31 50400
B 2027-11-01 70400
B 2027-11-02 70400
B 2027-11-03 70400
B 2027-11-04 70400
B 2027-11-05 70400
B 2027-11-06 70400
B 2027-11-07 70400
B 2027-11-08 90400
B 2027-11-09 90400
B 2027-11-10 90400
B 2027-11-11 70400
B 2027-11-12 70600
B 2027-11-13 70600
B 2027-11-14 30600
B 2027-11-15 50600
B 2027-11-16 50600
B 2027-11-17 50600
B 2027-11-18 50600
B 2027-11-19 30600
B 2027-11-20 30600
B 2027-11-21 30600
B 2027-11-22 50600
B 2027-11-23 50600
B 2027-11-24 10600
B 2027-11-25 10600
B 2027-11-26 19600
B 2027-11-27 116600
B 2027-11-28 0
B 2027-11-29 0
B 2027-11-30 0
B 2027-12-01 0
B 2027-12-02 0
B 2027-12-03 0
B 2027-12-04 0
B 2027-12-05 0
B 2027-12-06 0
B 2027-12-07 0
B 2027-12-08 0
T 2027-09-10 16400
T 2027-09-12 200
T 2027-09-13 20000
T 2027-09-14 5200
T 2027-09-20 20000
T 2027-09-23 -1060000
T 2027-09-23 47820
T 2027-09-27 20000
T 2027-10-03 1000
T 2027-10-04 20000
T 2027-10-10 -20000
T 2027-10-12 200
T 2027-10-14 -10000
T 2027-10-14 -20000
T 2027-10-14 -40000
T 2027-10-14 6000
T 2027-10-14 21360
T 2027-10-16 -40000
T 2027-10-23 -26180
T 2027-10-25 20000
T 2027-10-25 10400
T 2027-10-27 20000
T 2027-11-01 20000
T 2027-11-08 20000
T 2027-11-11 -40000
T 2027-11-11 20000
T 2027-11-12 200
T 2027-11-14 -40000
T 2027-11-15 20000
T 2027-11-18 20000
T 2027-11-18 -40000
T 2027-11-22 20000
T 2027-11-24 -40000
T 2027-11-26 9000
T 2027-11-27 9000
T 2027-11-27 19000
T 2027-11-27 12000
T 2027-11-27 10000
T 2027-11-27 19000
T 2027-11-27 19000
T 2027-11-27 9000
T 2027-11-27 -116600
M 2027-09-03 1800
M 2027-09-07 -400000
M 2027-09-07 16000
`

func parseVaultSeries(t *testing.T) ([]DailyBalance, []BookedMovement) {
	t.Helper()
	var days []DailyBalance
	var movements []BookedMovement
	for _, line := range strings.Split(savingsVaultSeries, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		date, err := golem.ParseDate(fields[1])
		if err != nil {
			t.Fatal(err)
		}
		thousandths, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		magnitude := amount(t, fmt.Sprintf("%d.%03d", abs(thousandths)/1000, abs(thousandths)%1000))
		switch {
		case fields[0] == "B":
			days = append(days, DailyBalance{Date: date, Amount: magnitude})
		case thousandths < 0:
			movements = append(movements, BookedMovement{Date: date, Direction: DirectionDebit, Amount: magnitude})
		default:
			movements = append(movements, BookedMovement{Date: date, Direction: DirectionCredit, Amount: magnitude})
		}
	}
	return days, movements
}

func abs(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func TestSavingsVaultHasNoGapOnceOneSidedMovesStateTheirMissingSide(t *testing.T) {
	days, movements := parseVaultSeries(t)

	gaps, err := ReconcileBalances(days, movements)
	if err != nil {
		t.Fatal(err)
	}

	requireGaps(t, gaps)
}

func TestSavingsVaultStillShowsTwoHundredTheBankNeverExplained(t *testing.T) {
	days, movements := parseVaultSeries(t)
	for i := range days {
		if days[i].Date.String() >= "2027-10-05" {
			days[i].Amount = amount(t, new(big.Rat).Sub(AmountRat(days[i].Amount), big.NewRat(200, 1)).FloatString(3))
		}
	}

	gaps, err := ReconcileBalances(days, movements)
	if err != nil {
		t.Fatal(err)
	}

	requireGaps(t, gaps, BalanceGap{From: mustDate("2027-10-05"), SettledOn: mustDate("2027-10-08"), Unexplained: amount(t, "-200.000")})
}
