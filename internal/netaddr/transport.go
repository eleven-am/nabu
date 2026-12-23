package netaddr

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
	"time"
)

const (
	defaultDialTimeout  = 20 * time.Second
	idleConnTimeout     = 90 * time.Second
	maxIdleConnsPerHost = 4
)

var (
	ErrNonPublicAddress = errors.New("destination is a non-public address")
	ErrNotHTTPS         = errors.New("destination is not an https url")
)

func PublicOnlyTransport(timeout time.Duration) http.RoundTripper {
	dialer := &net.Dialer{Timeout: timeout, Control: refuseNonPublicAddress}
	return &http.Transport{
		DialContext:         dialer.DialContext,
		Proxy:               nil,
		TLSHandshakeTimeout: timeout,
		IdleConnTimeout:     idleConnTimeout,
		MaxIdleConnsPerHost: maxIdleConnsPerHost,
	}
}

func HTTPSOnly(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = PublicOnlyTransport(defaultDialTimeout)
	}
	return httpsOnly{next: next}
}

type httpsOnly struct {
	next http.RoundTripper
}

func (t httpsOnly) RoundTrip(request *http.Request) (*http.Response, error) {
	if !strings.EqualFold(request.URL.Scheme, "https") || request.URL.Host == "" {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, ErrNotHTTPS
	}
	return t.next.RoundTrip(request)
}

func refuseNonPublicAddress(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !IsPublic(target.Addr()) {
		return ErrNonPublicAddress
	}
	return nil
}
