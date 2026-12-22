package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/secrets"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	signInStatePurpose = "oidc-flow"
	providerErrorQuery = "error"
)

type RelyingParty struct {
	app      *isis.App
	resource *isis.Resource
	source   tokenSource
}

func OpenRelyingParty(ctx context.Context, profile config.AuthProfile, settings config.OIDC, resourceURI string, sealer *secrets.Sealer, client *http.Client, now func() time.Time) (*RelyingParty, error) {
	verification, err := profileOf(profile, isis.StandardProfile{
		AccessTokenTypes: settings.AccessTokenTypes,
		GroupsClaim:      settings.GroupsClaim,
	})
	if err != nil {
		return nil, err
	}
	issuer, err := discover(ctx, settings.Issuer, verification, client, now)
	if err != nil {
		return nil, err
	}
	app, err := issuer.App(isis.AppConfig{
		ClientID:    settings.ClientID,
		Auth:        clientAuthentication(settings.ClientSecret),
		RedirectURL: settings.RedirectURL,
		Scopes:      settings.Scopes,
		StateKey:    [32]byte(sealer.DeriveKey(signInStatePurpose)),
	})
	if err != nil {
		return nil, err
	}
	resource, err := issuer.Resource(isis.ResourceConfig{URI: resourceURI, Audience: resourceURI})
	if err != nil {
		return nil, err
	}
	return &RelyingParty{app: app, resource: resource, source: tokenSource{issuer: settings.Issuer, profile: profile, groupsPath: settings.GroupsClaim}}, nil
}

func clientAuthentication(secret string) isis.ClientAuth {
	if secret == "" {
		return isis.PublicClient()
	}
	return isis.ClientSecret(secret)
}

func (p *RelyingParty) SignIn(w http.ResponseWriter, r *http.Request) error {
	return p.app.SignIn(w, r, isis.SignIn{})
}

func (p *RelyingParty) Complete(w http.ResponseWriter, r *http.Request) (store.ExternalIdentity, error) {
	signedIn, err := p.app.Complete(w, r)
	if err != nil {
		return store.ExternalIdentity{}, signInFailure(r, err)
	}
	return p.source.externalIdentity(signedIn.Caller)
}

func signInFailure(r *http.Request, err error) error {
	var refusal *isis.OAuthError
	if errors.As(err, &refusal) && r.URL.Query().Has(providerErrorQuery) {
		return fmt.Errorf("%w: %w", ErrProviderDenied, err)
	}
	return err
}

func (p *RelyingParty) SignOutURL(returnTo string) string {
	location, err := p.app.SignOutURL("", returnTo, "")
	if err != nil {
		return ""
	}
	return location
}

func (p *RelyingParty) Verify(r *http.Request) (store.ExternalIdentity, error) {
	caller, err := p.resource.Verify(r)
	if err != nil {
		return store.ExternalIdentity{}, err
	}
	return p.source.externalIdentity(caller)
}
