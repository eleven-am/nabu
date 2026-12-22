package identity

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
)

const (
	leeway          = 30 * time.Second
	accessTokenType = "at+jwt"
	insecureScheme  = "http://"
)

var signingAlgorithms = []string{"RS256", "ES256"}

var (
	ErrUnavailable    = isis.ErrKeysUnavailable
	ErrStateMismatch  = isis.ErrStateMismatch
	ErrProviderDenied = errors.New("the identity provider refused the sign-in")
)

func profileOf(profile config.AuthProfile, standard isis.StandardProfile) (isis.Profile, error) {
	if profile == config.ProfileIsis {
		return isis.ProfileIsis(), nil
	}
	standard.Algorithms = signingAlgorithms
	standard.AccessTokenType = accessTokenType
	return isis.Standard(standard)
}

func discover(ctx context.Context, issuerURL string, profile isis.Profile, client *http.Client, now func() time.Time) (*isis.Issuer, error) {
	options := []isis.Option{isis.WithProfile(profile), isis.WithHTTPClient(client), isis.WithClock(now), isis.WithLeeway(leeway)}
	if strings.HasPrefix(strings.ToLower(issuerURL), insecureScheme) {
		options = append(options, isis.WithAllowInsecureRequests())
	}
	return isis.Discover(ctx, issuerURL, options...)
}
