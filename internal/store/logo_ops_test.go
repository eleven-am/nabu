package store_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/merchants"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const logoSettleTimeout = 2 * time.Minute

func awaitLogoCondition(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(logoSettleTimeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %s", description, logoSettleTimeout)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func runLogoJobs(t *testing.T, f *logoFixture, user storetest.TestUser, count int) {
	t.Helper()
	for range count {
		if err := f.runLookup(user); err != nil {
			t.Fatalf("logo lookup job: %v", err)
		}
	}
}

func logoRefusalOf(t *testing.T, err error) *golem.Error {
	t.Helper()
	var failure *golem.Error
	if !errors.As(err, &failure) {
		t.Fatalf("error %v is not a golem error", err)
	}
	return failure
}

func TestIdentificationWithoutALogoKeyNeverCallsLogoDev(t *testing.T) {
	f := newLogoFixture(t)
	f.fake.autoMatch = true
	f.addMerchants(t, f.alice, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup without a key: %v", err)
	}
	if searches, images := f.fake.callCounts(); searches != 0 || images != 0 {
		t.Fatalf("logo.dev was called %d searches and %d images without a key", searches, images)
	}
	if count := f.imageCount(t); count != 0 {
		t.Fatalf("%d logo images stored without a key", count)
	}
}

func TestLogoSearchSavesTheMatchedDomainOnTheIdentityAndFetchesItsImage(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	identity, found := f.identityOf(t, f.alice, "netflix")
	if !found || identity.domain != "netflix.com" || identity.domainSource != store.PayeeDomainSearch || !identity.searchCheckedAt.Valid {
		t.Fatalf("identity = %+v, found %t", identity, found)
	}
	image, found := f.imageOf(t, "netflix.com")
	if !found || image.status != store.LogoFound || string(image.image) != "png:netflix.com" || image.contentType != "image/png" || image.etag != "etag:netflix.com" {
		t.Fatalf("stored image = %+v, found %t", image, found)
	}
}

func TestConcurrentLogoJobsShareTheSameDomainFetch(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	const domain = "example.com"
	f.fake.brands["example"] = []logodev.Brand{{Name: "Example", Domain: domain}}
	f.fake.brands["example shop"] = []logodev.Brand{{Name: "Example", Domain: domain}}
	f.fake.withLogo[domain] = true
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	secondSearch := make(chan struct{})
	f.fake.imageStart[domain] = started
	f.fake.imageWait[domain] = release
	f.fake.searchStart["example shop"] = secondSearch
	f.addMerchantNamed(t, f.alice, "example", "Example")
	f.addMerchantNamed(t, f.admin, "exampleshop", "Example Shop")
	results := make(chan error, 2)
	go func() { results <- f.runLookup(f.alice) }()
	select {
	case <-started:
	case <-time.After(logoSettleTimeout):
		close(release)
		t.Fatal("first logo image request never started")
	}
	go func() { results <- f.runLookup(f.admin) }()
	select {
	case <-secondSearch:
	case <-time.After(logoSettleTimeout):
		close(release)
		t.Fatal("second logo discovery never started")
	}
	select {
	case <-started:
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	for range 2 {
		if err := <-results; err != nil {
			t.Errorf("logo lookup: %v", err)
		}
	}
	if _, calls := f.fake.callCounts(); calls != 1 || f.fake.downloadCount() != 1 {
		t.Fatalf("got %d image lookups and %d downloads, want one shared fetch", calls, f.fake.downloadCount())
	}
}

func TestLogoSearchUsesThePayeeDisplayName(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["openai ireland"] = []logodev.Brand{{Name: "OpenAI", Domain: "openai.com"}}
	f.fake.withLogo["openai.com"] = true
	f.addMerchantNamed(t, f.alice, "openaiireland", "OpenAI Ireland Limited")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if searched := f.fake.searchedFor(); len(searched) != 1 || searched[0] != "openai ireland" {
		t.Fatalf("searched for %v, want the payee name without its company form", searched)
	}
	if identity, found := f.identityOf(t, f.alice, "openaiireland"); !found || identity.domain != "openai.com" {
		t.Fatalf("identity = %+v, found %t", identity, found)
	}
}

func TestLogoSearchUsesTheFirstBrandNamedByThePayee(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["lidl"] = []logodev.Brand{
		{Name: "Aldi", Domain: "aldi.com"},
		{Name: "Lidl", Domain: "lidl.com"},
	}
	f.fake.withLogo["lidl.com"] = true
	f.addMerchants(t, f.alice, "lidl")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if identity, found := f.identityOf(t, f.alice, "lidl"); !found || identity.domain != "lidl.com" {
		t.Fatalf("identity = %+v, found %t", identity, found)
	}
}

func TestLogoSearchAcceptsOnlyABrandMadeOfTheNamesLeadingWholeWords(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["edf clients particuliers"] = []logodev.Brand{{Name: "EDF", Domain: "edf.fr"}}
	f.fake.brands["royal canin"] = []logodev.Brand{{Name: "Roy", Domain: "roy.example"}}
	f.addMerchantNamed(t, f.alice, "edfclientsparticuliers", "EDF clients particuliers")
	f.addMerchantNamed(t, f.alice, "royalcanin", "Royal Canin")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if identity, _ := f.identityOf(t, f.alice, "edfclientsparticuliers"); identity.domain != "edf.fr" {
		t.Fatalf("EDF identity = %+v, want the brand named by its first word", identity)
	}
	if identity, _ := f.identityOf(t, f.alice, "royalcanin"); identity.domain != "" || !identity.searchCheckedAt.Valid {
		t.Fatalf("Royal Canin identity = %+v, want a checked identity without a domain", identity)
	}
}

func TestPayeesSharingADomainFetchItsImageOnce(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix")
	f.addMerchants(t, f.admin, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("first lookup: %v", err)
	}
	f.env.Clock.Advance(7 * 24 * time.Hour)
	for _, user := range []storetest.TestUser{f.alice, f.admin, f.alice} {
		if err := f.runLookup(user); err != nil {
			t.Fatalf("lookup for %s: %v", user.Username, err)
		}
	}
	if searches, images := f.fake.callCounts(); searches != 2 || images != 1 {
		t.Fatalf("logo.dev saw %d searches and %d lookups, want one search per user and one shared image", searches, images)
	}
}

func TestLogoRecheckDownloadsAgainOnlyWhenLogoDevsETagChanged(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix")
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("first lookup: %v", err)
	}

	f.env.Clock.Advance(merchants.NoMatchRetryDelay)
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("recheck with the same etag: %v", err)
	}
	if _, lookups := f.fake.callCounts(); lookups != 2 || f.fake.downloadCount() != 1 {
		t.Fatalf("after an unchanged recheck: %d lookups and %d downloads, want 2 and 1", lookups, f.fake.downloadCount())
	}
	image, _ := f.imageOf(t, "netflix.com")
	if want := f.env.Clock.Now().Add(merchants.NoMatchRetryDelay); !image.retryAfter.Equal(want) {
		t.Fatalf("next recheck at %s, want %s", image.retryAfter, want)
	}

	f.fake.reviseLogo("netflix.com", "etag:netflix.com:v2")
	f.env.Clock.Advance(merchants.NoMatchRetryDelay)
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("recheck with a new etag: %v", err)
	}
	if f.fake.downloadCount() != 2 {
		t.Fatalf("%d downloads after the etag changed, want 2", f.fake.downloadCount())
	}
	if image, _ := f.imageOf(t, "netflix.com"); image.etag != "etag:netflix.com:v2" {
		t.Fatalf("stored etag = %q, want logo.dev's new one", image.etag)
	}
}

func TestUnmatchedLogoSearchIsRetriedAfterThirtyDays(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["lidl"] = []logodev.Brand{{Name: "Aldi", Domain: "aldi.com"}}
	f.addMerchants(t, f.alice, "lidl")
	start := f.env.Clock.Now()

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	identity, _ := f.identityOf(t, f.alice, "lidl")
	if identity.domainSource != store.PayeeDomainNone || identity.domain != "" || !identity.searchCheckedAt.Valid || !identity.searchCheckedAt.Value.Equal(start) {
		t.Fatalf("weak match stored as %+v, want no domain checked at %s", identity, start)
	}
	if _, images := f.fake.callCounts(); images != 0 {
		t.Fatalf("an image was fetched for a rejected match")
	}

	f.env.Clock.Advance(30*24*time.Hour - time.Second)
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup before the retry: %v", err)
	}
	if searches, _ := f.fake.callCounts(); searches != 1 {
		t.Fatalf("searched %d times before the 30 days elapsed", searches)
	}

	f.env.Clock.Advance(time.Second)
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup at the retry: %v", err)
	}
	if searches, _ := f.fake.callCounts(); searches != 2 {
		t.Fatalf("searched %d times after the 30 days elapsed, want 2", searches)
	}
}

func TestMatchedDomainWithoutALogoIsRecordedAsMissing(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["foodtruck"] = []logodev.Brand{{Name: "Foodtruck", Domain: "foodtruck.com"}}
	f.addMerchants(t, f.alice, "foodtruck")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	identity, _ := f.identityOf(t, f.alice, "foodtruck")
	image, found := f.imageOf(t, "foodtruck.com")
	if identity.domain != "foodtruck.com" || !found || image.status != store.LogoNone || len(image.image) != 0 {
		t.Fatalf("identity = %+v, image = %+v (found %t)", identity, image, found)
	}
}

func TestLogoSearchSkipsNamesTooShortToSearch(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	f.addMerchants(t, f.alice, "ab", "shop4821")

	runLogoJobs(t, f, f.alice, 2)
	if searched := f.fake.searchedFor(); len(searched) != 1 || searched[0] != "shop" {
		t.Fatalf("searched for %v, want only the cleaned name shop", searched)
	}
	if identity, _ := f.identityOf(t, f.alice, "ab"); identity.domain != "" {
		t.Fatalf("short name stored as %+v", identity)
	}
}

func TestUsersWebsiteIsUsedInsteadOfSearching(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "weirdname")
	if err := f.setWebsite(t, f.alice, "weirdname", golem.InputValueOf(" Example.ORG ")); err != nil {
		t.Fatalf("set website: %v", err)
	}

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if searches, _ := f.fake.callCounts(); searches != 0 {
		t.Fatalf("searched %d times despite an override", searches)
	}
	image, _ := f.imageOf(t, "example.org")
	if image.status != store.LogoFound || string(image.image) != "png:example.org" {
		t.Fatalf("stored image = %+v", image)
	}
	if identity, _ := f.identityOf(t, f.alice, "weirdname"); identity.domain != "example.org" || identity.domainSource != store.PayeeDomainUser {
		t.Fatalf("identity = %+v, want the user's website", identity)
	}
}

func TestUsersWebsiteReplacesASearchedDomain(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "netflix")
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("first lookup: %v", err)
	}

	if err := f.setWebsite(t, f.alice, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("second lookup: %v", err)
	}
	if image, _ := f.imageOf(t, "example.org"); string(image.image) != "png:example.org" {
		t.Fatalf("stored image = %+v, want the override's logo", image)
	}
	if identity, _ := f.identityOf(t, f.alice, "netflix"); identity.domain != "example.org" || identity.domainSource != store.PayeeDomainUser {
		t.Fatalf("identity = %+v, want the user's website to replace the searched one", identity)
	}
}

func TestLogoDevFailuresAreRetriedOrTerminalByTheirCause(t *testing.T) {
	cases := []struct {
		name   string
		search int
		image  int
		want   queue.Resolution
	}{
		{"search server error", http.StatusInternalServerError, 0, queue.ResolutionRetry},
		{"search rate limited", http.StatusTooManyRequests, 0, queue.ResolutionRetry},
		{"search key rejected", http.StatusUnauthorized, 0, queue.ResolutionFailed},
		{"image server error", 0, http.StatusBadGateway, queue.ResolutionRetry},
		{"image key rejected", 0, http.StatusForbidden, queue.ResolutionFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLogoFixture(t)
			f.configureKey(t)
			f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
			f.fake.withLogo["netflix.com"] = true
			f.fake.setFaults(tc.search, tc.image)
			f.addMerchants(t, f.alice, "netflix")

			err := f.runLookup(f.alice)
			if err == nil {
				t.Fatal("lookup succeeded despite an upstream failure")
			}
			if got := queue.Classify(err).Resolution; got != tc.want {
				t.Fatalf("resolution = %v, want %v (error %v)", got, tc.want, err)
			}
			if image, found := f.imageOf(t, "netflix.com"); found && image.status == store.LogoFound {
				t.Fatalf("a failed lookup stored a logo image: %+v", image)
			}
		})
	}
}

func TestADomainLogoDevRejectsIsRecordedAsMissingWithoutFailingTheJob(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.setFaults(0, http.StatusUnprocessableEntity)
	f.addMerchants(t, f.alice, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("a rejected domain failed the whole job: %v", err)
	}
	image, found := f.imageOf(t, "netflix.com")
	if !found || image.status != store.LogoNone {
		t.Fatalf("rejected domain stored as %+v (found %v), want a missing logo", image, found)
	}
}

func TestLogoStillIndexingIsRetriedSoonInsteadOfBeingRecordedAsMissingForAMonth(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.setFaults(0, http.StatusAccepted)
	f.addMerchants(t, f.alice, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}

	image, found := f.imageOf(t, "netflix.com")
	if !found || image.status != store.LogoNone {
		t.Fatalf("stored image = %+v, found %v, want a none row with a retry time", image, found)
	}
	if wait := image.retryAfter.Sub(f.env.Clock.Now()); wait <= 0 || wait >= merchants.NoMatchRetryDelay {
		t.Fatalf("retry in %s, want soon rather than the no-match delay", wait)
	}
}

func TestIdentificationOnlyCoversTheJobsUser(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	f.addMerchants(t, f.alice, "netflix")
	f.addMerchants(t, f.admin, "spotify")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if _, found := f.identityOf(t, f.alice, "netflix"); !found {
		t.Fatal("the job's own merchant was not identified")
	}
	if _, found := f.identityOf(t, f.admin, "spotify"); found {
		t.Fatal("another user's merchant was identified")
	}
	if searched := f.fake.searchedFor(); len(searched) != 1 || searched[0] != "netflix" {
		t.Fatalf("searched for %v, want only the job user's merchant", searched)
	}
}

func TestIdentificationRefusesAPayloadWithoutAUserTerminally(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	job := queue.Job[store.PayeeIdentifyPayload]{Payload: store.PayeeIdentifyPayload{UserID: "not-a-uuid"}}
	err := store.RunPayeeIdentification(context.Background(), f.env.System, f.env.Deps, job)
	if err == nil || queue.Classify(err).Resolution != queue.ResolutionFailed {
		t.Fatalf("error = %v, want a terminal failure", err)
	}
}

func TestSetMerchantWebsiteRefusesInvalidInputAndReadOnlyCredentials(t *testing.T) {
	f := newLogoFixture(t)
	invalid := map[string]struct {
		key, domain, reason string
	}{
		"url instead of hostname": {"netflix", "https://netflix.com", "INVALID_DOMAIN"},
		"no top level domain":     {"netflix", "netflix", "INVALID_DOMAIN"},
		"empty domain":            {"netflix", "", "INVALID_DOMAIN"},
		"no merchant":             {"  !! ", "netflix.com", "INVALID_MERCHANT_KEY"},
	}
	for name, tc := range invalid {
		err := f.setWebsite(t, f.alice, tc.key, golem.InputValueOf(tc.domain))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if failure := logoRefusalOf(t, err); string(failure.Reason) != tc.reason {
			t.Errorf("%s: reason %q, want %q", name, failure.Reason, tc.reason)
		}
	}

	readOnly := f.env.Caller(t, f.alice, store.ScopeRead)
	_, err := store.Mutate(context.Background(), readOnly, store.SetMerchantWebsite, store.SetMerchantWebsiteArgs{MerchantKey: "netflix", Domain: golem.InputValueOf("netflix.com")})
	if err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Fatalf("read-only credential error = %v, want forbidden", err)
	}
}

func TestSetMerchantWebsiteKeepsOverridesPerUserAndNullClearsThem(t *testing.T) {
	f := newLogoFixture(t)
	ctx := context.Background()
	if err := f.setWebsite(t, f.alice, "Netflix", golem.InputValueOf("netflix.com")); err != nil {
		t.Fatalf("alice sets: %v", err)
	}
	if err := f.setWebsite(t, f.alice, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("alice replaces: %v", err)
	}
	if err := f.setWebsite(t, f.admin, "netflix", golem.InputValueOf("admin.example")); err != nil {
		t.Fatalf("admin sets: %v", err)
	}

	aliceRows, err := f.env.Caller(t, f.alice, store.ScopeRead).PayeeIdentities.FindMany(ctx, store.PayeeIdentities.Where(golem.All[store.PayeeIdentity]()),
		store.PayeeIdentities.Select(store.PayeeIdentities.PayeeKey, store.PayeeIdentities.Domain))
	if err != nil {
		t.Fatalf("alice reads: %v", err)
	}
	if len(aliceRows) != 1 {
		t.Fatalf("alice sees %d identities, want her own single one", len(aliceRows))
	}
	if domain, _ := golem.Value(aliceRows[0], store.PayeeIdentities.Domain).Get(); domain != "example.org" {
		t.Fatalf("alice's override = %q", domain)
	}

	if err := f.setWebsite(t, f.alice, "netflix", golem.NullInputValue[string]()); err != nil {
		t.Fatalf("alice clears: %v", err)
	}
	if identity, _ := f.identityOf(t, f.alice, "netflix"); identity.domain != "" || identity.domainSource != store.PayeeDomainNone || identity.searchCheckedAt.Valid {
		t.Fatalf("alice's identity after clearing = %+v, want no domain and a fresh search", identity)
	}
	if identity, _ := f.identityOf(t, f.admin, "netflix"); identity.domain != "admin.example" || identity.domainSource != store.PayeeDomainUser {
		t.Fatalf("the admin's identity after alice cleared hers = %+v", identity)
	}
	if err := f.setWebsite(t, f.alice, "spotify", golem.NullInputValue[string]()); err != nil {
		t.Fatalf("clearing a missing override: %v", err)
	}
}

func TestSetMerchantWebsiteEnqueuesALookupTheWorkerRuns(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "netflix")
	f.env.StartWorker(t)

	if err := f.setWebsite(t, f.alice, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}
	awaitLogoCondition(t, "the enqueued lookup storing the override's logo", func() bool {
		image, found := f.imageOf(t, "example.org")
		return found && image.status == store.LogoFound
	})
}

func TestEnqueuePayeeIdentificationForEveryUserSchedulesEveryUser(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	f.addMerchants(t, f.alice, "netflix")
	f.addMerchants(t, f.admin, "spotify")
	f.env.StartWorker(t)

	if err := store.EnqueuePayeeIdentificationForEveryUser(context.Background(), f.env.System, f.env.Deps); err != nil {
		t.Fatalf("enqueue identification for every user: %v", err)
	}
	awaitLogoCondition(t, "both users' merchants being looked up", func() bool { return f.imageCount(t) == 2 })
}

func TestLogoSettingsAreForAdministratorsWhoseWritesAreSealed(t *testing.T) {
	f := newLogoFixture(t)
	ctx := context.Background()
	adminRead := f.env.Caller(t, f.admin, store.ScopeRead)
	adminWrite := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	member := f.env.Caller(t, f.alice, store.ScopeReadWrite)
	set := func(caller *store.Caller[store.Principal], key golem.InputValue[string]) (store.LogoSettingsView, error) {
		return store.Mutate(ctx, caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: key})
	}
	view := func(caller *store.Caller[store.Principal]) (store.LogoSettingsView, error) {
		return store.Query(ctx, caller, store.ViewLogoSettings, store.LogoSettingsArgs{})
	}

	if _, err := view(member); err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Errorf("member view error = %v, want forbidden", err)
	}
	if _, err := set(member, golem.InputValueOf(logoAPIKey)); err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Errorf("member update error = %v, want forbidden", err)
	}
	if _, err := set(adminRead, golem.InputValueOf(logoAPIKey)); err == nil || logoRefusalOf(t, err).Code != golem.CodeForbidden {
		t.Errorf("read-only admin update error = %v, want forbidden", err)
	}
	if current, err := view(adminRead); err != nil || current.Configured {
		t.Fatalf("fresh settings = %+v, %v; want unconfigured", current, err)
	}

	updated, err := set(adminWrite, golem.InputValueOf("  "+logoAPIKey+" "))
	if err != nil || !updated.Configured {
		t.Fatalf("set key = %+v, %v", updated, err)
	}
	if current, err := view(adminRead); err != nil || !current.Configured {
		t.Fatalf("settings after set = %+v, %v; want configured", current, err)
	}
	stored, _, err := f.env.System.LogoSettingses.FindFirst(ctx, store.LogoSettingses.Where(golem.All[store.LogoSettings]()), store.LogoSettingses.Select(store.LogoSettingses.SealedAPIKey))
	if err != nil {
		t.Fatalf("read stored key: %v", err)
	}
	if sealed, _ := golem.Value(stored, store.LogoSettingses.SealedAPIKey).Get(); len(sealed) == 0 || bytes.Contains(sealed, []byte(logoAPIKey)) {
		t.Fatalf("stored key is not sealed: %q", sealed)
	}

	removed, err := set(adminWrite, golem.NullInputValue[string]())
	if err != nil || removed.Configured {
		t.Fatalf("remove key = %+v, %v", removed, err)
	}
	if current, err := view(adminRead); err != nil || current.Configured {
		t.Fatalf("settings after removal = %+v, %v; want unconfigured", current, err)
	}
}

func TestLogoSettingsRefuseABlankOverlongOrOmittedKey(t *testing.T) {
	f := newLogoFixture(t)
	caller := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	keys := map[string]golem.InputValue[string]{
		"blank":    golem.InputValueOf("   "),
		"overlong": golem.InputValueOf(strings.Repeat("k", 201)),
		"omitted":  {},
	}
	for name, key := range keys {
		_, err := store.Mutate(context.Background(), caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: key})
		if err == nil || string(logoRefusalOf(t, err).Reason) != "INVALID_API_KEY" {
			t.Errorf("%s key: error = %v, want INVALID_API_KEY", name, err)
		}
	}
}

func TestLogoDevIsNotCalledOnceTheKeyIsRemoved(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.autoMatch = true
	f.addMerchants(t, f.alice, "netflix")
	caller := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: golem.NullInputValue[string]()}); err != nil {
		t.Fatalf("remove key: %v", err)
	}

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if searches, images := f.fake.callCounts(); searches != 0 || images != 0 {
		t.Fatalf("logo.dev called %d/%d times after the key was removed", searches, images)
	}
}

func TestFindLogoContentReturnsOnlyFoundLogosForValidDomains(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.brands["foodtruck"] = []logodev.Brand{{Name: "Foodtruck", Domain: "foodtruck.com"}}
	f.addMerchants(t, f.alice, "netflix", "foodtruck")
	runLogoJobs(t, f, f.alice, 2)
	caller := f.env.Caller(t, f.alice, store.ScopeRead)

	image, found, err := store.FindLogoContent(context.Background(), caller, "Netflix.com")
	if err != nil || !found || string(image.Bytes) != "png:netflix.com" || image.ContentType != "image/png" || image.ETag != "etag:netflix.com" {
		t.Fatalf("found logo = %+v, %t, %v", image, found, err)
	}
	for _, domain := range []string{"foodtruck.com", "unknown.example", "not a domain"} {
		if _, found, err := store.FindLogoContent(context.Background(), caller, domain); err != nil || found {
			t.Errorf("%s: found=%t err=%v, want neither", domain, found, err)
		}
	}
	anonymous := f.env.Anonymous(t)
	if _, found, _ := store.FindLogoContent(context.Background(), anonymous, "netflix.com"); found {
		t.Error("an anonymous caller read a logo")
	}
}

func TestOneUsersWebsiteOverrideNeverChangesAnotherUsersLogo(t *testing.T) {
	f := newLogoFixture(t)
	bob := f.env.AddUser(t, "bob", store.RoleMember)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "netflix")
	f.addMerchants(t, bob, "netflix")
	if err := f.setWebsite(t, bob, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("alice's lookup: %v", err)
	}
	if err := f.runLookup(bob); err != nil {
		t.Fatalf("bob's lookup: %v", err)
	}

	if identity, _ := f.identityOf(t, f.alice, "netflix"); identity.domain != "netflix.com" {
		t.Fatalf("alice's identity = %+v after bob's override, want netflix.com", identity)
	}
	refs, err := store.LoadEventLogos(context.Background(), []golem.UUID{f.eventID(t, f.alice, "netflix"), f.eventID(t, bob, "netflix")}, store.LogoFieldArgs{})
	if err != nil {
		t.Fatalf("load logos: %v", err)
	}
	if got := logoRefURL(refs[f.eventID(t, f.alice, "netflix")]); got != store.LogoPath("netflix.com") {
		t.Errorf("alice's logo = %q, want netflix.com's", got)
	}
	if got := logoRefURL(refs[f.eventID(t, bob, "netflix")]); got != store.LogoPath("example.org") {
		t.Errorf("bob's logo = %q, want example.org's", got)
	}
}

func TestUsersWithDifferentOverridesCauseNoRepeatedLogoDevCallsOnRescans(t *testing.T) {
	f := newLogoFixture(t)
	bob := f.env.AddUser(t, "bob", store.RoleMember)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.withLogo["example.org"] = true
	f.addMerchants(t, f.alice, "netflix")
	f.addMerchants(t, bob, "netflix")
	if err := f.setWebsite(t, bob, "netflix", golem.InputValueOf("example.org")); err != nil {
		t.Fatalf("set website: %v", err)
	}

	for round := 0; round < 3; round++ {
		for _, user := range []storetest.TestUser{f.alice, bob} {
			if err := f.runLookup(user); err != nil {
				t.Fatalf("round %d lookup for %s: %v", round, user.Username, err)
			}
		}
		f.env.Clock.Advance(24 * time.Hour)
	}

	if searches, lookups := f.fake.callCounts(); searches != 1 || lookups != 2 || f.fake.downloadCount() != 2 {
		t.Fatalf("logo.dev saw %d searches, %d lookups and %d downloads, want 1, 2 and 2", searches, lookups, f.fake.downloadCount())
	}
}

func TestLogoRecheckThatIsStillIndexingKeepsTheStoredImage(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.addMerchants(t, f.alice, "netflix")
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("first lookup: %v", err)
	}

	f.env.Clock.Advance(merchants.NoMatchRetryDelay)
	f.fake.setFaults(0, http.StatusAccepted)
	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("recheck: %v", err)
	}

	image, _ := f.imageOf(t, "netflix.com")
	if image.status != store.LogoFound || string(image.image) != "png:netflix.com" {
		t.Fatalf("stored image = %+v, want the earlier logo kept", image)
	}
	if wait := image.retryAfter.Sub(f.env.Clock.Now()); wait <= 0 || wait >= merchants.NoMatchRetryDelay {
		t.Fatalf("retry in %s, want soon", wait)
	}
}

func TestOneFailingLogoImageDoesNotStopTheOtherDomains(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["afail"] = []logodev.Brand{{Name: "Afail", Domain: "afail.com"}}
	f.fake.brands["bgood"] = []logodev.Brand{{Name: "Bgood", Domain: "bgood.com"}}
	f.fake.withLogo["afail.com"] = true
	f.fake.withLogo["bgood.com"] = true
	f.fake.imageFaults["afail.com"] = http.StatusBadGateway
	f.addMerchants(t, f.alice, "afail", "bgood")

	err := f.runLookup(f.alice)
	if err == nil || queue.Classify(err).Resolution != queue.ResolutionRetry {
		t.Fatalf("error = %v, want the failing domain reported as retryable", err)
	}
	if image, found := f.imageOf(t, "bgood.com"); !found || image.status != store.LogoFound {
		t.Fatalf("the healthy domain's image = %+v (found %t), want it fetched despite the other failure", image, found)
	}
	failed, found := f.imageOf(t, "afail.com")
	if !found || failed.status != store.LogoNone || !failed.retryAfter.After(f.env.Clock.Now()) {
		t.Fatalf("the failing domain = %+v (found %t), want it deferred", failed, found)
	}
}

func TestStillIndexingRetryIsTimedFromTheFetchNotTheJobStart(t *testing.T) {
	f := newLogoFixture(t)
	f.configureKey(t)
	f.fake.brands["netflix"] = []logodev.Brand{{Name: "Netflix", Domain: "netflix.com"}}
	f.fake.withLogo["netflix.com"] = true
	f.fake.setFaults(0, http.StatusAccepted)
	f.fake.duringImage = func() { f.env.Clock.Advance(time.Minute) }
	f.addMerchants(t, f.alice, "netflix")

	if err := f.runLookup(f.alice); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	image, _ := f.imageOf(t, "netflix.com")
	if !image.retryAfter.After(f.env.Clock.Now()) {
		t.Fatalf("retry at %s is already due at %s, want it timed from the fetch", image.retryAfter, f.env.Clock.Now())
	}
}
