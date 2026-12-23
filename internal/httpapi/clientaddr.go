package httpapi

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
)

// errMalformedClientAddress reports a peer or forwarded address that cannot be parsed.
var errMalformedClientAddress = errors.New("malformed client address")

// forwardingHeaders are the headers by which a proxy states a client address.
var forwardingHeaders = []string{"X-Forwarded-For", "Forwarded"}

// clientResolver determines a request's client address, trusting forwarding
// headers only from peers inside the trusted proxy ranges.
type clientResolver struct {
	trusted []netip.Prefix
}

// resolve returns the rate-limiting key of the client: its address, with an IPv6 address reduced to its /64.
func (c clientResolver) resolve(r *http.Request) (netip.Addr, error) {
	address, err := c.address(r)
	if err != nil {
		return netip.Addr{}, err
	}
	return clientKeyOf(address), nil
}

// address returns the client address. A request from an untrusted peer, or with no
// X-Forwarded-For, is attributed to the peer. From a trusted peer the
// X-Forwarded-For chain is read from the right and the first address that is not
// itself a trusted proxy is the client.
func (c clientResolver) address(r *http.Request) (netip.Addr, error) {
	peerAddr, err := peerOf(r)
	if err != nil {
		return netip.Addr{}, err
	}
	forwarded := r.Header.Values("X-Forwarded-For")
	if len(forwarded) == 0 || !c.isTrusted(peerAddr) {
		return peerAddr, nil
	}
	hops := strings.Split(strings.Join(forwarded, ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, errMalformedClientAddress
		}
		hop = hop.Unmap().WithZone("")
		if !c.isTrusted(hop) {
			return hop, nil
		}
	}
	return peerAddr, nil
}

// fromTrustedPeer reports whether the socket peer is a trusted proxy.
func (c clientResolver) fromTrustedPeer(r *http.Request) bool {
	peer, err := peerOf(r)
	return err == nil && c.isTrusted(peer)
}

// forwardedByUntrustedPeer reports whether a peer outside the trusted ranges sent
// X-Forwarded-For or Forwarded headers, which are then ignored.
func (c clientResolver) forwardedByUntrustedPeer(r *http.Request) bool {
	peer, err := peerOf(r)
	if err != nil || c.isTrusted(peer) {
		return false
	}
	for _, header := range forwardingHeaders {
		if len(r.Header.Values(header)) > 0 {
			return true
		}
	}
	return false
}

// peerOf returns the socket peer address (IPv4-mapped form and zone removed).
func peerOf(r *http.Request) (netip.Addr, error) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, errMalformedClientAddress
	}
	return peer.Addr().Unmap().WithZone(""), nil
}

// ipv6SubscriberBits is the prefix length that identifies one IPv6 subscriber.
const ipv6SubscriberBits = 64

// clientKeyOf returns the key a client is limited under: IPv4 addresses as they are, IPv6 addresses by their /64.
func clientKeyOf(addr netip.Addr) netip.Addr {
	if !addr.Is6() {
		return addr
	}
	subscriber, err := addr.Prefix(ipv6SubscriberBits)
	if err != nil {
		return addr
	}
	return subscriber.Addr()
}

// isTrusted reports whether addr lies inside a trusted proxy range.
func (c clientResolver) isTrusted(addr netip.Addr) bool {
	for _, prefix := range c.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
