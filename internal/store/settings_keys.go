package store

import (
	"strings"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

const maxSettingsAPIKeyLength = 200

// sealedSettingsKey prepares a provider API key for storage. A null input returns empty bytes, which
// clears the key. Otherwise the key is trimmed and refused through refuseInvalid when it is absent,
// blank or longer than 200 characters; a valid key is sealed with the sealer, bound to owner.
func sealedSettingsKey(deps Dependencies, input golem.InputValue[string], owner []byte, refuseInvalid func(error) error) ([]byte, error) {
	if input.IsNull() {
		return []byte{}, nil
	}
	raw, present := input.Get()
	key := strings.TrimSpace(raw)
	if !present || key == "" || utf8.RuneCountInString(key) > maxSettingsAPIKeyLength {
		return nil, refuseInvalid(nil)
	}
	return deps.Sealer.Seal([]byte(key), owner)
}

// openSettingsKey unseals a stored provider key bound to owner. An empty stored key returns no key and
// false, meaning not configured. A sealing failure is returned as a terminal error, and any other
// failure unchanged.
func openSettingsKey(deps Dependencies, sealed, owner []byte) (string, bool, error) {
	if len(sealed) == 0 {
		return "", false, nil
	}
	key, err := deps.Sealer.Open(sealed, owner)
	if isSealingFailure(err) {
		return "", false, queue.Terminal(err)
	}
	if err != nil {
		return "", false, err
	}
	return string(key), true, nil
}
