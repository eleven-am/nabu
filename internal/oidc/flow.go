package oidc

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/nabu/internal/secrets"
)

const (
	flowLifetime = 10 * time.Minute
	flowOwner    = "oidc-flow"
	randomBytes  = 32
)

var ErrFlowInvalid = errors.New("the sign-in attempt is missing, damaged or expired")

type Flow struct {
	State    string    `json:"state"`
	Nonce    string    `json:"nonce"`
	Verifier string    `json:"verifier"`
	Expires  time.Time `json:"expires"`
}

func newFlow(verifier string, now time.Time) (Flow, error) {
	state, err := randomToken()
	if err != nil {
		return Flow{}, err
	}
	nonce, err := randomToken()
	if err != nil {
		return Flow{}, err
	}
	return Flow{State: state, Nonce: nonce, Verifier: verifier, Expires: now.Add(flowLifetime)}, nil
}

func randomToken() (string, error) {
	raw := make([]byte, randomBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate sign-in secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (f Flow) Seal(sealer *secrets.Sealer) (string, error) {
	plaintext, err := json.Marshal(f)
	if err != nil {
		return "", fmt.Errorf("encode sign-in attempt: %w", err)
	}
	sealed, err := sealer.Seal(plaintext, []byte(flowOwner))
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func OpenFlow(sealer *secrets.Sealer, value string, now time.Time) (Flow, error) {
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return Flow{}, ErrFlowInvalid
	}
	plaintext, err := sealer.Open(sealed, []byte(flowOwner))
	if err != nil {
		return Flow{}, errors.Join(ErrFlowInvalid, err)
	}
	var flow Flow
	if err = json.Unmarshal(plaintext, &flow); err != nil || !flow.Expires.After(now) {
		return Flow{}, ErrFlowInvalid
	}
	return flow, nil
}
