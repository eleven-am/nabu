package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSessionCookieIsHostPrefixedAndSecureOverHTTPS(t *testing.T) {
	endpoints := NewEndpoints("https://nabu.example.com")

	assert.Equal(t, SessionCookie{Name: "__Host-nabu_session", Secure: true}, endpoints.SessionCookie)
}

func TestSessionCookieIsPlainOverLoopbackHTTP(t *testing.T) {
	endpoints := NewEndpoints("http://localhost:5173")

	assert.Equal(t, SessionCookie{Name: "nabu_session", Secure: false}, endpoints.SessionCookie)
}

func TestOriginDropsThePathOfThePublicURL(t *testing.T) {
	assert.Equal(t, "https://nabu.example.com:8443", NewEndpoints("https://nabu.example.com:8443/app").Origin)
	assert.Equal(t, "http://127.0.0.1:8080", NewEndpoints("http://127.0.0.1:8080").Origin)
}

func TestPublicLinkJoinsAPathOntoTheKnownOrigin(t *testing.T) {
	link, known := NewEndpoints("https://nabu.test/base").PublicLink(RecurringPath)

	if !known || link != "https://nabu.test/recurring" {
		t.Fatalf("PublicLink = %q, %v", link, known)
	}
}

func TestPublicLinkIsUnknownWithoutAPublicURL(t *testing.T) {
	for _, publicURL := range []string{"", "nabu.test"} {
		if link, known := NewEndpoints(publicURL).PublicLink(RecurringPath); known || link != "" {
			t.Errorf("NewEndpoints(%q).PublicLink = %q, %v; want unknown", publicURL, link, known)
		}
	}
}
