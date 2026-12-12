package secrets

import (
	"bytes"
	"testing"
)

func TestTheSessionSigningKeyIsDerivedFromTheSecretKey(t *testing.T) {
	first, second := bytes.Repeat([]byte{1}, keyBytes), bytes.Repeat([]byte{2}, keyBytes)
	key, err := SessionSigningKey(first)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	again, _ := SessionSigningKey(first)
	other, _ := SessionSigningKey(second)

	if !bytes.Equal(key, again) {
		t.Error("the same secret key derives different session keys")
	}
	if bytes.Equal(key, first) {
		t.Error("the session key is the raw secret key")
	}
	if bytes.Equal(key, other) {
		t.Error("two secret keys derive the same session key")
	}
	if len(key) != 32 {
		t.Errorf("session key has %d bytes, want 32", len(key))
	}
}

func TestASecretKeyOfTheWrongSizeDerivesNoSessionKey(t *testing.T) {
	if _, err := SessionSigningKey(bytes.Repeat([]byte{1}, keyBytes-1)); err == nil {
		t.Fatal("a 31-byte secret key derived a session key")
	}
}

func TestThePageContinuationKeyHasItsOwnPurpose(t *testing.T) {
	secret := bytes.Repeat([]byte{1}, keyBytes)
	page, err := PageContinuationKey(secret)
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	session, _ := SessionSigningKey(secret)
	other, _ := PageContinuationKey(bytes.Repeat([]byte{2}, keyBytes))
	if bytes.Equal(page[:], session) || bytes.Equal(page[:], secret) {
		t.Fatal("the page continuation key equals another derived key or the raw secret key")
	}
	if page == other {
		t.Fatal("two secret keys derive the same page continuation key")
	}
	if _, err := PageContinuationKey(secret[:keyBytes-1]); err == nil {
		t.Fatal("a 31-byte secret key derived a page continuation key")
	}
}
