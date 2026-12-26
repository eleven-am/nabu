package oauth

import (
	"net"
	"net/url"
	"strings"
)

const (
	// Limits on how many redirect URIs a client may have and how long each may be.
	maxRedirectURIs   = 10
	maxRedirectURILen = 2048
)

// isLoopbackHost reports whether host is localhost or a loopback IP address.
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// parseRedirectURI parses a redirect URI and accepts only https URIs, or http
// URIs on a loopback host, with a host and no fragment or user info.
func parseRedirectURI(raw string) (*url.URL, bool) {
	if raw == "" || len(raw) > maxRedirectURILen {
		return nil, false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Fragment != "" || parsed.User != nil || strings.Contains(raw, "#") {
		return nil, false
	}
	switch parsed.Scheme {
	case "https":
		return parsed, true
	case "http":
		return parsed, isLoopbackHost(parsed.Hostname())
	}
	return nil, false
}

// validRedirectURIs reports whether the list has one to ten acceptable redirect URIs.
func validRedirectURIs(uris []string) bool {
	if len(uris) == 0 || len(uris) > maxRedirectURIs {
		return false
	}
	for _, raw := range uris {
		if _, ok := parseRedirectURI(raw); !ok {
			return false
		}
	}
	return true
}

// redirectURIRegistered reports whether the requested redirect URI matches one of the registered ones.
func redirectURIRegistered(registered []string, requested string) bool {
	want, ok := parseRedirectURI(requested)
	if !ok {
		return false
	}
	for _, raw := range registered {
		have, ok := parseRedirectURI(raw)
		if ok && redirectURIsMatch(have, want) {
			return true
		}
	}
	return false
}

// redirectURIsMatch compares two redirect URIs. They must be identical, except
// that for http loopback URIs the port is ignored.
func redirectURIsMatch(registered, requested *url.URL) bool {
	if registered.Scheme == "http" && requested.Scheme == "http" {
		return registered.Hostname() == requested.Hostname() &&
			registered.EscapedPath() == requested.EscapedPath() &&
			registered.RawQuery == requested.RawQuery
	}
	return registered.String() == requested.String()
}
