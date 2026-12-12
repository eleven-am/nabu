package oauth

import (
	"strings"

	"github.com/eleven-am/nabu/internal/store"
)

func parseScope(raw string) (store.Scope, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return store.ScopeRead, true
	}
	scope := store.ScopeRead
	for _, field := range fields {
		switch store.Scope(field) {
		case store.ScopeRead:
		case store.ScopeReadWrite:
			scope = store.ScopeReadWrite
		default:
			return "", false
		}
	}
	return scope, true
}

func supportedScopes() []string {
	return []string{string(store.ScopeRead), string(store.ScopeReadWrite)}
}
