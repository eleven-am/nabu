package oauth

import (
	"context"
	"errors"
	"net/url"

	"github.com/eleven-am/nabu/internal/store"
)

// maxClientIDLen is the longest accepted client identifier.
const maxClientIDLen = 2048

// errUnknownClient reports a client that is not registered or whose metadata is not acceptable.
var errUnknownClient = errors.New("oauth client is not registered")

// clientDirectory finds OAuth clients, whether registered dynamically or identified by a metadata document URL.
type clientDirectory struct {
	system   store.System[store.Principal]
	deps     store.Dependencies
	metadata *metadataFetcher
}

// newClientDirectory builds a directory over the store and a metadata fetcher.
func newClientDirectory(system store.System[store.Principal], deps store.Dependencies, metadata *metadataFetcher) *clientDirectory {
	return &clientDirectory{system: system, deps: deps, metadata: metadata}
}

// isMetadataClientID reports whether a client_id is an https URL with a path, no
// fragment and no credentials, which makes it a client metadata document address.
func isMetadataClientID(clientID string) bool {
	if len(clientID) > maxClientIDLen {
		return false
	}
	parsed, err := url.Parse(clientID)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.Path != "" && parsed.Path != "/" && parsed.Fragment == "" && parsed.User == nil
}

// resolve returns the client for a client_id. A URL client_id is resolved from
// its metadata document; otherwise the client must be a dynamically registered
// one. An unknown client gives errUnknownClient.
func (d *clientDirectory) resolve(ctx context.Context, clientID string) (store.OAuthClientInfo, error) {
	if isMetadataClientID(clientID) {
		return d.resolveMetadataClient(ctx, clientID)
	}
	info, found, err := store.FindOAuthClient(ctx, d.system, clientID)
	if err != nil {
		return store.OAuthClientInfo{}, err
	}
	if !found || info.Kind != store.OAuthClientDCR {
		return store.OAuthClientInfo{}, errUnknownClient
	}
	return info, nil
}

// resolveMetadataClient returns the stored client while its cached metadata is
// still fresh, otherwise fetches the document again and stores the result.
func (d *clientDirectory) resolveMetadataClient(ctx context.Context, clientID string) (store.OAuthClientInfo, error) {
	cached, found, err := store.FindOAuthClient(ctx, d.system, clientID)
	if err != nil {
		return store.OAuthClientInfo{}, err
	}
	if found && cached.Kind == store.OAuthClientCIMD && cached.MetadataExpiresAt.After(d.deps.Now()) {
		return cached, nil
	}
	document, err := d.metadata.fetch(ctx, clientID)
	if err != nil {
		return store.OAuthClientInfo{}, err
	}
	return store.CacheMetadataOAuthClient(ctx, d.system, d.deps, document)
}
