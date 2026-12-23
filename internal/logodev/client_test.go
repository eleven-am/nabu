package logodev_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/logodev"
	"github.com/eleven-am/nabu/internal/netaddr"
)

const testKey = "sk_secret_value"

var pngBytes = []byte("\x89PNG\r\n\x1a\nfake")

type recorded struct {
	path          string
	rawURL        string
	query         map[string]string
	authorization string
}

type fakeLogoDev struct {
	mu          sync.Mutex
	calls       []recorded
	logoHandler http.HandlerFunc
	download    http.HandlerFunc
	searchBody  string
}

func newFake(t *testing.T) (*logodev.Client, *fakeLogoDev) {
	t.Helper()
	fake := &fakeLogoDev{download: writeImage("image/png", pngBytes)}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := map[string]string{}
		for name, values := range r.URL.Query() {
			query[name] = values[0]
		}
		fake.mu.Lock()
		fake.calls = append(fake.calls, recorded{path: r.URL.Path, rawURL: r.URL.String(), query: query, authorization: r.Header.Get("Authorization")})
		fake.mu.Unlock()
		switch r.URL.Path {
		case "/v2/search":
			_, _ = w.Write([]byte(fake.searchBody))
		case "/v2/brands/logo":
			if fake.logoHandler != nil {
				fake.logoHandler(w, r)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":{"object":"image","status":"ready","url":"https://%s/signed/logo","etag":"revision-1"}}`, r.Host)
		default:
			fake.download(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client, err := logodev.NewClient(logodev.Config{BaseURL: server.URL, HTTPClient: server.Client()}, testKey)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client, fake
}

func (f *fakeLogoDev) recordedCalls() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.calls...)
}

func writeImage(contentType string, body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}
}

func fetchLogo(client *logodev.Client, domain string) (logodev.Image, error) {
	revision, err := client.Lookup(context.Background(), domain)
	if err != nil {
		return logodev.Image{}, err
	}
	return client.Download(context.Background(), revision)
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func TestNewClientRequiresAKeyAndABaseURL(t *testing.T) {
	if _, err := logodev.NewClient(logodev.DefaultConfig(), ""); !errors.Is(err, logodev.ErrKeyRequired) {
		t.Errorf("empty key: %v", err)
	}
	if _, err := logodev.NewClient(logodev.Config{}, testKey); !errors.Is(err, logodev.ErrURLRequired) {
		t.Errorf("missing base url: %v", err)
	}
}

func TestSearchSendsTheBearerKeyAndDecodesBrandsIgnoringTheirLogoURL(t *testing.T) {
	client, fake := newFake(t)
	fake.searchBody = `{"data":[{"object":"search_result","name":"Netflix","domain":"netflix.com","logo_url":"https://img.logo.dev/netflix.com?token=pk"}],"metadata":{}}`

	brands, err := client.Search(context.Background(), "netflix")
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	if len(brands) != 1 || brands[0].Name != "Netflix" || brands[0].Domain != "netflix.com" {
		t.Fatalf("brands = %+v", brands)
	}
	call := fake.recordedCalls()[0]
	if call.path != "/v2/search" || call.query["q"] != "netflix" || call.query["limit"] != "5" || call.authorization != "Bearer "+testKey {
		t.Fatalf("request = %+v", call)
	}
}

func TestSearchWithoutMatchesReturnsNoBrands(t *testing.T) {
	client, fake := newFake(t)
	fake.searchBody = `{"data":[],"metadata":{}}`
	brands, err := client.Search(context.Background(), "zzzz")
	if err != nil || len(brands) != 0 {
		t.Fatalf("brands = %+v, error = %v", brands, err)
	}
}

func TestSearchReportsStatusFailuresWithTheirRetryability(t *testing.T) {
	cases := map[int]bool{
		http.StatusInternalServerError: true,
		http.StatusTooManyRequests:     true,
		http.StatusUnauthorized:        false,
		http.StatusForbidden:           false,
		http.StatusBadRequest:          false,
	}
	for code, retryable := range cases {
		server := httptest.NewTLSServer(status(code))
		defer server.Close()
		client, err := logodev.NewClient(logodev.Config{BaseURL: server.URL, HTTPClient: server.Client()}, testKey)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.Search(context.Background(), "netflix")
		var apiErr *logodev.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != code {
			t.Fatalf("status %d: error = %v", code, err)
		}
		if apiErr.Retryable() != retryable {
			t.Errorf("status %d: retryable=%t, want %t", code, apiErr.Retryable(), retryable)
		}
	}
}

func TestSearchRefusesAMalformedResponse(t *testing.T) {
	client, fake := newFake(t)
	fake.searchBody = `[{"not":"an envelope"`
	if _, err := client.Search(context.Background(), "netflix"); err == nil {
		t.Fatal("malformed search response accepted")
	}
}

func TestLogoAsksForASmallPNGWithTheBearerKeyThenDownloadsTheSignedURLWithoutAnyCredential(t *testing.T) {
	client, fake := newFake(t)

	image, err := fetchLogo(client, "netflix.com")
	if err != nil {
		t.Fatalf("logo: %v", err)
	}

	if string(image.Bytes) != string(pngBytes) || image.ContentType != "image/png" {
		t.Fatalf("image = %q %q", image.Bytes, image.ContentType)
	}
	calls := fake.recordedCalls()
	if len(calls) != 2 {
		t.Fatalf("calls = %+v, want the logo lookup and the download", calls)
	}
	lookup, download := calls[0], calls[1]
	if lookup.path != "/v2/brands/logo" || lookup.query["domain"] != "netflix.com" || lookup.query["format"] != "png" || lookup.query["size"] != "64" || lookup.authorization != "Bearer "+testKey {
		t.Fatalf("lookup = %+v", lookup)
	}
	if download.path != "/signed/logo" || download.authorization != "" {
		t.Fatalf("download = %+v, want the signed url with no Authorization header", download)
	}
}

func TestLookupReturnsTheSignedURLAndLogoDevsETagWithoutDownloading(t *testing.T) {
	client, fake := newFake(t)

	revision, err := client.Lookup(context.Background(), "netflix.com")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}

	if revision.ETag != "revision-1" || !strings.HasSuffix(revision.URL, "/signed/logo") {
		t.Fatalf("revision = %+v", revision)
	}
	if calls := fake.recordedCalls(); len(calls) != 1 || calls[0].path != "/v2/brands/logo" {
		t.Fatalf("calls = %+v, want only the lookup", calls)
	}
}

func TestLookupRefusesAReadyResponseWithoutAnETag(t *testing.T) {
	client, fake := newFake(t)
	fake.logoHandler = func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"data":{"status":"ready","url":"https://%s/signed/logo"}}`, r.Host)
	}

	if _, err := client.Lookup(context.Background(), "netflix.com"); err == nil {
		t.Fatal("a response without an etag was accepted")
	}
}

func TestAnExpiredSignedDownloadIsRetriedRatherThanTreatedAsARejectedKey(t *testing.T) {
	client, _ := newFake(t)
	expired := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(expired.Close)

	_, err := client.Download(context.Background(), logodev.Revision{URL: expired.URL + "/signed/logo", ETag: "revision-1"})

	var notReady *logodev.NotReadyError
	if !errors.As(err, &notReady) || notReady.RetryAfter <= 0 {
		t.Fatalf("expired download error = %v, want a retry-soon NotReadyError", err)
	}
}

func TestTheKeyNeverAppearsInAnyRequestURL(t *testing.T) {
	client, fake := newFake(t)
	fake.searchBody = `{"data":[{"name":"Netflix","domain":"netflix.com"}]}`

	if _, err := client.Search(context.Background(), "netflix"); err != nil {
		t.Fatalf("search: %v", err)
	}
	if _, err := fetchLogo(client, "netflix.com"); err != nil {
		t.Fatalf("logo: %v", err)
	}

	for _, call := range fake.recordedCalls() {
		if strings.Contains(call.rawURL, testKey) {
			t.Errorf("request URL %q contains the key", call.rawURL)
		}
	}
}

func TestLogoStillIndexingIsNotReadyWithTheServersRetryDelay(t *testing.T) {
	client, fake := newFake(t)
	fake.logoHandler = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusAccepted)
	}

	_, err := fetchLogo(client, "netflix.com")

	var notReady *logodev.NotReadyError
	if !errors.As(err, &notReady) || notReady.RetryAfter != 45*time.Second {
		t.Fatalf("error = %v, want NotReadyError with 45s", err)
	}
	if errors.Is(err, logodev.ErrNoLogo) {
		t.Fatal("an indexing brand was reported as having no logo")
	}
}

func TestLogoReportsNoLogoForMissingOversizedOrNonRasterResponses(t *testing.T) {
	cases := map[string]func(*fakeLogoDev){
		"brand not found": func(f *fakeLogoDev) { f.logoHandler = status(http.StatusNotFound) },
		"download gone":   func(f *fakeLogoDev) { f.download = status(http.StatusNotFound) },
		"svg":             func(f *fakeLogoDev) { f.download = writeImage("image/svg+xml", []byte("<svg/>")) },
		"html":            func(f *fakeLogoDev) { f.download = writeImage("text/html", []byte("<html/>")) },
		"empty body":      func(f *fakeLogoDev) { f.download = writeImage("image/png", nil) },
		"oversize body":   func(f *fakeLogoDev) { f.download = writeImage("image/png", []byte(strings.Repeat("x", 600<<10))) },
	}
	for name, arrange := range cases {
		client, fake := newFake(t)
		arrange(fake)
		if _, err := fetchLogo(client, "netflix.com"); !errors.Is(err, logodev.ErrNoLogo) {
			t.Errorf("%s: error = %v, want ErrNoLogo", name, err)
		}
	}
}

func TestLogoRejectedKeyIsATerminalAPIError(t *testing.T) {
	client, fake := newFake(t)
	fake.logoHandler = status(http.StatusUnauthorized)
	_, err := fetchLogo(client, "netflix.com")
	var apiErr *logodev.APIError
	if !errors.As(err, &apiErr) || apiErr.Retryable() || apiErr.Status != http.StatusUnauthorized {
		t.Fatalf("error = %v", err)
	}
}

func TestLogoServerFailureIsAnAPIErrorNotAMissingLogo(t *testing.T) {
	client, fake := newFake(t)
	fake.logoHandler = status(http.StatusBadGateway)
	_, err := fetchLogo(client, "netflix.com")
	var apiErr *logodev.APIError
	if !errors.As(err, &apiErr) || !apiErr.Retryable() {
		t.Fatalf("error = %v", err)
	}
}

func TestTransportFailuresDoNotLeakTheKeyThroughTheRequestURL(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	url, httpClient := server.URL, server.Client()
	server.Close()
	client, err := logodev.NewClient(logodev.Config{BaseURL: url, HTTPClient: httpClient}, testKey)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	_, err = fetchLogo(client, "netflix.com")
	if err == nil {
		t.Fatal("request to a closed server succeeded")
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatalf("error leaks the key: %v", err)
	}
}

func TestDownloadRefusesAPlainHTTPURLWithoutRequestingIt(t *testing.T) {
	client, _ := newFake(t)
	var hits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeImage("image/png", pngBytes)(w, r)
	}))
	t.Cleanup(plain.Close)

	_, err := client.Download(context.Background(), logodev.Revision{URL: plain.URL + "/signed/logo", ETag: "revision-1"})

	if !errors.Is(err, logodev.ErrNoLogo) {
		t.Fatalf("error = %v, want ErrNoLogo", err)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("plain http server hit %d times", got)
	}
}

func TestDownloadRefusesARedirectDowngradingToPlainHTTP(t *testing.T) {
	var hits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeImage("image/png", pngBytes)(w, r)
	}))
	t.Cleanup(plain.Close)
	redirecting := httptest.NewTLSServer(http.RedirectHandler(plain.URL+"/signed/logo", http.StatusFound))
	t.Cleanup(redirecting.Close)
	client, err := logodev.NewClient(logodev.Config{BaseURL: redirecting.URL, HTTPClient: redirecting.Client()}, testKey)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Download(context.Background(), logodev.Revision{URL: redirecting.URL + "/signed/logo", ETag: "revision-1"})

	if !errors.Is(err, logodev.ErrNoLogo) {
		t.Fatalf("error = %v, want ErrNoLogo", err)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("plain http server hit %d times through a redirect", got)
	}
}

func TestTheDefaultClientRefusesToReachLoopback(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client, err := logodev.NewClient(logodev.Config{BaseURL: server.URL}, testKey)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Download(context.Background(), logodev.Revision{URL: server.URL + "/signed/logo", ETag: "revision-1"})

	if !errors.Is(err, netaddr.ErrNonPublicAddress) {
		t.Fatalf("error = %v, want ErrNonPublicAddress", err)
	}
}

func TestLookupAgainstAPlainHTTPBaseURLIsAMisconfigurationNotAMissingLogo(t *testing.T) {
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	client, err := logodev.NewClient(logodev.Config{BaseURL: plain.URL}, testKey)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = client.Lookup(context.Background(), "example.com")

	if err == nil || errors.Is(err, logodev.ErrNoLogo) {
		t.Fatalf("error = %v, want a non-ErrNoLogo failure", err)
	}
	if !errors.Is(err, netaddr.ErrNotHTTPS) {
		t.Fatalf("error = %v, want ErrNotHTTPS", err)
	}
}
