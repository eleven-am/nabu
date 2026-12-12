package mcpapi

import (
	"context"

	"github.com/eleven-am/nabu/internal/store"
)

type linkPayeeInput struct {
	Payee  string `json:"payee" jsonschema:"the payee to file under another, by its name or payee key as list_transactions shows it"`
	SameAs string `json:"same_as" jsonschema:"the payee it is the same as, by its name or payee key"`
}

type linkPayeeOutput struct {
	Linked bool `json:"linked"`
}

func (s *server) addPayeeTools() {
	register(s, toolSpec{name: "link_payee", description: "Same payee as: file every past and future transaction of a payee under another payee, for example when one shop charges under two names; its transactions then show under that payee. Needs a read_write credential.", write: true}, linkPayee)
}

func linkPayee(ctx context.Context, caller *store.Caller[store.Principal], input linkPayeeInput) (linkPayeeOutput, error) {
	const tool = "link_payee"
	payeeKey, err := store.Query(ctx, caller, store.PayeeKeyNamed, store.PayeeNamedArgs{Operation: tool, Name: input.Payee})
	if err != nil {
		return linkPayeeOutput{}, err
	}
	sameAs, err := store.Query(ctx, caller, store.PayeeKeyNamed, store.PayeeNamedArgs{Operation: tool, Name: input.SameAs})
	if err != nil {
		return linkPayeeOutput{}, err
	}
	linked, err := store.Mutate(ctx, caller, store.SamePayee, store.SamePayeeArgs{PayeeKey: payeeKey, SameAs: sameAs})
	return linkPayeeOutput{Linked: linked}, err
}
