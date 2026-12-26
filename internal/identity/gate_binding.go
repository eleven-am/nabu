package identity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	golemisis "github.com/eleven-am/golem/go/identity/isis"
	"github.com/eleven-am/golem/go/identity/isis/capability"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	gateRead capability.Set = 1 << iota
	gateWrite
)

// Bind resolves verified isis gateway callers into scoped Nabu principals and bounds
// each request by Golem's credential deadline. It fails on invalid scope configuration.
func (g *Gate) Bind(system store.System[store.Principal], auth config.Auth, log *slog.Logger) (*golemisis.Binding[store.Principal], error) {
	resolver := gatePrincipalResolver{system: system, auth: auth}
	return golemisis.Bind(g.authenticator, gateAdmission(auth), resolver.resolve, golemisis.BindOptions{
		AllowAnonymous: true,
		ReportError: func(r *http.Request, err error) {
			log.ErrorContext(r.Context(), "isis gateway authentication failed", "error", err)
		},
	})
}

func gateAdmission(auth config.Auth) golemisis.Admission {
	var grants []golemisis.ScopeGrant
	if auth.ReadScope != auth.WriteScope {
		grants = append(grants, golemisis.ScopeGrant{Scope: auth.ReadScope, Capabilities: gateRead})
	}
	grants = append(grants, golemisis.ScopeGrant{Scope: auth.WriteScope, Capabilities: gateRead | gateWrite})
	return golemisis.Admission{RequiredGroup: auth.RequiredGroup, Session: gateRead | gateWrite, Scopes: grants}
}

type gatePrincipalResolver struct {
	system store.System[store.Principal]
	auth   config.Auth
}

func (r gatePrincipalResolver) resolve(ctx context.Context, decision golemisis.Decision) (store.Principal, error) {
	if !decision.Authenticated {
		return store.Principal{}, nil
	}
	if err := ctx.Err(); err != nil {
		return store.Principal{}, gateResolutionError(err)
	}
	var scope store.Scope
	switch {
	case decision.Capabilities&gateWrite != 0:
		scope = store.ScopeReadWrite
	case decision.Capabilities&gateRead != 0:
		scope = store.ScopeRead
	default:
		return store.Principal{}, golemisis.ErrDenied
	}
	verified := decision.Identity
	identity := externalIdentity(verified.Issuer, verified.Caller, false, verified.Machine)
	principal, err := store.SignInAdmittedExternal(ctx, r.system, r.auth, identity, scope)
	return principal, gateResolutionError(err)
}

func gateResolutionError(err error) error {
	if errors.Is(err, store.ErrExternalAccessDenied) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", golemisis.ErrDenied, err)
	}
	return err
}
