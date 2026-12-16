package tokenidentity

import (
	"slices"
	"strings"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	machineGrantType  = "gty"
	machineGrant      = "client-credentials"
	subjectTypeClaim  = "subject_type"
	serviceSubject    = "service"
	machineSubjectEnd = "@clients"
	subjectClaim      = "sub"
	verifiedClaim     = "email_verified"
)

type ClaimNames struct {
	Email  string
	Name   string
	Groups string
	Scope  string
}

func (n ClaimNames) Identity(issuer string, claims map[string]any) store.ExternalIdentity {
	subject := TextClaim(claims[subjectClaim])
	scopes, _ := ListClaim(claims[n.Scope])
	groups, groupsStated := ListClaim(claims[n.Groups])
	verified, _ := claims[verifiedClaim].(bool)
	return store.ExternalIdentity{
		Issuer:        issuer,
		Subject:       subject,
		Email:         TextClaim(claims[n.Email]),
		EmailVerified: verified,
		Name:          TextClaim(claims[n.Name]),
		Groups:        groups,
		GroupsStated:  groupsStated,
		Scopes:        scopes,
		Unscoped:      n.Scope == "",
		Machine:       isMachine(claims, subject),
	}
}

func isMachine(claims map[string]any, subject string) bool {
	return TextClaim(claims[machineGrantType]) == machineGrant || TextClaim(claims[subjectTypeClaim]) == serviceSubject || strings.HasSuffix(subject, machineSubjectEnd)
}

func TextClaim(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func ListClaim(value any) ([]string, bool) {
	switch typed := value.(type) {
	case string:
		return strings.Fields(typed), true
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := TextClaim(item); text != "" && !slices.Contains(items, text) {
				items = append(items, text)
			}
		}
		return items, true
	default:
		return nil, false
	}
}
