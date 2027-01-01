package mcpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/eleven-am/golem/go/graphql"
	golemmcp "github.com/eleven-am/golem/go/mcp"

	"github.com/eleven-am/nabu/internal/store"
)

// writeArgumentRuntime places the retry ID in the MCP schema without adding a
// transport argument to any application operation or to the public GraphQL schema.
type writeArgumentRuntime struct {
	*graphql.MCPRuntime[store.Principal]
	catalog       []byte
	catalogDigest string
}

// MCPCatalog returns the generated catalog with a required retry ID on write tools.
func (runtime writeArgumentRuntime) MCPCatalog() []byte {
	return runtime.catalog
}

// ExecuteMCPWrite sends only the application arguments to Golem's write boundary.
func (runtime writeArgumentRuntime) ExecuteMCPWrite(ctx context.Context, principal store.Principal, name, key string, args map[string]any) graphql.MCPWriteResult {
	delete(args, store.MCPRequestID)
	ctx = context.WithValue(ctx, advertisedCatalogKey{}, runtime.catalogDigest)
	return runtime.MCPRuntime.ExecuteMCPWrite(ctx, principal, name, key, args)
}

type advertisedCatalogKey struct{}

// bindAdvertisedCatalog gives both hooks the catalog the caller saw on the wire.
func bindAdvertisedCatalog(hooks graphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]) graphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]] {
	if hooks.Claim == nil || hooks.Record == nil {
		return hooks
	}
	return graphql.MCPWriteHooks[store.Principal, *store.CallerTx[store.Principal]]{
		Claim: func(ctx context.Context, principal store.Principal, tx *store.CallerTx[store.Principal], attempt graphql.MCPWriteAttempt) (graphql.MCPWriteClaim, error) {
			return hooks.Claim(ctx, principal, tx, withAdvertisedCatalog(ctx, attempt))
		},
		Record: func(ctx context.Context, principal store.Principal, tx *store.CallerTx[store.Principal], attempt graphql.MCPWriteAttempt, receipt string) error {
			return hooks.Record(ctx, principal, tx, withAdvertisedCatalog(ctx, attempt), receipt)
		},
	}
}

// withAdvertisedCatalog includes transport input metadata in the write binding.
func withAdvertisedCatalog(ctx context.Context, attempt graphql.MCPWriteAttempt) graphql.MCPWriteAttempt {
	if digest, ok := ctx.Value(advertisedCatalogKey{}).(string); ok {
		attempt.CatalogDigest = digest
	}
	return attempt
}

// withWriteArguments derives the retry schemas and key registrations from the same generated mutations.
func withWriteArguments(runtime *graphql.MCPRuntime[store.Principal]) (writeArgumentRuntime, map[string]golemmcp.WriteKeySource, error) {
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(runtime.MCPCatalog(), &catalog); err != nil {
		return writeArgumentRuntime{}, nil, err
	}
	var tools []map[string]json.RawMessage
	if err := json.Unmarshal(catalog["tools"], &tools); err != nil {
		return writeArgumentRuntime{}, nil, err
	}
	keys := make(map[string]golemmcp.WriteKeySource)
	for _, tool := range tools {
		if string(tool["operation"]) != `"mutation"` {
			continue
		}
		var name string
		if err := json.Unmarshal(tool["name"], &name); err != nil {
			return writeArgumentRuntime{}, nil, err
		}
		schema, err := writeInputSchema(tool["inputSchema"])
		if err != nil {
			return writeArgumentRuntime{}, nil, fmt.Errorf("MCP tool %q: %w", name, err)
		}
		tool["inputSchema"] = schema
		keys[name] = golemmcp.WriteKeySource{Location: golemmcp.WriteKeyArgument, Field: store.MCPRequestID}
	}
	toolsJSON, err := json.Marshal(tools)
	if err != nil {
		return writeArgumentRuntime{}, nil, err
	}
	catalog["tools"] = toolsJSON
	result, err := json.Marshal(catalog)
	if err != nil {
		return writeArgumentRuntime{}, nil, err
	}
	return writeArgumentRuntime{
		MCPRuntime: runtime, catalog: result, catalogDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(result)),
	}, keys, nil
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
