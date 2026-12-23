package credential

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	inviteAlphabet     = "ABCDEFGHJKMNPQRSTUVWXYZ"
	inviteCodeLength   = 6
	inviteGroupLength  = 3
	inviteGroupDivider = "-"
	inviteIgnored      = " -"
	randomByteRange    = 256
)

// InviteCode is a short code an administrator gives to a person so they can sign up.
// Raw is the code as drawn and Hash is its keyed hash, the only form to store.
type InviteCode struct {
	Raw  string
	Hash string
}

// InviteCodeOf returns the InviteCode for raw, hashing it under key.
func InviteCodeOf(raw string, key []byte) InviteCode {
	return InviteCode{Raw: raw, Hash: HashInviteCode(raw, key)}
}

// Display returns the code formatted for a person to read and type, such as ABC-DEF.
func (c InviteCode) Display() string {
	return FormatInviteCode(c.Raw)
}

// NewInviteCode draws a random six-letter code from an alphabet without look-alike
// characters and hashes it under key. It fails only when the system's random source
// fails.
func NewInviteCode(key []byte) (InviteCode, error) {
	raw, err := drawInviteCode()
	if err != nil {
		return InviteCode{}, fmt.Errorf("generate invite code: %w", err)
	}
	return InviteCodeOf(raw, key), nil
}

func drawInviteCode() (string, error) {
	limit := randomByteRange - randomByteRange%len(inviteAlphabet)
	code := make([]byte, 0, inviteCodeLength)
	buffer := make([]byte, inviteCodeLength*2)
	for len(code) < inviteCodeLength {
		if _, err := rand.Read(buffer); err != nil {
			return "", err
		}
		for _, drawn := range buffer {
			if int(drawn) < limit && len(code) < inviteCodeLength {
				code = append(code, inviteAlphabet[int(drawn)%len(inviteAlphabet)])
			}
		}
	}
	return string(code), nil
}

// HashInviteCode returns the hex-encoded HMAC-SHA256 of the normalized code raw under
// key. Callers must pass the output of NormalizeInviteCode or NewInviteCode.
func HashInviteCode(raw string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}

// FormatInviteCode splits a six-letter code into two dash-separated groups. Any other
// input is returned unchanged.
func FormatInviteCode(raw string) string {
	if len(raw) != inviteCodeLength {
		return raw
	}
	return raw[:inviteGroupLength] + inviteGroupDivider + raw[inviteGroupLength:]
}

// NormalizeInviteCode turns what a person typed into the canonical code: it ignores
// case, spaces and dashes. It reports false when the result is not a valid code.
func NormalizeInviteCode(input string) (string, bool) {
	code := strings.ToUpper(strings.Map(func(character rune) rune {
		if strings.ContainsRune(inviteIgnored, character) {
			return -1
		}
		return character
	}, input))
	if len(code) != inviteCodeLength || strings.Trim(code, inviteAlphabet) != "" {
		return "", false
	}
	return code, true
}

// InviteCodeShape describes the format of an invite code: the characters it may use, its
// length, and the length of the groups it is displayed in.
type InviteCodeShape struct {
	Alphabet    string
	Length      int
	GroupLength int
}

// InviteCodeFormat returns the shape of the invite codes nabu issues and accepts.
func InviteCodeFormat() InviteCodeShape {
	return InviteCodeShape{Alphabet: inviteAlphabet, Length: inviteCodeLength, GroupLength: inviteGroupLength}
}
