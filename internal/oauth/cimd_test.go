package oauth_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/oauth"
)

type documentHost struct {
	server *httptest.Server
	hits   atomic.Int32
	status int
	header http.Header
	body   func(clientID string) string
}

func newDocumentHost(t *testing.T) *documentHost {
	t.Helper()
	host := &documentHost{status: http.StatusOK, header: http.Header{}}
	host.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host.hits.Add(1)
		for name, values := range host.header {
			w.Header()[name] = values
		}
		w.WriteHeader(host.status)
		_, _ = fmt.Fprint(w, host.body(host.server.URL+r.URL.Path))
	}))
	t.Cleanup(host.server.Close)
	host.body = func(clientID string) string {
		return fmt.Sprintf(`{"client_id":%q,"client_name":"Document Client","redirect_uris":[%q],"token_endpoint_auth_method":"none"}`, clientID, callbackURL)
	}
	return host
}

func (h *documentHost) clientID() string {
	return h.server.URL + "/client.json"
}

func TestAuthorizeResolvesAClientIDMetadataDocument(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)

	response := f.authorize(f.authorizeValues(host.clientID()))

	if response.StatusCode != http.StatusFound || locationOf(t, response).Path != "/consent" {
		t.Fatalf("status=%d, want the consent redirect", response.StatusCode)
	}
	view := decodeBody[consentRequestReply](t, f.consentRequest(locationOf(t, response).Query().Get("request")))
	if view.Client.Name != "Document Client" || view.Client.Kind != "metadata_document" || view.Client.Host != strings.TrimPrefix(host.server.URL, "https://") {
		t.Fatalf("consent view client = %+v, want the document's name, kind and host", view.Client)
	}
}

func TestMetadataClientCompletesTheWholeFlow(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)

	tokens := f.issuedTokens(host.clientID())

	if !f.authenticates(tokens.AccessToken) {
		t.Fatal("token issued to a metadata-document client does not authenticate")
	}
}

func TestMetadataDocumentIsCachedForItsMaxAge(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)
	host.header.Set("Cache-Control", "public, max-age=600")

	f.authorize(f.authorizeValues(host.clientID()))
	f.authorize(f.authorizeValues(host.clientID()))
	if host.hits.Load() != 1 {
		t.Fatalf("document fetched %d times within its max-age, want 1", host.hits.Load())
	}

	f.env.Clock.Advance(601 * time.Second)
	f.authorize(f.authorizeValues(host.clientID()))
	if host.hits.Load() != 2 {
		t.Fatalf("document fetched %d times after expiry, want 2", host.hits.Load())
	}
}

func TestMetadataDocumentIsNotCachedWhenTheHostForbidsIt(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)
	host.header.Set("Cache-Control", "no-store")

	f.authorize(f.authorizeValues(host.clientID()))
	f.authorize(f.authorizeValues(host.clientID()))

	if host.hits.Load() != 2 {
		t.Fatalf("document fetched %d times despite no-store, want 2", host.hits.Load())
	}
}

func TestMetadataDocumentCacheLifetimeIsCappedAtADay(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)
	host.header.Set("Cache-Control", "max-age=31536000")

	f.authorize(f.authorizeValues(host.clientID()))
	f.env.Clock.Advance(24*time.Hour + time.Second)
	f.authorize(f.authorizeValues(host.clientID()))

	if host.hits.Load() != 2 {
		t.Fatalf("document fetched %d times, want a refetch after the 24h cap", host.hits.Load())
	}
}

func TestAuthorizeRefusesUnacceptableMetadataDocuments(t *testing.T) {
	cases := []struct {
		name   string
		status int
		header http.Header
		body   func(string) string
	}{
		{"client id of another document", http.StatusOK, nil, func(string) string {
			return fmt.Sprintf(`{"client_id":"https://other.test/client.json","redirect_uris":[%q]}`, callbackURL)
		}},
		{"confidential auth method", http.StatusOK, nil, func(id string) string {
			return fmt.Sprintf(`{"client_id":%q,"redirect_uris":[%q],"token_endpoint_auth_method":"client_secret_post"}`, id, callbackURL)
		}},
		{"redirect over plain http", http.StatusOK, nil, func(id string) string {
			return fmt.Sprintf(`{"client_id":%q,"redirect_uris":["http://example.com/cb"]}`, id)
		}},
		{"no redirects", http.StatusOK, nil, func(id string) string {
			return fmt.Sprintf(`{"client_id":%q,"redirect_uris":[]}`, id)
		}},
		{"overlong name", http.StatusOK, nil, func(id string) string {
			return fmt.Sprintf(`{"client_id":%q,"client_name":%q,"redirect_uris":[%q]}`, id, strings.Repeat("n", 101), callbackURL)
		}},
		{"not json", http.StatusOK, nil, func(string) string { return "<html>" }},
		{"oversized document", http.StatusOK, nil, func(id string) string {
			return fmt.Sprintf(`{"client_id":%q,"redirect_uris":[%q],"padding":%q}`, id, callbackURL, strings.Repeat("p", 70<<10))
		}},
		{"server error", http.StatusInternalServerError, nil, func(string) string { return "{}" }},
		{"redirecting host", http.StatusFound, http.Header{"Location": {"https://elsewhere.test/client.json"}}, func(string) string { return "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			host := newDocumentHost(t)
			host.status = tc.status
			if tc.header != nil {
				host.header = tc.header
			}
			host.body = tc.body

			response := f.authorize(f.authorizeValues(host.clientID()))

			requireErrorPageRedirect(t, response, "client_unknown")
		})
	}
}

func TestAuthorizeRefusesARedirectNotListedInTheDocument(t *testing.T) {
	f := newFixture(t)
	host := newDocumentHost(t)
	values := f.authorizeValues(host.clientID())
	values.Set("redirect_uri", "https://evil.test/cb")

	requireErrorPageRedirect(t, f.authorize(values), "redirect_unregistered")
}

func TestProductionFetcherRefusesLoopbackHosts(t *testing.T) {
	f := newFixture(t, func(config *oauth.Config) { config.MetadataFetcher = nil })
	host := newDocumentHost(t)

	response := f.authorize(f.authorizeValues(host.clientID()))

	requireErrorPageRedirect(t, response, "client_unknown")
	if host.hits.Load() != 0 {
		t.Fatalf("hits=%d, want no request reaching a loopback host", host.hits.Load())
	}
}

func TestPlainHTTPClientIDsAreNotMetadataDocuments(t *testing.T) {
	f := newFixture(t)

	response := f.authorize(f.authorizeValues("http://client.test/client.json"))

	requireErrorPageRedirect(t, response, "client_unknown")
}

func requireErrorPageRedirect(t *testing.T, response *http.Response, reason string) {
	t.Helper()
	location, err := url.Parse(response.Header.Get("Location"))
	if err != nil || response.StatusCode != http.StatusSeeOther || location.Path != "/consent/error" || location.Query().Get("reason") != reason {
		t.Fatalf("status=%d location=%q, want a 303 to the error page with reason %q", response.StatusCode, response.Header.Get("Location"), reason)
	}
}
