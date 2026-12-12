package credential

import (
	"crypto/rand"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

type PasswordVerifier struct {
	cost      int
	dummyHash []byte
}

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

func (v *PasswordVerifier) Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), v.cost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

func (v *PasswordVerifier) Verify(hash string, found bool, password string) bool {
	comparedHash := []byte(hash)
	if !found {
		comparedHash = v.dummyHash
	}
	err := bcrypt.CompareHashAndPassword(comparedHash, []byte(password))
	return found && err == nil
}
