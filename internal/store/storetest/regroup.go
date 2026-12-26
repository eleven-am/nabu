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

// RegroupPause lets fixtures hold a real regroup just after its snapshot commits.
// Golem delivers transaction child observations after releasing the connection.
type RegroupPause struct {
	armed   atomic.Bool
	reached chan struct{}
	release chan struct{}
	resume  sync.Once
}

// NewRegroupPause returns an observer that runs normally until armed.
func NewRegroupPause() *RegroupPause {
	return &RegroupPause{reached: make(chan struct{}), release: make(chan struct{})}
}

// Arm pauses the next regroup that reads the ledger's corrections.
func (pause *RegroupPause) Arm() { pause.armed.Store(true) }

// Await fails the fixture if the armed regroup does not reach its snapshot.
func (pause *RegroupPause) Await(t testing.TB) {
	t.Helper()
	select {
	case <-pause.reached:
	case <-time.After(15 * time.Second):
		t.Fatal("regroup did not reach its snapshot")
	}
}

// Resume releases a paused regroup and is safe to call again during cleanup.
func (pause *RegroupPause) Resume() { pause.resume.Do(func() { close(pause.release) }) }

// ObserveGolem holds the armed regroup until the fixture releases it.
func (pause *RegroupPause) ObserveGolem(_ context.Context, observation observe.Observation) {
	if observation.Kind() == observe.KindRead && observation.Phase() == observe.PhaseFinish &&
		observation.ModelID() == store.GolemGeneratedCorrectionDescriptor.Metadata().ModelID() &&
		pause.armed.CompareAndSwap(true, false) {
		close(pause.reached)
		<-pause.release
	}
}
