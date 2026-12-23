// Package merchants holds the rules for recognising merchants from the names, text
// and websites on transactions.
//
// It cleans payee names into search terms, matches names against brands and payment
// processors, validates domains, and decides which payees that share a website are
// the same merchant.
package merchants
