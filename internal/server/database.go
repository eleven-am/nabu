package server

import (
	"context"
	"fmt"

	"github.com/eleven-am/golem/go/provider"
	"github.com/eleven-am/golem/go/provider/sqlite"

	"github.com/eleven-am/nabu/internal/config"
)

func openDatabase(ctx context.Context, profile config.SQLiteProfile, path string) (*provider.Database, error) {
	source := sqlite.Config{DataSourceName: "file:" + path}
	switch profile {
	case config.SQLiteLocal:
		return sqlite.Open(ctx, source)
	case config.SQLiteNetwork:
		return sqlite.OpenNetworkFilesystem(ctx, source)
	case config.SQLiteNetworkWAL:
		return sqlite.OpenNetworkFilesystemWAL(ctx, source)
	}
	return nil, fmt.Errorf("unsupported sqlite profile %q", profile)
}
