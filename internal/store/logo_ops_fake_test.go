package store_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	logoAPIKey       = "sk_test_logo_key"
	descriptorAPIKey = "sk_test_descriptor_key"
)

type fakeLogoDev struct {
	mu          sync.Mutex
	searches    []string
	images      []string
	downloads   []string
	etags       map[string]string
	brands      map[string][]logodev.Brand
	withLogo    map[string]bool
	autoMatch   bool
	searchFault int
	imageFault  int
	imageFaults map[string]int
	duringImage func()
	searchWait  map[string]chan struct{}
	searchStart map[string]chan struct{}
	imageStart  map[string]chan struct{}
	imageWait   map[string]chan struct{}
}

func newFakeLogoDev(t *testing.T) (*fakeLogoDev, logodev.Config) {
	t.Helper()
	fake := &fakeLogoDev{
		brands:      map[string][]logodev.Brand{},
		withLogo:    map[string]bool{},
		etags:       map[string]string{},
		imageFaults: map[string]int{},
		searchWait:  map[string]chan struct{}{},
		searchStart: map[string]chan struct{}{},
		imageStart:  map[string]chan struct{}{},
		imageWait:   map[string]chan struct{}{},
	}
	server := httptest.NewTLSServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	return fake, logodev.Config{BaseURL: server.URL, HTTPClient: server.Client()}
}

func (f *fakeLogoDev) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v2/search":
		f.serveSearch(w, r)
	case "/v2/brands/logo":
		f.serveLogo(w, r)
	default:
		f.serveDownload(w, r)
	}
}

func (f *fakeLogoDev) serveSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	f.mu.Lock()
	f.searches = append(f.searches, query)
	fault := f.searchFault
	brands := append([]logodev.Brand(nil), f.brands[query]...)
	autoMatch := f.autoMatch
	started := f.searchStart[query]
	wait := f.searchWait[query]
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if wait != nil {
		<-wait
	}
	if fault != 0 {
		w.WriteHeader(fault)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+logoAPIKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if brands == nil && autoMatch {
		brands = []logodev.Brand{{Name: query, Domain: query + ".com"}}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": append([]logodev.Brand{}, brands...)})
}

func (f *fakeLogoDev) serveLogo(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	domain := r.URL.Query().Get("domain")
	f.images = append(f.images, domain)
	fault := f.imageFault
	if perDomain := f.imageFaults[domain]; perDomain != 0 {
		fault = perDomain
	}
	during := f.duringImage
	available := f.withLogo[domain] || f.autoMatch
	start := f.imageStart[domain]
	wait := f.imageWait[domain]
	etag, revised := f.etags[domain]
	f.mu.Unlock()
	if start != nil {
		start <- struct{}{}
	}
	if wait != nil {
		<-wait
	}
	if during != nil {
		during()
	}
	if fault != 0 {
		w.WriteHeader(fault)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+logoAPIKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !available {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if !revised {
		etag = "etag:" + domain
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"status": "ready", "url": "https://" + r.Host + "/download/" + domain, "etag": etag}})
}

func (f *fakeLogoDev) serveDownload(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads = append(f.downloads, strings.TrimPrefix(r.URL.Path, "/download/"))
	if r.Header.Get("Authorization") != "" || r.URL.RawQuery != "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write([]byte("png:" + strings.TrimPrefix(r.URL.Path, "/download/")))
}

func (f *fakeLogoDev) callCounts() (searches, images int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.searches), len(f.images)
}

func (f *fakeLogoDev) downloadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.downloads)
}

func (f *fakeLogoDev) reviseLogo(domain, etag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.etags[domain] = etag
}

func (f *fakeLogoDev) searchedFor() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.searches...)
}

func (f *fakeLogoDev) setFaults(search, image int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchFault, f.imageFault = search, image
}

type logoFixture struct {
	env        *storetest.Env
	fake       *fakeLogoDev
	descriptor *fakeDescriptor
	admin      storetest.TestUser
	alice      storetest.TestUser
	batches    int
}

type namedMerchant struct {
	key         string
	name        string
	description string
	bookedOn    string
	direction   string
	amount      string
}

func newLogoFixture(t *testing.T, options ...storetest.Option) *logoFixture {
	t.Helper()
	f := newPayeeFixture(t, newFakeDescriptor(t, nil), options...)
	f.admin = f.env.AddUser(t, "root", store.RoleAdmin)
	f.alice = f.env.AddUser(t, "alice", store.RoleMember)
	return f
}

func newPayeeFixture(t *testing.T, descriptor *fakeDescriptor, options ...storetest.Option) *logoFixture {
	t.Helper()
	env := storetest.New(t, append(options, storetest.WithDescriptorAPI(descriptor.config))...)
	fake, config := newFakeLogoDev(t)
	env.Deps.LogoDev = config
	return &logoFixture{env: env, fake: fake, descriptor: descriptor}
}

func (f *logoFixture) addOwner(t *testing.T) storetest.TestUser {
	t.Helper()
	f.alice = f.env.AddUser(t, "alice", store.RoleMember)
	return f.alice
}

func (f *logoFixture) configureKey(t *testing.T) {
	t.Helper()
	caller := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.UpdateLogoSettings, store.UpdateLogoSettingsArgs{APIKey: golem.InputValueOf(logoAPIKey)}); err != nil {
		t.Fatalf("configure logo key: %v", err)
	}
	f.discardQueuedIdentifications(t)
}

func (f *logoFixture) discardQueuedIdentifications(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	operator := f.env.App.QueueOperator()
	page, err := operator.List(ctx, queue.JobQuery{Types: []string{"payee.identify"}, States: []queue.State{queue.StatePending}, Limit: 100})
	if err != nil {
		t.Fatalf("list queued identifications: %v", err)
	}
	ids := make([]queue.JobID, len(page.Jobs))
	for i, job := range page.Jobs {
		ids[i] = job.ID
	}
	if _, err := operator.CancelMany(ctx, ids); err != nil {
		t.Fatalf("discard queued identifications: %v", err)
	}
}

func (f *logoFixture) configureDescriptorKey(t *testing.T) {
	t.Helper()
	if f.admin == (storetest.TestUser{}) {
		f.admin = f.env.AddUser(t, "root", store.RoleAdmin)
	}
	caller := f.env.Caller(t, f.admin, store.ScopeReadWrite)
	if _, err := store.Mutate(context.Background(), caller, store.UpdateDescriptorSettings, store.UpdateDescriptorSettingsArgs{APIKey: golem.InputValueOf(descriptorAPIKey)}); err != nil {
		t.Fatalf("configure DescriptorAPI key: %v", err)
	}
	f.discardQueuedIdentifications(t)
}

func (f *logoFixture) configureKeys(t *testing.T) {
	t.Helper()
	f.configureDescriptorKey(t)
	f.configureKey(t)
}

func (f *logoFixture) addMerchants(t *testing.T, user storetest.TestUser, merchantKeys ...string) {
	t.Helper()
	merchants := make([]namedMerchant, len(merchantKeys))
	for i, key := range merchantKeys {
		merchants[i] = namedMerchant{key: key, name: key}
	}
	f.addNamedMerchants(t, user, merchants...)
}

func (f *logoFixture) addMerchantNamed(t *testing.T, user storetest.TestUser, merchantKey, name string) {
	t.Helper()
	f.addNamedMerchants(t, user, namedMerchant{key: merchantKey, name: name})
}

func (f *logoFixture) addNamedMerchants(t *testing.T, user storetest.TestUser, merchants ...namedMerchant) {
	t.Helper()
	f.addMerchantsOn(t, user, "CACC", merchants...)
}

func (f *logoFixture) addCardMerchants(t *testing.T, user storetest.TestUser, merchants ...namedMerchant) {
	t.Helper()
	f.addMerchantsOn(t, user, "CARD", merchants...)
}

func (f *logoFixture) addMerchantsOn(t *testing.T, user storetest.TestUser, accountType string, merchants ...namedMerchant) {
	t.Helper()
	ctx := context.Background()
	env := f.env
	session, err := env.System.BankSessions.Create(ctx, store.BankSessions.Create(
		store.BankSessions.UserID.Create(user.ID), store.BankSessions.ExternalSessionID.Create(fmt.Sprintf("session-%s-%d", user.Username, f.batches)),
		store.BankSessions.AspspName.Create("Boursorama"), store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(env.Clock.Now().Add(24*time.Hour))), store.BankSessions.Select(store.BankSessions.ID))
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	sessionID, _ := golem.Value(session, store.BankSessions.ID).Get()
	account, err := env.System.Accounts.Create(ctx, store.Accounts.Create(
		store.Accounts.UserID.Create(user.ID), store.Accounts.BankSessionID.Create(sessionID), store.Accounts.AccountKey.Create(fmt.Sprintf("key-%d", f.batches)),
		store.Accounts.ExternalID.Create(fmt.Sprintf("ext-%s-%d", user.Username, f.batches)), store.Accounts.IBAN.Create("FR76"+user.Username),
		store.Accounts.Name.Create("Checking"), store.Accounts.Currency.Create("EUR"), store.Accounts.AccountType.Create(accountType)),
		store.Accounts.Select(store.Accounts.ID))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	accountID, _ := golem.Value(account, store.Accounts.ID).Get()
	batch := f.batches
	f.batches++
	lines := make([]enablebanking.TransactionEntry, len(merchants))
	for index, merchant := range merchants {
		description := merchant.description
		if description == "" {
			description = "CARTE 01/12/26 " + strings.ToUpper(merchant.name)
		}
		bookedOn := merchant.bookedOn
		if bookedOn == "" {
			bookedOn = "2026-12-01"
		}
		lines[index] = ledgerLine(fmt.Sprintf("%s-%d-%d", user.Username, batch, index), bookedOn, cmp.Or(merchant.amount, "10.00"), cmp.Or(merchant.direction, "DBIT"), merchant.name, description)
	}
	fetch := store.RecordFetch{Records: fetchedRecords(t, lines...), ObservedAt: env.Clock.Now()}
	if _, err := store.IngestRecords(ctx, env.System, user.ID, accountID, fetch); err != nil {
		t.Fatalf("ingest records: %v", err)
	}
	if _, err := store.RegroupLedger(ctx, env.System, user.ID); err != nil {
		t.Fatalf("regroup ledger: %v", err)
	}
}

func (f *logoFixture) runLookup(user storetest.TestUser) error {
	job := queue.Job[store.PayeeIdentifyPayload]{Payload: store.PayeeIdentifyPayload{UserID: user.ID.String()}}
	return store.RunPayeeIdentification(context.Background(), f.env.System, f.env.Deps, job)
}

func (f *logoFixture) identify(t *testing.T, user storetest.TestUser) {
	t.Helper()
	if err := f.runLookup(user); err != nil {
		t.Fatalf("identify payees: %v", err)
	}
}

func (f *logoFixture) pendingIdentifications(t *testing.T) int64 {
	t.Helper()
	counts, err := f.env.App.QueueOperator().CountByState(context.Background(), queue.CountQuery{Types: []string{"payee.identify"}})
	if err != nil {
		t.Fatalf("count queued identifications: %v", err)
	}
	return counts.Pending
}

func (f *logoFixture) payeeNames(t *testing.T, user storetest.TestUser) map[string]string {
	t.Helper()
	var response struct {
		Errors []json.RawMessage
		Data   struct {
			TransactionFeed struct {
				Items []struct {
					Description string
					PayeeName   string
				}
			}
		}
	}
	encoded := recurringGraphQL(t, f.env, user, `{ transactionFeed(take: 100) { items { description payeeName } } }`)
	if err := json.Unmarshal([]byte(encoded), &response); err != nil || len(response.Errors) != 0 {
		t.Fatalf("failed to load events: %s (%v)", encoded, err)
	}
	names := make(map[string]string)
	for _, event := range response.Data.TransactionFeed.Items {
		names[event.Description] = event.PayeeName
	}
	return names
}

type storedIdentity struct {
	name                string
	nameSource          store.PayeeNameSource
	domain              string
	domainSource        store.PayeeDomainSource
	descriptorCheckedAt golem.Null[time.Time]
	searchCheckedAt     golem.Null[time.Time]
}

type storedImage struct {
	status      store.LogoStatus
	image       []byte
	contentType string
	etag        string
	retryAfter  time.Time
}

func (f *logoFixture) identityOf(t *testing.T, user storetest.TestUser, payeeKey string) (storedIdentity, bool) {
	t.Helper()
	row, found, err := f.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.PayeeIdentities.Select(store.PayeeIdentities.DisplayName, store.PayeeIdentities.NameSource, store.PayeeIdentities.Domain,
			store.PayeeIdentities.DomainSource, store.PayeeIdentities.DescriptorCheckedAt, store.PayeeIdentities.SearchCheckedAt))
	if err != nil {
		t.Fatalf("read identity %s: %v", payeeKey, err)
	}
	if !found {
		return storedIdentity{}, false
	}
	var identity storedIdentity
	identity.name, _ = golem.Value(row, store.PayeeIdentities.DisplayName).Get()
	identity.nameSource, _ = golem.Value(row, store.PayeeIdentities.NameSource).Get()
	identity.domain, _ = golem.Value(row, store.PayeeIdentities.Domain).Get()
	identity.domainSource, _ = golem.Value(row, store.PayeeIdentities.DomainSource).Get()
	checked, wasChecked := golem.Value(row, store.PayeeIdentities.DescriptorCheckedAt).Get()
	identity.descriptorCheckedAt = golem.Null[time.Time]{Value: checked, Valid: wasChecked}
	searched, wasSearched := golem.Value(row, store.PayeeIdentities.SearchCheckedAt).Get()
	identity.searchCheckedAt = golem.Null[time.Time]{Value: searched, Valid: wasSearched}
	return identity, true
}

func (f *logoFixture) imageOf(t *testing.T, domain string) (storedImage, bool) {
	t.Helper()
	row, found, err := f.env.System.LogoImages.FindFirst(context.Background(),
		store.LogoImages.Where(store.LogoImages.Domain.Compare(golem.DefaultComparison()).Eq(domain)),
		store.LogoImages.Select(store.LogoImages.Status, store.LogoImages.Image, store.LogoImages.ContentType, store.LogoImages.ETag, store.LogoImages.RetryAfter))
	if err != nil {
		t.Fatalf("read logo image %s: %v", domain, err)
	}
	if !found {
		return storedImage{}, false
	}
	var image storedImage
	image.status, _ = golem.Value(row, store.LogoImages.Status).Get()
	image.image, _ = golem.Value(row, store.LogoImages.Image).Get()
	image.contentType, _ = golem.Value(row, store.LogoImages.ContentType).Get()
	image.etag, _ = golem.Value(row, store.LogoImages.ETag).Get()
	image.retryAfter, _ = golem.Value(row, store.LogoImages.RetryAfter).Get()
	return image, true
}

func (f *logoFixture) imageCount(t *testing.T) int64 {
	t.Helper()
	count, err := f.env.System.LogoImages.Count(context.Background())
	if err != nil {
		t.Fatalf("count logo images: %v", err)
	}
	return count
}

func (f *logoFixture) setWebsite(t *testing.T, user storetest.TestUser, merchantKey string, domain golem.InputValue[string]) error {
	t.Helper()
	caller := f.env.Caller(t, user, store.ScopeReadWrite)
	_, err := store.Mutate(context.Background(), caller, store.SetMerchantWebsite, store.SetMerchantWebsiteArgs{MerchantKey: merchantKey, Domain: domain})
	return err
}

type storedAnswer struct {
	name       golem.Null[string]
	website    golem.Null[string]
	normalized golem.Null[string]
	kind       golem.Null[string]
	confidence golem.Null[int32]
	verified   golem.Null[bool]
}

func (f *logoFixture) descriptorAnswerOf(t *testing.T, user storetest.TestUser, payeeKey string) storedAnswer {
	t.Helper()
	row, found, err := f.env.System.PayeeIdentities.FindFirst(context.Background(),
		store.PayeeIdentities.Where(store.PayeeIdentities.UserID.Eq(user.ID).And(store.PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(payeeKey))),
		store.PayeeIdentities.Select(store.PayeeIdentities.DescriptorName, store.PayeeIdentities.DescriptorWebsite, store.PayeeIdentities.DescriptorNormalized,
			store.PayeeIdentities.DescriptorKind, store.PayeeIdentities.DescriptorConfidence, store.PayeeIdentities.DescriptorVerified))
	if err != nil || !found {
		t.Fatalf("read answer of %s: found=%t err=%v", payeeKey, found, err)
	}
	var answer storedAnswer
	answer.name.Value, answer.name.Valid = golem.Value(row, store.PayeeIdentities.DescriptorName).Get()
	answer.website.Value, answer.website.Valid = golem.Value(row, store.PayeeIdentities.DescriptorWebsite).Get()
	answer.normalized.Value, answer.normalized.Valid = golem.Value(row, store.PayeeIdentities.DescriptorNormalized).Get()
	answer.kind.Value, answer.kind.Valid = golem.Value(row, store.PayeeIdentities.DescriptorKind).Get()
	answer.confidence.Value, answer.confidence.Valid = golem.Value(row, store.PayeeIdentities.DescriptorConfidence).Get()
	answer.verified.Value, answer.verified.Valid = golem.Value(row, store.PayeeIdentities.DescriptorVerified).Get()
	return answer
}
