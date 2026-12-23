package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

const (
	logoPath          = "/v1/logo/netflix.com"
	bankLogoPath      = "/v1/bank-logo/FR/Boursorama"
	logoRefreshWindow = 24 * time.Hour
	logoETag          = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

var logoBytes = []byte("\x89PNG\r\n\x1a\nlogo")

func (f *fixture) storeLogoImage(domain string, status store.LogoStatus) {
	f.t.Helper()
	_, err := f.env.System.LogoImages.Create(context.Background(), store.LogoImages.Create(
		store.LogoImages.Domain.Create(domain),
		store.LogoImages.Status.Create(status),
		store.LogoImages.Image.Create(logoBytes),
		store.LogoImages.ContentType.Create("image/png"),
		store.LogoImages.ETag.Create(logoETag),
		store.LogoImages.FetchedAt.Create(f.env.Clock.Now()),
		store.LogoImages.RetryAfter.Create(f.env.Clock.Now().Add(logoRefreshWindow)),
	))
	if err != nil {
		f.t.Fatalf("store logo image: %v", err)
	}
}

func (f *fixture) getWithBearer(path string, user storetest.TestUser, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	merged := map[string]string{"Authorization": bearer(f.jwtFor(user))}
	for name, value := range headers {
		merged[name] = value
	}
	return f.send(http.MethodGet, path, merged, "")
}

func TestLogoRouteServesAFoundLogoWithCacheHeaders(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.storeLogoImage("netflix.com", store.LogoFound)

	response := f.getWithBearer(logoPath, alice, nil)

	if response.Code != http.StatusOK || response.Body.String() != string(logoBytes) {
		t.Fatalf("status %d body %q", response.Code, response.Body.String())
	}
	header := response.Header()
	if header.Get("Content-Type") != "image/png" || header.Get("Cache-Control") != "private, max-age=604800" ||
		header.Get("ETag") != `"`+logoETag+`"` || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", header)
	}
}

func TestLogoRouteAnswersNotModifiedToAMatchingETag(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.storeLogoImage("netflix.com", store.LogoFound)

	response := f.getWithBearer(logoPath, alice, map[string]string{"If-None-Match": `"` + logoETag + `"`})

	if response.Code != http.StatusNotModified || response.Body.Len() != 0 {
		t.Fatalf("status %d body %q, want an empty 304", response.Code, response.Body.String())
	}
}

func TestLogoRouteHasNothingForUnknownDomainsInvalidDomainsOrMissingLogos(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.storeLogoImage("foodtruck.com", store.LogoNone)

	for _, path := range []string{logoPath, "/v1/logo/foodtruck.com", "/v1/logo/not%20a%20domain", "/v1/logo/unknown.example"} {
		if response := f.getWithBearer(path, alice, nil); response.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, response.Code)
		}
	}
}

func TestLogoRouteNeedsAnAuthenticatedSession(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.storeLogoImage("netflix.com", store.LogoFound)
	key, _ := f.apiKeyFor(alice, store.ScopeRead)

	cases := map[string]map[string]string{
		"anonymous": nil,
		"api key":   {"Authorization": bearer(key)},
		"garbage":   {"Authorization": bearer("not-a-token")},
	}
	for name, headers := range cases {
		response := f.send(http.MethodGet, logoPath, headers, "")
		if response.Code != http.StatusUnauthorized || strings.Contains(response.Body.String(), "png") {
			t.Errorf("%s: status %d, want 401 without the image", name, response.Code)
		}
	}
}

func TestLogoRouteAcceptsTheSessionCookieOnlyForSameOriginFetches(t *testing.T) {
	f := newFixture(t)
	alice := f.env.AddUser(t, "alice", store.RoleMember)
	f.storeLogoImage("netflix.com", store.LogoFound)
	cookie := f.sessionCookieFor(alice)
	withCookie := func(headers map[string]string) *httptest.ResponseRecorder {
		merged := map[string]string{"Cookie": cookie.Name + "=" + cookie.Value}
		for name, value := range headers {
			merged[name] = value
		}
		return f.send(http.MethodGet, logoPath, merged, "")
	}

	cases := map[string]struct {
		headers map[string]string
		status  int
	}{
		"same-origin image request": {map[string]string{"Sec-Fetch-Site": "same-origin"}, http.StatusOK},
		"own origin header":         {map[string]string{"Origin": publicURL}, http.StatusOK},
		"cross-site image request":  {map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		"foreign origin":            {map[string]string{"Origin": foreignOrigin, "Sec-Fetch-Site": "same-origin"}, http.StatusForbidden},
		"no fetch metadata":         {nil, http.StatusForbidden},
	}
	for name, tc := range cases {
		if response := withCookie(tc.headers); response.Code != tc.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, tc.status)
		}
	}
}

type bankLogoFixture struct {
	*fixture
	user       storetest.TestUser
	logoServer *httptest.Server
	logoHits   atomic.Int32
	logoStatus atomic.Int32
	logoDelay  atomic.Int64
	logoSizes  chan string
}

func newBankLogoFixture(t *testing.T) *bankLogoFixture {
	t.Helper()
	b := newUnconfiguredBankLogoFixture(t)
	b.env.ConfigureBanking(b.t)
	return b
}

func newUnconfiguredBankLogoFixture(t *testing.T) *bankLogoFixture {
	t.Helper()
	b := &bankLogoFixture{logoSizes: make(chan string, 16)}
	b.logoStatus.Store(http.StatusOK)
	b.logoServer = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.logoHits.Add(1)
		time.Sleep(time.Duration(b.logoDelay.Load()))
		select {
		case b.logoSizes <- r.URL.Query().Get("s"):
		default:
		}
		if status := int(b.logoStatus.Load()); status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoBytes)
	}))
	b.fixture = newFixtureWithStoreOptions(t, []storetest.Option{storetest.WithSeparateBankCatalogue()}, func(config *httpapi.Config) {
		config.BankLogoTransport = b.logoServer.Client().Transport
	})
	t.Cleanup(b.logoServer.Close)
	b.user = b.env.AddUser(t, "alice", store.RoleMember)
	b.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR", Logo: b.logoServer.URL + "/boursorama.png"})
	return b
}

func (b *bankLogoFixture) get(path string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.getWithBearer(path, b.user, nil)
}

func TestBankLogoRouteServesTheCataloguedLogoAtASmallSize(t *testing.T) {
	b := newBankLogoFixture(t)

	response := b.get(bankLogoPath)

	if response.Code != http.StatusOK || response.Body.String() != string(logoBytes) {
		t.Fatalf("status %d body %q", response.Code, response.Body.String())
	}
	header := response.Header()
	if header.Get("Content-Type") != "image/png" || header.Get("Cache-Control") != "private, max-age=86400" || header.Get("ETag") == "" {
		t.Fatalf("headers = %v", header)
	}
	if size := <-b.logoSizes; size != "64" {
		t.Fatalf("logo requested with size %q, want 64", size)
	}
}

func TestBankLogoRouteFetchesTheCatalogueAndTheLogoOnlyOnce(t *testing.T) {
	b := newBankLogoFixture(t)
	b.env.BankCatalogue.SetASPSPs("FR",
		enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR", Logo: b.logoServer.URL + "/boursorama.png"},
		enablebanking.ASPSPEntry{Name: "Crédit Agricole", Country: "FR", Logo: b.logoServer.URL + "/ca.png"})

	paths := []string{bankLogoPath, "/v1/bank-logo/fr/boursorama", bankLogoPath, "/v1/bank-logo/FR/" + url.PathEscape("Crédit Agricole")}
	for _, path := range paths {
		if response := b.get(path); response.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, response.Code)
		}
	}

	if calls := b.env.BankCatalogue.Calls(ebfake.ListASPSPs); calls != 1 {
		t.Errorf("catalogue fetched %d times, want once for the country", calls)
	}
	if calls := b.env.Bank.Calls(ebfake.ListASPSPs); calls != 0 {
		t.Errorf("account endpoint received %d catalogue calls", calls)
	}
	if hits := b.logoHits.Load(); hits != 2 {
		t.Errorf("logo server hit %d times, want once per bank", hits)
	}
}

func TestBankLogoRouteHasNothingForUnknownBanksOrCountries(t *testing.T) {
	b := newBankLogoFixture(t)

	cases := map[string]*httptest.ResponseRecorder{
		"unknown bank":          b.get("/v1/bank-logo/FR/Nowhere"),
		"country without banks": b.get("/v1/bank-logo/DE/Boursorama"),
		"invalid country":       b.get("/v1/bank-logo/FRA/Boursorama"),
	}
	for name, response := range cases {
		if response.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", name, response.Code)
		}
	}
}

func TestBankLogoRouteHasNothingUntilAnAdminHasSetUpBanking(t *testing.T) {
	b := newUnconfiguredBankLogoFixture(t)

	if response := b.get(bankLogoPath); response.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", response.Code)
	}
}

func TestBankLogoRouteHidesUpstreamFailureDetails(t *testing.T) {
	cases := map[string]func(*bankLogoFixture){
		"catalogue unavailable": func(b *bankLogoFixture) {
			b.env.BankCatalogue.Fail("/aspsps", ebfake.Fault{Status: http.StatusInternalServerError, Body: "secret upstream detail", Times: 1})
		},
		"logo download failing": func(b *bankLogoFixture) { b.logoStatus.Store(http.StatusInternalServerError) },
	}
	for name, breakUpstream := range cases {
		t.Run(name, func(t *testing.T) {
			b := newBankLogoFixture(t)
			breakUpstream(b)

			response := b.get(bankLogoPath)

			body := response.Body.String()
			if response.Code != http.StatusBadGateway || strings.Contains(body, "secret") || strings.Contains(body, b.logoServer.URL) {
				t.Fatalf("status %d body %q, want a bare 502", response.Code, body)
			}
		})
	}
}

func TestBankLogoRouteRefusesACataloguedLogoOverPlainHTTP(t *testing.T) {
	b := newBankLogoFixture(t)
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoBytes)
	}))
	t.Cleanup(plain.Close)
	b.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR", Logo: plain.URL + "/boursorama.png"})

	response := b.get(bankLogoPath)

	if response.Code != http.StatusBadGateway {
		t.Fatalf("status %d, want 502", response.Code)
	}
	if hits := plainHits.Load(); hits != 0 {
		t.Fatalf("plain http server hit %d times for an http logo url", hits)
	}
}

func TestBankLogoRouteRefusesARedirectDowngradingToPlainHTTP(t *testing.T) {
	b := newBankLogoFixture(t)
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		plainHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoBytes)
	}))
	t.Cleanup(plain.Close)
	redirecting := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/boursorama.png", http.StatusFound))
	t.Cleanup(redirecting.Close)
	b.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Boursorama", Country: "FR", Logo: redirecting.URL + "/boursorama.png"})

	response := b.get(bankLogoPath)

	if response.Code != http.StatusBadGateway {
		t.Fatalf("status %d, want 502", response.Code)
	}
	if hits := plainHits.Load(); hits != 0 {
		t.Fatalf("plain http server hit %d times through a redirect", hits)
	}
}

func TestBankLogoRouteNeedsAnAuthenticatedSession(t *testing.T) {
	b := newBankLogoFixture(t)

	response := b.fixture.get(bankLogoPath)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", response.Code)
	}
	if calls := b.env.BankCatalogue.Calls(ebfake.ListASPSPs); calls != 0 {
		t.Fatalf("an anonymous request reached the bank catalogue %d times", calls)
	}
}

func TestBankLogoRouteSharesOneFetchBetweenUsers(t *testing.T) {
	b := newBankLogoFixture(t)
	bob := b.env.AddUser(t, "bob", store.RoleMember)

	for _, user := range []storetest.TestUser{b.user, bob} {
		if response := b.getWithBearer(bankLogoPath, user, nil); response.Code != http.StatusOK {
			t.Fatalf("%s: status %d", user.Username, response.Code)
		}
	}

	if calls := b.env.BankCatalogue.Calls(ebfake.ListASPSPs); calls != 1 {
		t.Errorf("catalogue fetched %d times, want once for both users", calls)
	}
	if hits := b.logoHits.Load(); hits != 1 {
		t.Errorf("logo server hit %d times, want once for both users", hits)
	}
}

func TestBankLogoRouteFetchesOnceForConcurrentMisses(t *testing.T) {
	b := newBankLogoFixture(t)
	if response := b.get("/v1/bank-logo/FR/Nowhere"); response.Code != http.StatusNotFound {
		t.Fatalf("warm the catalogue: status %d", response.Code)
	}
	b.logoDelay.Store(int64(300 * time.Millisecond))
	const callers = 8
	codes := make(chan int, callers)
	var started sync.WaitGroup
	started.Add(callers)
	for range callers {
		go func() {
			started.Done()
			started.Wait()
			codes <- b.getWithBearer(bankLogoPath, b.user, nil).Code
		}()
	}
	for range callers {
		if code := <-codes; code != http.StatusOK {
			t.Fatalf("concurrent request status %d", code)
		}
	}

	if hits := b.logoHits.Load(); hits != 1 {
		t.Fatalf("logo server hit %d times by %d concurrent misses, want once", hits, callers)
	}
}
