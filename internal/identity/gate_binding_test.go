package identity

import (
	"context"
	"testing"
	"time"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	"github.com/stretchr/testify/require"
)

func TestGateResolverRefusesAnAlreadyExpiredAdmission(t *testing.T) {
	now := time.Now()
	deadline := now.Add(-time.Second)
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	resolver := gatePrincipalResolver{now: func() time.Time { return now }}

	principal, err := resolver.resolve(ctx, golemisis.Decision{
		Authenticated: true, Deadline: deadline, Capabilities: gateRead,
	})

	require.ErrorIs(t, err, golemisis.ErrDenied)
	require.Empty(t, principal)
}

func TestGateResolverReportsAnEarlierContextDeadline(t *testing.T) {
	now := time.Now()
	ctx, cancel := context.WithDeadline(t.Context(), now.Add(-time.Second))
	defer cancel()
	resolver := gatePrincipalResolver{now: func() time.Time { return now }}

	principal, err := resolver.resolve(ctx, golemisis.Decision{
		Authenticated: true, Deadline: now.Add(time.Minute), Capabilities: gateRead,
	})

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, golemisis.ErrDenied)
	require.Empty(t, principal)
}

func TestGateResolverStopsBeforeAccountLinkingWhenTheRequestIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	resolver := gatePrincipalResolver{now: time.Now}

	principal, err := resolver.resolve(ctx, golemisis.Decision{
		Authenticated: true, Deadline: time.Now().Add(time.Minute), Capabilities: gateRead,
	})

	require.ErrorIs(t, err, context.Canceled)
	require.Empty(t, principal)
}

func TestGateAccountLinkingTimeoutRemainsAnOperationalError(t *testing.T) {
	err := gateSignInError(context.DeadlineExceeded)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NotErrorIs(t, err, golemisis.ErrDenied)
}
