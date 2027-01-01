package server

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store"
)

func TestGolemOpenHasABoundedStartupContext(t *testing.T) {
	before := time.Now()
	var startup context.Context
	_, err := openStoreApp(t.Context(), store.Config[store.Principal]{}, func(ctx context.Context, _ store.Config[store.Principal]) (*store.App[store.Principal], error) {
		startup = ctx
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.False(t, deadline.Before(before.Add(storeStartupTimeout)))
		require.False(t, deadline.After(time.Now().Add(storeStartupTimeout)))
		return nil, nil
	})
	require.NoError(t, err)
	require.ErrorIs(t, startup.Err(), context.Canceled)
	require.NoError(t, t.Context().Err())
}

func TestGolemOpenPreservesAnEarlierCallerDeadline(t *testing.T) {
	parent, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := openStoreApp(parent, store.Config[store.Principal]{}, func(ctx context.Context, _ store.Config[store.Principal]) (*store.App[store.Principal], error) {
		want, _ := parent.Deadline()
		got, ok := ctx.Deadline()
		require.True(t, ok)
		require.Equal(t, want, got)
		return nil, ctx.Err()
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
