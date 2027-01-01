package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/secrets"
)

var (
	// ErrDependenciesNotInstalled is returned by operations that need the
	// dependencies before Install has run.
	ErrDependenciesNotInstalled = errors.New("store dependencies are not installed")
	// ErrDependenciesAlreadyInstalled is returned by Install when dependencies are
	// already installed and not released.
	ErrDependenciesAlreadyInstalled = errors.New("store dependencies are already installed")
	// ErrInviteCodesMissing is returned by Install when Dependencies has no invite
	// code generator.
	ErrInviteCodesMissing = errors.New("store dependencies need an invite code generator")
	// ErrLoggerMissing is returned by Install when Dependencies has no logger.
	ErrLoggerMissing = errors.New("store dependencies need a logger")
	// ErrPSURequirementsMissing is returned by Install when Dependencies has no PSU
	// requirements cache.
	ErrPSURequirementsMissing = errors.New("store dependencies need a PSU requirements cache")
	// ErrBankListsMissing is returned by Install when Dependencies has no bank
	// catalogue memory.
	ErrBankListsMissing = errors.New("store dependencies need a bank catalogue memory")
	// ErrZoneMissing is returned by Install when Dependencies has no application time
	// zone.
	ErrZoneMissing = errors.New("store dependencies need the application time zone")
	// ErrSystemNotBound is returned by operations that need the bound system before
	// BindSystem has run.
	ErrSystemNotBound = errors.New("store system is not bound")
	// ErrSystemAlreadyBound is returned by BindSystem when a system is already bound
	// and not released.
	ErrSystemAlreadyBound = errors.New("store system is already bound")
)

// SyncPayload is the queued job that syncs a user's bank data: the user, what
// triggered it and, optionally, the one bank session to sync.
type SyncPayload struct {
	UserID        string      `json:"userId"`
	Trigger       SyncTrigger `json:"trigger"`
	BankSessionID string      `json:"bankSessionId,omitempty"`
}

// ReminderPayload is the queued job that sends one reminder to a user: its kind
// and the key of the subject it is about.
type ReminderPayload struct {
	UserID     string       `json:"userId"`
	Kind       ReminderKind `json:"kind"`
	SubjectKey string       `json:"subjectKey"`
}

// InviteEmailPayload is the queued job that emails an invite: the invite and its
// sealed code.
type InviteEmailPayload struct {
	InviteID   string `json:"inviteId"`
	SealedCode []byte `json:"sealedCode"`
}

// PayeeIdentifyPayload is the queued job that identifies the payees of one user.
type PayeeIdentifyPayload struct {
	UserID string `json:"userId"`
}

// RegroupPayload is the queued job that regroups the ledger of one user.
type RegroupPayload struct {
	UserID   string `json:"userId"`
	Revision int64  `json:"revision,omitempty"`
}

// NotifyPayload is the queued job that sends a notification with a title and a
// message.
type NotifyPayload struct {
	Title   string `json:"title"`
	Message string `json:"message"`
}

// SyncPolicy holds the timing rules of bank syncs: the interval between syncs, the
// cooldown after a manual sync, the unattended syncs allowed per day and how long
// before a bank consent ends the user is warned.
type SyncPolicy struct {
	Interval          time.Duration
	ManualCooldown    time.Duration
	UnattendedPerDay  int
	ConsentWarnWindow time.Duration
}

// Dependencies is everything the store's operations need from outside the
// database: credential and sealing services, bank, logo and descriptor service
// configuration, queues, the clock, the application time zone, the sync policy
// and the logger. Install makes one value available to all operations.
type Dependencies struct {
	Tokens           *credential.TokenIssuer
	Passwords        *credential.PasswordVerifier
	Sealer           *secrets.Sealer
	InviteCodes      func(key []byte) (credential.InviteCode, error)
	Bank             enablebanking.Config
	BankCatalogue    enablebanking.Config
	PSURequirements  *enablebanking.PSURequirements
	BankLists        *enablebanking.BankCatalogue
	LogoDev          logodev.Config
	Descriptor       descriptorapi.Config
	Endpoints        config.Endpoints
	Auth             config.Auth
	SyncJob          queue.Type[SyncPayload]
	BankSyncJob      queue.Type[SyncPayload]
	NotifyJob        queue.Type[NotifyPayload]
	ReminderJob      queue.Type[ReminderPayload]
	PayeeIdentifyJob queue.Type[PayeeIdentifyPayload]
	InviteEmailJob   queue.Type[InviteEmailPayload]
	RegroupJob       queue.Type[RegroupPayload]
	MCPBankJob       queue.Type[MCPBankPayload]
	Notifications    bool
	Now              func() time.Time
	Zone             *time.Location
	Policy           SyncPolicy
	Log              *slog.Logger
}

var installation struct {
	mu   sync.RWMutex
	deps *Dependencies
}

// JobInspector reports the status of a queued job by ID.
type JobInspector interface {
	Inspect(ctx context.Context, id queue.JobID) (queue.Status, error)
}

var systemBinding struct {
	mu     sync.RWMutex
	system *System[Principal]
	jobs   JobInspector
}

// Install makes deps the dependencies every operation uses. It returns
// ErrInviteCodesMissing, ErrLoggerMissing, ErrPSURequirementsMissing,
// ErrBankListsMissing or ErrZoneMissing for a missing required field, and
// ErrDependenciesAlreadyInstalled when they are already installed. The release
// function removes them again.
func Install(deps Dependencies) (release func(), err error) {
	if deps.InviteCodes == nil {
		return nil, ErrInviteCodesMissing
	}
	if deps.Log == nil {
		return nil, ErrLoggerMissing
	}
	if deps.PSURequirements == nil {
		return nil, ErrPSURequirementsMissing
	}
	if deps.BankLists == nil {
		return nil, ErrBankListsMissing
	}
	if deps.Zone == nil {
		return nil, ErrZoneMissing
	}
	installation.mu.Lock()
	defer installation.mu.Unlock()
	if installation.deps != nil {
		return nil, ErrDependenciesAlreadyInstalled
	}
	installation.deps = &deps
	return uninstall, nil
}

// BindSystem binds the system access and the job inspector that operations use
// to work beyond the caller's scope. It returns ErrSystemAlreadyBound when one
// is bound. The release function unbinds them.
func BindSystem(system System[Principal], jobs JobInspector) (release func(), err error) {
	systemBinding.mu.Lock()
	defer systemBinding.mu.Unlock()
	if systemBinding.system != nil {
		return nil, ErrSystemAlreadyBound
	}
	systemBinding.system = &system
	systemBinding.jobs = jobs
	return unbindSystem, nil
}

func unbindSystem() {
	systemBinding.mu.Lock()
	defer systemBinding.mu.Unlock()
	systemBinding.system = nil
	systemBinding.jobs = nil
}

// boundJobs returns the bound job inspector, or ErrSystemNotBound.
func boundJobs() (JobInspector, error) {
	systemBinding.mu.RLock()
	defer systemBinding.mu.RUnlock()
	if systemBinding.jobs == nil {
		return nil, ErrSystemNotBound
	}
	return systemBinding.jobs, nil
}

// boundSystem returns the bound system access, or ErrSystemNotBound.
func boundSystem() (System[Principal], error) {
	systemBinding.mu.RLock()
	defer systemBinding.mu.RUnlock()
	if systemBinding.system == nil {
		return System[Principal]{}, ErrSystemNotBound
	}
	return *systemBinding.system, nil
}

func uninstall() {
	installation.mu.Lock()
	defer installation.mu.Unlock()
	installation.deps = nil
}

// installed returns the installed dependencies, or ErrDependenciesNotInstalled.
func installed() (Dependencies, error) {
	installation.mu.RLock()
	defer installation.mu.RUnlock()
	if installation.deps == nil {
		return Dependencies{}, ErrDependenciesNotInstalled
	}
	return *installation.deps, nil
}

// BankClient builds the bank service client from a stored banking credential row
// that carries the app ID and the sealed key. It fails when the row lacks either,
// the key cannot be opened or parsed, or the client rejects its configuration.
func (d Dependencies) BankClient(credentialRow golem.Row[BankingCredential]) (*enablebanking.Client, error) {
	return d.bankClient(credentialRow, d.Bank)
}

// BankCatalogueClient is BankClient for the bank catalogue endpoint, using the
// catalogue configuration and falling back to the bank configuration when the
// catalogue has no base URL.
func (d Dependencies) BankCatalogueClient(credentialRow golem.Row[BankingCredential]) (*enablebanking.Client, error) {
	config := d.BankCatalogue
	if config.BaseURL == "" {
		config = d.Bank
	}
	return d.bankClient(credentialRow, config)
}

func (d Dependencies) bankClient(credentialRow golem.Row[BankingCredential], config enablebanking.Config) (*enablebanking.Client, error) {
	appID, ok := golem.Value(credentialRow, BankingCredentials.AppID).Get()
	if !ok {
		return nil, errors.New("banking credential row does not carry its app id")
	}
	sealed, ok := golem.Value(credentialRow, BankingCredentials.SealedPrivateKey).Get()
	if !ok {
		return nil, errors.New("banking credential row does not carry its sealed key")
	}
	pemBytes, err := d.Sealer.Open(sealed, bankKeyOwner)
	if err != nil {
		return nil, fmt.Errorf("open banking private key: %w", err)
	}
	key, err := enablebanking.ParsePrivateKey(pemBytes)
	if err != nil {
		return nil, err
	}
	return enablebanking.NewClient(config, appID, key)
}

// SealBankKey seals a banking private key for storage. Only BankClient can open
// it again.
func (d Dependencies) SealBankKey(privateKeyPEM []byte) ([]byte, error) {
	return d.Sealer.Seal(privateKeyPEM, bankKeyOwner)
}

const inviteHashPurpose = "invite-code-hash"

// InviteHashKey returns the key used to hash invite codes, derived from the
// installed sealer.
func InviteHashKey(deps Dependencies) []byte {
	return deps.Sealer.DeriveKey(inviteHashPurpose)
}
