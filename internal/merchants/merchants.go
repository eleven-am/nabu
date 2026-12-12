package merchants

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eleven-am/nabu/internal/ledger"
)

const (
	NoMatchRetryDelay = 30 * 24 * time.Hour

	minNameLength   = 3
	maxNameLength   = 255
	maxDomainLength = 253
	maxLabelLength  = 63
)

var ErrInvalidDomain = errors.New("domain must be a bare hostname such as example.com")

func SearchName(merchantName string) string {
	name := strings.TrimSpace(merchantName)
	name = strings.TrimRightFunc(name, unicode.IsDigit)
	name = strings.TrimSpace(strings.TrimRight(name, "#-/"))
	keyLength := utf8.RuneCountInString(ledger.NameKey(name))
	if keyLength < minNameLength || utf8.RuneCountInString(name) > maxNameLength {
		return ""
	}
	return strings.ToLower(name)
}

func NamesBrand(name, brand string) bool {
	brandKey := ledger.NameKey(brand)
	if utf8.RuneCountInString(brandKey) < minNameLength {
		return false
	}
	return wordRunMatches(wordKeys(name), brandKey)
}

func DomainNamesBrand(domain, brand string) bool {
	registrable, ok := RegistrableDomain(domain)
	if !ok {
		return false
	}
	label, _, _ := strings.Cut(registrable, ".")
	return NamesBrand(label, brand) || processorWebsiteLabel(brand) == label
}

func NamesPaymentProcessor(name string) bool {
	return slices.ContainsFunc(ledger.PaymentProcessors(), func(processor ledger.PaymentProcessor) bool {
		return NamesBrand(name, processor.Name)
	})
}

func processorWebsiteLabel(brand string) string {
	website, known := ledger.PaymentProcessorWebsite(brand)
	if !known {
		return ""
	}
	label, _, _ := strings.Cut(website, ".")
	return label
}

func MentionsName(text, name string) bool {
	nameKey := ledger.NameKey(name)
	if utf8.RuneCountInString(nameKey) < minNameLength {
		return false
	}
	words := wordKeys(text)
	for start := range words {
		if wordRunMatches(words[start:], nameKey) {
			return true
		}
	}
	return false
}

func wordKeys(text string) []string {
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
	for i, word := range words {
		words[i] = ledger.NameKey(word)
	}
	return words
}

func wordRunMatches(words []string, key string) bool {
	var run string
	for _, word := range words {
		run += word
		if run == key {
			return true
		}
		if !strings.HasPrefix(key, run) {
			return false
		}
	}
	return false
}

func NoMatchRetryAt(now time.Time) time.Time {
	return now.Add(NoMatchRetryDelay)
}

func NormalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	if len(domain) > maxDomainLength {
		return "", ErrInvalidDomain
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || !isTopLevelLabel(labels[len(labels)-1]) {
		return "", ErrInvalidDomain
	}
	for _, label := range labels {
		if !isHostLabel(label) {
			return "", ErrInvalidDomain
		}
	}
	return domain, nil
}

func isTopLevelLabel(label string) bool {
	return len(label) >= 2 && strings.IndexFunc(label, func(r rune) bool { return r < 'a' || r > 'z' }) < 0
}

func isHostLabel(label string) bool {
	if label == "" || len(label) > maxLabelLength || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	return strings.IndexFunc(label, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	}) < 0
}
