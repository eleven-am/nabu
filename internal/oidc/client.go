package oidc

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	goidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/proxyauth"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	accessTokenType = "at+jwt"
	emailClaim      = "email"
	nameClaim       = "name"
	usernameClaim   = "preferred_username"
	scopeClaim      = "scope"
)

var (
	ErrStateMismatch  = errors.New("the sign-in response does not belong to this sign-in attempt")
	ErrProviderDenied = errors.New("the identity provider refused the sign-in")
	ErrIdentityToken  = errors.New("the identity provider returned an unusable identity token")
)

type Client struct {
	settings   config.OIDC
	oauth      oauth2.Config
	verifier   *goidc.IDTokenVerifier
	endSession string
	http       *http.Client
	now        func() time.Time
}

func New(ctx context.Context, settings config.OIDC, httpClient *http.Client, now func() time.Time) (*Client, error) {
	provider, err := goidc.NewProvider(goidc.ClientContext(ctx, httpClient), settings.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover oidc issuer %q: %w", settings.Issuer, err)
	}
	var metadata struct {
		EndSessionEndpoint string `json:"end_session_endpoint"`
	}
	if err = provider.Claims(&metadata); err != nil {
		return nil, fmt.Errorf("read oidc issuer metadata: %w", err)
	}
	return &Client{
		settings: settings,
		oauth: oauth2.Config{
			ClientID:     settings.ClientID,
			ClientSecret: settings.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  settings.RedirectURL,
			Scopes:       settings.Scopes,
		},
		verifier:   provider.Verifier(&goidc.Config{ClientID: settings.ClientID, Now: now}),
		endSession: metadata.EndSessionEndpoint,
		http:       httpClient,
		now:        now,
	}, nil
}

func (c *Client) Begin() (string, Flow, error) {
	flow, err := newFlow(oauth2.GenerateVerifier(), c.now())
	if err != nil {
		return "", Flow{}, err
	}
	location := c.oauth.AuthCodeURL(flow.State,
		oauth2.S256ChallengeOption(flow.Verifier),
		oauth2.SetAuthURLParam("nonce", flow.Nonce))
	return location, flow, nil
}

func (c *Client) Complete(ctx context.Context, flow Flow, response url.Values) (store.ExternalIdentity, error) {
	if subtle.ConstantTimeCompare([]byte(response.Get("state")), []byte(flow.State)) != 1 {
		return store.ExternalIdentity{}, ErrStateMismatch
	}
	if reason := response.Get("error"); reason != "" {
		return store.ExternalIdentity{}, fmt.Errorf("%w: %s", ErrProviderDenied, reason)
	}
	ctx = goidc.ClientContext(ctx, c.http)
	token, err := c.oauth.Exchange(ctx, response.Get("code"), oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return store.ExternalIdentity{}, fmt.Errorf("exchange the authorization code: %w", err)
	}
	return c.identityOf(ctx, token, flow.Nonce)
}

func (c *Client) identityOf(ctx context.Context, token *oauth2.Token, nonce string) (store.ExternalIdentity, error) {
	raw, _ := token.Extra("id_token").(string)
	if raw == "" {
		return store.ExternalIdentity{}, fmt.Errorf("%w: no id_token in the token response", ErrIdentityToken)
	}
	idToken, err := c.verifier.Verify(ctx, raw)
	if err != nil {
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", ErrIdentityToken, err)
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(nonce)) != 1 {
		return store.ExternalIdentity{}, fmt.Errorf("%w: nonce mismatch", ErrIdentityToken)
	}
	var claims map[string]any
	if err = idToken.Claims(&claims); err != nil {
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", ErrIdentityToken, err)
	}
	verified, _ := claims["email_verified"].(bool)
	return store.ExternalIdentity{
		Issuer:        c.settings.Issuer,
		Subject:       idToken.Subject,
		Email:         proxyauth.TextClaim(claims[emailClaim]),
		EmailVerified: verified,
		Name:          displayName(claims),
		Groups:        groupsOf(claims[c.settings.GroupsClaim]),
		ValidUntil:    idToken.Expiry,
	}, nil
}

func displayName(claims map[string]any) string {
	if name := proxyauth.TextClaim(claims[nameClaim]); name != "" {
		return name
	}
	return proxyauth.TextClaim(claims[usernameClaim])
}

func groupsOf(value any) []string {
	groups, _ := proxyauth.ListClaim(value)
	return groups
}

func (c *Client) EndSessionURL(returnTo string) string {
	if c.endSession == "" {
		return ""
	}
	target, err := url.Parse(c.endSession)
	if err != nil {
		return ""
	}
	query := target.Query()
	query.Set("client_id", c.settings.ClientID)
	query.Set("post_logout_redirect_uri", returnTo)
	target.RawQuery = query.Encode()
	return target.String()
}

func (c *Client) AccessTokens(ctx context.Context, resource string) (*proxyauth.Verifier, error) {
	return proxyauth.New(ctx, config.Proxy{
		Issuer:      c.settings.Issuer,
		Audience:    resource,
		TokenType:   accessTokenType,
		EmailClaim:  emailClaim,
		NameClaim:   nameClaim,
		GroupsClaim: c.settings.GroupsClaim,
		ScopeClaim:  scopeClaim,
	}, c.http, c.now)
}
