package httpapi

import "net/http"

// uiContentSecurityPolicy restricts the UI to same-origin scripts, styles, images (and data: images), fonts and connections, and forbids framing, plugins and a base element.
const uiContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"

// withUISecurityHeaders sets the content security policy, X-Frame-Options DENY,
// nosniff and a same-origin referrer policy on every response of next.
func withUISecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", uiContentSecurityPolicy)
		header.Set("X-Frame-Options", "DENY")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}
