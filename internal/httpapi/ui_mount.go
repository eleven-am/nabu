package httpapi

import (
	"net/http"
	"strings"
)

var apiNamespaces = []string{"/v1/", "/oauth/", "/.well-known/", "/graphql/", "/mcp/"}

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

func inAPINamespace(path string) bool {
	for _, namespace := range apiNamespaces {
		if strings.HasPrefix(path, namespace) {
			return true
		}
	}
	return false
}
