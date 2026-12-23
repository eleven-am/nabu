package recurring

import (
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

// Show selects which part of the month the list displays.
type Show string

const (
	// ShowAll displays to-pay, paid, later, maybe and ended groups.
	ShowAll Show = "all"
	// ShowDue displays only the to-pay and paid groups.
	ShowDue Show = "due"
	// ShowMaybe displays only the maybe group.
	ShowMaybe Show = "maybe"
)

// ListGroupKind names a group of the list.
type ListGroupKind string

const (
	// GroupToPay holds series still to be paid this month, including ones already past due.
	GroupToPay ListGroupKind = "to_pay"
	// GroupPaid holds series paid this month with nothing further due this month.
	GroupPaid ListGroupKind = "paid"
	// GroupLater holds current series neither due nor paid this month.
	GroupLater ListGroupKind = "later"
	// GroupMaybe holds late series that may have stopped.
	GroupMaybe ListGroupKind = "maybe"
	// GroupEnded holds series that have ended.
	GroupEnded ListGroupKind = "ended"
	// GroupMatches holds the non-hidden series matching a search, in place of all
	// other groups; matching hidden series are still listed after it.
	GroupMatches ListGroupKind = "matches"
	// GroupHidden holds the series the user hid; it is listed after every other group and never counted in Groups.
	GroupHidden ListGroupKind = "hidden"
)

// ListTotalKind names a total in the list summary.
type ListTotalKind string

const (
	// TotalToPay sums the to-pay group.
	TotalToPay ListTotalKind = "to_pay"
	// TotalPaid sums series that are on schedule and were paid this month.
	TotalPaid ListTotalKind = "paid"
	// TotalMonth sums the spent series (on schedule and paid this month, not the
	// paid group) plus the to-pay group; a series paid this month that is due again
	// this month counts in both.
	TotalMonth ListTotalKind = "month"
	// TotalMaybe sums the maybe group.
	TotalMaybe ListTotalKind = "maybe"
)

// Listed is a stored series as the list needs it; Amount is the price of one payment.
type Listed struct {
	ID        golem.UUID
	Name      string
	Currency  string
	Amount    golem.Decimal
	Hidden    bool
	LastSeen  golem.Date
	Frequency Frequency
}

// CurrencyTotal is a sum in one currency.
type CurrencyTotal struct {
	Currency string
	Amount   golem.Decimal
}

// ListTotal is one summary total, with one sum per currency in currency order.
type ListTotal struct {
	Kind   ListTotalKind
	Totals []CurrencyTotal
}

// Entry is one row of the list: the series, the group it appears in, and its place.
type Entry struct {
	Group  ListGroupKind
	Series Listed
	Place  Place
}

// ListView is the computed list. Groups are the visible groups in order and
// Entries every row in display order. Summary holds the totals (empty while
// searching). Searching says a search was applied and Matched counts the matches.
// Following counts the series that are not hidden, Hidden the hidden series that
// match the search, and Empty is true when there are no series at all.
type ListView struct {
	Groups    []ListGroupKind
	Entries   []Entry
	Summary   []ListTotal
	Searching bool
	Matched   int
	Following int
	Hidden    int
	Empty     bool
}

// ListViewOf builds the list as of today. Hidden series are kept apart from the
// rest. A non-empty search (trimmed, case-insensitive substring of the name)
// replaces the groups with a single matches group and no summary. Otherwise the
// followed series are sorted into the month's groups (see monthOf) and show picks
// which groups and totals to display. It fails for an unknown frequency or when
// amounts cannot be summed; the frequency error arises only for series that are
// not hidden.
func ListViewOf(series []Listed, show Show, search string, today golem.Date) (ListView, error) {
	needle := strings.ToLower(strings.TrimSpace(search))
	following, err := followedOf(series, today)
	if err != nil {
		return ListView{}, err
	}
	matching := matchingName(following, needle)
	hidden := hiddenOf(series, needle)
	view := ListView{
		Searching: needle != "",
		Following: len(following),
		Hidden:    len(hidden),
		Empty:     len(series) == 0,
	}
	groups := []group{{GroupMatches, matching}}
	if view.Searching {
		view.Matched = len(matching)
	} else if groups, view.Summary, err = monthOf(matching).view(show); err != nil {
		return ListView{}, err
	}
	view.Groups, view.Entries = entriesOf(groups, hidden)
	return view, nil
}
