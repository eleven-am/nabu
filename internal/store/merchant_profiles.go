package store

import (
	"cmp"
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

type merchantProfile struct {
	name    string
	domain  string
	answers categories.LookupAnswers
}

type merchantProfiles map[string]merchantProfile

type payeeGroup struct {
	own     payeeIdentity
	members []payeeIdentity
}

func newMerchantProfiles(identities map[string]payeeIdentity, rules []ledger.PayeeRule) merchantProfiles {
	groups := make(map[string]payeeGroup, len(identities))
	for key, identity := range identities {
		group := groups[key]
		group.own = identity
		groups[key] = group
	}
	resolver := ledger.PayeeRulesOf(rules)
	for _, rule := range rules {
		member, identified := identities[rule.PayeeKey]
		root := resolver.Resolve(rule.PayeeKey)
		if !identified || root == rule.PayeeKey {
			continue
		}
		group := groups[root]
		group.members = append(group.members, member)
		groups[root] = group
	}
	profiles := make(merchantProfiles, len(groups))
	for key, group := range groups {
		profiles[key] = group.profile()
	}
	return profiles
}

func (profiles merchantProfiles) profileOf(key string) merchantProfile {
	return profiles[key]
}

func (group payeeGroup) profile() merchantProfile {
	return merchantProfile{
		name:    cmp.Or(group.agreed(payeeIdentity.providerMerchant), group.own.providerSpelledName()),
		domain:  cmp.Or(group.agreed(payeeIdentity.userDomain), group.agreed(payeeIdentity.anyDomain)),
		answers: group.lookupAnswers(),
	}
}

func (group payeeGroup) agreed(valueOf func(payeeIdentity) string) string {
	members := make([]string, len(group.members))
	for i, member := range group.members {
		members[i] = valueOf(member)
	}
	return ledger.MergedPayeeValue(valueOf(group.own), members)
}

func (group payeeGroup) lookupAnswers() categories.LookupAnswers {
	answers := categories.LookupAnswers{Own: group.own.lookupAnswer(), Members: make([]categories.LookupAnswer, len(group.members))}
	for i, member := range group.members {
		answers.Members[i] = member.lookupAnswer()
	}
	return answers
}

func (identity payeeIdentity) providerSpelledName() string {
	if spelled := safeProviderName(identity.descriptorName.Value); ledger.NameKey(spelled) == ledger.NameKey(identity.name) {
		return spelled
	}
	return identity.name
}

func (identity payeeIdentity) userDomain() string {
	if identity.domainSource != PayeeDomainUser {
		return ""
	}
	return identity.domain
}

func (identity payeeIdentity) anyDomain() string {
	return identity.domain
}

func (identity payeeIdentity) lookupAnswer() categories.LookupAnswer {
	return categories.LookupAnswer{
		Category:             identity.descriptorCategory.Value,
		Subcategory:          identity.descriptorSubcategory.Value,
		MerchantCategoryCode: identity.descriptorMerchantCategoryCode.Value,
	}
}

func ownerProfiles[K comparable](ctx context.Context, system System[Principal], owners map[K]payeeOwner) (map[payeeOwner]merchantProfile, error) {
	keysByUser := make(map[golem.UUID][]string)
	for _, owner := range owners {
		keysByUser[owner.userID] = append(keysByUser[owner.userID], owner.key)
	}
	found := make(map[payeeOwner]merchantProfile)
	for userID, keys := range keysByUser {
		profiles, err := userMerchantProfiles(ctx, system, userID, keys)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			found[payeeOwner{userID: userID, key: key}] = profiles.profileOf(key)
		}
	}
	return found, nil
}

func userMerchantProfiles(ctx context.Context, system System[Principal], userID golem.UUID, keys []string) (merchantProfiles, error) {
	rules, err := aliasesInto(ctx, system.PayeeRules, userID, keys)
	if err != nil {
		return nil, err
	}
	groupKeys := slices.Clone(keys)
	for _, rule := range rules {
		groupKeys = append(groupKeys, rule.PayeeKey)
	}
	identities, err := payeeIdentitiesOf(ctx, system.PayeeIdentities, userID, groupKeys)
	if err != nil {
		return nil, err
	}
	return newMerchantProfiles(identities, rules), nil
}

func profileDomains(profiles map[payeeOwner]merchantProfile) []string {
	var domains []string
	for _, profile := range profiles {
		if profile.domain != "" {
			domains = append(domains, profile.domain)
		}
	}
	return domains
}
