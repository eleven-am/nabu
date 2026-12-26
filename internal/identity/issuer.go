package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
)

const (
	leeway         = golemisis.DefaultLeeway
	insecureScheme = "http://"
)

// Errors reported by the identity provider. ErrUnavailable means the provider's
// signing keys could not be fetched, ErrStateMismatch means a sign-in callback does not
// match the sign-in that started it, and ErrProviderDenied means the provider refused
// the sign-in itself.
var (
	ErrUnavailable    = isis.ErrKeysUnavailable
	ErrStateMismatch  = isis.ErrStateMismatch
	ErrProviderDenied = errors.New("the identity provider refused the sign-in")
)

func profileOf(profile config.AuthProfile, standard isis.StandardProfile) (isis.Profile, error) {
	if profile == config.ProfileIsis {
		return isis.ProfileIsis(), nil
	}
	return isis.Standard(standard)
}

func discover(ctx context.Context, issuerURL string, profile isis.Profile, client *http.Client, now func() time.Time) (*isis.Issuer, error) {
	options := []isis.Option{isis.WithProfile(profile), isis.WithHTTPClient(client), isis.WithClock(now), isis.WithLeeway(leeway)}
	if strings.HasPrefix(strings.ToLower(issuerURL), insecureScheme) {
		options = append(options, isis.WithAllowInsecureRequests())
	}
	issuer, err := isis.Discover(ctx, issuerURL, options...)
	if err != nil {
		return nil, err
	}
	if err = issuer.Ready(ctx); err != nil {
		return nil, fmt.Errorf("load the signing keys of issuer %q: %w", issuerURL, err)
	}
	return issuer, nil
}
