package ledger

import (
	"slices"
	"strings"
	"unicode/utf8"
)

type PersonName []string

var (
	cardWords           = []string{"carte", "card"}
	nameTitles          = []string{"m", "mr", "mme", "mrs", "ms", "mlle", "dr"}
	accountProductWords = []string{"compte", "courant", "cheque", "livret", "epargne", "joint", "carte", "visa", "mastercard", "card", "account", "current", "savings", "pel", "cel", "ldds"}
)

const minHolderNameWords = 2

func PersonNameOf(text string) PersonName {
	words := slices.DeleteFunc(wordsOf(text), func(word string) bool { return slices.Contains(nameTitles, word) })
	slices.Sort(words)
	return slices.Compact(words)
}

func HolderCandidateOf(accountName string) PersonName {
	name := slices.DeleteFunc(PersonNameOf(accountName), func(word string) bool {
		return utf8.RuneCountInString(word) == 1 || slices.Contains(accountProductWords, word)
	})
	if len(name) < minHolderNameWords {
		return nil
	}
	return name
}

func (name PersonName) Equal(other PersonName) bool {
	return slices.Equal(name, other)
}

func (name PersonName) Within(other PersonName) bool {
	return containsEvery(other, name)
}

func CardProductOf(accountName string) string {
	words := strings.Fields(accountName)
	for i := len(words) - 2; i >= 0; i-- {
		if words[i] == "-" && slices.Contains(nameTitles, strings.TrimSuffix(strings.ToLower(words[i+1]), ".")) {
			words = words[:i]
			break
		}
	}
	if len(words) > 0 && slices.Contains(cardWords, strings.ToLower(words[0])) {
		words = words[1:]
	}
	return strings.Join(words, " ")
}
