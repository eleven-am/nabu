package mcpapi

import (
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"unicode"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	messageInternal        = "internal error"
	messageUnauthenticated = "authentication required"
	messageReadScope       = "this credential has read scope; this tool needs read_write"
)

// failure converts an error from a tool into the error shown to the client.
// Validation, not-found, conflict and limit errors keep their message with field
// names rewritten to MCP input names; forbidden errors go through forbidden;
// unauthenticated errors become a fixed message; every other error is logged and
// reported only as an internal error.
func (s *server) failure(spec toolSpec, err error) error {
	var public *golem.Error
	if !errors.As(err, &public) {
		return s.internalFailure(spec, err)
	}
	switch public.Code {
	case golem.CodeForbidden:
		return s.forbidden(spec, public)
	case golem.CodeUnauthenticated:
		return errors.New(messageUnauthenticated)
	case golem.CodeBadUserInput, golem.CodeNotFound, golem.CodeConflict, golem.CodeLimitExceeded:
		return errors.New(inMCPInputNames(public.Message))
	default:
		return s.internalFailure(spec, err)
	}
}

// graphQLFieldName matches camelCase identifiers, the form field names take in
// store error messages.
var graphQLFieldName = regexp.MustCompile(`\b[a-z]+(?:[A-Z][a-z0-9]*)+\b`)

// mcpInputNameOf lists the store field names whose MCP input name is not their
// snake_case form.
var mcpInputNameOf = map[string]string{"payeeKey": "payee"}

// inMCPInputNames rewrites each camelCase field name in message to the name of
// the corresponding MCP tool input.
func inMCPInputNames(message string) string {
	return graphQLFieldName.ReplaceAllStringFunc(message, func(field string) string {
		if input, renamed := mcpInputNameOf[field]; renamed {
			return input
		}
		return snakeCase(field)
	})
}

// snakeCase converts a camelCase name to snake_case.
func snakeCase(name string) string {
	var snake strings.Builder
	for i, letter := range name {
		if unicode.IsUpper(letter) && i > 0 {
			snake.WriteByte('_')
		}
		snake.WriteRune(unicode.ToLower(letter))
	}
	return snake.String()
}

// forbidden reports a permission failure. A write tool refused because the
// credential only has read scope gets a message saying read_write is needed;
// any other refusal keeps the store's message.
func (s *server) forbidden(spec toolSpec, public *golem.Error) error {
	if spec.write && s.principal.Scope == store.ScopeRead && public.Reason == golem.ReasonNotGranted {
		return errors.New(messageReadScope)
	}
	return errors.New(inMCPInputNames(public.Message))
}

// internalFailure logs err with the tool name and returns a generic internal
// error, so details never reach the client.
func (s *server) internalFailure(spec toolSpec, err error) error {
	s.log.Error("mcp tool failed", slog.String("tool", spec.name), slog.Any("error", err))
	return errors.New(messageInternal)
}

// invalidInput builds a bad-input error for one field of a tool.
func invalidInput(tool, field, message string) error {
	return golem.InputError(golem.ReasonInvalidValue, tool, field, message, nil)
}
