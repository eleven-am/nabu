package publicaddress

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
)

const (
	lookupTimeout   = 5 * time.Second
	maxTraceBytes   = 4 << 10
	traceAddressKey = "ip="
)

// DNS returns a Lookup that asks the DNS server at resolverAddress (host:port) for the
// IPv4 addresses of name and answers with the first public one. The lookup fails when
// the resolver cannot be reached or answers no public address. Each call is bounded by
// a five-second timeout.
func DNS(resolverAddress, name string) Lookup {
	resolver := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, resolverAddress)
		},
	}
	return func(ctx context.Context) (netip.Addr, error) {
		ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		addresses, err := resolver.LookupNetIP(ctx, "ip4", name)
		if err != nil {
			return netip.Addr{}, fmt.Errorf("dns %s via %s: %w", name, resolverAddress, err)
		}
		for _, address := range addresses {
			if netaddr.IsPublic(address) {
				return address.Unmap(), nil
			}
		}
		return netip.Addr{}, fmt.Errorf("dns %s via %s answered no public address", name, resolverAddress)
	}
}

// Trace returns a Lookup that fetches url with client and reads the "ip=" line of the
// response body, the format of a Cloudflare trace endpoint. The lookup fails when the
// request fails, the status is not 200 OK, or the body holds no public address. Each
// call is bounded by a five-second timeout.
func Trace(client *http.Client, url string) Lookup {
	return func(ctx context.Context) (netip.Addr, error) {
		ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return netip.Addr{}, err
		}
		response, err := client.Do(request)
		if err != nil {
			return netip.Addr{}, fmt.Errorf("trace %s: %w", url, err)
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode != http.StatusOK {
			return netip.Addr{}, fmt.Errorf("trace %s answered %d", url, response.StatusCode)
		}
		return traceAddressOf(io.LimitReader(response.Body, maxTraceBytes), url)
	}
}

func traceAddressOf(body io.Reader, url string) (netip.Addr, error) {
	lines := bufio.NewScanner(body)
	for lines.Scan() {
		value, found := strings.CutPrefix(lines.Text(), traceAddressKey)
		if !found {
			continue
		}
		address, err := netip.ParseAddr(strings.TrimSpace(value))
		if err != nil || !netaddr.IsPublic(address) {
			return netip.Addr{}, fmt.Errorf("trace %s answered %q, not a public address", url, value)
		}
		return address.Unmap(), nil
	}
	if err := lines.Err(); err != nil {
		return netip.Addr{}, fmt.Errorf("trace %s: %w", url, err)
	}
	return netip.Addr{}, fmt.Errorf("trace %s answered no address", url)
}
