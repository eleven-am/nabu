package banking

import (
	"errors"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

// MappedBalance is one balance reported by a bank, with its type code, amount, currency
// and the day it was fetched.
type MappedBalance struct {
	Type     string
	Amount   golem.Decimal
	Currency string
	AsOf     golem.Date
}

// MapBalance converts a bank balance entry, stamping it with the day it was fetched. It
// returns an error when the balance type is missing, the amount is malformed, has more
// than three decimals or more than fifteen integer digits, or the currency is missing.
func MapBalance(entry enablebanking.BalanceEntry, fetchedOn golem.Date) (MappedBalance, error) {
	balanceType := strings.TrimSpace(entry.BalanceType)
	if balanceType == "" {
		return MappedBalance{}, errors.New("balance has no balance_type")
	}

	amount, currency, err := parseAmount(entry.BalanceAmount)
	if err != nil {
		return MappedBalance{}, err
	}

	return MappedBalance{
		Type:     balanceType,
		Amount:   amount,
		Currency: currency,
		AsOf:     fetchedOn,
	}, nil
}

// ChooseAccountCurrency picks the account's currency: the first usable one among the
// balance currencies, otherwise among the transaction currencies. The boolean is
// false when none is usable.
func ChooseAccountCurrency(balanceCurrencies []string, transactionCurrencies []string) (string, bool) {
	for _, candidates := range [][]string{balanceCurrencies, transactionCurrencies} {
		for _, currency := range candidates {
			if IsUsableCurrency(currency) {
				return normalizeCode(currency), true
			}
		}
	}
	return "", false
}
