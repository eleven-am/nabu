package banking

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

const (
	maxAmountScale         = 3
	maxAmountIntegerDigits = 15
)

// parseOptionalAmount parses an amount that may be absent, naming field in the error.
// An absent amount yields a null value and empty currency.
func parseOptionalAmount(field string, amount *enablebanking.Amount) (golem.Null[golem.Decimal], string, error) {
	if amount == nil {
		return golem.Null[golem.Decimal]{}, "", nil
	}
	value, currency, err := parseAmount(*amount)
	if err != nil {
		return golem.Null[golem.Decimal]{}, "", fmt.Errorf("invalid %s: %w", field, err)
	}
	return golem.Null[golem.Decimal]{Value: value, Valid: true}, currency, nil
}

// parseDirection converts the bank's credit/debit indicator, rejecting anything else.
func parseDirection(indicator string) (Direction, error) {
	switch direction := Direction(indicator); direction {
	case DirectionCredit, DirectionDebit:
		return direction, nil
	default:
		return "", fmt.Errorf("unsupported credit_debit_indicator %q", indicator)
	}
}

// parseAmount parses an amount and normalises its currency. It rejects malformed
// numbers, more than three decimals, more than fifteen integer digits and a missing
// currency.
func parseAmount(amount enablebanking.Amount) (golem.Decimal, string, error) {
	value, err := golem.ParseDecimal(amount.Amount)
	if err != nil {
		return golem.Decimal{}, "", fmt.Errorf("invalid amount %q: %w", amount.Amount, err)
	}

	if value.Scale() > maxAmountScale {
		return golem.Decimal{}, "", fmt.Errorf("amount %q has more than %d decimals", amount.Amount, maxAmountScale)
	}

	if integerDigits(value) > maxAmountIntegerDigits {
		return golem.Decimal{}, "", fmt.Errorf("amount %q has more than %d integer digits", amount.Amount, maxAmountIntegerDigits)
	}

	currency := normalizeCode(amount.Currency)
	if currency == "" {
		return golem.Decimal{}, "", errors.New("amount has no currency")
	}
	return value, currency, nil
}

// integerDigits returns the number of digits before the decimal point.
func integerDigits(value golem.Decimal) int {
	coefficient := value.Coefficient()
	if coefficient < 0 {
		coefficient = -coefficient
	}
	digits := len(strconv.FormatInt(coefficient, 10)) - int(value.Scale())
	return max(digits, 0)
}

// parseOptionalDate parses a date that may be empty, naming field in the error.
func parseOptionalDate(field, value string) (golem.Null[golem.Date], error) {
	if value == "" {
		return golem.Null[golem.Date]{}, nil
	}
	date, err := golem.ParseDate(value)
	if err != nil {
		return golem.Null[golem.Date]{}, fmt.Errorf("invalid %s %q: %w", field, value, err)
	}
	return golem.Null[golem.Date]{Value: date, Valid: true}, nil
}

// absolute returns the amount without its sign.
func absolute(value golem.Decimal) (golem.Decimal, error) {
	if value.Coefficient() >= 0 {
		return value, nil
	}
	return golem.NewDecimal(-value.Coefficient(), value.Scale())
}

const merchantCategoryCodeLength = 4

// NormalizeMerchantCategoryCode returns the code if it is exactly four digits and empty
// otherwise, after trimming spaces.
func NormalizeMerchantCategoryCode(code string) string {
	code = strings.TrimSpace(code)
	if len(code) != merchantCategoryCodeLength || strings.ContainsFunc(code, func(r rune) bool { return r < '0' || r > '9' }) {
		return ""
	}
	return code
}
