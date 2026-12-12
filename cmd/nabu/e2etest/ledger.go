package e2etest

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

type cents int64

func (c cents) String() string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

func centsOf(amount string) cents {
	whole, fraction, _ := strings.Cut(amount, ".")
	units, _ := strconv.ParseInt(whole+fraction, 10, 64)
	return cents(units)
}

type merchant struct {
	name         string
	categoryCode string
	website      string
}

type counterparty struct {
	name string
	iban string
}

type ledger struct {
	accountUID string
	currency   string
	opening    cents
	entries    []enablebanking.TransactionEntry
}

func (l *ledger) cardPurchase(date time.Time, shop merchant, amount cents) {
	l.add(date, "DBIT", "CCRD", amount, enablebanking.TransactionEntry{
		MerchantCategoryCode: shop.categoryCode,
		Creditor:             &enablebanking.Party{Name: shop.name},
	})
}

func (l *ledger) directDebit(date time.Time, biller merchant, remittance string, amount cents) {
	l.add(date, "DBIT", "RDDT", amount, enablebanking.TransactionEntry{
		Creditor:       &enablebanking.Party{Name: biller.name},
		RemittanceInfo: enablebanking.FlexString(remittance),
	})
}

func (l *ledger) transferOut(date time.Time, to counterparty, remittance string, amount cents) {
	l.add(date, "DBIT", "ICDT", amount, enablebanking.TransactionEntry{
		Creditor:        &enablebanking.Party{Name: to.name},
		CreditorAccount: accountOf(to),
		RemittanceInfo:  enablebanking.FlexString(remittance),
	})
}

func (l *ledger) transferIn(date time.Time, from counterparty, remittance string, amount cents) {
	l.add(date, "CRDT", "RCDT", amount, enablebanking.TransactionEntry{
		Debtor:         &enablebanking.Party{Name: from.name},
		DebtorAccount:  accountOf(from),
		RemittanceInfo: enablebanking.FlexString(remittance),
	})
}

func accountOf(party counterparty) *enablebanking.AccountIdentifier {
	if party.iban == "" {
		return nil
	}
	return &enablebanking.AccountIdentifier{IBAN: party.iban}
}

func (l *ledger) add(date time.Time, indicator, bankCode string, amount cents, entry enablebanking.TransactionEntry) {
	entry.TransactionID = fmt.Sprintf("%s-%03d", l.accountUID, len(l.entries)+1)
	entry.BookingDate = date.Format(time.DateOnly)
	entry.TransactionAmount = enablebanking.Amount{Amount: amount.String(), Currency: l.currency}
	entry.CreditDebitIndicator = indicator
	entry.BankTransactionCode = &enablebanking.BankTransactionCode{Code: bankCode}
	l.entries = append(l.entries, entry)
}

func (l *ledger) balanceAtEndOf(day time.Time) cents {
	last := day.Format(time.DateOnly)
	balance := l.opening
	for _, entry := range l.entries {
		if entry.BookingDate <= last {
			balance += signed(entry)
		}
	}
	return balance
}

func (l *ledger) closing() cents {
	balance := l.opening
	for _, entry := range l.entries {
		balance += signed(entry)
	}
	return balance
}

func (l *ledger) pays(shop merchant) bool {
	for _, entry := range l.entries {
		if entry.Creditor != nil && entry.Creditor.Name == shop.name {
			return true
		}
	}
	return false
}

func signed(entry enablebanking.TransactionEntry) cents {
	amount := centsOf(entry.TransactionAmount.Amount)
	if entry.CreditDebitIndicator == "DBIT" {
		return -amount
	}
	return amount
}

func (l *ledger) pages() []ebfake.TransactionPage {
	var pages []ebfake.TransactionPage
	for start := 0; start < len(l.entries) || len(pages) == 0; start += bankPageSize {
		page := ebfake.TransactionPage{Transactions: l.entries[start:min(start+bankPageSize, len(l.entries))]}
		if start+bankPageSize < len(l.entries) {
			page.ContinuationKey = fmt.Sprintf("page-%d", len(pages)+2)
		}
		pages = append(pages, page)
	}
	return pages
}
