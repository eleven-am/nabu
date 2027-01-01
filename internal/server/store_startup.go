package server

import (
	"context"
	"time"

	"github.com/eleven-am/nabu/internal/store"
)

const storeStartupTimeout = time.Minute

// openStoreApp bounds Golem's startup retries without shortening the server lifetime.
func openStoreApp(ctx context.Context, cfg store.Config[store.Principal], open func(context.Context, store.Config[store.Principal]) (*store.App[store.Principal], error)) (*store.App[store.Principal], error) {
	ctx, cancel := context.WithTimeout(ctx, storeStartupTimeout)
	defer cancel()
	return open(ctx, cfg)
}
