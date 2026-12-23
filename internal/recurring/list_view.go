package recurring

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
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
	// GroupMatches holds the series matching a search, in place of all other groups.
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
	// TotalMonth sums paid and to-pay: everything expected this month.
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

// Place is a sort key: group, then name, then First, Second and ID as tie-breaks.
type Place struct {
	Group  int
	Name   string
	First  int64
	Second int64
	ID     string
}

// ComparePlaces orders two places by group, name, First, Second and ID, returning -1, 0 or 1.
func ComparePlaces(a, b Place) int {
	return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name), cmp.Compare(a.First, b.First), cmp.Compare(a.Second, b.Second), cmp.Compare(a.ID, b.ID))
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

// followed is a listed series with the timing facts the grouping uses.
type followed struct {
	Listed
	next     golem.Date
	standing Standing
	dueNow   bool
	paidNow  bool
}

// group is a named set of followed series.
type group struct {
	kind    ListGroupKind
	members []followed
}

// month sorts the followed series by what is expected this month. spent holds the
// series paid this month that are on schedule.
type month struct {
	toPay []followed
	paid  []followed
	later []followed
	maybe []followed
	ended []followed
	spent []followed
}

// ListViewOf builds the list as of today. Hidden series are kept apart from the
// rest. A non-empty search (trimmed, case-insensitive substring of the name)
// replaces the groups with a single matches group and no summary. Otherwise the
// followed series are sorted into the month's groups (see monthOf) and show picks
// which groups and totals to display. It fails for an unknown frequency or when
// amounts cannot be summed.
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

// entriesOf flattens the groups and hidden series into entries in display order, hidden series last.
func entriesOf(groups []group, hidden []Listed) ([]ListGroupKind, []Entry) {
	kinds := make([]ListGroupKind, len(groups))
	var entries []Entry
	for index, shown := range groups {
		kinds[index] = shown.kind
		for _, member := range shown.members {
			entries = append(entries, Entry{Group: shown.kind, Series: member.Listed, Place: followedPlace(index, shown.kind, member)})
		}
	}
	for _, entry := range hidden {
		entries = append(entries, Entry{Group: GroupHidden, Series: entry, Place: hiddenPlace(len(groups), entry)})
	}
	slices.SortFunc(entries, func(a, b Entry) int { return ComparePlaces(a.Place, b.Place) })
	return kinds, entries
}

// followedPlace gives a followed series its sort key. Paid series are ordered by
// most recent payment first; all others by soonest expected payment first, then
// most recent payment.
func followedPlace(index int, kind ListGroupKind, member followed) Place {
	if kind == GroupPaid {
		return Place{Group: index, First: -dayNumber(member.LastSeen), Second: dayNumber(member.next), ID: member.ID.String()}
	}
	return Place{Group: index, First: dayNumber(member.next), Second: -dayNumber(member.LastSeen), ID: member.ID.String()}
}

// hiddenPlace gives a hidden series its sort key: by name, then most recent payment first.
func hiddenPlace(index int, entry Listed) Place {
	return Place{Group: index, Name: strings.ToLower(entry.Name), First: -dayNumber(entry.LastSeen), ID: entry.ID.String()}
}

// followedOf attaches expected date, standing and this-month facts to every series that is not hidden.
func followedOf(series []Listed, today golem.Date) ([]followed, error) {
	var following []followed
	for _, entry := range series {
		if entry.Hidden {
			continue
		}
		next, err := NextExpected(entry.LastSeen, entry.Frequency)
		if err != nil {
			return nil, err
		}
		dueNow, err := DueThisMonth(entry.LastSeen, entry.Frequency, today)
		if err != nil {
			return nil, err
		}
		following = append(following, followed{
			Listed:   entry,
			next:     next,
			standing: StandingOf(entry.LastSeen, entry.Frequency, today),
			dueNow:   dueNow,
			paidNow:  PaidThisMonth(entry.LastSeen, today),
		})
	}
	return following, nil
}

// matchingName keeps the followed series whose name contains the search text; an empty search keeps all.
func matchingName(following []followed, needle string) []followed {
	return slices.DeleteFunc(slices.Clone(following), func(entry followed) bool { return !nameMatches(entry.Listed, needle) })
}

// nameMatches reports whether the lower-cased name contains the needle; an empty needle matches everything.
func nameMatches(entry Listed, needle string) bool {
	return needle == "" || strings.Contains(strings.ToLower(entry.Name), needle)
}

// hiddenOf returns the hidden series whose name matches the search.
func hiddenOf(series []Listed, needle string) []Listed {
	var hidden []Listed
	for _, entry := range series {
		if entry.Hidden && nameMatches(entry, needle) {
			hidden = append(hidden, entry)
		}
	}
	return hidden
}

// monthOf sorts followed series into the month's groups: Late into maybe, Ended
// into ended, due this month into to-pay, paid this month into paid, and the
// rest into later. A series that is Due and paid this month also counts as spent.
func monthOf(following []followed) month {
	var plan month
	for _, entry := range following {
		switch {
		case entry.standing == Late:
			plan.maybe = append(plan.maybe, entry)
		case entry.standing == Ended:
			plan.ended = append(plan.ended, entry)
		case entry.dueNow:
			plan.toPay = append(plan.toPay, entry)
		case entry.paidNow:
			plan.paid = append(plan.paid, entry)
		default:
			plan.later = append(plan.later, entry)
		}
		if entry.standing == Due && entry.paidNow {
			plan.spent = append(plan.spent, entry)
		}
	}
	return plan
}

// view returns the groups and totals for the chosen Show. ShowDue gives to-pay
// and paid with the month totals; ShowMaybe gives maybe with its total; any other
// value gives all five groups with the month totals.
func (m month) view(show Show) ([]group, []ListTotal, error) {
	switch show {
	case ShowDue:
		summary, err := m.monthSummary()
		return []group{{GroupToPay, m.toPay}, {GroupPaid, m.paid}}, summary, err
	case ShowMaybe:
		maybe, err := totalsOf(m.maybe)
		return []group{{GroupMaybe, m.maybe}}, []ListTotal{{TotalMaybe, maybe}}, err
	default:
		summary, err := m.monthSummary()
		return []group{{GroupToPay, m.toPay}, {GroupPaid, m.paid}, {GroupLater, m.later}, {GroupMaybe, m.maybe}, {GroupEnded, m.ended}}, summary, err
	}
}

// monthSummary returns the three month totals: to pay, paid (spent), and the
// month as a whole (spent plus to pay).
func (m month) monthSummary() ([]ListTotal, error) {
	toPay, err := totalsOf(m.toPay)
	if err != nil {
		return nil, err
	}
	paid, err := totalsOf(m.spent)
	if err != nil {
		return nil, err
	}
	whole, err := totalsOf(slices.Concat(m.spent, m.toPay))
	if err != nil {
		return nil, err
	}
	return []ListTotal{{TotalToPay, toPay}, {TotalPaid, paid}, {TotalMonth, whole}}, nil
}

// totalsOf sums the entries' amounts per currency, ordered by currency code.
func totalsOf(entries []followed) ([]CurrencyTotal, error) {
	amounts := make(map[string][]golem.Decimal)
	for _, entry := range entries {
		amounts[entry.Currency] = append(amounts[entry.Currency], entry.Amount)
	}
	currencies := slices.Sorted(maps.Keys(amounts))
	totals := make([]CurrencyTotal, len(currencies))
	for i, currency := range currencies {
		sum, err := banking.SumAmounts(amounts[currency])
		if err != nil {
			return nil, err
		}
		totals[i] = CurrencyTotal{Currency: currency, Amount: sum}
	}
	return totals, nil
}
