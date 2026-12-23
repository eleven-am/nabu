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

// validatedBankSearch trims the search text and refuses it with INVALID_SEARCH when it is longer than
// 80 characters. It returns the text in searchable form, or an empty text when no search was given.
func validatedBankSearch(input golem.InputValue[string]) (string, error) {
	search, _ := input.Get()
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > maxBankSearch {
		return "", refusal{"INVALID_SEARCH", banksOperation, "search", "search can be at most 80 characters"}.err(nil)
	}
	return searchableBankText(search), nil
}

// bankNameMatches reports whether a bank name contains search, which must already be in searchable
// form. An empty search matches every name.
func bankNameMatches(name, search string) bool {
	return search == "" || strings.Contains(searchableBankText(name), search)
}

// searchableBankText lower-cases text and removes accents, so a search ignores case and diacritics.
func searchableBankText(text string) string {
	return strings.ToLower(strings.Map(withoutMarks, norm.NFD.String(text)))
}

func withoutMarks(character rune) rune {
	if unicode.Is(unicode.Mn, character) {
		return -1
	}
	return character
}

// preferredBankCountry picks the country to list banks for first, from the offered country codes. It
// counts the caller's bank connections, reading at most 500, by country among the offered ones and
// returns the country with the most; a tie goes to the code that sorts first. With no connection in an
// offered country it returns the first offered code, and with none offered an empty text. It fails on
// a storage error or a missing column.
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
