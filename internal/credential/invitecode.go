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

type InviteCode struct {
	Raw  string
	Hash string
}

func InviteCodeOf(raw string, key []byte) InviteCode {
	return InviteCode{Raw: raw, Hash: HashInviteCode(raw, key)}
}

func (c InviteCode) Display() string {
	return FormatInviteCode(c.Raw)
}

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

func HashInviteCode(raw string, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(raw))
	return hex.EncodeToString(mac.Sum(nil))
}

func FormatInviteCode(raw string) string {
	if len(raw) != inviteCodeLength {
		return raw
	}
	return raw[:inviteGroupLength] + inviteGroupDivider + raw[inviteGroupLength:]
}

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

type InviteCodeShape struct {
	Alphabet    string
	Length      int
	GroupLength int
}

func InviteCodeFormat() InviteCodeShape {
	return InviteCodeShape{Alphabet: inviteAlphabet, Length: inviteCodeLength, GroupLength: inviteGroupLength}
}
