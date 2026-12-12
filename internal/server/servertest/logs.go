package servertest

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

const pollInterval = 10 * time.Millisecond

type LogBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *LogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *LogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func (b *LogBuffer) Count(fragment string) int {
	return strings.Count(b.String(), fragment)
}

func (b *LogBuffer) WaitFor(t testing.TB, fragment string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for b.Count(fragment) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("log never contained %q within %v; log:\n%s", fragment, timeout, b.String())
		}
		time.Sleep(pollInterval)
	}
}
