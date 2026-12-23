package publicaddress_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/eleven-am/nabu/internal/publicaddress"
)

type answers struct {
	address netip.Addr
	err     error
	calls   int
}

func (a *answers) lookup(context.Context) (netip.Addr, error) {
	a.calls++
	return a.address, a.err
}

func quietLog() (*slog.Logger, *bytes.Buffer) {
	var buffer bytes.Buffer
	return slog.New(slog.NewTextHandler(&buffer, nil)), &buffer
}

func TestADetectedWatcherKnowsNoAddressUntilALookupSucceeds(t *testing.T) {
	log, _ := quietLog()
	primary := &answers{address: netip.MustParseAddr("8.8.8.8")}
	watcher := publicaddress.Detected(log, 0, primary.lookup)

	assert.False(t, watcher.Address().IsValid())
	watcher.Refresh(context.Background())

	assert.Equal(t, netip.MustParseAddr("8.8.8.8"), watcher.Address())
}

func TestARefreshFollowsTheNetworkWhenItsPublicAddressChanges(t *testing.T) {
	log, _ := quietLog()
	primary := &answers{address: netip.MustParseAddr("8.8.8.8")}
	watcher := publicaddress.Detected(log, 0, primary.lookup)
	watcher.Refresh(context.Background())

	primary.address = netip.MustParseAddr("8.8.4.4")
	watcher.Refresh(context.Background())

	assert.Equal(t, netip.MustParseAddr("8.8.4.4"), watcher.Address())
}

func TestTheSecondSourceAnswersWhenTheFirstFails(t *testing.T) {
	log, _ := quietLog()
	primary := &answers{err: errors.New("dns unreachable")}
	fallback := &answers{address: netip.MustParseAddr("1.1.1.10")}
	watcher := publicaddress.Detected(log, 0, primary.lookup, fallback.lookup)

	watcher.Refresh(context.Background())

	assert.Equal(t, netip.MustParseAddr("1.1.1.10"), watcher.Address())
	assert.Equal(t, 1, primary.calls)
}

func TestWhenEverySourceFailsTheLastKnownAddressStaysAndTheFailureIsLogged(t *testing.T) {
	log, logs := quietLog()
	primary := &answers{address: netip.MustParseAddr("8.8.8.8")}
	fallback := &answers{err: errors.New("trace unreachable")}
	watcher := publicaddress.Detected(log, 0, primary.lookup, fallback.lookup)
	watcher.Refresh(context.Background())

	primary.address, primary.err = netip.Addr{}, errors.New("dns unreachable")
	watcher.Refresh(context.Background())

	assert.Equal(t, netip.MustParseAddr("8.8.8.8"), watcher.Address())
	assert.Contains(t, logs.String(), "could not learn the network's public address")
}

func TestWhenEverySourceFailsBeforeAnyAnswerNoAddressIsInvented(t *testing.T) {
	log, _ := quietLog()
	primary := &answers{err: errors.New("dns unreachable")}
	watcher := publicaddress.Detected(log, 0, primary.lookup)

	watcher.Refresh(context.Background())

	assert.False(t, watcher.Address().IsValid())
}

func TestAFixedAddressNeedsNoLookupAndRunReturnsAtOnce(t *testing.T) {
	watcher := publicaddress.Fixed(netip.MustParseAddr("1.0.0.1"))

	assert.NoError(t, watcher.Run(context.Background()))
	assert.Equal(t, netip.MustParseAddr("1.0.0.1"), watcher.Address())
}

func TestRefreshingAFixedWatcherKeepsItsAddress(t *testing.T) {
	watcher := publicaddress.Fixed(netip.MustParseAddr("1.0.0.1"))

	assert.NotPanics(t, func() { watcher.Refresh(context.Background()) })
	assert.Equal(t, netip.MustParseAddr("1.0.0.1"), watcher.Address())
}

func TestTheTraceLookupReadsTheAddressLine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("fl=1\nh=1.1.1.1\nip=149.112.112.112\nts=1\n"))
	}))
	defer server.Close()

	address, err := publicaddress.Trace(server.Client(), server.URL)(context.Background())

	assert.NoError(t, err)
	assert.Equal(t, netip.MustParseAddr("149.112.112.112"), address)
}

func TestTheTraceLookupRefusesAnAddressThatIsNotPublic(t *testing.T) {
	for _, body := range []string{"ip=192.168.1.4\n", "ip=nope\n", "fl=1\n"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))

		_, err := publicaddress.Trace(server.Client(), server.URL)(context.Background())
		server.Close()

		assert.Error(t, err, body)
	}
}

func TestTheTraceLookupFailsOnAnErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	_, err := publicaddress.Trace(server.Client(), server.URL)(context.Background())

	assert.Error(t, err)
}
