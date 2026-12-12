package credential

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func TestInviteAlphabetHasNoLookAlikes(t *testing.T) {
	for _, look := range "OIL01" {
		if strings.ContainsRune(inviteAlphabet, look) {
			t.Errorf("alphabet contains the look-alike %q", look)
		}
	}
	for _, want := range "ABCDEFGHJKMNPQRSTUVWXYZ" {
		if !strings.ContainsRune(inviteAlphabet, want) {
			t.Errorf("alphabet lacks %q", want)
		}
	}
	if len(inviteAlphabet) != 23 {
		t.Errorf("alphabet has %d characters, want 23", len(inviteAlphabet))
	}
}

func TestInviteAlphabetIsLettersOnly(t *testing.T) {
	for _, character := range inviteAlphabet {
		if character < 'A' || character > 'Z' {
			t.Errorf("alphabet contains the non-letter %q", character)
		}
	}
}

func TestAnInviteCodeWithADigitIsRefused(t *testing.T) {
	for _, input := range []string{"KQM2RT", "KQM-RT7", "234567"} {
		if got, ok := NormalizeInviteCode(input); ok {
			t.Errorf("NormalizeInviteCode(%q) accepted as %q", input, got)
		}
	}
}

func TestGeneratedInviteCodesAreSixAlphabetCharacters(t *testing.T) {
	seen := make(map[string]bool)
	for range 500 {
		code, err := NewInviteCode(testKey)
		if err != nil {
			t.Fatalf("NewInviteCode: %v", err)
		}
		if len(code.Raw) != 6 || strings.Trim(code.Raw, inviteAlphabet) != "" {
			t.Fatalf("code %q is not six alphabet characters", code.Raw)
		}
		if code.Hash != HashInviteCode(code.Raw, testKey) {
			t.Fatalf("hash %q is not the hash of the code", code.Hash)
		}
		seen[code.Raw] = true
	}
	if len(seen) < 495 {
		t.Fatalf("only %d distinct codes in 500", len(seen))
	}
}

func TestEveryAlphabetCharacterIsGeneratedEvenly(t *testing.T) {
	counts := make(map[rune]int)
	for range 3000 {
		code, err := NewInviteCode(testKey)
		if err != nil {
			t.Fatal(err)
		}
		for _, character := range code.Raw {
			counts[character]++
		}
	}
	for _, character := range inviteAlphabet {
		if got := counts[character]; got < 600 || got > 980 {
			t.Errorf("%q appeared %d times in 18000 draws, want about 780", character, got)
		}
	}
}

func TestInviteCodeIsDisplayedInTwoGroups(t *testing.T) {
	if got := FormatInviteCode("KQMXRT"); got != "KQM-XRT" {
		t.Fatalf("FormatInviteCode = %q", got)
	}
	if got := (InviteCode{Raw: "KQMXRT"}).Display(); got != "KQM-XRT" {
		t.Fatalf("Display = %q", got)
	}
}

func TestAGeneratedInviteCodeIsDisplayedAsTwoGroupsOfThreeLetters(t *testing.T) {
	shape := regexp.MustCompile(`^[A-Z]{3}-[A-Z]{3}$`)
	for range 200 {
		code, err := NewInviteCode(testKey)
		if err != nil {
			t.Fatal(err)
		}
		if display := code.Display(); !shape.MatchString(display) {
			t.Fatalf("code is displayed as %q, want XXX-XXX letters", display)
		}
	}
}

func TestInviteCodeInputIsNormalised(t *testing.T) {
	accepted := map[string]string{
		"KQMXRT":    "KQMXRT",
		"kqmxrt":    "KQMXRT",
		"KQM-XRT":   "KQMXRT",
		"kqm-xrt":   "KQMXRT",
		" kqm xrt ": "KQMXRT",
		"KQM - XRT": "KQMXRT",
	}
	for input, want := range accepted {
		if got, ok := NormalizeInviteCode(input); !ok || got != want {
			t.Errorf("NormalizeInviteCode(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
	for _, input := range []string{"", "KQMXR", "KQMXRTT", "KQMXR0", "KQMXRO", "KQMXRI", "KQMXRL", "KQMXR1", "KQMXR!", "ÉKQMXR"} {
		if got, ok := NormalizeInviteCode(input); ok {
			t.Errorf("NormalizeInviteCode(%q) accepted as %q", input, got)
		}
	}
}

func TestInviteCodeHashDependsOnTheKey(t *testing.T) {
	other := []byte("fedcba9876543210fedcba9876543210")

	if HashInviteCode("K7Q2MX", testKey) == HashInviteCode("K7Q2MX", other) {
		t.Fatal("two keys hash the same code to the same value")
	}
	first, second := HashInviteCode("K7Q2MX", testKey), HashInviteCode("K7Q2MX", testKey)
	if first != second {
		t.Fatal("the hash is not stable for one key")
	}
}

func TestAnUnkeyedHashDoesNotMatchTheKeyedOne(t *testing.T) {
	plain := sha256.Sum256([]byte("K7Q2MX"))

	if hex.EncodeToString(plain[:]) == HashInviteCode("K7Q2MX", testKey) {
		t.Fatal("the stored hash is a plain SHA-256 that can be brute-forced without the key")
	}
}
