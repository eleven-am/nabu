package store

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPToolGrantsMatchTheGeneratedCatalog(t *testing.T) {
	data, err := os.ReadFile("zz_golem_mcp.catalog.json")
	require.NoError(t, err)

	var catalog struct {
		Tools []struct {
			Name      string `json:"name"`
			Operation string `json:"operation"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(data, &catalog))

	names := make([]string, 0, len(catalog.Tools))
	var mutations []string
	for _, tool := range catalog.Tools {
		names = append(names, tool.Name)
		if tool.Operation == "mutation" {
			mutations = append(mutations, tool.Name)
		}
	}
	require.ElementsMatch(t, mutations, mcpWriteTools)
	for name := range mcpAdminTools {
		require.Contains(t, names, name)
	}
}
