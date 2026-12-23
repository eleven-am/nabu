package banking

import (
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

const (
	gapConfirmationObservations = 3
	lagSettlementObservations   = 2
	gapToleranceCents           = 1
)

var reconcilableBalanceTypes = []string{"ITBD", "CLBD", "OPBD", "ITAV", "CLAV", "OPAV"}

// DailyBalance is the account balance observed on one day.
type DailyBalance struct {
	Date   golem.Date
	Amount golem.Decimal
}

// BookedMovement is one booked transaction: its day, direction and absolute amount.
type BookedMovement struct {
	Date      golem.Date
	Direction Direction
	Amount    golem.Decimal
}

// BalanceGap is a stretch where the balance moved differently from the booked
// transactions. From is the first observation that deviated, SettledOn the observation
// that confirmed it, and Unexplained the extra change that remains, positive when the
// balance rose more than the bookings explain.
type BalanceGap struct {
	From        golem.Date
	SettledOn   golem.Date
	Unexplained golem.Decimal
}

// ReconcilableBalanceType reports whether balances of this type can be compared with
// booked movements.
func ReconcilableBalanceType(balanceType string) bool {
	return slices.Contains(reconcilableBalanceTypes, balanceType)
}

// ReconcileBalances finds gaps between balance changes and booked movements. Between each
// pair of consecutive observations the change in balance is compared with the net of
// movements dated after the earlier and up to the later day, and the differences are
// accumulated. A deviation beyond one cent that returns within two observations is
// treated as bookings lagging and ignored; one that persists for three further
// observations is reported as a gap and becomes the new baseline. Days need not be
// sorted. It returns an error when an amount is not a valid decimal or a gap is out of
// range.
func ReconcileBalances(days []DailyBalance, movements []BookedMovement) ([]BalanceGap, error) {
	observations := slices.Clone(days)
	slices.SortFunc(observations, func(left, right DailyBalance) int {
		return strings.Compare(left.Date.String(), right.Date.String())
	})
	drifts, err := driftsOf(observations, movements)
	if err != nil {
		return nil, err
	}
	return gapsOf(observations, withoutLagSwings(drifts), amountScale(observations, movements))
}

// driftsOf returns, for each observation, the running difference between the balance
// change and the booked movements since the first observation.
func driftsOf(observations []DailyBalance, movements []BookedMovement) ([]*big.Rat, error) {
	drifts := make([]*big.Rat, len(observations))
	for i := range observations {
		drifts[i] = new(big.Rat)
		if i == 0 {
			continue
		}
		balanceChange, err := ratChange(observations[i-1].Amount, observations[i].Amount)
		if err != nil {
			return nil, err
		}
		booked, err := netBooked(movements, observations[i-1].Date, observations[i].Date)
		if err != nil {
			return nil, err
		}
		drifts[i].Add(drifts[i-1], balanceChange).Sub(drifts[i], booked)
	}
	return drifts, nil
}

// withoutLagSwings flattens short swings in the drifts: a departure from the previous
// level that returns within the settlement window is replaced by that level.
func withoutLagSwings(drifts []*big.Rat) []*big.Rat {
	settled := make([]*big.Rat, len(drifts))
	for i := range drifts {
		settled[i] = drifts[i]
		if i == 0 {
			continue
		}
		if returnsAt := lagReturnIndex(settled[i-1], drifts, i); returnsAt > i {
			for j := i; j < returnsAt; j++ {
				settled[j] = settled[i-1]
			}
		}
	}
	return settled
}

// lagReturnIndex returns the index at which the drift from swingStart onward returns to
// level, or swingStart when it does not leave level or does not return in time.
func lagReturnIndex(level *big.Rat, drifts []*big.Rat, swingStart int) int {
	if !awayFrom(level, drifts[swingStart]) {
		return swingStart
	}
	for offset := 1; offset <= lagSettlementObservations && swingStart+offset < len(drifts); offset++ {
		if !awayFrom(level, drifts[swingStart+offset]) {
			return swingStart + offset
		}
	}
	return swingStart
}

// gapsOf scans the drifts for deviations from the baseline that persist, and returns each
// as a gap whose amount is formatted at scale.
func gapsOf(observations []DailyBalance, drifts []*big.Rat, scale int) ([]BalanceGap, error) {
	var gaps []BalanceGap
	base := new(big.Rat)
	for i := 1; i+gapConfirmationObservations < len(observations); i++ {
		if !awayFrom(base, drifts[i:i+1+gapConfirmationObservations]...) {
			continue
		}
		settled := i + gapConfirmationObservations
		unexplained, err := golem.ParseDecimal(new(big.Rat).Sub(drifts[settled], base).FloatString(scale))
		if err != nil {
			return nil, fmt.Errorf("unexplained amount on %s is out of range: %w", observations[i].Date, err)
		}
		gaps = append(gaps, BalanceGap{From: observations[i].Date, SettledOn: observations[settled].Date, Unexplained: unexplained})
		base = drifts[settled]
		i = settled
	}
	return gaps, nil
}

// amountScale returns the largest decimal scale among the balances and movements.
func amountScale(observations []DailyBalance, movements []BookedMovement) int {
	scale := 0
	for _, observation := range observations {
		scale = max(scale, int(observation.Amount.Scale()))
	}
	for _, movement := range movements {
		scale = max(scale, int(movement.Amount.Scale()))
	}
	return scale
}

// awayFrom reports whether every drift differs from base by more than the tolerance.
func awayFrom(base *big.Rat, drifts ...*big.Rat) bool {
	tolerance := big.NewRat(gapToleranceCents, 100)
	for _, drift := range drifts {
		distance := new(big.Rat).Sub(drift, base)
		if distance.Abs(distance).Cmp(tolerance) <= 0 {
			return false
		}
	}
	return true
}

// netBooked returns the signed total of movements dated after after and up to through,
// credits positive and debits negative.
func netBooked(movements []BookedMovement, after, through golem.Date) (*big.Rat, error) {
	net := new(big.Rat)
	for _, movement := range movements {
		if movement.Date.String() <= after.String() || movement.Date.String() > through.String() {
			continue
		}
		value, err := ratOf(movement.Amount)
		if err != nil {
			return nil, err
		}
		if movement.Direction == DirectionDebit {
			value.Neg(value)
		}
		net.Add(net, value)
	}
	return net, nil
}

// ratChange returns the exact difference to minus from.
func ratChange(from, to golem.Decimal) (*big.Rat, error) {
	before, err := ratOf(from)
	if err != nil {
		return nil, err
	}
	after, err := ratOf(to)
	if err != nil {
		return nil, err
	}
	return after.Sub(after, before), nil
}

// ratOf returns the exact rational value of amount, or an error when it is not a valid
// decimal.
func ratOf(amount golem.Decimal) (*big.Rat, error) {
	value, ok := new(big.Rat).SetString(amount.String())
	if !ok {
		return nil, fmt.Errorf("amount %q is not a decimal", amount)
	}
	return value, nil
}
