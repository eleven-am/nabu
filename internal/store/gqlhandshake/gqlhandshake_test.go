package gqlhandshake_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/eleven-am/nabu/internal/store/gqlhandshake"
)

const (
	generatedClientPath = "../zz_golem_client.gen.ts"
	clientProtocolPath  = "../../../web/node_modules/@eleven-am/golem-client/dist/protocol.d.ts"
	manifestPrefix      = "export const golemClientManifest = "
	manifestSuffix      = " as const;"
)

type clientManifest struct {
	FormatVersion        int      `json:"formatVersion"`
	RequiredCapabilities []string `json:"requiredCapabilities"`
	Contract             string   `json:"contract"`
}

type sentHandshake struct {
	Extensions struct {
		Golem struct {
			Protocol        int      `json:"protocol"`
			Contract        string   `json:"contract"`
			ManifestVersion int      `json:"manifestVersion"`
			Capabilities    []string `json:"capabilities"`
		} `json:"golem"`
	} `json:"extensions"`
}

func generatedManifest(t *testing.T) clientManifest {
	t.Helper()
	source, err := os.ReadFile(generatedClientPath)
	require.NoError(t, err)
	text := string(source)
	start := strings.Index(text, manifestPrefix)
	end := strings.Index(text, manifestSuffix)
	require.True(t, start >= 0 && end > start, "generated client manifest not found")
	var manifest clientManifest
	require.NoError(t, json.Unmarshal([]byte(text[start+len(manifestPrefix):end]), &manifest))
	return manifest
}

func clientProtocolVersion(t *testing.T) int {
	t.Helper()
	source, err := os.ReadFile(clientProtocolPath)
	require.NoError(t, err)
	match := regexp.MustCompile(`PROTOCOL_VERSION = (\d+)`).FindSubmatch(source)
	require.NotNil(t, match, "client PROTOCOL_VERSION not found")
	version, err := strconv.Atoi(string(match[1]))
	require.NoError(t, err)
	return version
}

func sentBy(t *testing.T) sentHandshake {
	t.Helper()
	body, err := gqlhandshake.Body("", "{ viewer { id } }", nil)
	require.NoError(t, err)
	var sent sentHandshake
	require.NoError(t, json.Unmarshal(body, &sent))
	return sent
}

func TestHandshakeMatchesTheGeneratedClientManifest(t *testing.T) {
	manifest := generatedManifest(t)
	sent := sentBy(t).Extensions.Golem

	assert.Equal(t, manifest.FormatVersion, sent.ManifestVersion)
	assert.Equal(t, manifest.RequiredCapabilities, sent.Capabilities)
	assert.Equal(t, manifest.Contract, sent.Contract)
}

func TestHandshakeMatchesTheClientProtocolVersion(t *testing.T) {
	assert.Equal(t, clientProtocolVersion(t), sentBy(t).Extensions.Golem.Protocol)
}

const knownIncarnation = "0123456789abcdef0123456789abcdef"

func TestBodyCarriesTheDataIncarnation(t *testing.T) {
	body, err := gqlhandshake.Body(knownIncarnation, "{ viewer { id } }", nil)
	require.NoError(t, err)

	var sent struct {
		Extensions struct {
			Golem struct {
				DataIncarnation string `json:"dataIncarnation"`
			} `json:"golem"`
		} `json:"extensions"`
	}
	require.NoError(t, json.Unmarshal(body, &sent))
	assert.Equal(t, knownIncarnation, sent.Extensions.Golem.DataIncarnation)
}

func echoingDiscovery(t *testing.T, incarnation string) func([]byte) ([]byte, error) {
	t.Helper()
	return func(body []byte) ([]byte, error) {
		var sent struct {
			Extensions struct {
				Golem struct {
					Discover struct {
						Nonce string `json:"nonce"`
					} `json:"discover"`
				} `json:"golem"`
			} `json:"extensions"`
		}
		require.NoError(t, json.Unmarshal(body, &sent))
		return json.Marshal(map[string]any{"data": nil, "extensions": map[string]any{"golem": map[string]any{
			"discover": map[string]any{"nonce": sent.Extensions.Golem.Discover.Nonce}, "dataIncarnation": incarnation,
		}}})
	}
}

func TestDiscoverReturnsTheIncarnationAnsweringItsNonce(t *testing.T) {
	found, err := gqlhandshake.Discover(echoingDiscovery(t, knownIncarnation))

	require.NoError(t, err)
	assert.Equal(t, knownIncarnation, found)
}

func TestDiscoverRejectsAnAnswerToAnotherNonce(t *testing.T) {
	_, err := gqlhandshake.Discover(func([]byte) ([]byte, error) {
		return []byte(`{"extensions":{"golem":{"discover":{"nonce":"stale"},"dataIncarnation":"` + knownIncarnation + `"}}}`), nil
	})

	assert.ErrorIs(t, err, gqlhandshake.ErrDiscoveryRejected)
}

func TestDiscoverRejectsAMalformedIncarnation(t *testing.T) {
	_, err := gqlhandshake.Discover(echoingDiscovery(t, "short"))

	assert.ErrorIs(t, err, gqlhandshake.ErrDiscoveryRejected)
}
