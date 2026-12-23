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

var graphQLFieldName = regexp.MustCompile(`\b[a-z]+(?:[A-Z][a-z0-9]*)+\b`)

var mcpInputNameOf = map[string]string{"payeeKey": "payee"}

func inMCPInputNames(message string) string {
	return graphQLFieldName.ReplaceAllStringFunc(message, func(field string) string {
		if input, renamed := mcpInputNameOf[field]; renamed {
			return input
		}
		return snakeCase(field)
	})
}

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

func (s *server) forbidden(spec toolSpec, public *golem.Error) error {
	if spec.write && s.principal.Scope == store.ScopeRead && public.Reason == golem.ReasonNotGranted {
		return errors.New(messageReadScope)
	}
	return errors.New(inMCPInputNames(public.Message))
}

func (s *server) internalFailure(spec toolSpec, err error) error {
	s.log.Error("mcp tool failed", slog.String("tool", spec.name), slog.Any("error", err))
	return errors.New(messageInternal)
}

func invalidInput(tool, field, message string) error {
	return golem.InputError(golem.ReasonInvalidValue, tool, field, message, nil)
}
