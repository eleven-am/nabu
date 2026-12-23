package email

import (
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/eleven-am/nabu/internal/brand/horizon"
	"github.com/eleven-am/nabu/internal/notify"
)

// Amount is a formatted sum of money, kept in parts so a layout can style the sign,
// currency symbol and fraction separately. Approximate marks a rounded figure.
type Amount struct {
	Approximate bool
	Sign        string
	Symbol      string
	Whole       string
	Fraction    string
}

// Qualifier returns the word that precedes an approximate amount, or nothing for an exact one.
func (a Amount) Qualifier() string {
	if a.Approximate {
		return "about "
	}
	return ""
}

// String returns the amount as one line of text, such as about −€15.99.
func (a Amount) String() string {
	return a.Qualifier() + a.Sign + a.Symbol + a.Whole + a.Fraction
}

// Span is a run of text in the sentence of an email, optionally accented or emphasised.
type Span struct {
	Text   string
	Accent bool
	Strong bool
}

// Mark is the symbol beside a row: the inline image ImageID when set, otherwise a
// dot in Color.
type Mark struct {
	ImageID string
	Color   string
}

// Row is one line of a list in an email: a Mark, a name, a note, and an optional
// Amount. A Quiet row shows its amount in a muted tone.
type Row struct {
	Mark   Mark
	Name   string
	Note   string
	Amount *Amount
	Quiet  bool
}

// Link is a labelled web address.
type Link struct {
	Label string
	URL   string
}

// Content describes one email: its date, header Variant, eyebrow and headline, an
// optional hero Amount and sentence, an optional titled list of rows, an aside, an
// optional call-to-action Link, the reason the person receives it and a Link to their
// settings, and any extra inline Images. Render it with HTML, PlainText or Compose.
type Content struct {
	Date      time.Time
	Variant   horizon.Variant
	Eyebrow   string
	Headline  string
	Hero      *Amount
	Sentence  []Span
	RowsTitle string
	Rows      []Row
	Aside     string
	Action    *Link
	Reason    string
	Settings  *Link
	Images    []notify.InlineImage
}

var moneyPrinter = message.NewPrinter(language.English)

const (
	groupSeparator             = ","
	decimalSeparator           = "."
	groupSize                  = 3
	unknownCurrencyMinorDigits = 2
)

// MoneyAmount formats the decimal number value in the currency with ISO code, showing
// the magnitude only and prefixing sign as given. It fails when value is not a
// decimal number. See MoneyAmountOf.
func MoneyAmount(value, code, sign string) (Amount, error) {
	rational, ok := new(big.Rat).SetString(value)
	if !ok {
		return Amount{}, fmt.Errorf("amount %q is not a decimal number", value)
	}
	return MoneyAmountOf(rational, code, sign), nil
}

// MoneyAmountOf formats value in the currency with ISO code: the symbol, the magnitude
// rounded once to the currency's minor units, and thousands separators. An unknown
// currency code is shown as the upper-case code with two decimals. sign is prefixed as
// given, so a negative value shows no sign of its own.
func MoneyAmountOf(value *big.Rat, code, sign string) Amount {
	symbol, minorDigits := currencyStyle(code)
	whole, fraction, _ := strings.Cut(new(big.Rat).Abs(value).FloatString(minorDigits), ".")
	return Amount{Sign: sign, Symbol: symbol, Whole: groupDigits(whole), Fraction: fractionDigits(fraction)}
}

func currencyStyle(code string) (symbol string, minorDigits int) {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return strings.ToUpper(code) + " ", unknownCurrencyMinorDigits
	}
	minorDigits, _ = currency.Standard.Rounding(unit)
	return separatedFromDigits(moneyPrinter.Sprint(currency.Symbol(unit))), minorDigits
}

func separatedFromDigits(symbol string) string {
	if last, _ := utf8.DecodeLastRuneInString(symbol); unicode.IsLetter(last) {
		return symbol + " "
	}
	return symbol
}

func fractionDigits(fraction string) string {
	if fraction == "" {
		return ""
	}
	return decimalSeparator + fraction
}

func groupDigits(whole string) string {
	var groups []string
	for len(whole) > groupSize {
		groups = append([]string{whole[len(whole)-groupSize:]}, groups...)
		whole = whole[:len(whole)-groupSize]
	}
	return strings.Join(append([]string{whole}, groups...), groupSeparator)
}

func (c Content) sentence() string {
	var text strings.Builder
	for _, span := range c.Sentence {
		text.WriteString(span.Text)
	}
	return text.String()
}
