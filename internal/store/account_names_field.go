package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

type eventAccounts struct {
	account golem.UUID
	counter golem.Null[golem.UUID]
}

func LoadEventAccountNames(ctx context.Context, eventIDs []golem.UUID, _ AccountFieldArgs) (map[golem.UUID]string, error) {
	accounts, names, err := eventAccountNames(ctx, eventIDs)
	if err != nil {
		return nil, err
	}
	shown := make(map[golem.UUID]string, len(accounts))
	for eventID, held := range accounts {
		shown[eventID] = displayNameOf(names, held.account)
	}
	return shown, nil
}

func LoadEventCounterAccounts(ctx context.Context, eventIDs []golem.UUID, _ AccountFieldArgs) (map[golem.UUID]*AccountRef, error) {
	accounts, names, err := eventAccountNames(ctx, eventIDs)
	if err != nil {
		return nil, err
	}
	counters := make(map[golem.UUID]*AccountRef, len(accounts))
	for eventID, held := range accounts {
		if !held.counter.Valid {
			counters[eventID] = nil
			continue
		}
		counters[eventID] = &AccountRef{ID: held.counter.Value, Name: displayNameOf(names, held.counter.Value)}
	}
	return counters, nil
}

func LoadRecordAccountNames(ctx context.Context, recordIDs []golem.UUID, _ AccountFieldArgs) (map[golem.UUID]string, error) {
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	rows, err := system.Records.FindMany(ctx, Records.Where(Records.ID.In(recordIDs...)), Records.Select(Records.ID, Records.AccountID))
	if err != nil {
		return nil, err
	}
	accountOf := make(map[golem.UUID]golem.UUID, len(rows))
	for _, row := range rows {
		id, idOK := golem.Value(row, Records.ID).Get()
		account, accountOK := golem.Value(row, Records.AccountID).Get()
		if !idOK || !accountOK {
			return nil, errIncompleteRow
		}
		accountOf[id] = account
	}
	names, err := loadAccountNames(ctx, uniqueValues(accountOf))
	if err != nil {
		return nil, err
	}
	shown := make(map[golem.UUID]string, len(accountOf))
	for recordID, account := range accountOf {
		shown[recordID] = displayNameOf(names, account)
	}
	return shown, nil
}

func eventAccountNames(ctx context.Context, eventIDs []golem.UUID) (map[golem.UUID]eventAccounts, map[golem.UUID]AccountName, error) {
	system, err := boundSystem()
	if err != nil {
		return nil, nil, err
	}
	rows, err := system.Events.FindMany(ctx, Events.Where(Events.ID.In(eventIDs...)), Events.Select(Events.ID, Events.AccountID, Events.CounterAccountID))
	if err != nil {
		return nil, nil, err
	}
	accounts := make(map[golem.UUID]eventAccounts, len(rows))
	var accountIDs []golem.UUID
	for _, row := range rows {
		id, idOK := golem.Value(row, Events.ID).Get()
		account, accountOK := golem.Value(row, Events.AccountID).Get()
		counter := golem.Value(row, Events.CounterAccountID)
		if !idOK || !accountOK || !counter.IsSelected() {
			return nil, nil, errIncompleteRow
		}
		counterID, hasCounter := counter.Get()
		accounts[id] = eventAccounts{account: account, counter: golem.Null[golem.UUID]{Value: counterID, Valid: hasCounter}}
		accountIDs = append(accountIDs, account)
		if hasCounter {
			accountIDs = append(accountIDs, counterID)
		}
	}
	names, err := loadAccountNames(ctx, accountIDs)
	return accounts, names, err
}

func displayNameOf(names map[golem.UUID]AccountName, account golem.UUID) string {
	return names[account].DisplayName
}

func uniqueValues(byKey map[golem.UUID]golem.UUID) []golem.UUID {
	seen := make(map[golem.UUID]bool, len(byKey))
	var values []golem.UUID
	for _, value := range byKey {
		if !seen[value] {
			seen[value] = true
			values = append(values, value)
		}
	}
	return values
}
