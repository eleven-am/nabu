package store_test

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/credential"
	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/store"
)

func TestInstallRefusesDependenciesWithoutAnInviteCodeGenerator(t *testing.T) {
	release, err := store.Install(store.Dependencies{})

	if !errors.Is(err, store.ErrInviteCodesMissing) || release != nil {
		t.Fatalf("Install = %v, %v; want ErrInviteCodesMissing", release != nil, err)
	}
}

func TestInstallRefusesDependenciesWithoutALogger(t *testing.T) {
	release, err := store.Install(store.Dependencies{InviteCodes: credential.NewInviteCode})

	if !errors.Is(err, store.ErrLoggerMissing) || release != nil {
		t.Fatalf("Install = %v, %v; want ErrLoggerMissing", release != nil, err)
	}
}

func TestInstallRefusesDependenciesWithoutABankCatalogueMemory(t *testing.T) {
	release, err := store.Install(store.Dependencies{InviteCodes: credential.NewInviteCode, Log: slog.New(slog.DiscardHandler), PSURequirements: enablebanking.NewPSURequirements(time.Hour)})

	if !errors.Is(err, store.ErrBankListsMissing) || release != nil {
		t.Fatalf("Install = %v, %v; want ErrBankListsMissing", release != nil, err)
	}
}

func TestInstallRefusesDependenciesWithoutAPSURequirementsCache(t *testing.T) {
	release, err := store.Install(store.Dependencies{InviteCodes: credential.NewInviteCode, Log: slog.New(slog.DiscardHandler)})

	if !errors.Is(err, store.ErrPSURequirementsMissing) || release != nil {
		t.Fatalf("Install = %v, %v; want ErrPSURequirementsMissing", release != nil, err)
	}
}

func TestInstallRefusesDependenciesWithoutAnApplicationZone(t *testing.T) {
	release, err := store.Install(store.Dependencies{InviteCodes: credential.NewInviteCode, Log: slog.New(slog.DiscardHandler), PSURequirements: enablebanking.NewPSURequirements(time.Hour), BankLists: enablebanking.NewBankCatalogue(time.Hour)})

	if !errors.Is(err, store.ErrZoneMissing) || release != nil {
		t.Fatalf("Install = %v, %v; want ErrZoneMissing", release != nil, err)
	}
}
