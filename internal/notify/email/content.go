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

type Amount struct {
	Approximate bool
	Sign        string
	Symbol      string
	Whole       string
	Fraction    string
}

func (a Amount) Qualifier() string {
	if a.Approximate {
		return "about "
	}
	return ""
}

func (a Amount) String() string {
	return a.Qualifier() + a.Sign + a.Symbol + a.Whole + a.Fraction
}

type Span struct {
	Text   string
	Accent bool
	Strong bool
}

type Mark struct {
	ImageID string
	Color   string
}

type Row struct {
	Mark   Mark
	Name   string
	Note   string
	Amount *Amount
	Quiet  bool
}

type Link struct {
	Label string
	URL   string
}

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

func MoneyAmount(value, code, sign string) (Amount, error) {
	rational, ok := new(big.Rat).SetString(value)
	if !ok {
		return Amount{}, fmt.Errorf("amount %q is not a decimal number", value)
	}
	return MoneyAmountOf(rational, code, sign), nil
}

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
