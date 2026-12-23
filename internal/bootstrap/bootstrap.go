// Package bootstrap is the process entry point of nabu: it loads the configuration,
// builds the logger, and runs the server.
//
// Main runs the production process from the environment and OS signals. Run is the
// same startup with every input supplied through Options, for tests and embedding.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server"
	"github.com/eleven-am/nabu/internal/webui"
)

// Options supplies Run with its inputs. Lookup resolves configuration keys, Logs
// receives the JSON log output, and Bundle is the web UI. Listener, when set, is used
// instead of opening the configured port; Run takes ownership of it. Build is the
// version and commit the server logs at startup.
type Options struct {
	Lookup   config.Lookup
	Logs     io.Writer
	Bundle   fs.FS
	Listener net.Listener
	Build    server.Build
}

// Main runs nabu with configuration from the environment, logs to standard error, the
// embedded web UI and build's version and commit. It returns when the server stops or
// startup fails; an interrupt or SIGTERM shuts it down.
func Main(build server.Build) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	bundle, err := webui.Bundle()
	if err != nil {
		return fmt.Errorf("open embedded ui: %w", err)
	}
	return Run(ctx, Options{Lookup: os.LookupEnv, Logs: os.Stderr, Bundle: bundle, Build: build})
}

// Run loads the configuration, builds the logger, opens the listener, and serves
// until ctx is cancelled or the server fails. When the configuration or logger setup
// fails, the supplied Listener is closed before the error is returned.
func Run(ctx context.Context, options Options) error {
	cfg, log, err := prepare(options)
	if err != nil {
		return errors.Join(err, options.releaseListener())
	}
	listener, err := options.listener(cfg.Port)
	if err != nil {
		return err
	}
	return server.Run(ctx, cfg, options.Build, log, options.Bundle, listener)
}

func prepare(options Options) (config.Config, *slog.Logger, error) {
	cfg, err := config.LoadFrom(options.Lookup)
	if err != nil {
		return config.Config{}, nil, fmt.Errorf("load configuration: %w", err)
	}
	log, err := newLogger(cfg.LogLevel, options.Logs)
	if err != nil {
		return config.Config{}, nil, err
	}
	return cfg, log, nil
}

func (o Options) listener(port int) (net.Listener, error) {
	if o.Listener != nil {
		return o.Listener, nil
	}
	return server.Listen(port)
}

func (o Options) releaseListener() error {
	if o.Listener == nil {
		return nil
	}
	return o.Listener.Close()
}

func newLogger(levelName string, output io.Writer) (*slog.Logger, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(levelName)); err != nil {
		return nil, errors.Join(fmt.Errorf("unknown log level %q", levelName), err)
	}
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})), nil
}
