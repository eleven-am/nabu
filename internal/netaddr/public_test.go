package netaddr_test

import (
	"net/netip"
	"testing"

	"github.com/eleven-am/nabu/internal/netaddr"
)

func TestAddressesAreClassifiedAsPublicOrNot(t *testing.T) {
	tests := []struct {
		name    string
		address string
		public  bool
	}{
		{"public IPv4", "93.184.216.34", true},
		{"public IPv6", "2606:2800:220:1:248:1893:25c8:1946", true},
		{"IPv4-mapped public", "::ffff:93.184.216.34", true},
		{"NAT64 embedding a public IPv4", "64:ff9b::808:808", true},
		{"6to4 embedding a public IPv4", "2002:808:808::1", true},
		{"this network", "0.0.0.1", false},
		{"RFC 1918 10/8", "10.1.2.3", false},
		{"CGNAT", "100.64.0.1", false},
		{"IPv4 loopback", "127.0.0.1", false},
		{"IPv4 link-local", "169.254.169.254", false},
		{"RFC 1918 172.16/12", "172.31.0.1", false},
		{"IETF protocol assignments 192.0.0.0/24", "192.0.0.8", false},
		{"documentation TEST-NET-1", "192.0.2.1", false},
		{"6to4 relay anycast", "192.88.99.1", false},
		{"RFC 1918 192.168/16", "192.168.1.1", false},
		{"benchmarking 198.18.0.0/15", "198.19.255.1", false},
		{"documentation TEST-NET-2", "198.51.100.1", false},
		{"documentation TEST-NET-3", "203.0.113.1", false},
		{"IPv4 multicast", "224.0.0.1", false},
		{"reserved 240.0.0.0/4", "240.0.0.1", false},
		{"limited broadcast", "255.255.255.255", false},
		{"IPv6 unspecified", "::", false},
		{"IPv6 loopback", "::1", false},
		{"IPv4-mapped loopback", "::ffff:127.0.0.1", false},
		{"IPv4-mapped private", "::ffff:10.0.0.1", false},
		{"NAT64 embedding loopback", "64:ff9b::7f00:1", false},
		{"NAT64 embedding private", "64:ff9b::a00:1", false},
		{"NAT64 embedding metadata address", "64:ff9b::a9fe:a9fe", false},
		{"local-use NAT64", "64:ff9b:1::1", false},
		{"discard-only", "100::1", false},
		{"IETF protocol assignments 2001::/23", "2001:1::1", false},
		{"Teredo", "2001::1", false},
		{"documentation 2001:db8::/32", "2001:db8::1", false},
		{"documentation 3fff::/20", "3fff::1", false},
		{"SRv6 SIDs", "5f00::1", false},
		{"6to4 embedding loopback", "2002:7f00:1::1", false},
		{"6to4 embedding private", "2002:a00:1::1", false},
		{"unique local", "fd00::1", false},
		{"IPv6 link-local", "fe80::1", false},
		{"deprecated site-local", "fec0::1", false},
		{"IPv6 multicast", "ff02::1", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := netaddr.IsPublic(netip.MustParseAddr(test.address)); got != test.public {
				t.Fatalf("IsPublic(%s) = %v, want %v", test.address, got, test.public)
			}
		})
	}
}
