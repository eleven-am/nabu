// Package recurring decides which payments are recurring bills.
//
// It looks for scheduled payments (rent, subscriptions, insurance), not
// habits: a series is payments to the same payee, in one currency, that
// repeat on a monthly, quarterly or yearly schedule. A fixed-price series pays
// a steady amount; a varying-price series follows the schedule whatever the
// amount. Buying coffee often is not a series; paying the same amount on about
// the same day each month is.
//
// The pieces are:
//
//   - Schedules (schedule.go) hold the day windows for each frequency: the
//     regular gap between payments, the gap when one payment was skipped, the
//     minimum payment count, and whether near prices are accepted.
//   - The walker (walker.go) starts at one payment and follows the schedule
//     backward and forward through the payee's history, building a chain
//     (chain.go). For fixed pricing it tolerates an amount within 10 percent
//     (monthly and quarterly only; yearly accepts exact prices only), a late
//     payment, a skipped period at any gap (a chain may skip several times),
//     and a price change that settles. A finished chain becomes a Series in series.go.
//   - Detection (detect.go) tries every unused payment as a starting point and
//     keeps the chains that qualify as exact or near chains. A chain that does
//     not qualify is trimmed to its newest clean run (detectedRun) and kept if
//     that run is an exact chain. Follow and InferPricing (follow.go) rebuild
//     the series of a payment the user marked.
//   - Reconcile (reconcile.go), Known (known.go) and Mark (mark.go) compare the
//     series with the stored rows (detected, user-marked or dismissed) and say
//     what to create, update and delete.
//   - Standing (standing.go) is the recency rule: a series is Due while its
//     last payment is within the regular gap, Late within the skipped-payment
//     gap, and Ended after that, when it stops counting.
//   - Timing and upcoming (timing.go, upcoming.go, calendar.go) place a series
//     in the current month and list the bills expected in the coming days.
//   - The list view (list_view.go) groups stored series into to-pay, paid,
//     later, maybe and ended (list_grouping.go), with search, hidden series,
//     per-currency totals (list_totals.go) and display order (list_order.go).
package recurring
