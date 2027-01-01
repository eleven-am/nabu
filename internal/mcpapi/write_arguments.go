package mcpapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/eleven-am/golem/go/graphql"

	"github.com/eleven-am/nabu/internal/store"
)

// writeArgumentRuntime places the retry ID in the MCP schema without adding a
// transport argument to any application operation or to the public GraphQL schema.
type writeArgumentRuntime struct {
	*graphql.MCPRuntime[store.Principal]
	catalog []byte
}

// MCPCatalog returns the generated catalog with a required retry ID on write tools.
func (runtime writeArgumentRuntime) MCPCatalog() []byte {
	return runtime.catalog
}

// ExecuteMCPWrite sends only the application arguments to Golem's write boundary.
func (runtime writeArgumentRuntime) ExecuteMCPWrite(ctx context.Context, principal store.Principal, name, key string, args map[string]any) graphql.MCPWriteResult {
	delete(args, store.MCPRequestID)
	return runtime.MCPRuntime.ExecuteMCPWrite(ctx, principal, name, key, args)
}

// withWriteArguments adds the transport retry field without re-encoding unrelated schema metadata.
func withWriteArguments(runtime *graphql.MCPRuntime[store.Principal]) (writeArgumentRuntime, error) {
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(runtime.MCPCatalog(), &catalog); err != nil {
		return writeArgumentRuntime{}, err
	}
	var tools []map[string]json.RawMessage
	if err := json.Unmarshal(catalog["tools"], &tools); err != nil {
		return writeArgumentRuntime{}, err
	}
	for _, tool := range tools {
		if string(tool["operation"]) != `"mutation"` {
			continue
		}
		schema, err := writeInputSchema(tool["inputSchema"])
		if err != nil {
			return writeArgumentRuntime{}, fmt.Errorf("MCP tool %s: %w", tool["name"], err)
		}
		tool["inputSchema"] = schema
	}
	toolsJSON, err := json.Marshal(tools)
	if err != nil {
		return writeArgumentRuntime{}, err
	}
	catalog["tools"] = toolsJSON
	result, err := json.Marshal(catalog)
	return writeArgumentRuntime{MCPRuntime: runtime, catalog: result}, err
}

// writeInputSchema preserves the operation inputs and reserves one required transport field.
func writeInputSchema(source json.RawMessage) (json.RawMessage, error) {
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(source, &schema); err != nil {
		return nil, err
	}
	properties := make(map[string]json.RawMessage)
	if raw, ok := schema["properties"]; ok {
		if err := json.Unmarshal(raw, &properties); err != nil {
			return nil, err
		}
	}
	if _, exists := properties[store.MCPRequestID]; exists {
		return nil, fmt.Errorf("input property %q is reserved for MCP retries", store.MCPRequestID)
	}
	property, err := json.Marshal(map[string]any{
		"type": "string", "minLength": 1, "maxLength": store.MCPRequestIDMaxLength,
		"pattern":     store.MCPRequestIDPattern,
		"description": fmt.Sprintf("Client-generated retry ID, 1–%d ASCII characters. Start with a letter or digit, then use letters, digits, '.', '_', ':' or '-'. Reuse only for the same write.", store.MCPRequestIDMaxLength),
	})
	if err != nil {
		return nil, err
	}
	properties[store.MCPRequestID] = property
	schema["properties"], err = json.Marshal(properties)
	if err != nil {
		return nil, err
	}
	var required []string
	if raw, ok := schema["required"]; ok {
		if err := json.Unmarshal(raw, &required); err != nil {
			return nil, err
		}
	}
	schema["required"], err = json.Marshal(append(required, store.MCPRequestID))
	if err != nil {
		return nil, err
	}
	return json.Marshal(schema)
}
