package recurring

import (
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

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
