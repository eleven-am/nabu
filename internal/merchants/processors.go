package merchants

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/eleven-am/nabu/internal/ledger"
)

var neverMergeWebsites = ledger.PaymentWebsites()

// PayeeWebsite is what is known about a payee's websites: the website of its
// merchant and the one found in its descriptor, the payment processor and merchant
// name resolved for it, how many payments it has, and when it first appeared. UserRuled
// marks a payee whose grouping the user decided, which is never merged automatically.
type PayeeWebsite struct {
	PayeeKey          string
	Name              string
	Payments          int
	Website           string
	DescriptorWebsite string
	Processor         string
	Merchant          string
	FirstSeen         time.Time
	UserRuled         bool
}

// WebsiteMerge says the payee PayeeKey is the same merchant as the payee SameAs.
type WebsiteMerge struct {
	PayeeKey string
	SameAs   string
}

// RegistrableDomain returns the part of domain that can be registered, such as
// example.co.uk for www.example.co.uk. It reports false when domain has none.
func RegistrableDomain(domain string) (string, bool) {
	registrable, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(strings.TrimSpace(domain)))
	return registrable, err == nil
}

// SharedWebsiteMerges decides which payees are the same merchant because they share a
// website. Payees are grouped by the registrable domain of their websites, ignoring
// payment processor sites, and by a brand whose name they share across several sites.
// Payees with different known merchants are never joined, and user-ruled payees are
// left alone.
//
// In each group the earliest-seen payee on the most-paid payee's website is the
// target; every other member is returned as a WebsiteMerge into it. The result is
// sorted by PayeeKey.
func SharedWebsiteMerges(payees []PayeeWebsite) []WebsiteMerge {
	ordered := slices.Clone(payees)
	slices.SortFunc(ordered, firstSeenOrder)
	partners := partnersByWebsite(payees)
	merchants := newMerchantComponents(payees)
	for _, payee := range ordered {
		for _, partner := range partners[payee.PayeeKey] {
			if firstSeenOrder(partner, payee) < 0 {
				merchants.join(partner, payee)
			}
		}
	}
	var merges []WebsiteMerge
	for _, component := range merchants.components(ordered) {
		target := groupTarget(component)
		for _, member := range component {
			if member.PayeeKey != target.PayeeKey {
				merges = append(merges, WebsiteMerge{PayeeKey: member.PayeeKey, SameAs: target.PayeeKey})
			}
		}
	}
	slices.SortFunc(merges, func(a, b WebsiteMerge) int { return strings.Compare(a.PayeeKey, b.PayeeKey) })
	return merges
}

func groupTarget(component []PayeeWebsite) PayeeWebsite {
	mostPaid := slices.MaxFunc(component, func(a, b PayeeWebsite) int {
		return cmp.Or(cmp.Compare(a.Payments, b.Payments), firstSeenOrder(b, a))
	})
	shown, ok := RegistrableDomain(mostPaid.Website)
	if !ok {
		return component[0]
	}
	at := slices.IndexFunc(component, func(member PayeeWebsite) bool {
		website, ok := RegistrableDomain(member.Website)
		return ok && website == shown
	})
	return component[at]
}

func firstSeenOrder(a, b PayeeWebsite) int {
	return cmp.Or(compareSeen(a, b), a.FirstSeen.Compare(b.FirstSeen), strings.Compare(a.PayeeKey, b.PayeeKey))
}

func compareSeen(a, b PayeeWebsite) int {
	switch {
	case a.FirstSeen.IsZero() == b.FirstSeen.IsZero():
		return 0
	case a.FirstSeen.IsZero():
		return 1
	default:
		return -1
	}
}

func partnersByWebsite(payees []PayeeWebsite) map[string][]PayeeWebsite {
	partners := map[string][]PayeeWebsite{}
	byWebsite := payeesByMergeableWebsite(payees)
	for _, sharing := range append(slices.Collect(maps.Values(byWebsite)), payeesByBrandSite(byWebsite)...) {
		for _, merchant := range merchantsSharing(sharing) {
			for _, payee := range merchant {
				partners[payee.PayeeKey] = append(partners[payee.PayeeKey], merchant...)
			}
		}
	}
	for key := range partners {
		slices.SortFunc(partners[key], firstSeenOrder)
	}
	return partners
}

func (p PayeeWebsite) websites() []string {
	var websites []string
	for _, raw := range []string{p.Website, p.DescriptorWebsite} {
		if website, ok := RegistrableDomain(raw); ok && !slices.Contains(websites, website) {
			websites = append(websites, website)
		}
	}
	return websites
}

func payeesByMergeableWebsite(payees []PayeeWebsite) map[string][]PayeeWebsite {
	processorWebsites := map[string]bool{}
	for _, payee := range payees {
		for _, website := range payee.websites() {
			if payee.Processor != "" && DomainNamesBrand(website, payee.Processor) {
				processorWebsites[website] = true
			}
		}
	}
	byWebsite := map[string][]PayeeWebsite{}
	for _, payee := range payees {
		if payee.UserRuled {
			continue
		}
		for _, website := range payee.websites() {
			if !processorWebsites[website] && !slices.Contains(neverMergeWebsites, website) {
				byWebsite[website] = append(byWebsite[website], payee)
			}
		}
	}
	return byWebsite
}

type brandSighting struct {
	payees map[string]PayeeWebsite
	sites  map[string]bool
}

func (sighting brandSighting) spansSeveralSites() bool {
	return len(sighting.sites) > 1
}

func payeesByBrandSite(byWebsite map[string][]PayeeWebsite) [][]PayeeWebsite {
	sightings := map[string]brandSighting{}
	for website, payees := range byWebsite {
		brand, _, _ := strings.Cut(website, ".")
		if ledger.IsPaymentProcessor(brand) {
			continue
		}
		for _, payee := range payees {
			if !NamesBrand(payee.Name, brand) {
				continue
			}
			sighting, seen := sightings[brand]
			if !seen {
				sighting = brandSighting{payees: map[string]PayeeWebsite{}, sites: map[string]bool{}}
				sightings[brand] = sighting
			}
			sighting.payees[payee.PayeeKey] = payee
			sighting.sites[website] = true
		}
	}
	var groups [][]PayeeWebsite
	for _, sighting := range sightings {
		if sighting.spansSeveralSites() && len(sighting.payees) > 1 {
			groups = append(groups, slices.Collect(maps.Values(sighting.payees)))
		}
	}
	return groups
}

type merchantComponents struct {
	parent   map[string]string
	merchant map[string]string
}

func newMerchantComponents(payees []PayeeWebsite) merchantComponents {
	components := merchantComponents{parent: map[string]string{}, merchant: map[string]string{}}
	for _, payee := range payees {
		components.merchant[payee.PayeeKey] = ledger.NameKey(payee.Merchant)
	}
	return components
}

func (m merchantComponents) root(key string) string {
	for {
		parent, joined := m.parent[key]
		if !joined {
			return key
		}
		key = parent
	}
}

func (m merchantComponents) join(earlier, later PayeeWebsite) {
	rootEarlier, rootLater := m.root(earlier.PayeeKey), m.root(later.PayeeKey)
	merchantEarlier, merchantLater := m.merchant[rootEarlier], m.merchant[rootLater]
	if rootEarlier == rootLater || (merchantEarlier != "" && merchantLater != "" && merchantEarlier != merchantLater) {
		return
	}
	m.parent[rootLater] = rootEarlier
	m.merchant[rootEarlier] = cmp.Or(merchantEarlier, merchantLater)
}

func (m merchantComponents) components(ordered []PayeeWebsite) map[string][]PayeeWebsite {
	byRoot := map[string][]PayeeWebsite{}
	for _, payee := range ordered {
		root := m.root(payee.PayeeKey)
		byRoot[root] = append(byRoot[root], payee)
	}
	return byRoot
}

func merchantsSharing(website []PayeeWebsite) [][]PayeeWebsite {
	byMerchant := map[string][]PayeeWebsite{}
	var named []string
	for _, payee := range website {
		merchant := ledger.NameKey(payee.Merchant)
		if merchant != "" && byMerchant[merchant] == nil {
			named = append(named, merchant)
		}
		byMerchant[merchant] = append(byMerchant[merchant], payee)
	}
	if len(named) <= 1 {
		return [][]PayeeWebsite{website}
	}
	merchants := make([][]PayeeWebsite, len(named))
	for i, merchant := range named {
		merchants[i] = byMerchant[merchant]
	}
	return merchants
}
