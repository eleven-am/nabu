package recurring

import (
	"testing"

	"github.com/eleven-am/golem/go/golem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const planToday = "2026-12-10"

func listed(name string, frequency Frequency, lastSeen, currency, amount string) Listed {
	var id [16]byte
	copy(id[:], name)
	return Listed{ID: golem.NewUUID(id), Name: name, Currency: currency, Amount: mustDecimal(amount), LastSeen: mustDate(lastSeen), Frequency: frequency}
}

func hiddenListed(name string) Listed {
	entry := listed(name, Monthly, "2026-12-01", "EUR", "5")
	entry.Hidden = true
	return entry
}

func planBook() []Listed {
	return []Listed{
		listed("Rent", Monthly, "2026-11-15", "EUR", "900"),
		listed("Netflix", Monthly, "2026-12-03", "EUR", "15"),
		listed("Spotify", Monthly, "2026-12-02", "GBP", "10"),
		listed("Insurance", Yearly, "2026-03-01", "EUR", "300"),
		listed("Gym", Monthly, "2026-10-20", "EUR", "30"),
		listed("Old box", Monthly, "2026-08-01", "EUR", "12"),
		hiddenListed("Magazine"),
	}
}

func planOf(t *testing.T, show Show, search string) ListView {
	t.Helper()
	plan, err := ListViewOf(planBook(), show, search, mustDate(planToday))
	require.NoError(t, err)
	return plan
}

func groupNames(plan ListView) map[ListGroupKind][]string {
	named := make(map[ListGroupKind][]string, len(plan.Groups))
	for _, entry := range plan.Entries {
		named[entry.Group] = append(named[entry.Group], entry.Series.Name)
	}
	return named
}

func groupKinds(plan ListView) []ListGroupKind {
	return plan.Groups
}

func summaryText(plan ListView) map[ListTotalKind][]string {
	text := make(map[ListTotalKind][]string, len(plan.Summary))
	for _, line := range plan.Summary {
		totals := []string{}
		for _, total := range line.Totals {
			totals = append(totals, total.Currency+" "+total.Amount.String())
		}
		text[line.Kind] = totals
	}
	return text
}

func summaryKinds(plan ListView) []ListTotalKind {
	kinds := make([]ListTotalKind, len(plan.Summary))
	for i, line := range plan.Summary {
		kinds[i] = line.Kind
	}
	return kinds
}

func TestDueThisMonthShowsWhatIsStillToPayAndWhatIsPaidWithTotalsPerCurrency(t *testing.T) {
	plan := planOf(t, ShowDue, "")

	assert.Equal(t, []ListGroupKind{GroupToPay, GroupPaid}, groupKinds(plan))
	assert.Equal(t, []string{"Rent"}, groupNames(plan)[GroupToPay])
	assert.Equal(t, []string{"Netflix", "Spotify"}, groupNames(plan)[GroupPaid])
	assert.Equal(t, []ListTotalKind{TotalToPay, TotalPaid, TotalMonth}, summaryKinds(plan))
	assert.Equal(t, []string{"EUR 900"}, summaryText(plan)[TotalToPay])
	assert.Equal(t, []string{"EUR 15", "GBP 10"}, summaryText(plan)[TotalPaid])
	assert.Equal(t, []string{"EUR 915", "GBP 10"}, summaryText(plan)[TotalMonth])
}

func TestMaybeShowsTheLateSeriesAndTheirTotal(t *testing.T) {
	plan := planOf(t, ShowMaybe, "")

	assert.Equal(t, []ListGroupKind{GroupMaybe}, groupKinds(plan))
	assert.Equal(t, []string{"Gym"}, groupNames(plan)[GroupMaybe])
	assert.Equal(t, []ListTotalKind{TotalMaybe}, summaryKinds(plan))
	assert.Equal(t, []string{"EUR 30"}, summaryText(plan)[TotalMaybe])
}

func TestAllKeepsEveryGroupAndTheMonthSummary(t *testing.T) {
	plan := planOf(t, ShowAll, "")

	assert.Equal(t, []ListGroupKind{GroupToPay, GroupPaid, GroupLater, GroupMaybe, GroupEnded}, groupKinds(plan))
	assert.Equal(t, []string{"Insurance"}, groupNames(plan)[GroupLater])
	assert.Equal(t, []string{"Old box"}, groupNames(plan)[GroupEnded])
	assert.Equal(t, []ListTotalKind{TotalToPay, TotalPaid, TotalMonth}, summaryKinds(plan))
	assert.Equal(t, []string{"Magazine"}, groupNames(plan)[GroupHidden])
	assert.Equal(t, 1, plan.Hidden)
	assert.False(t, plan.Searching)
}

func TestTheSummaryChangesWithTheFilter(t *testing.T) {
	assert.NotEqual(t, summaryText(planOf(t, ShowDue, "")), summaryText(planOf(t, ShowMaybe, "")))
	assert.Equal(t, summaryText(planOf(t, ShowDue, "")), summaryText(planOf(t, ShowAll, "")))
}

func TestSearchListsEveryFollowedMatchWhateverTheFilter(t *testing.T) {
	plan := planOf(t, ShowMaybe, "  NET ")

	assert.True(t, plan.Searching)
	assert.Equal(t, []ListGroupKind{GroupMatches}, groupKinds(plan))
	assert.Equal(t, []string{"Netflix"}, groupNames(plan)[GroupMatches])
	assert.Empty(t, plan.Summary)
	assert.Equal(t, 1, plan.Matched)
	assert.Equal(t, 6, plan.Following)
	assert.Empty(t, groupNames(plan)[GroupHidden])
	assert.Zero(t, plan.Hidden)
}

func TestFollowedSeriesAreOrderedByTheirNextPayment(t *testing.T) {
	book := []Listed{
		listed("Later bill", Monthly, "2026-11-28", "EUR", "1"),
		listed("Sooner bill", Monthly, "2026-11-12", "EUR", "1"),
	}
	plan, err := ListViewOf(book, ShowDue, "", mustDate(planToday))
	require.NoError(t, err)

	assert.Equal(t, []string{"Sooner bill", "Later bill"}, groupNames(plan)[GroupToPay])
}

func TestAnEmptyBookIsEmpty(t *testing.T) {
	plan, err := ListViewOf(nil, ShowAll, "", mustDate(planToday))
	require.NoError(t, err)

	assert.True(t, plan.Empty)
	assert.False(t, planOf(t, ShowAll, "").Empty)
}

func TestEntriesFollowTheirGroupsAndEachTakesItsOwnPlace(t *testing.T) {
	plan := planOf(t, ShowAll, "")

	shown := []ListGroupKind{}
	for i, entry := range plan.Entries {
		if i > 0 {
			assert.Negative(t, ComparePlaces(plan.Entries[i-1].Place, entry.Place), "%s must come after %s", entry.Series.Name, plan.Entries[i-1].Series.Name)
		}
		if len(shown) == 0 || shown[len(shown)-1] != entry.Group {
			shown = append(shown, entry.Group)
		}
	}
	assert.Equal(t, []ListGroupKind{GroupToPay, GroupPaid, GroupLater, GroupMaybe, GroupEnded, GroupHidden}, shown)
}

func TestPaymentsOnTheSameDayAreOrderedByTheirSeries(t *testing.T) {
	book := []Listed{
		listed("Bravo", Monthly, "2026-11-12", "EUR", "1"),
		listed("Alpha", Monthly, "2026-11-12", "EUR", "1"),
	}
	plan, err := ListViewOf(book, ShowDue, "", mustDate(planToday))
	require.NoError(t, err)

	assert.Equal(t, []string{"Alpha", "Bravo"}, groupNames(plan)[GroupToPay])
}
