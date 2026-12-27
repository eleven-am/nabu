// Package identity authenticates people and machines through an external identity
// provider.
//
// Gate verifies the signed assertion a trusted proxy attaches to each request.
// RelyingParty runs the OpenID Connect sign-in flow and verifies bearer tokens for the
// API. Both report who the caller is as a store.ExternalIdentity.
package identity

import (
	"strings"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const machineSubjectEnd = "@clients"

type tokenSource struct {
	issuer  string
	profile config.AuthProfile
}

func (s tokenSource) externalIdentity(caller isis.Caller) store.ExternalIdentity {
	return externalIdentity(s.issuer, caller, caller.Credential == isis.CredentialSession, s.isMachine(caller))
}

func externalIdentity(issuer string, caller isis.Caller, session, machine bool) store.ExternalIdentity {
	identity := store.ExternalIdentity{
		Issuer:         issuer,
		Subject:        caller.Subject,
		Groups:         caller.Groups,
		GroupsStated:   caller.GroupsStated,
		Scopes:         caller.Scopes,
		Unscoped:       session,
		BrowserSession: caller.Credential == isis.CredentialSession,
		Machine:        machine,
	}
	if caller.Person != nil {
		identity.Email = caller.Person.Email
		identity.EmailVerified = caller.Person.EmailVerified
		identity.Name = caller.Person.Name
	}
	if !caller.Expires.IsZero() {
		identity.ValidUntil = caller.Expires.Add(leeway)
	}
	return identity
}

func (s tokenSource) isMachine(caller isis.Caller) bool {
	if caller.Kind == isis.SubjectService {
		return true
	}
	return s.profile == config.ProfileStandard && strings.HasSuffix(caller.Subject, machineSubjectEnd)
}
