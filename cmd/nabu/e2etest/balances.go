package e2etest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/events"
	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/provider/sqlite"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	balanceHistoryDays = 90
	closingBalanceType = "CLBD"
)

var seedPageKey = [32]byte{1}

func seedBalanceHistoryForDevelopment(ctx context.Context, databasePath string, now time.Time, history *demoHistory) (err error) {
	database, err := sqlite.Open(ctx, sqlite.Config{DataSourceName: "file:" + databasePath})
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { err = errors.Join(err, database.Close()) }()
	transport, err := events.NewMemoryTransport(events.MemoryLimits{})
	if err != nil {
		return fmt.Errorf("create event transport: %w", err)
	}
	var app *store.App[store.Principal]
	app, err = store.Open(ctx, store.WithEventDependencyEvidence(store.Config[store.Principal]{
		Database:            database,
		Pages:               store.NewPageConfig(seedPageKey),
		EventTransport:      transport,
		ReportEventOperator: func(context.Context, events.OperatorAuditRecord) {},
		ResolvePrincipal: func(ctx context.Context, principal store.Principal) (store.Actor, error) {
			return store.ResolveActor(ctx, app.System(), principal)
		},
	}))
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	accounts, err := app.System().Accounts.FindMany(ctx,
		store.Accounts.Select(store.Accounts.ID, store.Accounts.UserID, store.Accounts.ExternalID, store.Accounts.Currency))
	if err != nil {
		return fmt.Errorf("list accounts: %w", err)
	}
	for _, account := range accounts {
		if err = writeBalanceHistory(ctx, app.System(), account, now, history); err != nil {
			return err
		}
	}
	return nil
}

func writeBalanceHistory(ctx context.Context, system store.System[store.Principal], account golem.Row[store.Account], now time.Time, history *demoHistory) error {
	id, _ := golem.Value(account, store.Accounts.ID).Get()
	userID, _ := golem.Value(account, store.Accounts.UserID).Get()
	externalID, _ := golem.Value(account, store.Accounts.ExternalID).Get()
	currency, _ := golem.Value(account, store.Accounts.Currency).Get()
	source, known := history.ledgerOf(externalID)
	if !known || source == history.legacy {
		return nil
	}
	for daysAgo := 1; daysAgo <= balanceHistoryDays; daysAgo++ {
		day := now.AddDate(0, 0, -daysAgo)
		asOf, err := golem.DateFromTime(day)
		if err != nil {
			return err
		}
		amount, err := golem.NewDecimal(int64(source.balanceAtEndOf(day)), 2)
		if err != nil {
			return err
		}
		_, err = system.Balances.Upsert(ctx,
			store.Balances.AccountID_BalanceType_AsOf.Value(id, closingBalanceType, asOf),
			store.Balances.Create(
				store.Balances.UserID.Create(userID),
				store.Balances.AccountID.Create(id),
				store.Balances.BalanceType.Create(closingBalanceType),
				store.Balances.AsOf.Create(asOf),
				store.Balances.Amount.Create(amount),
				store.Balances.Currency.Create(currency),
				store.Balances.FetchedAt.Create(now),
			),
			store.Balances.Update(store.Balances.Amount.Set(amount)),
		)
		if err != nil {
			return fmt.Errorf("write balance %d days ago: %w", daysAgo, err)
		}
	}
	return nil
}
