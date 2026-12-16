package httpapi

import (
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/eleven-am/nabu/internal/store"
)

const principalExtraKey = "principal"

func TokenInfoFor(principal store.Principal, expiresAt time.Time) *auth.TokenInfo {
	return &auth.TokenInfo{
		Scopes:     []string{string(principal.Scope)},
		Expiration: expiresAt,
		UserID:     principal.UserID.String(),
		Extra:      map[string]any{principalExtraKey: principal},
	}
}

func PrincipalOfToken(info *auth.TokenInfo) (store.Principal, bool) {
	if info == nil {
		return store.Principal{}, false
	}
	principal, ok := info.Extra[principalExtraKey].(store.Principal)
	return principal, ok && principal.Authenticated
}
