package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/eleven-am/golem/go/events"
	observeslog "github.com/eleven-am/golem/go/observe/slog"
	"github.com/eleven-am/golem/go/provider"
	"golang.org/x/sync/errgroup"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/identity"
	"github.com/eleven-am/nabu/internal/mcpapi"
	"github.com/eleven-am/nabu/internal/notify"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/publicaddress"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/webui"
)

const (
	networkAddressRefresh = 30 * time.Minute
	openDNSResolver       = "208.67.222.222:53"
	openDNSOwnAddress     = "myip.opendns.com"
	cloudflareTrace       = "https://1.1.1.1/cdn-cgi/trace"

	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 60 * time.Second
	httpIdleTimeout       = 2 * time.Minute
	httpShutdownTimeout   = 10 * time.Second
	notifyHTTPTimeout     = 15 * time.Second
	issuerHTTPTimeout     = 15 * time.Second
	liveQueriesPerTab     = 128
	liveSignInRecheck     = time.Minute
)

type process struct {
	cfg      config.Config
	log      *slog.Logger
	database *provider.Database
	observer *observeslog.Adapter
	release  func()
	unbind   func()
	deps     store.Dependencies
	app      *store.App[store.Principal]
	graphql  *store.GraphQLServer
	ui       http.Handler
	handler  http.Handler
	healthy  atomic.Bool

	shutdownBudget time.Duration

	networkAddress *publicaddress.Watcher
}

func Listen(port int) (net.Listener, error) {
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return nil, fmt.Errorf("listen on port %d: %w", port, err)
	}
	return listener, nil
}

// Build identifies the release a process was built from.
type Build struct {
	Version string
	Commit  string
}

func Run(ctx context.Context, cfg config.Config, build Build, log *slog.Logger, bundle fs.FS, listener net.Listener) error {
	p, err := open(ctx, cfg, log, bundle)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	return errors.Join(p.serve(ctx, listener, build), p.close())
}

func open(ctx context.Context, cfg config.Config, log *slog.Logger, bundle fs.FS) (_ *process, err error) {
	ui, err := webui.NewHandler(bundle)
	if err != nil {
		return nil, fmt.Errorf("serve ui bundle: %w", err)
	}
	p, err := openStore(ctx, cfg, log)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, p.close())
		}
	}()
	p.ui = ui
	if p.graphql, err = p.app.GraphQL(httpapi.GraphQLConfig(log)); err != nil {
		return nil, fmt.Errorf("build graphql: %w", err)
	}
	if p.handler, err = p.newHandler(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

func openStore(ctx context.Context, cfg config.Config, log *slog.Logger) (_ *process, err error) {
	if err := applyMigrations(ctx, log, cfg.GolemBin, cfg.DatabasePath, cfg.SQLiteProfile); err != nil {
		return nil, err
	}
	p := &process{cfg: cfg, log: log, shutdownBudget: httpShutdownTimeout, networkAddress: networkAddressOf(cfg, log)}
	defer func() {
		if err != nil {
			err = errors.Join(err, p.close())
		}
	}()
	if p.database, err = openDatabase(ctx, cfg.SQLiteProfile, cfg.DatabasePath); err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if p.observer, err = observeslog.New(observeslog.Config{Logger: log}); err != nil {
		return nil, fmt.Errorf("create golem observer: %w", err)
	}
	jobs, err := p.registerJobs(newPushover(cfg))
	if err != nil {
		return nil, fmt.Errorf("register queue jobs: %w", err)
	}
	if p.deps, err = newDependencies(cfg, jobs, log); err != nil {
		return nil, err
	}
	if p.release, err = store.Install(p.deps); err != nil {
		return nil, fmt.Errorf("install store dependencies: %w", err)
	}
	transport, err := events.NewMemoryTransport(events.MemoryLimits{})
	if err != nil {
		return nil, fmt.Errorf("create event transport: %w", err)
	}
	pageKey, err := secrets.PageContinuationKey(cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("derive page continuation key: %w", err)
	}
	p.app, err = store.OpenApp(ctx, store.Config[store.Principal]{
		Database:            p.database,
		Queue:               jobs.queueConfig(),
		Pages:               store.NewPageConfig(pageKey),
		QueueFailed:         jobs.failureCallbacks(log, cfg.NotificationsEnabled()),
		Observer:            p.observer,
		EventTransport:      transport,
		ReportEventOperator: eventOperatorReporter(log),
		ResolvePrincipal:    p.resolvePrincipal,
		EventLimits:         events.Limits{MaxSubscriptionsPerConnection: liveQueriesPerTab, RevalidateEvery: liveSignInRecheck},
	})
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	if p.unbind, err = store.BindSystem(p.app.System(), p.app.QueueOperator()); err != nil {
		return nil, fmt.Errorf("bind store system: %w", err)
	}
	return p, nil
}

func eventOperatorReporter(log *slog.Logger) events.OperatorAudit {
	return func(ctx context.Context, record events.OperatorAuditRecord) {
		log.InfoContext(ctx, "event operator action",
			"action", record.Action(), "outcome", record.Outcome(), "causations", record.Causations(), "facts", record.Facts())
	}
}

func (p *process) resolvePrincipal(ctx context.Context, principal store.Principal) (store.Actor, error) {
	return store.ResolveActor(ctx, p.app.System(), principal)
}

func newPushover(cfg config.Config) *notify.Pushover {
	if !cfg.NotificationsEnabled() {
		return nil
	}
	httpClient := &http.Client{Timeout: notifyHTTPTimeout}
	return notify.NewPushover(notify.DefaultBaseURL, httpClient, cfg.PushoverUserKey, cfg.PushoverAPIToken)
}

func (p *process) newHandler(ctx context.Context) (http.Handler, error) {
	mcp, approval, err := mcpapi.NewCutoverHandlers(p.app, p.deps, p.log)
	if err != nil {
		return nil, fmt.Errorf("create MCP server: %w", err)
	}
	httpConfig := httpapi.Config{
		Logger:      p.log,
		App:         p.app,
		System:      p.app.System(),
		Deps:        p.deps,
		GraphQL:     p.graphql.Handler(),
		MCP:         mcp,
		MCPApproval: approval,
		MCPVerifier: oauth.NewVerifier(p.app.System(), p.deps, p.log),
		Proxy:       p.cfg.Proxy,
		OIDC:        p.cfg.OIDC,
		UI:          p.ui,
		Healthy:     p.healthy.Load,

		TrustedProxies: p.cfg.TrustedProxies,
		NetworkAddress: p.networkAddress,
	}
	if err := p.configureExternalAuthentication(ctx, &httpConfig); err != nil {
		return nil, err
	}
	authorization, err := oauth.New(oauth.Config{App: p.app, Deps: p.deps, Logger: p.log})
	if err != nil {
		return nil, fmt.Errorf("create oauth server: %w", err)
	}
	httpConfig.OAuth = oauthRoutes(authorization)
	return httpapi.New(httpConfig), nil
}

func (p *process) configureExternalAuthentication(ctx context.Context, cfg *httpapi.Config) error {
	client := &http.Client{Timeout: issuerHTTPTimeout}
	switch p.cfg.Auth.Mode {
	case config.AuthProxy:
		gate, err := identity.OpenGate(ctx, p.cfg, client, p.deps.Now)
		if err != nil {
			return fmt.Errorf("prepare proxy authentication: %w", err)
		}
		cfg.Assertions = gate
		if p.cfg.Auth.Profile == config.ProfileIsis {
			binding, err := gate.Bind(cfg.System, p.cfg.Auth, p.log)
			if err != nil {
				return fmt.Errorf("bind isis proxy authentication: %w", err)
			}
			cfg.GateBinding = binding
		}
	case config.AuthOIDC:
		party, err := identity.OpenRelyingParty(ctx, p.cfg.Auth.Profile, p.cfg.OIDC, p.cfg.Endpoints.MCPResource, p.deps.Sealer, client, p.deps.Now)
		if err != nil {
			return fmt.Errorf("prepare oidc sign-in: %w", err)
		}
		cfg.Assertions, cfg.BrowserSignIn = party, party
	}
	return nil
}

func oauthRoutes(authorization *oauth.Server) []httpapi.Route {
	routes := authorization.Routes()
	converted := make([]httpapi.Route, len(routes))
	for i, route := range routes {
		converted[i] = httpapi.Route(route)
	}
	return converted
}

func (p *process) serve(ctx context.Context, listener net.Listener, build Build) error {
	httpServer := &http.Server{
		Handler:           p.handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
		ErrorLog:          slog.NewLogLogger(p.log.Handler(), slog.LevelWarn),
	}
	workerCtx, stopWorker := context.WithCancel(context.WithoutCancel(ctx))
	defer stopWorker()

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error { return p.runWorker(workerCtx) })
	group.Go(func() error { return p.app.RunEventPublisher(workerCtx) })
	group.Go(func() error { return p.runScheduler(groupCtx) })
	group.Go(func() error { return p.regroupEveryLedger(groupCtx) })
	group.Go(func() error { return p.networkAddress.Run(groupCtx) })
	group.Go(func() error { return serveHTTP(httpServer, listener) })
	group.Go(func() error {
		<-groupCtx.Done()
		return p.shutdown(httpServer, stopWorker)
	})
	p.log.InfoContext(ctx, "nabu serving", "address", listener.Addr().String(), "version", build.Version, "commit", build.Commit)
	return group.Wait()
}

func (p *process) runWorker(ctx context.Context) error {
	p.healthy.Store(true)
	defer p.healthy.Store(false)
	return p.app.RunQueueWorker(ctx)
}

func serveHTTP(httpServer *http.Server, listener net.Listener) error {
	if err := httpServer.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve http: %w", err)
	}
	return nil
}

func (p *process) shutdown(httpServer *http.Server, stopWorker context.CancelFunc) error {
	defer stopWorker()
	return errors.Join(p.drainHTTP(httpServer), p.shutdownGraphQL())
}

func (p *process) drainHTTP(httpServer *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), p.shutdownBudget)
	defer cancel()
	err := httpServer.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	p.log.Warn("http requests still running after the shutdown budget; closing their connections", "budget", p.shutdownBudget)
	return httpServer.Close()
}

func (p *process) shutdownGraphQL() error {
	ctx, cancel := context.WithTimeout(context.Background(), p.shutdownBudget)
	defer cancel()
	return p.graphql.Shutdown(ctx)
}

func (p *process) close() error {
	var errs []error
	if p.unbind != nil {
		p.unbind()
	}
	if p.release != nil {
		p.release()
	}
	if p.observer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), httpShutdownTimeout)
		defer cancel()
		errs = append(errs, p.observer.Shutdown(ctx))
	}
	if p.database != nil {
		errs = append(errs, p.database.Close())
	}
	return errors.Join(errs...)
}

func networkAddressOf(cfg config.Config, log *slog.Logger) *publicaddress.Watcher {
	switch {
	case cfg.PSUPublicAddress.IsValid():
		return publicaddress.Fixed(cfg.PSUPublicAddress)
	case cfg.PSUDetectAddress:
		return publicaddress.Detected(log, networkAddressRefresh,
			publicaddress.DNS(openDNSResolver, openDNSOwnAddress),
			publicaddress.Trace(&http.Client{}, cloudflareTrace),
		)
	default:
		return publicaddress.Fixed(netip.Addr{})
	}
}
