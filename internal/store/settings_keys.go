package store

import (
	"strings"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

const maxSettingsAPIKeyLength = 200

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
