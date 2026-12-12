package oauth

import (
	"context"
	"errors"
	"net/url"

	"github.com/eleven-am/nabu/internal/store"
)

const maxClientIDLen = 2048

var errUnknownClient = errors.New("oauth client is not registered")

type clientDirectory struct {
	system   store.System[store.Principal]
	deps     store.Dependencies
	metadata *metadataFetcher
}

func newClientDirectory(system store.System[store.Principal], deps store.Dependencies, metadata *metadataFetcher) *clientDirectory {
	return &clientDirectory{system: system, deps: deps, metadata: metadata}
}

func isMetadataClientID(clientID string) bool {
	if len(clientID) > maxClientIDLen {
		return false
	}
	parsed, err := url.Parse(clientID)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.Path != "" && parsed.Path != "/" && parsed.Fragment == "" && parsed.User == nil
}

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
