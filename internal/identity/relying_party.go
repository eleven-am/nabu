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

// RelyingParty signs people in through an OpenID Connect provider and verifies the
// bearer tokens that the provider issued for this application.
type RelyingParty struct {
	app      *isis.App
	resource *isis.Resource
	source   tokenSource
}

// OpenRelyingParty discovers the provider named by settings.Issuer, loads its signing
// keys, and returns a RelyingParty registered with settings.ClientID. Tokens are
// accepted when issued for resourceURI. sealer protects the state of in-flight
// sign-ins. A blank client secret makes it a public client. It performs network
// requests with client and fails when the provider is unreachable or misconfigured.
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
	return &RelyingParty{app: app, resource: resource, source: tokenSource{issuer: settings.Issuer, profile: profile}}, nil
}

func clientAuthentication(secret string) isis.ClientAuth {
	if secret == "" {
		return isis.PublicClient()
	}
	return isis.ClientSecret(secret)
}

// SignIn starts a sign-in by redirecting the browser to the provider. It also stores
// the sign-in state on w, so Complete must be called with the same browser.
func (p *RelyingParty) SignIn(w http.ResponseWriter, r *http.Request) error {
	return p.app.SignIn(w, r, isis.SignIn{})
}

// Complete finishes the sign-in on the provider's callback request r and returns the
// identity of the person who signed in. It wraps ErrProviderDenied when the provider
// sent back an error, and ErrStateMismatch when the callback does not belong to a
// sign-in started by this browser.
func (p *RelyingParty) Complete(w http.ResponseWriter, r *http.Request) (store.ExternalIdentity, error) {
	signedIn, err := p.app.Complete(w, r)
	if err != nil {
		return store.ExternalIdentity{}, signInFailure(r, err)
	}
	return p.source.externalIdentity(signedIn.Caller), nil
}

func signInFailure(r *http.Request, err error) error {
	var refusal *isis.OAuthError
	if errors.As(err, &refusal) && r.URL.Query().Has(providerErrorQuery) {
		return fmt.Errorf("%w: %w", ErrProviderDenied, err)
	}
	return err
}

// SignOutURL returns the provider address that ends the person's provider session and
// then sends the browser to returnTo. It returns an empty string when the provider
// offers no sign-out.
func (p *RelyingParty) SignOutURL(returnTo string) string {
	location, err := p.app.SignOutURL("", returnTo, "")
	if err != nil {
		return ""
	}
	return location
}

// Verify checks the bearer token on r and returns the identity it establishes. It
// returns an error when the token is missing, invalid, expired, or not issued for this
// application.
func (p *RelyingParty) Verify(r *http.Request) (store.ExternalIdentity, error) {
	caller, err := p.resource.Verify(r)
	if err != nil {
		return store.ExternalIdentity{}, err
	}
	return p.source.externalIdentity(caller), nil
}
