// Package categories decides which spending category a payment belongs to.
//
// Categories lists the built-in catalogue. Decide applies one ordered set of rules to
// the evidence about a payment, a person's own choices first and the bank's and
// merchant lookup's signals after, and returns a Decision saying which category won
// and why.
package categories
