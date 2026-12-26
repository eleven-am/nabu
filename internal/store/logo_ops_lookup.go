package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
	"golang.org/x/sync/singleflight"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/merchants"
)

const logoRefreshDelay = merchants.NoMatchRetryDelay

// logoImageRefreshes makes concurrent refreshes of the same domain share one provider call.
var logoImageRefreshes singleflight.Group

// logoImageState is what is stored about a domain's logo: its status, the ETag of the image and the
// time before which it is not fetched again.
type logoImageState struct {
	status     LogoStatus
	etag       string
	retryAfter time.Time
}

// logoImageOutcome is the result of fetching a logo: the image and its type and ETag when found, an
// unchanged flag when the stored image is still current, and when it was fetched and may next be.
type logoImageOutcome struct {
	domain      string
	found       bool
	unchanged   bool
	image       []byte
	contentType string
	etag        string
	fetchedAt   time.Time
	retryAfter  time.Time
}

// openLogoClient builds the logo provider client from the key sealed in the logo settings. It returns
// no client and false when there are no settings or no key is configured. An unsealing failure or a
// client that cannot be built is a terminal error.
func openLogoClient(ctx context.Context, system System[Principal], deps Dependencies) (*logodev.Client, bool, error) {
	row, found, err := system.LogoSettingses.FindFirst(ctx, LogoSettingses.Select(LogoSettingses.SealedAPIKey))
	if err != nil || !found {
		return nil, false, err
	}
	sealed, ok := golem.Value(row, LogoSettingses.SealedAPIKey).Get()
	if !ok {
		return nil, false, errIncompleteRow
	}
	key, configured, err := openSettingsKey(deps, sealed, logoKeyOwner)
	if err != nil || !configured {
		return nil, false, err
	}
	client, err := logodev.NewClient(deps.LogoDev, key)
	if err != nil {
		return nil, false, queue.Terminal(err)
	}
	return client, true, nil
}

// logoImageStates reads the stored state of the given domains, indexed by domain. A domain with no
// stored row is absent. It returns nothing for an empty list and fails on a storage error or a missing
// column.
func logoImageStates(ctx context.Context, system System[Principal], domains []string) (map[string]logoImageState, error) {
	if len(domains) == 0 {
		return nil, nil
	}
	rows, err := system.LogoImages.FindMany(ctx,
		LogoImages.Where(LogoImages.Domain.Compare(golem.DefaultComparison()).In(domains...)),
		LogoImages.Select(LogoImages.Domain, LogoImages.Status, LogoImages.ETag, LogoImages.RetryAfter),
	)
	if err != nil {
		return nil, err
	}
	states := make(map[string]logoImageState, len(rows))
	for _, row := range rows {
		domain, domainOK := golem.Value(row, LogoImages.Domain).Get()
		status, statusOK := golem.Value(row, LogoImages.Status).Get()
		etag, etagOK := golem.Value(row, LogoImages.ETag).Get()
		retryAfter, retryOK := golem.Value(row, LogoImages.RetryAfter).Get()
		if !domainOK || !statusOK || !etagOK || !retryOK {
			return nil, errIncompleteRow
		}
		states[domain] = logoImageState{status: status, etag: etag, retryAfter: retryAfter}
	}
	return states, nil
}

// refreshLogoImage refreshes the logo of one domain if it is due, sharing the work between concurrent
// callers for the same domain. See refreshDueLogoImage.
func refreshLogoImage(ctx context.Context, system System[Principal], client *logodev.Client, domain string, clock func() time.Time) error {
	_, err, _ := logoImageRefreshes.Do(domain, func() (any, error) {
		return nil, refreshDueLogoImage(ctx, system, client, domain, clock)
	})
	return err
}

// refreshDueLogoImage does nothing while the domain's stored retry time is in the future. Otherwise it
// fetches the logo. If the provider is still indexing the domain, only the retry time is pushed back
// by the provider's delay. If the stored image is unchanged, only the retry time moves forward by the
// refresh delay. Otherwise the outcome, a logo or a no-logo result, is stored. Any other fetch failure
// is returned and nothing is stored.
func refreshDueLogoImage(ctx context.Context, system System[Principal], client *logodev.Client, domain string, clock func() time.Time) error {
	states, err := logoImageStates(ctx, system, []string{domain})
	if err != nil {
		return err
	}
	current, known := states[domain]
	if known && current.retryAfter.After(clock()) {
		return nil
	}
	outcome, err := fetchLogoImage(ctx, client, domain, current, clock)
	var indexing *logodev.NotReadyError
	if errors.As(err, &indexing) {
		fetchedAt := clock()
		return deferLogoImage(ctx, system, domain, fetchedAt, fetchedAt.Add(indexing.RetryAfter))
	}
	if err != nil {
		return err
	}
	if outcome.unchanged {
		return deferLogoImage(ctx, system, domain, outcome.fetchedAt, outcome.retryAfter)
	}
	return storeLogoImage(ctx, system, outcome)
}

// fetchLogoImage looks up the domain's logo revision and downloads the image when it differs from the
// stored one. A domain the provider has no logo for, or refuses, gives a no-logo outcome. A stored
// found image with the same ETag gives an unchanged outcome and no download. Other failures are
// returned, terminal when the provider will not accept a retry.
func fetchLogoImage(ctx context.Context, client *logodev.Client, domain string, current logoImageState, clock func() time.Time) (logoImageOutcome, error) {
	revision, err := client.Lookup(ctx, domain)
	if errors.Is(err, logodev.ErrNoLogo) || rejectedTarget(err) {
		return missingLogoImage(domain, clock()), nil
	}
	if err != nil {
		return logoImageOutcome{}, classifyLogoDevError(err)
	}
	if current.status == LogoFound && revision.ETag == current.etag {
		fetchedAt := clock()
		return logoImageOutcome{unchanged: true, fetchedAt: fetchedAt, retryAfter: fetchedAt.Add(logoRefreshDelay)}, nil
	}
	image, err := client.Download(ctx, revision)
	if errors.Is(err, logodev.ErrNoLogo) || rejectedTarget(err) {
		return missingLogoImage(domain, clock()), nil
	}
	if err != nil {
		return logoImageOutcome{}, classifyLogoDevError(err)
	}
	return foundLogoImage(domain, revision, image, clock()), nil
}

// rejectedTarget reports whether the provider refused this particular domain, that is, a non-retryable
// API error that is not a rejected key.
func rejectedTarget(err error) bool {
	var failure *logodev.APIError
	return errors.As(err, &failure) && !failure.Retryable() && !failure.KeyRejected()
}

// classifyLogoDevError makes a non-retryable provider error terminal so the job is not retried, and
// returns any other error unchanged.
func classifyLogoDevError(err error) error {
	var failure *logodev.APIError
	if errors.As(err, &failure) && !failure.Retryable() {
		return queue.Terminal(err)
	}
	return err
}

// foundLogoImage is the outcome for a downloaded logo, due for a refresh after the refresh delay.
func foundLogoImage(domain string, revision logodev.Revision, image logodev.Image, now time.Time) logoImageOutcome {
	return logoImageOutcome{
		domain:      domain,
		found:       true,
		image:       image.Bytes,
		contentType: image.ContentType,
		etag:        revision.ETag,
		fetchedAt:   now,
		retryAfter:  now.Add(logoRefreshDelay),
	}
}

// missingLogoImage is the outcome for a domain with no logo: an empty image, retried after the no-
// match delay.
func missingLogoImage(domain string, now time.Time) logoImageOutcome {
	return logoImageOutcome{domain: domain, image: []byte{}, fetchedAt: now, retryAfter: merchants.NoMatchRetryAt(now)}
}

// status is found for an outcome with an image and none otherwise.
func (o logoImageOutcome) status() LogoStatus {
	if o.found {
		return LogoFound
	}
	return LogoNone
}

// storeLogoImage writes the outcome to the domain's row, creating the row or replacing its image,
// type, ETag, status and times.
func storeLogoImage(ctx context.Context, system System[Principal], outcome logoImageOutcome) error {
	_, err := system.LogoImages.Upsert(ctx, LogoImages.ByDomain.Value(outcome.domain),
		LogoImages.Create(
			LogoImages.Domain.Create(outcome.domain),
			LogoImages.Status.Create(outcome.status()),
			LogoImages.Image.Create(outcome.image),
			LogoImages.ContentType.Create(outcome.contentType),
			LogoImages.ETag.Create(outcome.etag),
			LogoImages.FetchedAt.Create(outcome.fetchedAt),
			LogoImages.RetryAfter.Create(outcome.retryAfter),
		),
		LogoImages.Update(
			LogoImages.Status.Set(outcome.status()),
			LogoImages.Image.Set(outcome.image),
			LogoImages.ContentType.Set(outcome.contentType),
			LogoImages.ETag.Set(outcome.etag),
			LogoImages.FetchedAt.Set(outcome.fetchedAt),
			LogoImages.RetryAfter.Set(outcome.retryAfter),
		),
	)
	return err
}

// deferLogoImage pushes back the time the domain is next fetched. A domain with no row gets a no-logo
// row with an empty image; an existing row, and any image it holds, keeps everything but its retry
// time.
func deferLogoImage(ctx context.Context, system System[Principal], domain string, now, retryAt time.Time) error {
	_, err := system.LogoImages.Upsert(ctx, LogoImages.ByDomain.Value(domain),
		LogoImages.Create(
			LogoImages.Domain.Create(domain),
			LogoImages.Status.Create(LogoNone),
			LogoImages.Image.Create([]byte{}),
			LogoImages.ContentType.Create(""),
			LogoImages.ETag.Create(""),
			LogoImages.FetchedAt.Create(now),
			LogoImages.RetryAfter.Create(retryAt),
		),
		LogoImages.Update(LogoImages.RetryAfter.Set(retryAt)),
	)
	return err
}

const (
	payeeLogoFetchesPerRun = 20
	logoFailureRetryDelay  = 15 * time.Minute
)

// refreshPayeeLogoImages refreshes the logos of the websites of the user's payees. The domains with no
// stored row, or whose retry time has passed, are due; at most 20 of them are refreshed per run. A
// failed domain is deferred for 15 minutes and the failures are returned together, except that a
// rejected provider key ends the run at once. The boolean is true when due domains remain for a later
// run.
func refreshPayeeLogoImages(ctx context.Context, system System[Principal], deps Dependencies, client *logodev.Client, userID golem.UUID) (bool, error) {
	now := deps.Now()
	domains, err := payeeDomains(ctx, system, userID)
	if err != nil {
		return false, err
	}
	states, err := logoImageStates(ctx, system, domains)
	if err != nil {
		return false, err
	}
	var due []string
	for _, domain := range domains {
		if state, known := states[domain]; !known || !state.retryAfter.After(now) {
			due = append(due, domain)
		}
	}
	var failures []error
	for _, domain := range due[:min(len(due), payeeLogoFetchesPerRun)] {
		err := refreshLogoImage(ctx, system, client, domain, deps.Now)
		if err == nil {
			continue
		}
		failures = append(failures, err)
		if providerKeyRejected(err) {
			return false, errors.Join(failures...)
		}
		failedAt := deps.Now()
		if err := deferLogoImage(ctx, system, domain, failedAt, failedAt.Add(logoFailureRetryDelay)); err != nil {
			return false, errors.Join(append(failures, err)...)
		}
	}
	return len(due) > payeeLogoFetchesPerRun, errors.Join(failures...)
}

// payeeDomains returns the user's payee websites, without blanks or duplicates, sorted.
func payeeDomains(ctx context.Context, system System[Principal], userID golem.UUID) ([]string, error) {
	identities, err := payeeIdentitiesOf(ctx, system.PayeeIdentities, userID, nil)
	if err != nil {
		return nil, err
	}
	var domains []string
	for _, identity := range identities {
		if identity.domain != "" {
			domains = append(domains, identity.domain)
		}
	}
	slices.Sort(domains)
	return slices.Compact(domains), nil
}
