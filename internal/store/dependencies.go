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
	ErrDependenciesNotInstalled     = errors.New("store dependencies are not installed")
	ErrDependenciesAlreadyInstalled = errors.New("store dependencies are already installed")
	ErrInviteCodesMissing           = errors.New("store dependencies need an invite code generator")
	ErrLoggerMissing                = errors.New("store dependencies need a logger")
	ErrPSURequirementsMissing       = errors.New("store dependencies need a PSU requirements cache")
	ErrBankListsMissing             = errors.New("store dependencies need a bank catalogue memory")
	ErrZoneMissing                  = errors.New("store dependencies need the application time zone")
	ErrSystemNotBound               = errors.New("store system is not bound")
	ErrSystemAlreadyBound           = errors.New("store system is already bound")
)

type SyncPayload struct {
	UserID        string      `json:"userId"`
	Trigger       SyncTrigger `json:"trigger"`
	BankSessionID string      `json:"bankSessionId,omitempty"`
}

type ReminderPayload struct {
	UserID     string       `json:"userId"`
	Kind       ReminderKind `json:"kind"`
	SubjectKey string       `json:"subjectKey"`
}

type InviteEmailPayload struct {
	InviteID   string `json:"inviteId"`
	SealedCode []byte `json:"sealedCode"`
}

type PayeeIdentifyPayload struct {
	UserID string `json:"userId"`
}

type RegroupPayload struct {
	UserID string `json:"userId"`
}

type NotifyPayload struct {
	Title   string `json:"title"`
	Message string `json:"message"`
}

type SyncPolicy struct {
	Interval          time.Duration
	ManualCooldown    time.Duration
	UnattendedPerDay  int
	ConsentWarnWindow time.Duration
}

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

type JobInspector interface {
	Inspect(ctx context.Context, id queue.JobID) (queue.Status, error)
}

var systemBinding struct {
	mu     sync.RWMutex
	system *System[Principal]
	jobs   JobInspector
}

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

func boundJobs() (JobInspector, error) {
	systemBinding.mu.RLock()
	defer systemBinding.mu.RUnlock()
	if systemBinding.jobs == nil {
		return nil, ErrSystemNotBound
	}
	return systemBinding.jobs, nil
}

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

func installed() (Dependencies, error) {
	installation.mu.RLock()
	defer installation.mu.RUnlock()
	if installation.deps == nil {
		return Dependencies{}, ErrDependenciesNotInstalled
	}
	return *installation.deps, nil
}

func (d Dependencies) BankClient(credentialRow golem.Row[BankingCredential]) (*enablebanking.Client, error) {
	return d.bankClient(credentialRow, d.Bank)
}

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

func (d Dependencies) SealBankKey(privateKeyPEM []byte) ([]byte, error) {
	return d.Sealer.Seal(privateKeyPEM, bankKeyOwner)
}

const inviteHashPurpose = "invite-code-hash"

func InviteHashKey(deps Dependencies) []byte {
	return deps.Sealer.DeriveKey(inviteHashPurpose)
}
