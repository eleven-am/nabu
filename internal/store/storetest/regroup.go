package storetest

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/observe"

	"github.com/eleven-am/nabu/internal/store"
)

// RegroupPause lets fixtures hold a real regroup between committed transactions.
// Golem delivers transaction child observations after releasing the connection.
type RegroupPause struct {
	match   func(observe.Observation) bool
	armed   atomic.Bool
	reached chan struct{}
	release chan struct{}
	resume  sync.Once
}

// NewRegroupPause returns an observer that runs normally until armed.
func NewRegroupPause() *RegroupPause {
	return newRegroupPause(func(observation observe.Observation) bool {
		return observation.Kind() == observe.KindRead && observation.Phase() == observe.PhaseFinish &&
			observation.ModelID() == store.GolemGeneratedCorrectionDescriptor.Metadata().ModelID()
	})
}

// NewRegroupInsertPause pauses the first committed event-insert batch after arming.
func NewRegroupInsertPause() *RegroupPause {
	return newRegroupPause(func(observation observe.Observation) bool {
		return observation.Operation() == observe.OperationMutationCreate && observation.Phase() == observe.PhaseFinish &&
			observation.ModelID() == store.GolemGeneratedEventDescriptor.Metadata().ModelID()
	})
}

func newRegroupPause(match func(observe.Observation) bool) *RegroupPause {
	return &RegroupPause{match: match, reached: make(chan struct{}), release: make(chan struct{})}
}

// Arm pauses the next matching observation from a regroup.
func (pause *RegroupPause) Arm() { pause.armed.Store(true) }

// Await fails the fixture if the armed regroup does not reach its pause point.
func (pause *RegroupPause) Await(t testing.TB) {
	t.Helper()
	select {
	case <-pause.reached:
	case <-time.After(15 * time.Second):
		t.Fatal("regroup did not reach its pause point")
	}
}

// Resume releases a paused regroup and is safe to call again during cleanup.
func (pause *RegroupPause) Resume() { pause.resume.Do(func() { close(pause.release) }) }

// ObserveGolem holds the armed regroup until the fixture releases it.
func (pause *RegroupPause) ObserveGolem(_ context.Context, observation observe.Observation) {
	if pause.match(observation) && pause.armed.CompareAndSwap(true, false) {
		close(pause.reached)
		<-pause.release
	}
}
