package identity

import (
	"encoding/json"
	"fmt"
	"strings"

	isis "github.com/eleven-am/isis-sdk/go"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	machineSubjectEnd = "@clients"
	nullClaim         = "null"
)

type tokenSource struct {
	issuer     string
	profile    config.AuthProfile
	groupsPath []string
}

func (s tokenSource) externalIdentity(caller isis.Caller) (store.ExternalIdentity, error) {
	stated, err := s.statesGroups(caller)
	if err != nil {
		return store.ExternalIdentity{}, fmt.Errorf("read the groups claim: %w", err)
	}
	identity := store.ExternalIdentity{
		Issuer:       s.issuer,
		Subject:      caller.Subject,
		Groups:       caller.Groups,
		GroupsStated: stated,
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
	return identity, nil
}

func (s tokenSource) statesGroups(caller isis.Caller) (bool, error) {
	var claim json.RawMessage
	if err := caller.Claims(&claim); err != nil {
		return false, err
	}
	for _, name := range s.groupsPath {
		var members map[string]json.RawMessage
		if err := json.Unmarshal(claim, &members); err != nil {
			return false, err
		}
		member, present := members[name]
		if !present {
			return false, nil
		}
		claim = member
	}
	return string(claim) != nullClaim, nil
}

func (s tokenSource) isMachine(caller isis.Caller) bool {
	if caller.Kind == isis.SubjectService {
		return true
	}
	return s.profile == config.ProfileStandard && strings.HasSuffix(caller.Subject, machineSubjectEnd)
}
