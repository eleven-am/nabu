package credential

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeUsernameAccepts(t *testing.T) {
	tests := map[string]string{
		"abc":                   "abc",
		"Alice.Smith_1-x":       "alice.smith_1-x",
		strings.Repeat("a", 64): strings.Repeat("a", 64),
		"LEO":                   "leo",
	}

	for raw, want := range tests {
		got, err := NormalizeUsername(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeUsername(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
}

func TestNormalizeUsernameRefuses(t *testing.T) {
	tests := map[string]string{
		"empty":         "",
		"two chars":     "ab",
		"65 chars":      strings.Repeat("a", 65),
		"space":         "ab cd",
		"at sign":       "a@b",
		"slash":         "ab/cd",
		"non ascii":     "café",
		"leading space": " abc",
		"newline":       "abc\n",
		"kelvin sign":   "\u212Aelvin",
		"dotted I":      "\u0130an",
	}

	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := NormalizeUsername(raw); !errors.Is(err, ErrInvalidUsername) {
				t.Fatalf("err = %v, want ErrInvalidUsername", err)
			}
		})
	}
}

func TestValidateNewPasswordBoundaries(t *testing.T) {
	tests := map[string]struct {
		password string
		valid    bool
	}{
		"11 bytes":                {strings.Repeat("a", 11), false},
		"12 bytes":                {strings.Repeat("a", 12), true},
		"72 bytes":                {strings.Repeat("a", 72), true},
		"73 bytes":                {strings.Repeat("a", 73), false},
		"empty":                   {"", false},
		"multibyte counted bytes": {strings.Repeat("é", 37), false},
		"multibyte at the limit":  {strings.Repeat("é", 36), true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := ValidateNewPassword(tt.password)
			if tt.valid && err != nil {
				t.Fatalf("err = %v", err)
			}
			if !tt.valid && !errors.Is(err, ErrWeakPassword) {
				t.Fatalf("err = %v, want ErrWeakPassword", err)
			}
		})
	}
}
