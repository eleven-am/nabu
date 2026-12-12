package secrets

import (
	"bytes"
	"testing"
)

func TestDerivedKeysAreStableAndDependOnTheKeyAndThePurpose(t *testing.T) {
	first, _ := NewSealer(bytes.Repeat([]byte{1}, keyBytes))
	second, _ := NewSealer(bytes.Repeat([]byte{2}, keyBytes))

	if !bytes.Equal(first.DeriveKey("invite"), first.DeriveKey("invite")) {
		t.Error("the same key and purpose derive different keys")
	}
	if bytes.Equal(first.DeriveKey("invite"), second.DeriveKey("invite")) {
		t.Error("two secret keys derive the same key")
	}
	if bytes.Equal(first.DeriveKey("invite"), first.DeriveKey("other")) {
		t.Error("two purposes derive the same key")
	}
	if len(first.DeriveKey("invite")) != 32 {
		t.Errorf("derived key has %d bytes", len(first.DeriveKey("invite")))
	}
}
