package identity

import (
	"context"
	"net/http"
	"time"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

// Gate authenticates requests that a trusted reverse proxy has already authenticated,
// by verifying the signed assertion the proxy attaches.
type Gate struct {
	gate   *isis.Gate
	source tokenSource
}

// OpenGate discovers the identity provider named by settings.Issuer, loads its signing
// keys, and returns a Gate that accepts assertions issued for settings.Audience.
// profile selects how assertions are interpreted. It performs network requests with
// client and fails when the issuer is unreachable or its keys cannot be loaded.
func OpenGate(ctx context.Context, profile config.AuthProfile, settings config.Proxy, client *http.Client, now func() time.Time) (*Gate, error) {
	verification, err := profileOf(profile, isis.StandardProfile{
		AssertionType:   settings.TokenType,
		AssertionHeader: settings.AssertionHeader,
		GroupsClaim:     settings.GroupsClaim,
	})
	if err != nil {
		return nil, err
	}
	issuer, err := discover(ctx, settings.Issuer, verification, client, now)
	if err != nil {
		return nil, err
	}
	gate, err := issuer.Gate(settings.Audience)
	if err != nil {
		return nil, err
	}
	return &Gate{gate: gate, source: tokenSource{issuer: settings.Issuer, profile: profile}}, nil
}

// Verify checks the proxy assertion on r and returns the identity it establishes. It
// returns an error when the assertion is missing, invalid, or expired.
func (g *Gate) Verify(r *http.Request) (store.ExternalIdentity, error) {
	caller, err := g.gate.Verify(r)
	if err != nil {
		return store.ExternalIdentity{}, err
	}
	return g.source.externalIdentity(caller), nil
}
