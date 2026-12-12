package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
)

type PayeeFlow string

const (
	PayeeFlowPaid     PayeeFlow = "paid"
	PayeeFlowReceived PayeeFlow = "received"
)

func (PayeeFlow) GolemEnum() golem.EnumSpec[PayeeFlow] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeFlowPaid, golem.GraphQLValue("paid")),
		golem.EnumValue(PayeeFlowReceived, golem.GraphQLValue("received")),
	)
}

type PayeeFlowView struct {
	Leading     PayeeFlow `golem:"graphql=leading"`
	PaidAny     bool      `golem:"graphql=paidAny"`
	ReceivedAny bool      `golem:"graphql=receivedAny"`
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
