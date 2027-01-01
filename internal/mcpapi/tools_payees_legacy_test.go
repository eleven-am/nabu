package mcpapi

import (
	"context"

	"github.com/eleven-am/nabu/internal/store"
)

// linkPayeeInput describes the legacy transport's argument names.
type linkPayeeInput struct {
	Payee  string `json:"payee" jsonschema:"the payee to file under another, by its name or payee key as list_transactions shows it"`
	SameAs string `json:"same_as" jsonschema:"the payee it is the same as, by its name or payee key"`
}

type linkPayeeOutput struct {
	Linked bool `json:"linked"`
}

// addPayeeTools registers the write tool link_payee.
func (s *server) addPayeeTools() {
	register(s, toolSpec{name: "link_payee", description: "Same payee as: file every past and future transaction of a payee under another payee, for example when one shop charges under two names; its transactions then show under that payee. Needs a read_write credential.", write: true}, linkPayee)
}

// linkPayee is the link_payee tool (write). It resolves both names to payee keys
// through the store and files every past and future transaction of the first under
// the second.
func linkPayee(ctx context.Context, caller *store.Caller[store.Principal], input linkPayeeInput) (linkPayeeOutput, error) {
	linked, err := store.Mutate(ctx, caller, store.LinkPayeeByName, store.LinkPayeeByNameArgs{
		Payee: input.Payee, SameAs: input.SameAs,
	})
	return linkPayeeOutput{Linked: linked}, err
}
