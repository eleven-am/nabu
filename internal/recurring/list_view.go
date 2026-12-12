package recurring

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

type Show string

const (
	ShowAll   Show = "all"
	ShowDue   Show = "due"
	ShowMaybe Show = "maybe"
)

type ListGroupKind string

const (
	GroupToPay   ListGroupKind = "to_pay"
	GroupPaid    ListGroupKind = "paid"
	GroupLater   ListGroupKind = "later"
	GroupMaybe   ListGroupKind = "maybe"
	GroupEnded   ListGroupKind = "ended"
	GroupMatches ListGroupKind = "matches"
	GroupHidden  ListGroupKind = "hidden"
)

type ListTotalKind string

const (
	TotalToPay ListTotalKind = "to_pay"
	TotalPaid  ListTotalKind = "paid"
	TotalMonth ListTotalKind = "month"
	TotalMaybe ListTotalKind = "maybe"
)

type Listed struct {
	ID        golem.UUID
	Name      string
	Currency  string
	Amount    golem.Decimal
	Hidden    bool
	LastSeen  golem.Date
	Frequency Frequency
}

type CurrencyTotal struct {
	Currency string
	Amount   golem.Decimal
}

type ListTotal struct {
	Kind   ListTotalKind
	Totals []CurrencyTotal
}

type Place struct {
	Group  int
	Name   string
	First  int64
	Second int64
	ID     string
}

func ComparePlaces(a, b Place) int {
	return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Name, b.Name), cmp.Compare(a.First, b.First), cmp.Compare(a.Second, b.Second), cmp.Compare(a.ID, b.ID))
}

type Entry struct {
	Group  ListGroupKind
	Series Listed
	Place  Place
}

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

type followed struct {
	Listed
	next     golem.Date
	standing Standing
	dueNow   bool
	paidNow  bool
}

type group struct {
	kind    ListGroupKind
	members []followed
}

type month struct {
	toPay []followed
	paid  []followed
	later []followed
	maybe []followed
	ended []followed
	spent []followed
}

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

func followedPlace(index int, kind ListGroupKind, member followed) Place {
	if kind == GroupPaid {
		return Place{Group: index, First: -dayNumber(member.LastSeen), Second: dayNumber(member.next), ID: member.ID.String()}
	}
	return Place{Group: index, First: dayNumber(member.next), Second: -dayNumber(member.LastSeen), ID: member.ID.String()}
}

func hiddenPlace(index int, entry Listed) Place {
	return Place{Group: index, Name: strings.ToLower(entry.Name), First: -dayNumber(entry.LastSeen), ID: entry.ID.String()}
}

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

func matchingName(following []followed, needle string) []followed {
	return slices.DeleteFunc(slices.Clone(following), func(entry followed) bool { return !nameMatches(entry.Listed, needle) })
}

func nameMatches(entry Listed, needle string) bool {
	return needle == "" || strings.Contains(strings.ToLower(entry.Name), needle)
}

func hiddenOf(series []Listed, needle string) []Listed {
	var hidden []Listed
	for _, entry := range series {
		if entry.Hidden && nameMatches(entry, needle) {
			hidden = append(hidden, entry)
		}
	}
	return hidden
}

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
