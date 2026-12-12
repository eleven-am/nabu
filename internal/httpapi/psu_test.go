package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/publicaddress"
	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

func withTrustedProxy(prefix string) fixtureOption {
	return func(config *httpapi.Config) {
		config.TrustedProxies = []netip.Prefix{netip.MustParsePrefix(prefix)}
	}
}

func syncableUser(t *testing.T, f *fixture) storetest.TestUser {
	t.Helper()
	user := f.env.AddUser(t, "alice", store.RoleMember)
	f.env.ConfigureBanking(t)
	if _, err := f.env.System.BankSessions.Create(context.Background(), store.BankSessions.Create(
		store.BankSessions.UserID.Create(user.ID),
		store.BankSessions.ExternalSessionID.Create("session-alice"),
		store.BankSessions.AspspName.Create("Bank"),
		store.BankSessions.AspspCountry.Create("FR"),
		store.BankSessions.ValidUntil.Create(f.env.Clock.Now().Add(30*24*time.Hour)),
	)); err != nil {
		t.Fatalf("create bank session: %v", err)
	}
	return user
}

const proxiedBrowser = "1.1.1.1, 10.0.0.9"

func (f *fixture) requestSyncFromBrowser(user storetest.TestUser, forwardedFor string) {
	f.t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(f.graphQLBody(`mutation { requestSync { id } }`)))
	request.RemoteAddr = "10.0.0.2:4100"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", bearer(f.jwtFor(user)))
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 Test")
	request.Header.Set("Accept-Language", "fr-FR")
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	if body := bodyOf(f.t, recorder); recorder.Code != http.StatusOK || strings.Contains(body, `"errors"`) {
		f.t.Fatalf("requestSync answered %d %s", recorder.Code, body)
	}
}

func storedPSUHeaders(t *testing.T, f *fixture, user storetest.TestUser) (enablebanking.PSUHeaders, bool) {
	t.Helper()
	row, found, err := f.env.System.SyncRuns.FindFirst(context.Background(),
		store.SyncRuns.Where(store.SyncRuns.UserID.Eq(user.ID)), store.SyncRuns.Select(store.SyncRuns.PSUHeaders))
	if err != nil || !found {
		t.Fatalf("read sync run: found=%v err=%v", found, err)
	}
	encoded, present := golem.Value(row, store.SyncRuns.PSUHeaders).Get()
	if !present {
		return nil, false
	}
	var headers enablebanking.PSUHeaders
	if err := json.Unmarshal([]byte(encoded), &headers); err != nil {
		t.Fatalf("decode stored headers: %v", err)
	}
	return headers, true
}

func bankRequiresTheClientAddress(f *fixture) {
	f.env.BankCatalogue.SetASPSPs("FR", enablebanking.ASPSPEntry{Name: "Bank", Country: "FR", RequiredPSUHeaders: []string{"Psu-Ip-Address"}})
}

func TestASignedInBrowserSyncRequestKeepsItsUserHeadersOnTheRunWithTheProxiedClientAddress(t *testing.T) {
	f := newFixture(t, withTrustedProxy("10.0.0.0/8"))
	alice := syncableUser(t, f)
	bankRequiresTheClientAddress(f)

	f.requestSyncFromBrowser(alice, proxiedBrowser)

	headers, present := storedPSUHeaders(t, f, alice)
	if !present {
		t.Fatal("the manual run kept no user headers")
	}
	for name, value := range map[string]string{"Psu-Ip-Address": "1.1.1.1", "Psu-User-Agent": "Mozilla/5.0 Test", "Psu-Accept-Language": "fr-FR"} {
		if headers[name] != value {
			t.Errorf("%s = %q, want %q", name, headers[name], value)
		}
	}
	if strings.Contains(f.logs.String(), "1.1.1.1") || strings.Contains(f.logs.String(), "Mozilla/5.0 Test") {
		t.Fatalf("the request log carries user headers: %s", f.logs.String())
	}
}

func TestABrowserReachingNabuFromAPrivateAddressIsNotTakenAsPresent(t *testing.T) {
	f := newFixture(t)
	alice := syncableUser(t, f)
	bankRequiresTheClientAddress(f)

	f.requestSyncFromBrowser(alice, "")

	if headers, present := storedPSUHeaders(t, f, alice); present {
		t.Fatalf("a request from a private peer kept user headers %v, want a background run", headers)
	}
}

func withPSUPublicAddress(address string) fixtureOption {
	return func(config *httpapi.Config) {
		config.NetworkAddress = publicaddress.Fixed(netip.MustParseAddr(address))
	}
}

func TestABrowserOnTheOperatorsPrivateNetworkIsPresentAsTheNetworksPublicAddress(t *testing.T) {
	f := newFixture(t, withPSUPublicAddress("8.8.8.8"))
	alice := syncableUser(t, f)
	bankRequiresTheClientAddress(f)

	f.requestSyncFromBrowser(alice, "")

	headers, present := storedPSUHeaders(t, f, alice)
	if !present {
		t.Fatal("a request from the operator's private network kept no user headers, want a present run")
	}
	for name, value := range map[string]string{"Psu-Ip-Address": "8.8.8.8", "Psu-User-Agent": "Mozilla/5.0 Test", "Psu-Accept-Language": "fr-FR"} {
		if headers[name] != value {
			t.Errorf("%s = %q, want %q", name, headers[name], value)
		}
	}
}

func TestABrowserWithItsOwnPublicAddressKeepsItEvenWhenTheNetworkAddressIsSet(t *testing.T) {
	f := newFixture(t, withTrustedProxy("10.0.0.0/8"), withPSUPublicAddress("8.8.8.8"))
	alice := syncableUser(t, f)
	bankRequiresTheClientAddress(f)

	f.requestSyncFromBrowser(alice, proxiedBrowser)

	headers, _ := storedPSUHeaders(t, f, alice)
	if headers["Psu-Ip-Address"] != "1.1.1.1" {
		t.Fatalf("Psu-Ip-Address = %q, want the browser's own public address 1.1.1.1", headers["Psu-Ip-Address"])
	}
}

func TestARequestForwardedByAnUntrustedPrivateProxyIsNotTakenAsPresent(t *testing.T) {
	for name, header := range map[string]string{"X-Forwarded-For": "X-Forwarded-For", "Forwarded": "Forwarded"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, withPSUPublicAddress("8.8.8.8"))
			alice := syncableUser(t, f)
			bankRequiresTheClientAddress(f)

			f.requestSyncThroughProxy(alice, header)

			if headers, present := storedPSUHeaders(t, f, alice); present {
				t.Fatalf("a request forwarded by an untrusted proxy kept user headers %v, want a background run", headers)
			}
			if warnings := strings.Count(f.logs.String(), "NABU_TRUSTED_PROXIES"); warnings != 1 {
				t.Fatalf("logged %d warnings naming NABU_TRUSTED_PROXIES, want exactly one: %s", warnings, f.logs.String())
			}
		})
	}
}

func (f *fixture) requestSyncThroughProxy(user storetest.TestUser, header string) {
	f.t.Helper()
	for _, query := range []string{`mutation { requestSync { id } }`, `query { __typename }`} {
		request := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(f.graphQLBody(query)))
		request.RemoteAddr = "172.18.0.4:4100"
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", bearer(f.jwtFor(user)))
		request.Header.Set(header, forwardedValueOf(header))
		request.Header.Set("User-Agent", "Mozilla/5.0 Test")
		recorder := httptest.NewRecorder()
		f.handler.ServeHTTP(recorder, request)
		if body := bodyOf(f.t, recorder); recorder.Code != http.StatusOK || strings.Contains(body, `"errors"`) {
			f.t.Fatalf("%s answered %d %s", query, recorder.Code, body)
		}
	}
}

func forwardedValueOf(header string) string {
	if header == "Forwarded" {
		return "for=1.1.1.1"
	}
	return "1.1.1.1"
}
