package recurring

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rowID(n byte) golem.UUID {
	return golem.NewUUID([16]byte{15: n})
}

type knownRow struct {
	id        byte
	at        int
	frequency Frequency
	marked    bool
	dismissed bool
	createdOn string
}

func knownOf(paid []Charge, row knownRow) Known {
	createdAt, _ := time.Parse(time.DateOnly, row.createdOn)
	return Known{
		ID:        rowID(row.id),
		Tracked:   markedAt(paid, row.at, row.frequency, Fixed),
		Price:     paid[row.at].Amount,
		Marked:    row.marked,
		Dismissed: row.dismissed,
		CreatedAt: createdAt,
	}
}

func updatedIDs(plan Plan) []golem.UUID {
	ids := make([]golem.UUID, len(plan.Updates))
	for i, update := range plan.Updates {
		ids[i] = update.ID
	}
	return sortedIDs(ids)
}

func sortedIDs(ids []golem.UUID) []golem.UUID {
	sorted := slices.Clone(ids)
	slices.SortFunc(sorted, func(a, b golem.UUID) int { return strings.Compare(a.String(), b.String()) })
	return sorted
}

func appleCharges() []Charge {
	return charges("apple", "EUR",
		[2]string{"2025-09-18", "39.99"},
		[2]string{"2026-09-05", "2.99"}, [2]string{"2026-09-20", "19.95"},
		[2]string{"2026-09-18", "39.99"},
		[2]string{"2026-10-05", "2.99"}, [2]string{"2026-10-20", "19.95"},
		[2]string{"2026-10-11", "0.99"},
		[2]string{"2026-11-05", "2.99"}, [2]string{"2026-11-20", "19.95"},
	)
}

const (
	appleYearlyAt  = 3
	iCloudAt       = 7
	appleOneAt     = 8
	appleOneCentAt = 6
)

func TestADismissedSeriesSuppressesALaterExactChainAtAboutItsPrice(t *testing.T) {
	paid := charges("volta", "EUR",
		[2]string{"2026-03-14", "5.99"}, [2]string{"2026-04-13", "6.20"}, [2]string{"2026-05-14", "5.80"}, [2]string{"2026-06-14", "6.05"},
		[2]string{"2026-09-14", "6.10"}, [2]string{"2026-10-14", "6.10"}, [2]string{"2026-11-14", "6.10"})
	dismissed := knownOf(paid, knownRow{id: 1, at: 3, frequency: Monthly, dismissed: true, createdOn: "2026-06-20"})

	require.Len(t, Reconcile(paid, nil, reviewDay).Creates, 1)
	assert.Equal(t, Plan{}, Reconcile(paid, []Known{dismissed}, reviewDay))
}

func TestDismissingICloudLeavesAppleOne(t *testing.T) {
	paid := appleCharges()
	iCloud := knownOf(paid, knownRow{id: 1, at: iCloudAt, frequency: Monthly, dismissed: true, createdOn: "2026-11-06"})
	appleOne := knownOf(paid, knownRow{id: 2, at: appleOneAt, frequency: Monthly, createdOn: "2026-11-21"})
	appleYearly := knownOf(paid, knownRow{id: 3, at: appleYearlyAt, frequency: Yearly, createdOn: "2026-09-19"})

	plan := Reconcile(paid, []Known{iCloud, appleOne, appleYearly}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(2), rowID(3)}, updatedIDs(plan))
	assert.Empty(t, plan.Creates)
	assert.Empty(t, plan.Deletes)
}

func TestMarkingAppleYearlyReplacesOnlyTheDetectedYearlyRow(t *testing.T) {
	paid := appleCharges()
	iCloud := knownOf(paid, knownRow{id: 1, at: iCloudAt, frequency: Monthly, createdOn: "2026-11-06"})
	dismissed := knownOf(paid, knownRow{id: 2, at: appleOneCentAt, frequency: Monthly, dismissed: true, createdOn: "2026-10-12"})
	yearly := knownOf(paid, knownRow{id: 3, at: appleYearlyAt, frequency: Yearly, createdOn: "2026-09-19"})
	appleOne := knownOf(paid, knownRow{id: 5, at: appleOneAt, frequency: Monthly, createdOn: "2026-11-21"})

	marking := Mark(paid, []Known{iCloud, dismissed, yearly, appleOne}, appleYearlyAt, Yearly, golem.Null[Pricing]{})

	assert.False(t, marking.Remarked.Valid)
	assert.Equal(t, []golem.UUID{rowID(3)}, marking.Deletes)
	assert.Equal(t, []int{0, appleYearlyAt}, marking.Series.Members)
	assert.Equal(t, Fixed, marking.Series.Pricing)

	marked := Known{ID: rowID(4), Tracked: marking.Series.Tracked, Price: marking.Series.Price, Marked: true, CreatedAt: time.Now()}
	plan := Reconcile(paid, []Known{iCloud, dismissed, appleOne, marked}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1), rowID(4), rowID(5)}, updatedIDs(plan))
	assert.Empty(t, plan.Creates)
	assert.Empty(t, plan.Deletes)
}

func TestTwoMarksAtOnePayeeGiveTwoRows(t *testing.T) {
	paid := appleCharges()
	first := Mark(paid, nil, iCloudAt, Monthly, golem.Null[Pricing]{})
	iCloud := Known{ID: rowID(1), Tracked: first.Series.Tracked, Price: first.Series.Price, Marked: true}

	second := Mark(paid, []Known{iCloud}, appleOneAt, Monthly, golem.Null[Pricing]{})

	assert.False(t, second.Remarked.Valid)
	assert.Empty(t, second.Deletes)
	appleOne := Known{ID: rowID(2), Tracked: second.Series.Tracked, Price: second.Series.Price, Marked: true}
	plan := Reconcile(paid, []Known{iCloud, appleOne}, reviewDay)
	assert.Equal(t, []golem.UUID{rowID(1), rowID(2)}, updatedIDs(plan))
}

func TestMarkingAPaymentOfAMarkedSeriesUpdatesThatRow(t *testing.T) {
	paid := appleCharges()
	iCloud := knownOf(paid, knownRow{id: 1, at: 1, frequency: Monthly, marked: true, dismissed: true, createdOn: "2026-09-06"})

	marking := Mark(paid, []Known{iCloud}, iCloudAt, Monthly, golem.Null[Pricing]{Valid: true, Value: Fixed})

	assert.Equal(t, golem.Null[golem.UUID]{Valid: true, Value: rowID(1)}, marking.Remarked)
	assert.Empty(t, marking.Deletes)
}

func TestMarkingDeletesTheDismissalCoveringItsPrice(t *testing.T) {
	paid := appleCharges()
	dismissed := knownOf(paid, knownRow{id: 1, at: 1, frequency: Monthly, dismissed: true, createdOn: "2026-09-06"})
	unrelated := knownOf(paid, knownRow{id: 2, at: appleOneCentAt, frequency: Monthly, dismissed: true, createdOn: "2026-10-12"})

	marking := Mark(paid, []Known{dismissed, unrelated}, iCloudAt, Monthly, golem.Null[Pricing]{})

	assert.Equal(t, []golem.UUID{rowID(1)}, marking.Deletes)
}

func TestAnActiveMarkedSeriesClaimsItsPaymentsFromDetection(t *testing.T) {
	paid := monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")
	marked := knownOf(paid, knownRow{id: 1, at: 0, frequency: Monthly, marked: true, createdOn: "2026-09-06"})

	plan := Reconcile(paid, []Known{marked}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1)}, updatedIDs(plan))
	assert.Equal(t, 3, plan.Updates[0].Series.Occurrences)
	assert.Empty(t, plan.Creates)
}

func TestOfTwoMarkedRowsFollowingTheSamePaymentsTheOlderWins(t *testing.T) {
	paid := monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")
	older := knownOf(paid, knownRow{id: 1, at: 2, frequency: Monthly, marked: true, createdOn: "2026-09-06"})
	newer := knownOf(paid, knownRow{id: 2, at: 0, frequency: Monthly, marked: true, createdOn: "2026-11-06"})

	plan := Reconcile(paid, []Known{newer, older}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1)}, updatedIDs(plan))
	assert.Equal(t, []golem.UUID{rowID(2)}, plan.Deletes)
}

func TestADetectedRowWhoseSeriesEndedIsDeleted(t *testing.T) {
	paid := monthly("netflix", "13.49", "2026-05-05", "2026-06-05", "2026-07-05")
	detected := knownOf(paid, knownRow{id: 1, at: 2, frequency: Monthly, createdOn: "2026-07-06"})

	plan := Reconcile(paid, []Known{detected}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1)}, plan.Deletes)
	assert.Empty(t, plan.Updates)
	assert.Empty(t, plan.Creates)
}

func TestADetectedRowKeepsItsIDWhileItsAnchorStaysInTheChain(t *testing.T) {
	paid := monthly("netflix", "13.49", "2026-09-05", "2026-10-05", "2026-11-05")
	detected := knownOf(paid, knownRow{id: 1, at: 1, frequency: Monthly, createdOn: "2026-10-06"})

	plan := Reconcile(paid, []Known{detected}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1)}, updatedIDs(plan))
	assert.Equal(t, "2026-11-05", plan.Updates[0].Series.LastSeen.String())
	assert.Empty(t, plan.Creates)
	assert.Empty(t, plan.Deletes)
}

func TestADismissalDoesNotHideARestoredSeriesAtAboutItsPrice(t *testing.T) {
	paid := monthly("netflix", "7.00", "2026-09-03", "2026-10-03", "2026-11-03")
	restored := knownOf(paid, knownRow{id: 1, at: 2, frequency: Monthly, createdOn: "2026-11-04"})
	sibling := Known{
		ID:        rowID(2),
		Tracked:   Tracked{PayeeKey: "netflix", Currency: "EUR", Frequency: Monthly, Pricing: Fixed, Anchor: Anchor{On: mustDate("2026-03-03"), Amount: mustDecimal("7.20")}},
		Price:     mustDecimal("7.20"),
		Dismissed: true,
	}

	plan := Reconcile(paid, []Known{restored, sibling}, reviewDay)

	assert.Equal(t, []golem.UUID{rowID(1)}, updatedIDs(plan))
	assert.Empty(t, plan.Creates)
	assert.Empty(t, plan.Deletes)
}

func edfBillAndBox() []Charge {
	return append(
		charges("edf", "EUR", [2]string{"2026-08-12", "84.10"}, [2]string{"2026-09-14", "61.75"}, [2]string{"2026-10-11", "47.30"}, [2]string{"2026-11-12", "52.90"}),
		monthly("edf", "10.00", "2026-08-13", "2026-09-13", "2026-10-13", "2026-11-13")...)
}

func TestMarkingAPaymentReMarksTheSeriesThatHoldsItNotAnOlderOneWhoseWalkWouldReachIt(t *testing.T) {
	paid := edfBillAndBox()
	createdAt, _ := time.Parse(time.DateOnly, "2026-08-20")
	varying := Known{ID: rowID(1), Tracked: markedAt(paid, 0, Monthly, Varying), Price: paid[3].Amount, Marked: true, CreatedAt: createdAt}
	fixed := Known{ID: rowID(2), Tracked: markedAt(paid, 4, Monthly, Fixed), Price: paid[4].Amount, Marked: true, CreatedAt: createdAt.AddDate(0, 1, 0)}

	marking := Mark(paid, []Known{varying, fixed}, 7, Monthly, golem.Null[Pricing]{Valid: true, Value: Varying})

	assert.Equal(t, golem.Null[golem.UUID]{Valid: true, Value: rowID(2)}, marking.Remarked)
	assert.Empty(t, marking.Deletes)
}

func TestAVaryingAndAFixedSeriesAtOnePayeeNeverSharePayments(t *testing.T) {
	paid := append(
		charges("edf", "EUR", [2]string{"2026-08-12", "84.10"}, [2]string{"2026-09-14", "61.75"}, [2]string{"2026-10-11", "47.30"}, [2]string{"2026-11-12", "52.90"}),
		monthly("edf", "10.00", "2026-08-13", "2026-09-13", "2026-10-13", "2026-11-13")...)
	createdAt, _ := time.Parse(time.DateOnly, "2026-08-20")
	varying := Known{ID: rowID(1), Tracked: markedAt(paid, 0, Monthly, Varying), Price: paid[0].Amount, Marked: true, CreatedAt: createdAt}
	fixed := Known{ID: rowID(2), Tracked: markedAt(paid, 4, Monthly, Fixed), Price: paid[4].Amount, Marked: true, CreatedAt: createdAt.AddDate(0, 1, 0)}

	plan := Reconcile(paid, []Known{varying, fixed}, reviewDay)

	followed := map[golem.UUID]Series{}
	counted := map[int]int{}
	for _, update := range plan.Updates {
		followed[update.ID] = update.Series
		for _, member := range update.Series.Members {
			counted[member]++
		}
	}
	assert.Equal(t, []int{0, 1, 2, 3}, followed[rowID(1)].Members)
	assert.Equal(t, "52.9", followed[rowID(1)].Price.String())
	assert.Equal(t, []int{4, 5, 6, 7}, followed[rowID(2)].Members)
	assert.Equal(t, "10", followed[rowID(2)].Price.String())
	assert.Len(t, counted, len(paid))
	for member, count := range counted {
		assert.Equal(t, 1, count, "payment %d", member)
	}
}
