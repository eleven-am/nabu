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

// descriptorMatch is the merchant a descriptor provider matched to a statement line, cleaned: name,
// website domain, category, subcategory and merchant category code.
type descriptorMatch struct {
	name        string
	domain      string
	category    string
	subcategory string
	mcc         string
}

// descriptorClaim is the provider's claim about a statement line: the match with its kind, payment
// processor, whether the merchant is verified and the confidence it gave.
type descriptorClaim struct {
	match      descriptorMatch
	kind       string
	processor  string
	verified   bool
	confidence golem.Null[float64]
}

// acceptDescriptorResult returns the provider's match when its result has a merchant and no error and
// its claim holds for the bank's name and statement descriptor of the payee (see holds). The fields of
// the match are cleaned and the merchant category code normalised. It returns false otherwise.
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

// storedClaim rebuilds the provider's claim from what is stored with the identity. The category fields
// are not part of what is rebuilt.
func (identity payeeIdentity) storedClaim() descriptorClaim {
	return descriptorClaim{
		match:      descriptorMatch{name: safeProviderName(identity.descriptorName.Value), domain: merchantWebsiteDomain(identity.descriptorWebsite.Value)},
		kind:       identity.descriptorKind.Value,
		processor:  identity.descriptorProcessor.Value,
		verified:   identity.descriptorVerified.Value,
		confidence: claimedConfidence(identity.descriptorConfidence),
	}
}

// verifiedMerchant reports whether the provider verified the merchant and gave it an ID.
func verifiedMerchant(result descriptorapi.Result) bool {
	return result.Verified && result.Merchant != nil && result.Merchant.ID != ""
}

// storedConfidence scales a confidence between 0 and 1 to the stored integer of ten thousandths, or
// null when it is outside that range or not a number.
func storedConfidence(value float64) golem.Null[int32] {
	if !validMerchantConfidence(value) {
		return golem.Null[int32]{}
	}
	return golem.Null[int32]{Value: int32(math.Round(value * storedConfidenceScale)), Valid: true}
}

// claimedConfidence turns a stored confidence back into a fraction, null when none is stored.
func claimedConfidence(stored golem.Null[int32]) golem.Null[float64] {
	return golem.Null[float64]{Value: float64(stored.Value) / storedConfidenceScale, Valid: stored.Valid}
}

// holds reports whether the claim can name the payee. The kind must be purchase or refund, the name
// must not be empty and must not merely be the payment processor in front of the real merchant. A
// verified claim then holds. An unverified one holds only with a confidence of at least 0.5 and when
// the bank's name or the descriptor mentions the merchant's name or the label of its website.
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

// namedBy reports whether any of the statements mentions the merchant's name or the first label of its
// registrable website.
func (match descriptorMatch) namedBy(statements ...string) bool {
	registrable, _ := merchants.RegistrableDomain(match.domain)
	websiteLabel, _, _ := strings.Cut(registrable, ".")
	return slices.ContainsFunc(statements, func(statement string) bool {
		return merchants.MentionsName(statement, match.name) || merchants.MentionsName(statement, websiteLabel)
	})
}

// validMerchantConfidence reports whether the value is a number from 0 to 1.
func validMerchantConfidence(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= 1
}

// safeProviderName collapses whitespace in a provider's text and returns an empty text when it is
// longer than 160 bytes or has no usable name.
func safeProviderName(value string) string {
	name := strings.Join(strings.Fields(value), " ")
	if len(name) > maxProviderNameLength || ledger.NameKey(name) == "" {
		return ""
	}
	return name
}

// answersOnlyItsPaymentProcessor reports whether name is a payment processor that is only the
// processor in front of the real merchant: it matches the provider's processor, in either direction,
// or the part of the descriptor before a star.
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

// merchantWebsiteDomain returns the normalised domain of a website text. A website with no scheme is
// read as https. It returns an empty text for a scheme other than http or https, for credentials or a
// port in the address, and for a host that cannot be normalised. A leading www. is dropped while the
// rest still has a dot.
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
