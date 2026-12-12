package secrets

import (
	"bytes"
	"errors"
	"testing"
)

var (
	testKey   = bytes.Repeat([]byte{0x11}, 32)
	otherKey  = bytes.Repeat([]byte{0x22}, 32)
	testOwner = []byte("user-1")
)

func newTestSealer(t *testing.T, key []byte) *Sealer {
	t.Helper()
	sealer, err := NewSealer(key)
	if err != nil {
		t.Fatalf("NewSealer: %v", err)
	}
	return sealer
}

func TestSealOpenRoundTrip(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	plaintext := []byte("-----BEGIN PRIVATE KEY-----")

	sealed, err := sealer.Seal(plaintext, testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	opened, err := sealer.Open(sealed, testOwner)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("opened = %q", opened)
	}
}

func TestSealOpenEmptyPlaintext(t *testing.T) {
	sealer := newTestSealer(t, testKey)

	sealed, err := sealer.Seal(nil, testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	opened, err := sealer.Open(sealed, testOwner)
	if err != nil || len(opened) != 0 {
		t.Fatalf("opened = %q, err %v", opened, err)
	}
}

func TestSealedFormatIsVersionNonceCiphertext(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	plaintext := []byte("secret value")

	sealed, err := sealer.Seal(plaintext, testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	if sealed[0] != 0x01 {
		t.Fatalf("version byte = %#x", sealed[0])
	}
	if want := 1 + 12 + len(plaintext) + 16; len(sealed) != want {
		t.Fatalf("len = %d, want %d", len(sealed), want)
	}
}

func TestSealedValueDoesNotContainPlaintext(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	plaintext := []byte("distinctive-plaintext-marker")

	sealed, err := sealer.Seal(plaintext, testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	if bytes.Contains(sealed, plaintext) {
		t.Fatal("sealed value contains the plaintext")
	}
}

func TestSealUsesFreshNonce(t *testing.T) {
	sealer := newTestSealer(t, testKey)

	first, err := sealer.Seal([]byte("same"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	second, err := sealer.Seal([]byte("same"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	if bytes.Equal(first, second) {
		t.Fatal("two seals of the same plaintext are identical")
	}
}

func TestOpenDetectsTampering(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	sealed, err := sealer.Seal([]byte("secret value"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	for _, position := range []int{1, 13, len(sealed) - 1} {
		tampered := bytes.Clone(sealed)
		tampered[position] ^= 0x01
		if _, err = sealer.Open(tampered, testOwner); !errors.Is(err, ErrOpenFailed) {
			t.Errorf("flip at %d: err = %v, want ErrOpenFailed", position, err)
		}
	}
}

func TestOpenRefusesWrongOwner(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	sealed, err := sealer.Seal([]byte("secret value"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	if _, err = sealer.Open(sealed, []byte("user-2")); !errors.Is(err, ErrOpenFailed) {
		t.Fatalf("err = %v, want ErrOpenFailed", err)
	}
}

func TestOpenRefusesWrongKey(t *testing.T) {
	sealed, err := newTestSealer(t, testKey).Seal([]byte("secret value"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	if _, err = newTestSealer(t, otherKey).Open(sealed, testOwner); !errors.Is(err, ErrOpenFailed) {
		t.Fatalf("err = %v, want ErrOpenFailed", err)
	}
}

func TestOpenRefusesUnknownVersion(t *testing.T) {
	sealer := newTestSealer(t, testKey)
	sealed, err := sealer.Seal([]byte("secret value"), testOwner)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	sealed[0] = 0x02

	if _, err = sealer.Open(sealed, testOwner); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("err = %v, want ErrUnsupportedVersion", err)
	}
}

func TestOpenRefusesTruncatedInput(t *testing.T) {
	sealer := newTestSealer(t, testKey)

	for _, sealed := range [][]byte{nil, {0x01}, bytes.Repeat([]byte{0x01}, 28)} {
		if _, err := sealer.Open(sealed, testOwner); !errors.Is(err, ErrOpenFailed) {
			t.Errorf("len %d: err = %v, want ErrOpenFailed", len(sealed), err)
		}
	}
}

func TestNewSealerValidatesKeyLength(t *testing.T) {
	for _, length := range []int{0, 16, 31, 33, 64} {
		if _, err := NewSealer(make([]byte, length)); err == nil {
			t.Errorf("%d-byte key accepted", length)
		}
	}
}
