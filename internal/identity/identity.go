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
		GroupsStated: caller.Groups != nil,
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
