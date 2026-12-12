package oauth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/store"
)

const PrincipalExtraKey = "principal"

var errVerificationUnavailable = errors.New("token verification is unavailable")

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
		return &auth.TokenInfo{
			Scopes:     []string{string(principal.Scope)},
			Expiration: credential.ExpiresAt,
			UserID:     principal.UserID.String(),
			Extra:      map[string]any{PrincipalExtraKey: principal},
		}, nil
	}
}
