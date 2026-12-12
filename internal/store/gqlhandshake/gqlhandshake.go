package gqlhandshake

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	protocolVersion        = 1
	clientManifestVersion  = 3
	invalidationCapability = "operation-invalidation-v1"
	incarnationCapability  = "data-incarnation-v1"
	nonceBytes             = 16
	incarnationLength      = 32
)

var ErrDiscoveryRejected = errors.New("data incarnation discovery was rejected")

type discovery struct {
	Nonce string `json:"nonce"`
}

type golemHandshake struct {
	Protocol        int        `json:"protocol"`
	Contract        string     `json:"contract"`
	ManifestVersion int        `json:"manifestVersion"`
	Capabilities    []string   `json:"capabilities"`
	DataIncarnation string     `json:"dataIncarnation,omitempty"`
	Discover        *discovery `json:"discover,omitempty"`
}

type extensions struct {
	Golem golemHandshake `json:"golem"`
}

type request struct {
	Query      string         `json:"query,omitempty"`
	Variables  map[string]any `json:"variables,omitempty"`
	Extensions extensions     `json:"extensions"`
}

type discoveryResponse struct {
	Extensions struct {
		Golem struct {
			Discover        discovery `json:"discover"`
			DataIncarnation string    `json:"dataIncarnation"`
		} `json:"golem"`
	} `json:"extensions"`
}

func handshake() golemHandshake {
	return golemHandshake{
		Protocol:        protocolVersion,
		Contract:        store.GolemGeneratedSchemaBundle().Contract().Fingerprint().String(),
		ManifestVersion: clientManifestVersion,
		Capabilities:    []string{incarnationCapability, invalidationCapability},
	}
}

func Body(incarnation, query string, variables map[string]any) ([]byte, error) {
	block := handshake()
	block.DataIncarnation = incarnation
	return json.Marshal(request{Query: query, Variables: variables, Extensions: extensions{Golem: block}})
}

func Discover(send func(body []byte) ([]byte, error)) (string, error) {
	raw := make([]byte, nonceBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("create discovery nonce: %w", err)
	}
	nonce := hex.EncodeToString(raw)
	block := handshake()
	block.Discover = &discovery{Nonce: nonce}
	body, err := json.Marshal(request{Extensions: extensions{Golem: block}})
	if err != nil {
		return "", err
	}
	reply, err := send(body)
	if err != nil {
		return "", err
	}
	var decoded discoveryResponse
	if err := json.Unmarshal(reply, &decoded); err != nil {
		return "", fmt.Errorf("decode discovery response: %w", err)
	}
	found := decoded.Extensions.Golem
	if found.Discover.Nonce != nonce || len(found.DataIncarnation) != incarnationLength {
		return "", ErrDiscoveryRejected
	}
	return found.DataIncarnation, nil
}
