package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
	golemruntime "github.com/eleven-am/golem/go/runtime"
)

const everyPageTake = 100

type PageResolver[A, T any] func(context.Context, *Caller[Principal], golem.PageRequest[A]) (golem.PageBatch[T], error)

func EveryPage[A, T any](ctx context.Context, caller *Caller[Principal], resolver PageResolver[A, T], arguments A) ([]T, error) {
	return EveryPageWithin(ctx, caller, resolver, arguments, everyPageTake, everyPageTake+1)
}

func EveryPageWithin[A, T any](ctx context.Context, caller *Caller[Principal], resolver PageResolver[A, T], arguments A, take, candidates uint32) ([]T, error) {
	ctx = golemruntime.CallerOperationContext(ctx, caller.runtime)
	var every []T
	var position []byte
	for {
		state := golem.RuntimePageStateValue(take, candidates, 0, position, time.Now().Add(time.Hour))
		batch, err := resolver(ctx, caller, golem.RuntimePageRequestValue(arguments, state))
		if err != nil {
			return nil, err
		}
		items, _, next, more := golem.RuntimePageBatchParts(batch)
		every = append(every, items...)
		if !more {
			return every, nil
		}
		position = next
	}
}
