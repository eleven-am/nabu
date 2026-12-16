package httpapi

import (
	"errors"
	"net/http"
	"net/netip"
	"strings"
)

var errMalformedClientAddress = errors.New("malformed client address")

var forwardingHeaders = []string{"X-Forwarded-For", "Forwarded"}

type clientResolver struct {
	trusted []netip.Prefix
}

func (c clientResolver) resolve(r *http.Request) (netip.Addr, error) {
	address, err := c.address(r)
	if err != nil {
		return netip.Addr{}, err
	}
	return clientKeyOf(address), nil
}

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

func (c clientResolver) fromTrustedPeer(r *http.Request) bool {
	peer, err := peerOf(r)
	return err == nil && c.isTrusted(peer)
}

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

func peerOf(r *http.Request) (netip.Addr, error) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, errMalformedClientAddress
	}
	return peer.Addr().Unmap().WithZone(""), nil
}

const ipv6SubscriberBits = 64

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

func (c clientResolver) isTrusted(addr netip.Addr) bool {
	for _, prefix := range c.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
