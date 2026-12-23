package netaddr_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/netaddr"
)

func TestPublicOnlyTransportRefusesToDialLoopback(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client := &http.Client{Transport: netaddr.PublicOnlyTransport(time.Second)}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	response, err := client.Do(request)

	if err == nil {
		_ = response.Body.Close()
		t.Fatal("request to a loopback server succeeded")
	}
	if !errors.Is(err, netaddr.ErrNonPublicAddress) {
		t.Fatalf("error = %v, want ErrNonPublicAddress", err)
	}
}

func TestHTTPSOnlyRefusesPlainRequestsAndRedirectsToPlainHTTP(t *testing.T) {
	var plainHits atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { plainHits.Add(1) }))
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	t.Cleanup(secure.Close)
	client := &http.Client{Transport: netaddr.HTTPSOnly(secure.Client().Transport)}

	for name, target := range map[string]string{"plain request": plain.URL, "redirect to plain": secure.URL} {
		t.Run(name, func(t *testing.T) {
			response, err := client.Get(target)
			if err == nil {
				_ = response.Body.Close()
				t.Fatal("request succeeded")
			}
			if !errors.Is(err, netaddr.ErrNotHTTPS) {
				t.Fatalf("error = %v, want ErrNotHTTPS", err)
			}
		})
	}
	if hits := plainHits.Load(); hits != 0 {
		t.Fatalf("plain http server hit %d times", hits)
	}
}

func TestHTTPSOnlyWithoutATransportStillRefusesToDialLoopback(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	client := &http.Client{Transport: netaddr.HTTPSOnly(nil)}

	response, err := client.Get(server.URL)

	if err == nil {
		_ = response.Body.Close()
		t.Fatal("request to a loopback server succeeded")
	}
	if !errors.Is(err, netaddr.ErrNonPublicAddress) {
		t.Fatalf("error = %v, want ErrNonPublicAddress", err)
	}
}
