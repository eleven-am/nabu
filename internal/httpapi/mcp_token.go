package httpapi

import (
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/store"
)

// principalExtraKey is the key under which a token's principal is kept in its extra data.
const principalExtraKey = "principal"

// TokenInfoFor describes an authenticated principal as an MCP bearer-token
// record: its scope, expiry, user id and the principal itself.
func TokenInfoFor(principal store.Principal, expiresAt time.Time) *auth.TokenInfo {
	return &auth.TokenInfo{
		Scopes:     []string{string(principal.Scope)},
		Expiration: expiresAt,
		UserID:     principal.UserID.String(),
		Extra:      map[string]any{principalExtraKey: principal},
	}
}

// PrincipalOfToken returns the principal stored in the token record by
// TokenInfoFor; ok is false for a nil token or one whose principal is not authenticated.
func PrincipalOfToken(info *auth.TokenInfo) (store.Principal, bool) {
	if info == nil {
		return store.Principal{}, false
	}
	principal, ok := info.Extra[principalExtraKey].(store.Principal)
	return principal, ok && principal.Authenticated
}
