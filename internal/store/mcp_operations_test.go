package store

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPAdminToolsExistInTheGeneratedCatalog(t *testing.T) {
	data, err := os.ReadFile("zz_golem_mcp.catalog.json")
	require.NoError(t, err)

	var catalog struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(data, &catalog))

	names := make([]string, 0, len(catalog.Tools))
	for _, tool := range catalog.Tools {
		names = append(names, tool.Name)
	}
	for name := range mcpAdminTools {
		require.Contains(t, names, name)
	}
}
