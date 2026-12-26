package oauth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

// errVerificationUnavailable reports that a token could not be checked, as opposed to being invalid.
var errVerificationUnavailable = errors.New("token verification is unavailable")

// NewVerifier returns the token verifier of the MCP endpoint. It checks the
// bearer token with the store and returns its principal and expiry. A rejected
// token, and a browser-session (JWT) credential, which is not valid for MCP, are
// reported as invalid tokens; any other failure is logged and reported as
// verification unavailable.
func NewVerifier(system store.System[store.Principal], deps store.Dependencies, log *slog.Logger) auth.TokenVerifier {
	return func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		principal, credential, err := store.AuthenticateBearer(ctx, system, deps, raw)
		if errors.Is(err, store.ErrCredentialRejected) || (err == nil && credential.Kind == store.CredentialJWT) {
			return nil, auth.ErrInvalidToken
		}
		if err != nil {
			log.ErrorContext(ctx, "verify mcp bearer token", "error", err)
			return nil, errVerificationUnavailable
		}
		return httpapi.TokenInfoFor(principal, credential.ExpiresAt), nil
	}
}
