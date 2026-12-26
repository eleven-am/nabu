package store

import (
	"slices"
	"strings"
)

const descriptorKindRefund = "refund"

// callsRefund reports whether the descriptor provider named the payee and called it a refund.
func (identity payeeIdentity) callsRefund() bool {
	return identity.nameSource == PayeeNamedByDescriptor && identity.descriptorKind.Valid && identity.descriptorKind.Value == descriptorKindRefund
}

// providerMerchant returns the payee's name when the descriptor provider chose it, and an empty text
// otherwise.
func (identity payeeIdentity) providerMerchant() string {
	if identity.nameSource != PayeeNamedByDescriptor {
		return ""
	}
	return identity.name
}

// sharesLookupNameWith reports whether both identities have the same non-blank normalised descriptor
// name, ignoring case.
func (identity payeeIdentity) sharesLookupNameWith(other payeeIdentity) bool {
	name := strings.TrimSpace(identity.descriptorNormalized.Value)
	return identity.descriptorNormalized.Valid && other.descriptorNormalized.Valid && name != "" &&
		strings.EqualFold(name, strings.TrimSpace(other.descriptorNormalized.Value))
}

// similarPayeeKeys returns, sorted, the keys other than source and those in filed whose identity
// shares the normalised descriptor name of source's identity. It returns nothing when source has no
// identity.
func similarPayeeKeys(source string, identities map[string]payeeIdentity, filed map[string]bool) []string {
	origin, known := identities[source]
	if !known {
		return nil
	}
	var keys []string
	for key, identity := range identities {
		if key != source && !filed[key] && origin.sharesLookupNameWith(identity) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}
