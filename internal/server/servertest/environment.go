package servertest

import (
	"encoding/base64"
	"net"
	"path/filepath"
	"strconv"
	"testing"
)

const secretKey = "0123456789abcdef0123456789abcdef"

type Environment struct {
	Port      int
	PublicURL string
	listener  net.Listener
	values    map[string]string
}

func NewEnvironment(t testing.TB, bankBaseURL string) *Environment {
	t.Helper()
	listener := reservedListener(t)
	port := listener.Addr().(*net.TCPAddr).Port
	publicURL := "http://127.0.0.1:" + strconv.Itoa(port)
	return &Environment{
		Port:      port,
		PublicURL: publicURL,
		listener:  listener,
		values: map[string]string{
			"NABU_PORT":               strconv.Itoa(port),
			"NABU_LOG_LEVEL":          "warn",
			"NABU_DATABASE_PATH":      filepath.Join(t.TempDir(), "nabu.db"),
			"NABU_SECRET_KEY":         base64.StdEncoding.EncodeToString([]byte(secretKey)),
			"NABU_PUBLIC_URL":         publicURL,
			"NABU_GOLEM_BIN":          GolemBin(t),
			"ENABLE_BANKING_BASE_URL": bankBaseURL,
			"NABU_PSU_DETECT_ADDRESS": "false",
		},
	}
}

func (e *Environment) Set(key, value string) *Environment {
	e.values[key] = value
	return e
}

func (e *Environment) DatabasePath() string {
	return e.values["NABU_DATABASE_PATH"]
}

func (e *Environment) Lookup(key string) (string, bool) {
	value, ok := e.values[key]
	return value, ok
}

func (e *Environment) Listener() net.Listener {
	return e.listener
}

func reservedListener(t testing.TB) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a listener: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func (e *Environment) WithFixedPort(port int) *Environment {
	_ = e.listener.Close()
	e.listener = nil
	e.Port = port
	e.values["NABU_PORT"] = strconv.Itoa(port)
	return e
}
