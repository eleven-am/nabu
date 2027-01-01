package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

// PayeeFlow names the direction of money between the user and a payee.
type PayeeFlow string

const (
	// PayeeFlowPaid means the user mostly pays the payee.
	PayeeFlowPaid PayeeFlow = "paid"
	// PayeeFlowReceived means the payee mostly pays the user.
	PayeeFlowReceived PayeeFlow = "received"
)

// GolemEnum registers PayeeFlow as the GraphQL enum with the values "paid" and "received".
func (PayeeFlow) GolemEnum() golem.EnumSpec[PayeeFlow] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeFlowPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(PayeeFlowReceived, golem.GraphQLValue("received")),
	)
}

// PayeeFlowView summarises a payee's money flow. Leading is the main direction, taken from
// the currency with the most counted events: received when that currency took in more than
// it paid out, paid otherwise. PaidAny and ReceivedAny tell whether any counted event in any
// currency paid out or took in a non-zero amount.
type PayeeFlowView struct {
	// Leading is the main direction of money flow in the payee’s leading currency.
	Leading PayeeFlow `golem:"graphql=leading"`
	// PaidAny reports whether any counted event paid a nonzero amount.
	PaidAny bool `golem:"graphql=paidAny"`
	// ReceivedAny reports whether any counted event received a nonzero amount.
	ReceivedAny bool `golem:"graphql=receivedAny"`
}

func payeeFlowOf(ctx context.Context, caller *Caller[Principal], payeeKey string) (*PayeeFlowView, error) {
	flows, err := currencyFlowGroups(ctx, caller, golem.And(CountedEvents(), Events.PayeeKey.Eq(payeeKey)), false)
	if err != nil || len(flows) == 0 {
		return nil, err
	}
	main := flows[0]
	view := &PayeeFlowView{Leading: PayeeFlowPaid}
	for _, flow := range flows {
		if flow.count > main.count {
			main = flow
		}
		if view.PaidAny, err = anyAmount(view.PaidAny, flow.paid); err != nil {
			return nil, err
		}
		if view.ReceivedAny, err = anyAmount(view.ReceivedAny, flow.received); err != nil {
			return nil, err
		}
	}
	order, err := banking.CompareAmounts(main.received, main.paid)
	if err != nil {
		return nil, err
	}
	if order > 0 {
		view.Leading = PayeeFlowReceived
	}
	return view, nil
}

func anyAmount(already bool, amount golem.Decimal) (bool, error) {
	if already {
		return true, nil
	}
	order, err := banking.CompareAmounts(amount, golem.Decimal{})
	return order != 0, err
}
