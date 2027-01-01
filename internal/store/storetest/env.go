package storetest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/events"
	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/observe"
	"github.com/eleven-am/golem/go/provider"
	"github.com/eleven-am/golem/go/provider/sqlite"
	"github.com/eleven-am/golem/go/queue"
	golemruntime "github.com/eleven-am/golem/go/runtime"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/server/servertest"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	BankAppID   = "test-app"
	Password    = "correct horse battery"
	jwtLifetime = time.Hour
)

var epoch = time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)

type Notice struct {
	Title   string
	Message string
}

type Env struct {
	App           *store.App[store.Principal]
	System        store.System[store.Principal]
	Deps          store.Dependencies
	Clock         *Clock
	Bank          *ebfake.Server
	BankCatalogue *ebfake.Server
	BankKeyPEM    []byte
	Logs          *servertest.LogBuffer

	bankingAdmin *TestUser

	DatabasePath string

	noticeMu sync.Mutex
	notices  []Notice
}

type Option func(*settings)

type settings struct {
	notifications         bool
	policy                store.SyncPolicy
	separateBankCatalogue bool
	databasePath          string
	descriptor            descriptorapi.Config
	inviteCodes           func(key []byte) (credential.InviteCode, error)
	observer              observe.Observer
	clockStart            time.Time
	zone                  *time.Location
	signInRecheck         time.Duration
	auth                  config.Auth
}

func WithAuth(auth config.Auth) Option {
	return func(s *settings) { s.auth = auth }
}

func BuiltinAuth() config.Auth {
	return config.Auth{Mode: config.AuthBuiltin, ReadScope: "nabu:read", WriteScope: "nabu:write"}
}

func WithInviteCodes(generate func(key []byte) (credential.InviteCode, error)) Option {
	return func(s *settings) { s.inviteCodes = generate }
}

func WithNotifications() Option {
	return func(s *settings) { s.notifications = true }
}

func WithSyncPolicy(policy store.SyncPolicy) Option {
	return func(s *settings) { s.policy = policy }
}

func WithSeparateBankCatalogue() Option {
	return func(s *settings) { s.separateBankCatalogue = true }
}

func WithDatabasePath(path string) Option {
	return func(s *settings) { s.databasePath = path }
}

func WithObserver(observer observe.Observer) Option {
	return func(s *settings) { s.observer = observer }
}

func WithSignInRecheck(every time.Duration) Option {
	return func(s *settings) { s.signInRecheck = every }
}

func WithApplicationZone(zone *time.Location) Option {
	return func(s *settings) { s.zone = zone }
}

func WithClockStart(start time.Time) Option {
	return func(s *settings) { s.clockStart = start }
}

func WithDescriptorAPI(config descriptorapi.Config) Option {
	return func(s *settings) { s.descriptor = config }
}

// New opens an isolated SQLite app and fake banking server. The test publisher
// acknowledges one delivery at a time to match SQLite's single writer.
func New(t *testing.T, options ...Option) *Env {
	t.Helper()
	cfg := settings{auth: BuiltinAuth(), clockStart: epoch, zone: time.UTC, inviteCodes: credential.NewInviteCode, policy: store.SyncPolicy{
		Interval:          6 * time.Hour,
		ManualCooldown:    15 * time.Minute,
		UnattendedPerDay:  4,
		ConsentWarnWindow: 72 * time.Hour,
	}}
	for _, apply := range options {
		apply(&cfg)
	}

	env := &Env{Clock: NewClock(cfg.clockStart), Logs: &servertest.LogBuffer{}}
	env.startBank(t, cfg.separateBankCatalogue)
	env.DatabasePath = cfg.databasePath
	if env.DatabasePath == "" {
		env.DatabasePath = filepath.Join(t.TempDir(), "nabu.db")
	}
	database := openDatabase(t, env.DatabasePath)
	var app *store.App[store.Principal]
	registry := queue.NewRegistry()
	syncRetry := store.SyncRetry{Attempts: 4, Timeout: time.Minute, Backoff: queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond}}
	runSync := func(ctx context.Context, job queue.Job[store.SyncPayload]) error {
		return store.RunSync(ctx, app.System(), env.Deps, job)
	}
	syncJob, err := queue.Register(registry, store.SyncDefinition("sync.user", syncRetry, runSync))
	if err != nil {
		t.Fatalf("register sync job: %v", err)
	}
	bankSyncJob, err := queue.Register(registry, store.SyncDefinition("sync.bank", syncRetry, runSync))
	if err != nil {
		t.Fatalf("register bank sync job: %v", err)
	}
	notifyJob, err := queue.Register(registry, queue.Definition[store.NotifyPayload]{
		Type:        "notify.pushover",
		MaxAttempts: 2,
		Timeout:     time.Minute,
		Backoff:     queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond},
		Handle: func(_ context.Context, job queue.Job[store.NotifyPayload]) error {
			env.recordNotice(Notice{Title: job.Payload.Title, Message: job.Payload.Message})
			return nil
		},
	})
	if err != nil {
		t.Fatalf("register notify job: %v", err)
	}

	reminderJob, err := queue.Register(registry, queue.Definition[store.ReminderPayload]{
		Type:        "reminder.send",
		MaxAttempts: 3,
		Timeout:     store.ReminderJobTimeout,
		Backoff:     queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond},
		Handle: func(ctx context.Context, job queue.Job[store.ReminderPayload]) error {
			return store.RunReminder(ctx, app.System(), env.Deps, job)
		},
	})
	if err != nil {
		t.Fatalf("register reminder job: %v", err)
	}
	inviteEmailJob, err := queue.Register(registry, queue.Definition[store.InviteEmailPayload]{
		Type:        "invite.email",
		MaxAttempts: 3,
		Timeout:     time.Minute,
		Backoff:     queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond},
		Handle: func(ctx context.Context, job queue.Job[store.InviteEmailPayload]) error {
			return store.RunInviteEmail(ctx, app.System(), env.Deps, job)
		},
	})
	if err != nil {
		t.Fatalf("register invite email job: %v", err)
	}
	payeeIdentifyJob, err := queue.Register(registry, queue.Definition[store.PayeeIdentifyPayload]{
		Type:        "payee.identify",
		MaxAttempts: 3,
		Timeout:     time.Minute,
		Backoff:     queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond},
		ExclusiveBy: func(payload store.PayeeIdentifyPayload) string { return payload.UserID },
		Handle: func(ctx context.Context, job queue.Job[store.PayeeIdentifyPayload]) error {
			return store.RunPayeeIdentification(ctx, app.System(), env.Deps, job)
		},
	})
	if err != nil {
		t.Fatalf("register payee identification job: %v", err)
	}

	regroupJob, err := queue.Register(registry, queue.Definition[store.RegroupPayload]{
		Type:        "ledger.regroup",
		MaxAttempts: 3,
		Timeout:     time.Minute,
		Backoff:     queue.Backoff{Base: 10 * time.Millisecond, Cap: 50 * time.Millisecond},
		ExclusiveBy: func(payload store.RegroupPayload) string { return payload.UserID },
		Handle: func(ctx context.Context, job queue.Job[store.RegroupPayload]) error {
			return store.RunRegroup(ctx, app.System(), job)
		},
	})
	if err != nil {
		t.Fatalf("register regroup job: %v", err)
	}

	mcpBankJob, err := queue.Register(registry, queue.Definition[store.MCPBankPayload]{
		Type: "bank.mcp_authorize", MaxAttempts: 1, Timeout: time.Minute,
		Handle: func(context.Context, queue.Job[store.MCPBankPayload]) error {
			return errors.New("MCP bank start requires an explicit worker fixture")
		},
	})
	if err != nil {
		t.Fatalf("register MCP bank job: %v", err)
	}

	env.Deps = store.Dependencies{
		Tokens:           mustTokenIssuer(t, env.Clock),
		Passwords:        mustPasswordVerifier(t),
		Sealer:           mustSealer(t),
		InviteCodes:      cfg.inviteCodes,
		Bank:             env.Bank.Config(),
		BankCatalogue:    env.BankCatalogue.Config(),
		PSURequirements:  enablebanking.NewPSURequirements(24 * time.Hour),
		BankLists:        enablebanking.NewBankCatalogue(24 * time.Hour),
		Endpoints:        config.NewEndpoints("https://nabu.test"),
		Auth:             cfg.auth,
		SyncJob:          syncJob,
		BankSyncJob:      bankSyncJob,
		NotifyJob:        notifyJob,
		ReminderJob:      reminderJob,
		InviteEmailJob:   inviteEmailJob,
		Descriptor:       cfg.descriptor,
		PayeeIdentifyJob: payeeIdentifyJob,
		RegroupJob:       regroupJob,
		MCPBankJob:       mcpBankJob,
		Notifications:    cfg.notifications,
		Now:              env.Clock.Now,
		Zone:             cfg.zone,
		Policy:           cfg.policy,
		Log:              slog.New(slog.NewJSONHandler(env.Logs, nil)),
	}
	release, err := store.Install(env.Deps)
	if err != nil {
		t.Fatalf("install dependencies: %v", err)
	}
	t.Cleanup(release)

	transport, err := events.NewMemoryTransport(events.MemoryLimits{})
	if err != nil {
		t.Fatalf("create event transport: %v", err)
	}
	app, err = store.OpenApp(context.Background(), store.Config[store.Principal]{
		Database:            database,
		Queue:               &golemruntime.QueueConfig{Registry: registry},
		Pages:               store.NewPageConfig(pageKey(t)),
		EventTransport:      transport,
		Observer:            cfg.observer,
		ReportEventOperator: func(context.Context, events.OperatorAuditRecord) {},
		EventLimits:         events.Limits{PublisherConcurrency: 1, RevalidateEvery: cfg.signInRecheck},
		QueueFailed: []golemruntime.JobFailed[store.Principal, store.Actor]{
			store.OnJobFailed(syncJob, store.MarkSyncFailed),
			store.OnJobFailed(bankSyncJob, store.MarkSyncFailed),
		},
		ResolvePrincipal: func(ctx context.Context, principal store.Principal) (store.Actor, error) {
			return store.ResolveActor(ctx, app.System(), principal)
		},
	})
	if err != nil {
		t.Fatalf("open app: %v", err)
	}
	env.App = app
	env.System = app.System()
	unbind, err := store.BindSystem(env.System, app.QueueOperator())
	if err != nil {
		t.Fatalf("bind system: %v", err)
	}
	t.Cleanup(unbind)
	return env
}

func openDatabase(t *testing.T, path string) *provider.Database {
	t.Helper()
	if err := ensureMigrated(path); err != nil {
		t.Fatal(err)
	}
	database, err := sqlite.Open(context.Background(), sqlite.Config{DataSourceName: "file:" + path})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func (e *Env) startBank(t *testing.T, separateCatalogue bool) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate bank key: %v", err)
	}
	e.BankKeyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: mustPKCS8(t, key)})
	e.Bank = ebfake.New(t, BankAppID, &key.PublicKey)
	e.BankCatalogue = e.Bank
	if separateCatalogue {
		e.BankCatalogue = ebfake.New(t, BankAppID, &key.PublicKey)
	}
}

func (e *Env) ConfigureBanking(t *testing.T) TestUser {
	t.Helper()
	if e.bankingAdmin != nil {
		return *e.bankingAdmin
	}
	admin := e.AddUser(t, "banking-admin", store.RoleAdmin)
	_, err := store.Mutate(context.Background(), e.Caller(t, admin, store.ScopeReadWrite), store.SetBankingCredentials,
		store.SetBankingCredentialsArgs{AppID: BankAppID, PrivateKeyPEM: string(e.BankKeyPEM)})
	if err != nil {
		t.Fatalf("configure banking: %v", err)
	}
	e.bankingAdmin = &admin
	return admin
}

func mustPKCS8(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal bank key: %v", err)
	}
	return der
}

func mustTokenIssuer(t *testing.T, clock *Clock) *credential.TokenIssuer {
	t.Helper()
	issuer, err := credential.NewTokenIssuer([]byte("0123456789abcdef0123456789abcdef"), jwtLifetime, clock.Now)
	if err != nil {
		t.Fatalf("token issuer: %v", err)
	}
	return issuer
}

func mustPasswordVerifier(t *testing.T) *credential.PasswordVerifier {
	t.Helper()
	verifier, err := credential.NewPasswordVerifier(4)
	if err != nil {
		t.Fatalf("password verifier: %v", err)
	}
	return verifier
}

var sealerKey = []byte("0123456789abcdef0123456789abcdef")

func mustSealer(t *testing.T) *secrets.Sealer {
	t.Helper()
	sealer, err := secrets.NewSealer(sealerKey)
	if err != nil {
		t.Fatalf("sealer: %v", err)
	}
	return sealer
}

func (e *Env) recordNotice(notice Notice) {
	e.noticeMu.Lock()
	defer e.noticeMu.Unlock()
	e.notices = append(e.notices, notice)
}

func (e *Env) Notices() []Notice {
	e.noticeMu.Lock()
	defer e.noticeMu.Unlock()
	return append([]Notice(nil), e.notices...)
}

func (e *Env) StartWorker(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = e.App.RunQueueWorker(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})
}

type TestUser struct {
	ID       golem.UUID
	Username string
}

func (e *Env) AddUser(t *testing.T, username string, role store.Role) TestUser {
	t.Helper()
	return e.addUser(t, username, role, "")
}

func (e *Env) AddUserWithEmail(t *testing.T, username string, role store.Role, email string) TestUser {
	t.Helper()
	return e.addUser(t, username, role, email)
}

func (e *Env) addUser(t *testing.T, username string, role store.Role, email string) TestUser {
	t.Helper()
	hash, err := e.Deps.Passwords.Hash(Password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	fields := []golem.CreateValue[store.User]{
		store.Users.Username.Create(username),
		store.Users.System().PasswordHash.Create(hash),
		store.Users.System().Role.Create(role),
	}
	if email != "" {
		fields = append(fields, store.Users.System().Email.Create(email))
	}
	row, err := e.System.Users.Create(context.Background(), store.Users.Create(fields...), store.Users.Select(store.Users.ID))
	if err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	id, _ := golem.Value(row, store.Users.ID).Get()
	return TestUser{ID: id, Username: username}
}

func (e *Env) Caller(t *testing.T, user TestUser, scope store.Scope) *store.Caller[store.Principal] {
	t.Helper()
	caller, err := e.App.ForPrincipal(context.Background(), store.InternalPrincipal(user.ID, scope))
	if err != nil {
		t.Fatalf("caller for %s: %v", user.Username, err)
	}
	return caller
}

func (e *Env) Anonymous(t *testing.T) *store.Caller[store.Principal] {
	t.Helper()
	caller, err := e.App.ForPrincipal(context.Background(), store.Principal{})
	if err != nil {
		t.Fatalf("anonymous caller: %v", err)
	}
	return caller
}

func pageKey(t testing.TB) [32]byte {
	t.Helper()
	key, err := secrets.PageContinuationKey(sealerKey)
	if err != nil {
		t.Fatalf("derive page continuation key: %v", err)
	}
	return key
}
