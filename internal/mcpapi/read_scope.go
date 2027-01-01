package mcpapi

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/graphql"

	"github.com/eleven-am/nabu/internal/store"
)

const maxMCPTransactionDays = 366

type declaredBackend struct {
	*graphql.MCPRuntime[store.Principal]
}

// ExecuteMCPTool keeps the MCP transaction date bound while delegating reads to Golem.
func (backend declaredBackend) ExecuteMCPTool(ctx context.Context, principal store.Principal, name string, args map[string]any) graphql.Response {
	if name == "list_transactions" && !withinMCPTransactionPeriod(args) {
		return graphql.Response{Errors: []graphql.Error{{
			Message:    "the date range must be ordered and cover at most 366 days",
			Extensions: map[string]any{"code": "BAD_USER_INPUT"},
		}}}
	}
	return backend.MCPRuntime.ExecuteMCPTool(ctx, principal, name, args)
}

func withinMCPTransactionPeriod(args map[string]any) bool {
	fromText, _ := args["from"].(string)
	toText, _ := args["to"].(string)
	from, err := golem.ParseDate(fromText)
	if err != nil {
		return false
	}
	to, err := golem.ParseDate(toText)
	if err != nil {
		return false
	}
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return !end.Before(start) && end.Before(start.AddDate(0, 0, maxMCPTransactionDays))
}
