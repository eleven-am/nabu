package store

import (
	"cmp"
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/categories"
	"github.com/eleven-am/nabu/internal/ledger"
)

// merchantProfile is what is known about a merchant from its provider: its name, its website and the
// provider's category answers.
type merchantProfile struct {
	name    string
	domain  string
	answers categories.LookupAnswers
}

// merchantProfiles are merchant profiles indexed by payee key.
type merchantProfiles map[string]merchantProfile

// payeeGroup is a payee's own identity with the identities of the payees aliased into it.
type payeeGroup struct {
	own     payeeIdentity
	members []payeeIdentity
}

// newMerchantProfiles builds a profile for every identity key from its own identity and from the
// identities of the payees whose alias rules resolve to it. It reads no storage.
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

// profileOf returns the profile of the payee key, empty when it has none.
func (profiles merchantProfiles) profileOf(key string) merchantProfile {
	return profiles[key]
}

// profile combines the group into one profile. The name is the provider's merchant name when the group
// agrees on one, otherwise the payee's own name. The website is the one the user entered when the
// group agrees on it, otherwise any agreed website.
func (group payeeGroup) profile() merchantProfile {
	return merchantProfile{
		name:    cmp.Or(group.agreed(payeeIdentity.providerMerchant), group.own.providerSpelledName()),
		domain:  cmp.Or(group.agreed(payeeIdentity.userDomain), group.agreed(payeeIdentity.anyDomain)),
		answers: group.lookupAnswers(),
	}
}

// agreed returns the value that the group's own identity and its members agree on, as decided by
// ledger.MergedPayeeValue.
func (group payeeGroup) agreed(valueOf func(payeeIdentity) string) string {
	members := make([]string, len(group.members))
	for i, member := range group.members {
		members[i] = valueOf(member)
	}
	return ledger.MergedPayeeValue(valueOf(group.own), members)
}

// lookupAnswers returns the provider's category answers of the group's own identity and of each
// member.
func (group payeeGroup) lookupAnswers() categories.LookupAnswers {
	answers := categories.LookupAnswers{Own: group.own.lookupAnswer(), Members: make([]categories.LookupAnswer, len(group.members))}
	for i, member := range group.members {
		answers.Members[i] = member.lookupAnswer()
	}
	return answers
}

// providerSpelledName returns the provider's spelling of the payee's name when it is the same name, as
// compared by name key, and the stored name otherwise.
func (identity payeeIdentity) providerSpelledName() string {
	if spelled := safeProviderName(identity.descriptorName.Value); ledger.NameKey(spelled) == ledger.NameKey(identity.name) {
		return spelled
	}
	return identity.name
}

// userDomain returns the website when the user entered it, and an empty text otherwise.
func (identity payeeIdentity) userDomain() string {
	if identity.domainSource != PayeeDomainUser {
		return ""
	}
	return identity.domain
}

// anyDomain returns the website whoever set it.
func (identity payeeIdentity) anyDomain() string {
	return identity.domain
}

// lookupAnswer returns the provider's category, subcategory and merchant category code for the payee.
func (identity payeeIdentity) lookupAnswer() categories.LookupAnswer {
	return categories.LookupAnswer{
		Category:             identity.descriptorCategory.Value,
		Subcategory:          identity.descriptorSubcategory.Value,
		MerchantCategoryCode: identity.descriptorMerchantCategoryCode.Value,
	}
}

// ownerProfiles loads the merchant profile of each payee of each owner, indexed by owner, with one
// load per user. It fails on a storage error.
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

// userMerchantProfiles loads the profiles of the user's payees for keys: the aliases into them and the
// identities of the keys and those aliases, combined by newMerchantProfiles.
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

// profileDomains lists the websites of the profiles that have one. It does not remove duplicates and
// its order is unspecified.
func profileDomains(profiles map[payeeOwner]merchantProfile) []string {
	var domains []string
	for _, profile := range profiles {
		if profile.domain != "" {
			domains = append(domains, profile.domain)
		}
	}
	return domains
}
