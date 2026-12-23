package credential

import (
	"crypto/rand"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// PasswordVerifier hashes passwords with bcrypt at a fixed cost and checks them in a
// way that takes the same time whether or not the account exists.
type PasswordVerifier struct {
	cost      int
	dummyHash []byte
}

// NewPasswordVerifier returns a PasswordVerifier using the given bcrypt cost, which
// must lie within bcrypt's supported range. It also prepares the throwaway hash used
// for unknown accounts, so it is slow at high costs.
func NewPasswordVerifier(cost int) (*PasswordVerifier, error) {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("bcrypt cost %d outside %d-%d", cost, bcrypt.MinCost, bcrypt.MaxCost)
	}

	dummyPassword := make([]byte, maxPasswordBytes)
	if _, err := rand.Read(dummyPassword); err != nil {
		return nil, fmt.Errorf("generate dummy password: %w", err)
	}
	dummyHash, err := bcrypt.GenerateFromPassword(dummyPassword, cost)
	if err != nil {
		return nil, fmt.Errorf("generate dummy hash: %w", err)
	}

	return &PasswordVerifier{cost: cost, dummyHash: dummyHash}, nil
}

// Hash returns the bcrypt hash of password. It fails when password is longer than 72
// bytes.
func (v *PasswordVerifier) Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), v.cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// Verify reports whether password matches hash. found states whether an account was
// located; when it is false, the comparison runs against a throwaway hash and the
// result is always false, so unknown and known accounts cost the same time.
func (v *PasswordVerifier) Verify(hash string, found bool, password string) bool {
	comparedHash := []byte(hash)
	if !found {
		comparedHash = v.dummyHash
	}
	err := bcrypt.CompareHashAndPassword(comparedHash, []byte(password))
	return found && err == nil
}
