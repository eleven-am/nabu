// Package recurring decides which payments are recurring bills.
//
// It looks for scheduled payments (rent, subscriptions, insurance), not
// habits: a series is payments to the same payee, in one currency, that
// repeat on a monthly, quarterly or yearly schedule at a steady price. Buying
// coffee often is not a series; paying the same amount on about the same day
// each month is.
//
// The pieces are:
//
//   - Schedules (schedule.go) hold the day windows for each frequency: the
//     regular gap between payments, the gap when one payment was skipped, the
//     minimum payment count, and whether near prices are accepted.
//   - The walker (walker.go) starts at one payment and follows the schedule
//     backward and forward through the payee's history, building a chain. It
//     tolerates an amount within 10 percent, a late payment, one skipped
//     period, and a price change that settles.
//   - Detection (detect.go) tries every unused payment as a starting point and
//     keeps the chains that qualify as exact or near chains. Follow and
//     InferPricing (follow.go) rebuild the series of a payment the user marked.
//   - Reconcile and Mark (reconcile.go) compare the series with the stored rows
//     (detected, user-marked or dismissed) and say what to create, update and delete.
//   - Standing (standing.go) is the recency rule: a series is Due while its
//     last payment is within the regular gap, Late within the skipped-payment
//     gap, and Ended after that, when it stops counting.
//   - Timing and upcoming (timing.go, upcoming.go, calendar.go) place a series
//     in the current month and list the bills expected in the coming days.
//   - The list view (list_view.go) groups stored series into to-pay, paid,
//     later, maybe and ended, with search, hidden series and per-currency totals.
package recurring
