package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	// Limits on fetching a client metadata document: timeout, size, and how long a
	// cached document may be used (default one hour, at most 24 hours); and the longest client name.
	metadataFetchTimeout = 5 * time.Second
	metadataMaxBytes     = 64 << 10
	metadataMaxTTL       = 24 * time.Hour
	metadataDefaultTTL   = time.Hour
	maxClientNameLen     = 100
)

var (
	// errBlockedAddress reports a metadata host that resolves to a non-public
	// address; errClientMetadata marks a metadata document that cannot be used, and
	// counts as an unknown client.
	errBlockedAddress = errors.New("client metadata host resolves to a non-public address")
	errClientMetadata = fmt.Errorf("%w: client metadata document is not acceptable", errUnknownClient)
)

// metadataDocument is the client metadata document a client_id URL serves.
type metadataDocument struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// metadataFetcher downloads client metadata documents with a bounded HTTP client
// that does not follow redirects.
type metadataFetcher struct {
	client *http.Client
	now    func() time.Time
}

// newMetadataFetcher builds a fetcher over the given transport, defaulting to one
// that only connects to public addresses.
func newMetadataFetcher(transport http.RoundTripper, now func() time.Time) *metadataFetcher {
	if transport == nil {
		transport = publicOnlyTransport()
	}
	return &metadataFetcher{
		client: &http.Client{
			Transport:     transport,
			Timeout:       metadataFetchTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now: now,
	}
}

// publicOnlyTransport returns a transport that refuses to connect to non-public
// addresses and ignores proxy settings.
func publicOnlyTransport() http.RoundTripper {
	dialer := &net.Dialer{Timeout: metadataFetchTimeout, Control: refuseNonPublicAddress}
	return &http.Transport{DialContext: dialer.DialContext, Proxy: nil, TLSHandshakeTimeout: metadataFetchTimeout}
}

// refuseNonPublicAddress is a dialer control that rejects a connection whose
// resolved address is not public, so a metadata URL cannot reach internal services.
func refuseNonPublicAddress(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !netaddr.IsPublic(target.Addr()) {
		return errBlockedAddress
	}
	return nil
}

// fetch downloads and validates the metadata document at clientID. The response
// must be 200, at most 64 KiB, valid JSON whose client_id equals the URL, with
// acceptable redirect URIs and name; the result's expiry follows Cache-Control.
// Any failure is reported as an unknown client.
func (f *metadataFetcher) fetch(ctx context.Context, clientID string) (store.MetadataOAuthClient, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, nil)
	if err != nil {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: %w", errClientMetadata, err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := f.client.Do(request)
	if err != nil {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: fetch: %w", errClientMetadata, err)
	}
	body, err := readLimited(response.Body)
	if err != nil {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: read: %w", errClientMetadata, err)
	}
	if response.StatusCode != http.StatusOK {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: status %d", errClientMetadata, response.StatusCode)
	}
	if len(body) > metadataMaxBytes {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: document exceeds %d bytes", errClientMetadata, metadataMaxBytes)
	}
	var document metadataDocument
	if err := json.Unmarshal(body, &document); err != nil {
		return store.MetadataOAuthClient{}, fmt.Errorf("%w: decode: %w", errClientMetadata, err)
	}
	if err := document.validate(clientID); err != nil {
		return store.MetadataOAuthClient{}, err
	}
	return store.MetadataOAuthClient{
		ClientID:     clientID,
		Name:         document.displayName(),
		RedirectURIs: document.RedirectURIs,
		ExpiresAt:    f.now().Add(cacheLifetime(response.Header.Get("Cache-Control"))),
	}, nil
}

// readLimited reads at most the maximum document size plus one byte (so an oversize document can be detected) and closes the body.
func readLimited(body io.ReadCloser) ([]byte, error) {
	data, readErr := io.ReadAll(io.LimitReader(body, metadataMaxBytes+1))
	return data, errors.Join(readErr, body.Close())
}

// validate checks that the document describes clientID, uses no client
// authentication, has acceptable redirect URIs and a name within the limit.
func (d metadataDocument) validate(clientID string) error {
	switch {
	case d.ClientID != clientID:
		return fmt.Errorf("%w: client_id does not match the document url", errClientMetadata)
	case d.TokenEndpointAuthMethod != "" && d.TokenEndpointAuthMethod != "none":
		return fmt.Errorf("%w: token_endpoint_auth_method must be none", errClientMetadata)
	case !validRedirectURIs(d.RedirectURIs):
		return fmt.Errorf("%w: redirect_uris are not acceptable", errClientMetadata)
	case len([]rune(d.ClientName)) > maxClientNameLen:
		return fmt.Errorf("%w: client_name is too long", errClientMetadata)
	}
	return nil
}

// displayName is the client name, or the document's host when it has none.
func (d metadataDocument) displayName() string {
	if d.ClientName != "" {
		return d.ClientName
	}
	return hostOf(d.ClientID)
}

// cacheLifetime returns how long a document may be cached: its max-age, at most
// 24 hours, one hour when unspecified, and none for no-store, no-cache or an
// unreadable max-age.
func cacheLifetime(cacheControl string) time.Duration {
	lifetime := metadataDefaultTTL
	for _, directive := range strings.Split(cacheControl, ",") {
		directive = strings.ToLower(strings.TrimSpace(directive))
		if directive == "no-store" || directive == "no-cache" {
			return 0
		}
		if seconds, found := strings.CutPrefix(directive, "max-age="); found {
			parsed, err := strconv.ParseInt(seconds, 10, 64)
			if err != nil || parsed < 0 {
				return 0
			}
			lifetime = time.Duration(parsed) * time.Second
		}
	}
	return min(lifetime, metadataMaxTTL)
}
