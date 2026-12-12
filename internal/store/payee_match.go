package store

import (
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/merchants"
)

const (
	minimumUnverifiedConfidence = .5
	maxProviderNameLength       = 160
	storedConfidenceScale       = 10_000
)

type descriptorMatch struct {
	name        string
	domain      string
	category    string
	subcategory string
	mcc         string
}

type descriptorClaim struct {
	match      descriptorMatch
	kind       string
	processor  string
	verified   bool
	confidence golem.Null[float64]
}

func acceptDescriptorResult(result descriptorapi.Result, bankName, descriptor string) (descriptorMatch, bool) {
	if result.Error != nil || result.Merchant == nil {
		return descriptorMatch{}, false
	}
	claim := descriptorClaim{
		match: descriptorMatch{
			name: safeProviderName(result.Merchant.Name), domain: merchantWebsiteDomain(result.Merchant.Website),
			category: safeProviderName(result.Merchant.Category), subcategory: safeProviderName(result.Merchant.Subcategory),
			mcc: banking.NormalizeMerchantCategoryCode(result.Merchant.MCC),
		},
		kind:       result.Kind,
		processor:  result.Processor,
		verified:   verifiedMerchant(result),
		confidence: claimedConfidence(storedConfidence(result.Confidence)),
	}
	if !claim.holds(bankName, descriptor) {
		return descriptorMatch{}, false
	}
	return claim.match, true
}

func (identity payeeIdentity) storedClaim() descriptorClaim {
	return descriptorClaim{
		match:      descriptorMatch{name: safeProviderName(identity.descriptorName.Value), domain: merchantWebsiteDomain(identity.descriptorWebsite.Value)},
		kind:       identity.descriptorKind.Value,
		processor:  identity.descriptorProcessor.Value,
		verified:   identity.descriptorVerified.Value,
		confidence: claimedConfidence(identity.descriptorConfidence),
	}
}

func verifiedMerchant(result descriptorapi.Result) bool {
	return result.Verified && result.Merchant != nil && result.Merchant.ID != ""
}

func storedConfidence(value float64) golem.Null[int32] {
	if !validMerchantConfidence(value) {
		return golem.Null[int32]{}
	}
	return golem.Null[int32]{Value: int32(math.Round(value * storedConfidenceScale)), Valid: true}
}

func claimedConfidence(stored golem.Null[int32]) golem.Null[float64] {
	return golem.Null[float64]{Value: float64(stored.Value) / storedConfidenceScale, Valid: stored.Valid}
}

func (claim descriptorClaim) holds(bankName, descriptor string) bool {
	if claim.kind != "purchase" && claim.kind != descriptorKindRefund {
		return false
	}
	if claim.match.name == "" || answersOnlyItsPaymentProcessor(claim.match.name, claim.processor, descriptor) {
		return false
	}
	if claim.verified {
		return true
	}
	return claim.confidence.Valid && claim.confidence.Value >= minimumUnverifiedConfidence && claim.match.namedBy(bankName, descriptor)
}

func (match descriptorMatch) namedBy(statements ...string) bool {
	registrable, _ := merchants.RegistrableDomain(match.domain)
	websiteLabel, _, _ := strings.Cut(registrable, ".")
	return slices.ContainsFunc(statements, func(statement string) bool {
		return merchants.MentionsName(statement, match.name) || merchants.MentionsName(statement, websiteLabel)
	})
}

func validMerchantConfidence(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= 1
}

func safeProviderName(value string) string {
	name := strings.Join(strings.Fields(value), " ")
	if len(name) > maxProviderNameLength || ledger.NameKey(name) == "" {
		return ""
	}
	return name
}

func answersOnlyItsPaymentProcessor(name, processor, descriptor string) bool {
	if !merchants.NamesPaymentProcessor(name) {
		return false
	}
	if merchants.NamesBrand(name, processor) || merchants.NamesBrand(processor, name) {
		return true
	}
	statementProcessor, _, separated := strings.Cut(descriptor, "*")
	return separated && merchants.NamesBrand(name, statementProcessor)
}

func merchantWebsiteDomain(website string) string {
	if !strings.Contains(website, "://") {
		website = "https://" + website
	}
	parsed, err := url.Parse(website)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil || parsed.Port() != "" {
		return ""
	}
	domain, err := merchants.NormalizeDomain(parsed.Hostname())
	if err != nil {
		return ""
	}
	if bare := strings.TrimPrefix(domain, "www."); strings.Contains(bare, ".") {
		return bare
	}
	return domain
}
