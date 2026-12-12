package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/merchants"
)

const payeeSearchesPerRun = 20

func searchPayeeDomains(ctx context.Context, system System[Principal], deps Dependencies, client *logodev.Client, userID golem.UUID, payees businessPayees) (providerRun, error) {
	now := deps.Now()
	due, err := searchDuePayees(ctx, system, userID, payees, now)
	if err != nil {
		return providerRun{}, err
	}
	var run providerRun
	for _, payee := range due[:min(len(due), payeeSearchesPerRun)] {
		domain, err := searchPayeeDomain(ctx, client, payee.identity.name)
		if err != nil {
			return run, err
		}
		if err := saveSearchOutcome(ctx, system, userID, payee.key, domain, now); err != nil {
			return run, err
		}
		run.identified = run.identified || domain != ""
	}
	run.pending = len(due) > payeeSearchesPerRun
	return run, nil
}

func searchDuePayees(ctx context.Context, system System[Principal], userID golem.UUID, payees businessPayees, now time.Time) (businessPayees, error) {
	identified, err := payees.identified(ctx, system, userID)
	if err != nil {
		return nil, err
	}
	var due businessPayees
	for _, payee := range identified {
		if payee.identity.domainSource == PayeeDomainNone && checkDue(payee.identity.searchCheckedAt, now, merchants.NoMatchRetryDelay) {
			due = append(due, payee)
		}
	}
	return due, nil
}

func searchPayeeDomain(ctx context.Context, client *logodev.Client, name string) (string, error) {
	query := merchants.SearchName(name)
	if query == "" {
		return "", nil
	}
	brands, err := client.Search(ctx, query)
	if rejectedTarget(err) {
		return "", nil
	}
	if err != nil {
		return "", classifyLogoDevError(err)
	}
	for _, brand := range brands {
		if !merchants.NamesBrand(name, brand.Name) {
			continue
		}
		if domain, err := merchants.NormalizeDomain(brand.Domain); err == nil {
			return domain, nil
		}
	}
	return "", nil
}

func saveSearchOutcome(ctx context.Context, system System[Principal], userID golem.UUID, payeeKey, domain string, now time.Time) error {
	changes := []golem.UpdateManyValue[PayeeIdentity]{PayeeIdentities.SearchCheckedAt.Set(now)}
	if domain != "" {
		changes = append(changes, PayeeIdentities.Domain.Set(domain), PayeeIdentities.DomainSource.Set(PayeeDomainSearch))
	}
	_, err := system.PayeeIdentities.UpdateMany(ctx,
		ownPayee(userID, payeeKey).And(PayeeIdentities.DomainSource.Eq(PayeeDomainNone)),
		PayeeIdentities.UpdateMany(changes[0], changes[1:]...),
	)
	return err
}
