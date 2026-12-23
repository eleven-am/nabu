package httpapi

import (
	"net/http"
	"strings"
)

// apiNamespaces are the path prefixes reserved for the API; the UI never answers under them.
var apiNamespaces = []string{"/v1/", "/oauth/", "/.well-known/", "/graphql/", "/mcp/"}

// uiMount serves the UI with security headers for every path outside the API
// namespaces; a path inside one that no route handled gets 404 rather than the UI.
func uiMount(ui http.Handler) http.Handler {
	app := withUISecurityHeaders(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if inAPINamespace(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

// inAPINamespace reports whether path starts with a reserved API prefix.
func inAPINamespace(path string) bool {
	for _, namespace := range apiNamespaces {
		if strings.HasPrefix(path, namespace) {
			return true
		}
	}
	return false
}
