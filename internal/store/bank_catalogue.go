package store

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"
	"golang.org/x/text/unicode/norm"
)

const (
	maxBankSearch             = 80
	maxCountedBankConnections = 500
)

func validatedBankSearch(input golem.InputValue[string]) (string, error) {
	search, _ := input.Get()
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > maxBankSearch {
		return "", refusal{"INVALID_SEARCH", banksOperation, "search", "search can be at most 80 characters"}.err(nil)
	}
	return searchableBankText(search), nil
}

func bankNameMatches(name, search string) bool {
	return search == "" || strings.Contains(searchableBankText(name), search)
}

func searchableBankText(text string) string {
	return strings.ToLower(strings.Map(withoutMarks, norm.NFD.String(text)))
}

func withoutMarks(character rune) rune {
	if unicode.Is(unicode.Mn, character) {
		return -1
	}
	return character
}

func preferredBankCountry(ctx context.Context, caller *Caller[Principal], offered []string) (string, error) {
	if len(offered) == 0 {
		return "", nil
	}
	rows, err := caller.BankSessions.FindMany(ctx,
		BankSessions.OrderBy(BankSessions.ID.Asc()),
		BankSessions.Take(maxCountedBankConnections),
		BankSessions.Select(BankSessions.AspspCountry))
	if err != nil {
		return "", err
	}
	connected := make(map[string]int)
	for _, row := range rows {
		country, found := golem.Value(row, BankSessions.AspspCountry).Get()
		if !found {
			return "", errIncompleteRow
		}
		if code := strings.ToUpper(country); slices.Contains(offered, code) {
			connected[code]++
		}
	}
	if len(connected) == 0 {
		return offered[0], nil
	}
	return slices.MaxFunc(slices.Sorted(maps.Keys(connected)), func(a, b string) int {
		return cmp.Or(cmp.Compare(connected[a], connected[b]), cmp.Compare(b, a))
	}), nil
}
