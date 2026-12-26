package identity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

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
	resolver := gatePrincipalResolver{system: system, auth: auth, now: g.clock}
	return golemisis.Bind(g.authenticator, gateAdmission(auth), resolver.resolve, golemisis.BindOptions{
		AllowAnonymous: true,
		ReportError: func(r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			log.ErrorContext(r.Context(), "isis gateway authentication failed", "error", err)
		},
	})
}

func gateAdmission(auth config.Auth) golemisis.Admission {
	configured := []golemisis.ScopeGrant{
		{Scope: auth.BrowserReadScope, Capabilities: gateRead},
		{Scope: auth.ReadScope, Capabilities: gateRead},
		{Scope: auth.BrowserWriteScope, Capabilities: gateRead | gateWrite},
		{Scope: auth.WriteScope, Capabilities: gateRead | gateWrite},
	}
	grants := make([]golemisis.ScopeGrant, 0, len(configured))
	for _, grant := range configured {
		if grant.Scope == "" {
			continue
		}
		index := slices.IndexFunc(grants, func(existing golemisis.ScopeGrant) bool { return existing.Scope == grant.Scope })
		if index >= 0 {
			grants[index].Capabilities |= grant.Capabilities
			continue
		}
		grants = append(grants, grant)
	}
	return golemisis.Admission{RequiredGroup: auth.RequiredGroup, Session: gateRead | gateWrite, Scopes: grants}
}

type gatePrincipalResolver struct {
	system store.System[store.Principal]
	auth   config.Auth
	now    func() time.Time
}

func (r gatePrincipalResolver) resolve(ctx context.Context, decision golemisis.Decision) (store.Principal, error) {
	if !decision.Authenticated {
		return store.Principal{}, nil
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && !decision.Deadline.After(r.now()) {
			return store.Principal{}, golemisis.ErrDenied
		}
		return store.Principal{}, err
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
	return principal, gateSignInError(err)
}

func gateSignInError(err error) error {
	if errors.Is(err, store.ErrExternalAccessDenied) {
		return fmt.Errorf("%w: %w", golemisis.ErrDenied, err)
	}
	return err
}
