package credential

import (
	"errors"
	"fmt"
	"strings"
)

const (
	minUsernameLength = 3
	maxUsernameLength = 64
	minPasswordBytes  = 12
	maxPasswordBytes  = 72
)

var (
	ErrInvalidUsername = errors.New("invalid username")
	ErrWeakPassword    = errors.New("weak password")
)

func NormalizeUsername(raw string) (string, error) {
	if len(raw) < minUsernameLength || len(raw) > maxUsernameLength {
		return "", fmt.Errorf("%w: length must be %d-%d", ErrInvalidUsername, minUsernameLength, maxUsernameLength)
	}
	for i := 0; i < len(raw); i++ {
		if !isUsernameByte(raw[i]) {
			return "", fmt.Errorf("%w: only ASCII letters, digits, '.', '_' and '-' are allowed", ErrInvalidUsername)
		}
	}
	return strings.ToLower(raw), nil
}

func isUsernameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '.' || b == '_' || b == '-'
}

func ValidateNewPassword(password string) error {
	if len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return fmt.Errorf("%w: length must be %d-%d bytes", ErrWeakPassword, minPasswordBytes, maxPasswordBytes)
	}
	return nil
}
