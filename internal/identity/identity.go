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
	identity := store.ExternalIdentity{
		Issuer:       s.issuer,
		Subject:      caller.Subject,
		Groups:       caller.Groups,
		GroupsStated: caller.GroupsStated,
		Scopes:       caller.Scopes,
		Unscoped:     caller.Credential == isis.CredentialSession,
		Machine:      s.isMachine(caller),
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
