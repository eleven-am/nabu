package credential

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

func TestAPIKeyFormat(t *testing.T) {
	key, err := NewAPIKey()
	if err != nil {
		t.Fatalf("NewAPIKey: %v", err)
	}

	if !strings.HasPrefix(key.Raw, "nbu_") || !IsAPIKey(key.Raw) {
		t.Fatalf("Raw = %q", key.Raw)
	}
	random, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key.Raw, "nbu_"))
	if err != nil || len(random) != 32 {
		t.Fatalf("random part: %d bytes, err %v", len(random), err)
	}
	if key.Prefix != key.Raw[:8] {
		t.Fatalf("Prefix = %q", key.Prefix)
	}
}

func TestAPIKeyHashIsStableSHA256Hex(t *testing.T) {
	key, err := NewAPIKey()
	if err != nil {
		t.Fatalf("NewAPIKey: %v", err)
	}

	sum := sha256.Sum256([]byte(key.Raw))
	want := hex.EncodeToString(sum[:])
	if key.Hash != want || HashAPIKey(key.Raw) != want {
		t.Fatalf("Hash = %q, want %q", key.Hash, want)
	}
}

func TestAPIKeysAreUnique(t *testing.T) {
	first, err := NewAPIKey()
	if err != nil {
		t.Fatalf("NewAPIKey: %v", err)
	}
	second, err := NewAPIKey()
	if err != nil {
		t.Fatalf("NewAPIKey: %v", err)
	}

	if first.Raw == second.Raw || first.Hash == second.Hash {
		t.Fatal("two generated keys collided")
	}
}

func TestIsAPIKeyRecognisesOnlyTheKeyMarker(t *testing.T) {
	tests := map[string]bool{
		"nbu_abc":  true,
		"nbo_abc":  false,
		"eyJhbGci": false,
		"":         false,
		"xnbu_abc": false,
	}

	for raw, want := range tests {
		if got := IsAPIKey(raw); got != want {
			t.Errorf("IsAPIKey(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestOAuthSecretFormatAndHash(t *testing.T) {
	secret, err := NewOAuthSecret()
	if err != nil {
		t.Fatalf("NewOAuthSecret: %v", err)
	}

	random, decodeErr := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(secret.Raw, "nbo_"))
	if !strings.HasPrefix(secret.Raw, "nbo_") || !IsOAuthSecret(secret.Raw) || decodeErr != nil || len(random) != 32 {
		t.Fatalf("Raw = %q (random %d bytes, err %v)", secret.Raw, len(random), decodeErr)
	}
	sum := sha256.Sum256([]byte(secret.Raw))
	if secret.Hash != hex.EncodeToString(sum[:]) || HashOAuthSecret(secret.Raw) != secret.Hash {
		t.Fatalf("Hash = %q, want sha256 hex of Raw", secret.Hash)
	}
	if IsOAuthSecret("nbu_x") {
		t.Fatal("other secret kinds are recognised as oauth secrets")
	}
}
