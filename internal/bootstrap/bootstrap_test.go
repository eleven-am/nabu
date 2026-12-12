package bootstrap_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/nabu/internal/bootstrap"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

const acceptDeadline = time.Second

func TestRunRefusesAnInvalidConfigurationBeforeServing(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test").Set("NABU_SECRET_KEY", "")

	err := bootstrap.Run(context.Background(), bootstrap.Options{Lookup: env.Lookup, Logs: &servertest.LogBuffer{}, Bundle: servertest.Bundle(), Listener: env.Listener()})

	if err == nil || !strings.Contains(err.Error(), "load configuration") || !strings.Contains(err.Error(), "NABU_SECRET_KEY") {
		t.Fatalf("error = %v, want a configuration error naming NABU_SECRET_KEY", err)
	}
}

func TestRunClosesTheInjectedListenerWhenItFails(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test").Set("NABU_SECRET_KEY", "")
	listener := env.Listener()

	if err := bootstrap.Run(context.Background(), bootstrap.Options{Lookup: env.Lookup, Logs: &servertest.LogBuffer{}, Bundle: servertest.Bundle(), Listener: listener}); err == nil {
		t.Fatal("run succeeded with an invalid configuration")
	}

	assertClosed(t, listener)
}

func TestRunClosesTheInjectedListenerWhenTheServerCannotStart(t *testing.T) {
	env := servertest.NewEnvironment(t, "http://bank.test").Set("NABU_GOLEM_BIN", t.TempDir()+"/golem")
	listener := env.Listener()

	if err := bootstrap.Run(context.Background(), bootstrap.Options{Lookup: env.Lookup, Logs: &servertest.LogBuffer{}, Bundle: servertest.Bundle(), Listener: listener}); err == nil {
		t.Fatal("run succeeded without bundled migrations")
	}

	assertClosed(t, listener)
}

func assertClosed(t *testing.T, listener net.Listener) {
	t.Helper()
	tcp, ok := listener.(*net.TCPListener)
	if !ok {
		t.Fatalf("listener is %T, want *net.TCPListener", listener)
	}
	_ = tcp.SetDeadline(time.Now().Add(acceptDeadline))
	if _, err := tcp.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("accept on the injected listener = %v, want net.ErrClosed", err)
	}
}
