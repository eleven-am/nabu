package httpapi

import (
	"encoding/json"
	"log/slog"

	golemgraphql "github.com/eleven-am/golem/go/graphql"

	"github.com/eleven-am/nabu/internal/store"
)

// DocumentCheckProfile returns, as JSON, the profile of the generated GraphQL
// document checker (schema bundle, limits and introspection settings of the
// GraphQL configuration), so a client can check documents against it offline.
func DocumentCheckProfile() ([]byte, error) {
	config := GraphQLConfig(slog.Default())
	checker, err := golemgraphql.NewGeneratedDocumentChecker(golemgraphql.GeneratedDocumentCheckConfig{
		Bundle:        store.GolemGeneratedSchemaBundle(),
		Limits:        config.Limits,
		Introspection: config.Introspection,
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(checker.Profile())
}
