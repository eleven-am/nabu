package oauth

import (
	"net"
	"net/url"
	"strings"
)

const (
	maxRedirectURIs   = 10
	maxRedirectURILen = 2048
)

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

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

func redirectURIsMatch(registered, requested *url.URL) bool {
	if registered.Scheme == "http" && requested.Scheme == "http" {
		return registered.Hostname() == requested.Hostname() &&
			registered.EscapedPath() == requested.EscapedPath() &&
			registered.RawQuery == requested.RawQuery
	}
	return registered.String() == requested.String()
}
