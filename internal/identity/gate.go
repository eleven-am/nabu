package identity

import (
	"context"
	"net/http"
	"time"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

type Gate struct {
	gate   *isis.Gate
	source tokenSource
}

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
	return &Gate{gate: gate, source: tokenSource{issuer: settings.Issuer, profile: profile, groupsPath: settings.GroupsClaim}}, nil
}

func (g *Gate) Verify(r *http.Request) (store.ExternalIdentity, error) {
	caller, err := g.gate.Verify(r)
	if err != nil {
		return store.ExternalIdentity{}, err
	}
	return g.source.externalIdentity(caller)
}
