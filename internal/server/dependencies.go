package server

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	passwordCost          = 12
	manualSyncCooldown    = 15 * time.Minute
	unattendedSyncsPerDay = 4
	psuRequirementsFresh  = 24 * time.Hour
	bankListsFresh        = 24 * time.Hour
)

func newDependencies(cfg config.Config, jobs jobTypes, log *slog.Logger) (store.Dependencies, error) {
	sessionKey, err := secrets.SessionSigningKey(cfg.SecretKey)
	if err != nil {
		return store.Dependencies{}, fmt.Errorf("derive session signing key: %w", err)
	}
	tokens, err := credential.NewTokenIssuer(sessionKey, cfg.JWTExpiry, time.Now)
	if err != nil {
		return store.Dependencies{}, fmt.Errorf("create token issuer: %w", err)
	}
	passwords, err := credential.NewPasswordVerifier(passwordCost)
	if err != nil {
		return store.Dependencies{}, fmt.Errorf("create password verifier: %w", err)
	}
	sealer, err := secrets.NewSealer(cfg.SecretKey)
	if err != nil {
		return store.Dependencies{}, fmt.Errorf("create sealer: %w", err)
	}
	return store.Dependencies{
		Log:              log,
		Tokens:           tokens,
		Passwords:        passwords,
		Sealer:           sealer,
		InviteCodes:      credential.NewInviteCode,
		Bank:             enablebanking.Config{BaseURL: cfg.EnableBankingBaseURL},
		BankCatalogue:    enablebanking.Config{BaseURL: cfg.EnableBankingCatalogueBaseURL},
		PSURequirements:  enablebanking.NewPSURequirements(psuRequirementsFresh),
		BankLists:        enablebanking.NewBankCatalogue(bankListsFresh),
		Endpoints:        cfg.Endpoints,
		Auth:             cfg.Auth,
		LogoDev:          logodev.DefaultConfig(),
		Descriptor:       descriptorapi.DefaultConfig(),
		SyncJob:          jobs.sync,
		BankSyncJob:      jobs.bankSync,
		NotifyJob:        jobs.notify,
		ReminderJob:      jobs.reminder,
		InviteEmailJob:   jobs.inviteEmail,
		PayeeIdentifyJob: jobs.payeeIdentify,
		RegroupJob:       jobs.regroup,
		MCPBankJob:       jobs.mcpBank,
		Notifications:    cfg.NotificationsEnabled(),
		Now:              time.Now,
		Zone:             cfg.Zone,
		Policy: store.SyncPolicy{
			Interval:          cfg.SyncInterval,
			ManualCooldown:    manualSyncCooldown,
			UnattendedPerDay:  unattendedSyncsPerDay,
			ConsentWarnWindow: cfg.ConsentWarnWindow,
		},
	}, nil
}
