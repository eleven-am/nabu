package recurring

import (
	"cmp"
	"slices"
	"strings"
)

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
