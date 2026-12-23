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

// NoMatchRetryDelay is how long to wait before looking a payee up again after no
// merchant matched.
const (
	NoMatchRetryDelay = 30 * 24 * time.Hour

	minNameLength   = 3
	maxNameLength   = 255
	maxDomainLength = 253
	maxLabelLength  = 63
)

// ErrInvalidDomain is returned by NormalizeDomain for anything but a bare hostname.
var ErrInvalidDomain = errors.New("domain must be a bare hostname such as example.com")

// SearchName turns a merchant name from a statement into the lower-case term used to
// look the merchant up, dropping trailing digits and reference marks such as '#'. It
// returns an empty string when too little remains to search for, or the name is
// longer than 255 characters.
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

// NamesBrand reports whether name begins with the whole words of brand, ignoring case
// and punctuation. A brand shorter than three characters never matches.
func NamesBrand(name, brand string) bool {
	brandKey := ledger.NameKey(brand)
	if utf8.RuneCountInString(brandKey) < minNameLength {
		return false
	}
	return wordRunMatches(wordKeys(name), brandKey)
}

// DomainNamesBrand reports whether domain belongs to brand: its registrable name
// begins with the brand's words, or, for a known payment processor, is the label of
// the processor's own website. It is false for an invalid domain.
func DomainNamesBrand(domain, brand string) bool {
	registrable, ok := RegistrableDomain(domain)
	if !ok {
		return false
	}
	label, _, _ := strings.Cut(registrable, ".")
	return NamesBrand(label, brand) || processorWebsiteLabel(brand) == label
}

// NamesPaymentProcessor reports whether name begins with a known payment processor.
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

// MentionsName reports whether text contains the whole words of name anywhere,
// ignoring case and punctuation. A name shorter than three characters never matches.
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

// NoMatchRetryAt returns when a payee with no merchant match should be looked up again.
func NoMatchRetryAt(now time.Time) time.Time {
	return now.Add(NoMatchRetryDelay)
}

// NormalizeDomain returns raw trimmed and in lower case when it is a bare hostname:
// at least two letters-digits-hyphen labels with an alphabetic top-level label, and
// no scheme, port or path. Otherwise it returns ErrInvalidDomain.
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
