// Package ledger decides what a user's bank records mean. It takes a Ledger
// of records, accounts and user decisions and groups the records into
// Events: purchases, income, refunds and moves between the user's own
// accounts, each with the rule that grouped it and any remaining doubt.
//
// The main entry points are Group, which produces the events,
// BookedSuccessors, which finds the booked record that replaced each pending
// one, and TieHolds, which says whether a tie the user made can still stand.
// The package also reads bank wording (Meaning, MandateOf, ForeignAmountOf)
// and derives payee names and keys (PayeeKeyOf, PayeeNameOf, NameKey).
//
// The package does no I/O and holds no state: the same Ledger always gives
// the same Events.
package ledger
