package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/merchants"
)

const payeeSearchesPerRun = 20

// searchPayeeDomains looks up a website for the user's business payees that do not have one. A payee
// is due when it has an identity with no website and was never searched or last searched more than the
// no-match delay ago. At most 20 due payees are searched per run, each by its display name with the
// logo provider; the outcome of each search is saved at once. It stops at the first failure and
// returns the progress made. The run is identified when some search found a domain and pending when
// more than 20 were due.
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

// searchDuePayees returns the payees that have an identity, no website and a search that is due at
// now.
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

// searchPayeeDomain searches the logo provider for the payee's name and returns the normalised domain
// of the first brand whose name matches it. It returns an empty text when the name has nothing to
// search for, when the provider refuses the query, or when no brand matches. Other failures are
// returned, terminal when the provider will not accept a retry.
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

// saveSearchOutcome stamps the payee's identity with the time of the search. When a domain was found
// it also stores it with the search as its source, but only while the identity still has no website.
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
