package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	sdk "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

// Gate verifies a signed assertion and accepts the configured header of a standard proxy.
type Gate struct {
	authenticator *golemisis.Authenticator
	header        string
	clock         func() time.Time
}

// OpenGate discovers the configured proxy issuer and loads its signing keys. It fails
// if the proxy configuration is invalid or the issuer or signing keys are unavailable.
func OpenGate(ctx context.Context, cfg config.Config, client *http.Client, now func() time.Time) (*Gate, error) {
	if now == nil {
		now = time.Now
	}
	settings := cfg.Proxy
	verification, err := profileOf(cfg.Auth.Profile, sdk.StandardProfile{
		AssertionType:   settings.TokenType,
		AssertionHeader: config.IsisAssertionHeader,
		GroupsClaim:     settings.GroupsClaim,
	})
	if err != nil {
		return nil, err
	}
	gateConfig := golemisis.Config{
		Mode:                golemisis.ModeGate,
		Issuer:              settings.Issuer,
		Audience:            settings.Audience,
		Origin:              cfg.Endpoints.Origin,
		TrustedProxies:      cfg.TrustedProxies,
		Profile:             &verification,
		Leeway:              leeway,
		SocketLifetime:      settings.SocketLifetime,
		HTTPClient:          client,
		Clock:               now,
		AllowInsecureIssuer: strings.HasPrefix(strings.ToLower(settings.Issuer), insecureScheme),
	}
	if cfg.Auth.Profile == config.ProfileStandard {
		gateConfig.MachineSubjectSuffix = machineSubjectEnd
	} else {
		gateConfig.PublicPathPrefix = strings.TrimPrefix(cfg.Endpoints.Issuer, cfg.Endpoints.Origin)
	}
	gate, err := golemisis.Open(ctx, gateConfig)
	if err != nil {
		return nil, err
	}
	return &Gate{authenticator: gate, header: settings.AssertionHeader, clock: now}, nil
}

// Verify checks the proxy assertion on r and returns the identity it establishes. It
// returns an error when the assertion is missing, invalid, or expired.
func (g *Gate) Verify(r *http.Request) (store.ExternalIdentity, error) {
	if !strings.EqualFold(g.header, config.IsisAssertionHeader) {
		assertion := r.Header.Get(g.header)
		if assertion == "" {
			return store.ExternalIdentity{}, golemisis.ErrNoCredential
		}
		// TODO: Remove the header translation when Golem Authenticate honours Profile.AssertionHeader.
		r = r.Clone(r.Context())
		r.Header.Set(config.IsisAssertionHeader, assertion)
	}
	verified, err := g.authenticator.Authenticate(r)
	if errors.Is(err, golemisis.ErrUnavailable) {
		return store.ExternalIdentity{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if err != nil {
		return store.ExternalIdentity{}, err
	}
	return externalIdentity(verified.Issuer, verified.Caller, verified.Session, verified.Machine), nil
}
