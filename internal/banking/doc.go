// Package banking holds nabu's rules for bank data, independent of storage and
// transport. It turns what a bank reports into nabu's own records and answers
// questions about them.
//
// Mapping (record_mapping.go, balance_mapping.go and the shared parsing in parse.go)
// converts Enable Banking transaction and balance entries into MappedRecord and
// MappedBalance, validating amounts, dates, statuses and currencies.
//
// Identity (identity.go) derives stable keys for accounts (AccountKeys) and for
// transactions (IdentifyRecords), so repeated fetches update existing rows and
// duplicate versions of one transaction collapse into the preferred one.
//
// Balances (balances.go) chooses which stored balance to show, and does exact decimal
// arithmetic on amounts.
//
// Reconciliation (reconciliation.go) compares day-to-day balance changes with booked
// transactions to find gaps the bookings do not explain.
//
// Trends (balance_trend.go) splits a date range into day, week or month windows and
// totals account balances per currency for each. Calendar (calendar.go) names the
// week and month a booking date belongs to.
package banking
