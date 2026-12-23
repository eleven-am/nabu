package pdfdocs

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"
	"golang.org/x/text/unicode/norm"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/documents"
	"github.com/eleven-am/nabu/internal/notify/email"
)

const (
	debitSign  = "−"
	creditSign = "+"

	shortDayLayout = "2 Jan"
	dayMonthLayout = "2 January"
	dateLayout     = "2 January 2006"
	weekdayLayout  = "Monday 2 January 2006"
	monthLayout    = "January 2006"
	isoDayLayout   = "2006-01-02"
	isoMonthLayout = "2006-01"
)

func timeOf(day golem.Date) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
}

func shortDay(day golem.Date) string {
	return timeOf(day).Format(shortDayLayout)
}

func weekday(day golem.Date) string {
	return timeOf(day).Format(weekdayLayout)
}

func generatedOn(day golem.Date, banks []string) documents.Generated {
	return documents.Generated{Day: timeOf(day).Format(dayMonthLayout), Date: timeOf(day).Format(dateLayout), Banks: banks}
}

// periodOf describes the days from through to for a document heading: a month name for
// a whole calendar month, otherwise a day or a range with the repeated month and year
// left out.
func periodOf(from, to golem.Date) string {
	first, last := timeOf(from), timeOf(to)
	switch {
	case wholeMonth(first, last):
		return first.Format(monthLayout)
	case first.Equal(last):
		return first.Format(dateLayout)
	case first.Year() == last.Year() && first.Month() == last.Month():
		return fmt.Sprintf("%d – %s", first.Day(), last.Format(dateLayout))
	case first.Year() == last.Year():
		return first.Format(dayMonthLayout) + " – " + last.Format(dateLayout)
	default:
		return first.Format(dateLayout) + " – " + last.Format(dateLayout)
	}
}

// periodInFilename describes the days from through to for a file name: yyyy-mm for a
// whole month, yyyy-mm-dd for a single day, otherwise yyyy-mm-dd-to-yyyy-mm-dd.
func periodInFilename(from, to golem.Date) string {
	first, last := timeOf(from), timeOf(to)
	switch {
	case wholeMonth(first, last):
		return first.Format(isoMonthLayout)
	case first.Equal(last):
		return first.Format(isoDayLayout)
	default:
		return first.Format(isoDayLayout) + "-to-" + last.Format(isoDayLayout)
	}
}

func wholeMonth(first, last time.Time) bool {
	return first.Day() == 1 && last.Equal(first.AddDate(0, 1, -1))
}

// slugOf reduces text to lower-case ASCII letters and digits separated by single
// dashes, dropping accents and any other character.
func slugOf(text string) string {
	var slug strings.Builder
	pendingDash := false
	for _, character := range norm.NFD.String(strings.ToLower(text)) {
		switch {
		case unicode.Is(unicode.Mn, character):
		case character < utf8.RuneSelf && (unicode.IsLetter(character) || unicode.IsDigit(character)):
			if pendingDash && slug.Len() > 0 {
				slug.WriteByte('-')
			}
			slug.WriteRune(character)
			pendingDash = false
		default:
			pendingDash = true
		}
	}
	return slug.String()
}

func capitalised(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

func negative(amount golem.Decimal) bool {
	return banking.AmountRat(amount).Sign() < 0
}

func sameAmount(a, b golem.Decimal) bool {
	return banking.AmountRat(a).Cmp(banking.AmountRat(b)) == 0
}

// moneyFormat formats amounts for a document and records the first error it meets, so a
// document can be laid out in full and checked once at the end.
type moneyFormat struct {
	err error
}

// amount formats value in currency, split into sign, symbol, whole and fraction parts.
// sign is shown as given. After a formatting failure it returns the zero parts and the
// error stays in f.err.
func (f *moneyFormat) amount(value golem.Decimal, currency, sign string) documents.Amount {
	formatted, err := email.MoneyAmount(value.String(), currency, sign)
	if err != nil && f.err == nil {
		f.err = err
	}
	return documents.Amount{Sign: formatted.Sign, Symbol: formatted.Symbol, Whole: formatted.Whole, Fraction: formatted.Fraction}
}

// figure formats value in currency as one string: sign, symbol, whole and fraction.
func (f *moneyFormat) figure(value golem.Decimal, currency, sign string) string {
	shown := f.amount(value, currency, sign)
	return shown.Sign + shown.Symbol + shown.Whole + shown.Fraction
}

// signedFigure formats value as a figure, marking a negative value with the debit sign.
func (f *moneyFormat) signedFigure(value golem.Decimal, currency string) string {
	if negative(value) {
		return f.figure(value, currency, debitSign)
	}
	return f.figure(value, currency, "")
}

// bare formats value without its sign or currency symbol.
func (f *moneyFormat) bare(value golem.Decimal, currency string) string {
	shown := f.amount(value, currency, "")
	return shown.Whole + shown.Fraction
}

// signedBare formats value as bare does, marking a negative value with the debit sign.
func (f *moneyFormat) signedBare(value golem.Decimal, currency string) string {
	if negative(value) {
		return debitSign + f.bare(value, currency)
	}
	return f.bare(value, currency)
}

func isZero(amount golem.Decimal) bool {
	return banking.AmountRat(amount).Sign() == 0
}
