package store

import (
	"slices"
	"strings"
)

const descriptorKindRefund = "refund"

func (identity payeeIdentity) callsRefund() bool {
	return identity.nameSource == PayeeNamedByDescriptor && identity.descriptorKind.Valid && identity.descriptorKind.Value == descriptorKindRefund
}

func (identity payeeIdentity) providerMerchant() string {
	if identity.nameSource != PayeeNamedByDescriptor {
		return ""
	}
	return identity.name
}

func (identity payeeIdentity) sharesLookupNameWith(other payeeIdentity) bool {
	name := strings.TrimSpace(identity.descriptorNormalized.Value)
	return identity.descriptorNormalized.Valid && other.descriptorNormalized.Valid && name != "" &&
		strings.EqualFold(name, strings.TrimSpace(other.descriptorNormalized.Value))
}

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
