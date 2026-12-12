package server

import (
	"context"
	"log/slog"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

type Store struct {
	App  *store.App[store.Principal]
	Deps store.Dependencies

	process *process
}

func OpenStore(ctx context.Context, cfg config.Config, log *slog.Logger) (*Store, error) {
	p, err := openStore(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	return &Store{App: p.app, Deps: p.deps, process: p}, nil
}

func (s *Store) Close() error {
	return s.process.close()
}
