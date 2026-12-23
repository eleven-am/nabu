package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// PayeeNameSource says where a payee's display name came from.
type PayeeNameSource string

const (
	// PayeeNamedByBank is the name as the bank wrote it.
	PayeeNamedByBank PayeeNameSource = "bank"
	// PayeeNamedByDescriptor is the cleaned merchant name returned by the descriptor lookup.
	PayeeNamedByDescriptor PayeeNameSource = "descriptor"
)

// GolemEnum declares the GraphQL values of PayeeNameSource.
func (PayeeNameSource) GolemEnum() golem.EnumSpec[PayeeNameSource] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeNamedByBank, golem.GraphQLValue("bank")),
		golem.EnumValue(PayeeNamedByDescriptor, golem.GraphQLValue("descriptor")),
	)
}

// PayeeDomainSource says how a payee's website domain was found, which decides whether it may be replaced.
type PayeeDomainSource string

const (
	// PayeeDomainNone means no domain is known.
	PayeeDomainNone PayeeDomainSource = "none"
	// PayeeDomainDescriptor is a domain returned by the descriptor lookup.
	PayeeDomainDescriptor PayeeDomainSource = "descriptor"
	// PayeeDomainSearch is a domain found by searching for the merchant.
	PayeeDomainSearch PayeeDomainSource = "search"
	// PayeeDomainUser is a domain the user set; automatic lookups never replace it.
	PayeeDomainUser PayeeDomainSource = "user"
)

// GolemEnum declares the GraphQL values of PayeeDomainSource.
func (PayeeDomainSource) GolemEnum() golem.EnumSpec[PayeeDomainSource] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeDomainNone, golem.GraphQLValue("none")),
		golem.EnumValue(PayeeDomainDescriptor, golem.GraphQLValue("descriptor")),
		golem.EnumValue(PayeeDomainSearch, golem.GraphQLValue("search")),
		golem.EnumValue(PayeeDomainUser, golem.GraphQLValue("user")),
	)
}

// PayeeIdentity is what nabu has learned about who a payee is: the name to display, the website whose logo represents it, and the raw answers of the merchant descriptor lookup. There is at most one row per user and payee key, created when the payee is first seen by sync or when the user sets its website, and filled in by later lookups. Deleting the user deletes their identities.
type PayeeIdentity struct {
	_ struct{} `golem:"model;id=nabu.PayeeIdentity;table=payee_identities"`
	_ struct{} `golem:"unique=uq_payee_identities_user_payee(user_id,payee_key)"`

	// ID identifies the row.
	ID golem.UUID `db:"id" golem:"id=nabu.PayeeIdentity.ID;pk;default=uuid"`
	// UserID is the user who owns the identity.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// PayeeKey is the payee the identity describes, matching Event.PayeeKey; unique per user.
	PayeeKey string `db:"payee_key" golem:"immutable;type=varchar(255)"`
	// DisplayName is the name shown for the payee.
	DisplayName string `db:"display_name"`
	// NameSource is where DisplayName came from.
	NameSource PayeeNameSource `db:"name_source"`
	// Domain is the website domain whose logo represents the payee; empty when unknown.
	Domain string `db:"domain" golem:"type=varchar(255)"`
	// DomainSource is how Domain was found.
	DomainSource PayeeDomainSource `db:"domain_source" golem:"default=none"`
	// DescriptorCheckedAt is when the descriptor lookup was last asked about the payee; null if never, so the lookup is not repeated needlessly.
	DescriptorCheckedAt golem.Null[time.Time] `db:"descriptor_checked_at"`
	// SearchCheckedAt is when the web search for the payee's domain last ran; null if never.
	SearchCheckedAt golem.Null[time.Time] `db:"search_checked_at"`
	// DescriptorName is the merchant name the descriptor lookup returned; null when it returned none.
	DescriptorName golem.Null[string] `db:"descriptor_name" golem:"internal"`
	// DescriptorWebsite is the website the descriptor lookup returned; null when it returned none.
	DescriptorWebsite golem.Null[string] `db:"descriptor_website" golem:"internal"`
	// DescriptorNormalized is the lookup's normalised form of the bank's descriptor text, kept as the lookup's own record of the descriptor.
	DescriptorNormalized golem.Null[string] `db:"descriptor_normalized" golem:"internal"`
	// DescriptorKind is the lookup's classification of the payee, for example a refund, which categorisation uses.
	DescriptorKind golem.Null[string] `db:"descriptor_kind" golem:"internal;type=varchar(32)"`
	// DescriptorConfidence is how sure the lookup is of its answer; null when none was given.
	DescriptorConfidence golem.Null[int32] `db:"descriptor_confidence" golem:"internal"`
	// DescriptorVerified is whether the lookup verified the merchant; null when it did not say.
	DescriptorVerified golem.Null[bool] `db:"descriptor_verified" golem:"internal"`
	// DescriptorProcessor is the payment processor the lookup found in front of the merchant; null when none.
	DescriptorProcessor golem.Null[string] `db:"descriptor_processor" golem:"internal;type=varchar(160)"`
	// DescriptorCategory is the lookup's category for the merchant; null when none.
	DescriptorCategory golem.Null[string] `db:"descriptor_category" golem:"internal;type=varchar(160)"`
	// DescriptorSubcategory is the lookup's subcategory for the merchant; null when none.
	DescriptorSubcategory golem.Null[string] `db:"descriptor_subcategory" golem:"internal;type=varchar(160)"`
	// DescriptorMerchantCategoryCode is the card merchant category code the lookup returned; null when none.
	DescriptorMerchantCategoryCode golem.Null[string] `db:"descriptor_merchant_category_code" golem:"internal;type=varchar(8)"`
	// UpdatedAt is when the row last changed.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
	// User is the owning user.
	User *User `db:"-" golem:"relation=belongs_to;fields=user_id;references=id;internal"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, the relation that deletes identities with their user, and no GraphQL operations.
func (PayeeIdentity) GolemModel() golem.ModelSpec[PayeeIdentity] {
	return golem.DefineModel(
		golem.Subscriptions[PayeeIdentity](
			golem.DeleteSnapshot(PayeeIdentities.UserID, PayeeIdentities.DisplayName, PayeeIdentities.Domain, PayeeIdentities.DescriptorNormalized),
		),
		golem.RelationOptions(PayeeIdentities.User).OnDelete(golem.Cascade),
		golem.GraphQL[PayeeIdentity](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own identities. A read-write credential may create an identity and change its domain through SetMerchantWebsite.
func (PayeeIdentity) DefinePolicy(rules *golem.Rules[PayeeIdentity], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := PayeeIdentities.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, SetMerchantWebsite).CanCreate(own)
		golem.Within(rules, SetMerchantWebsite).CanUpdateFields(own, PayeeIdentities.Domain, PayeeIdentities.DomainSource, PayeeIdentities.SearchCheckedAt)
	}
}

// DescriptorSettings is the installation's configuration for the merchant descriptor lookup service. It is a single row with ID 1, edited by an admin.
type DescriptorSettings struct {
	_ struct{} `golem:"model;id=nabu.DescriptorSettings;table=descriptor_settings"`

	// ID is always 1: the table holds one row.
	ID int32 `db:"id" golem:"id=nabu.DescriptorSettings.ID;pk"`
	// SealedAPIKey is the lookup service's API key, encrypted with the server's secret key. It is never readable through the API.
	SealedAPIKey []byte `db:"sealed_api_key" golem:"internal"`
	// UpdatedAt is when the key was last changed.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel exposes no GraphQL operations for DescriptorSettings.
func (DescriptorSettings) GolemModel() golem.ModelSpec[DescriptorSettings] {
	return golem.DefineModel(
		golem.GraphQL[DescriptorSettings](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets admins read the row. A read-write admin credential may create or change it through UpdateDescriptorSettings.
func (DescriptorSettings) DefinePolicy(rules *golem.Rules[DescriptorSettings], actor Actor) {
	if !actor.Authenticated || actor.Role != RoleAdmin {
		return
	}
	rules.CanRead(golem.All[DescriptorSettings]())
	if writable(actor) {
		golem.Within(rules, UpdateDescriptorSettings).CanCreate(golem.All[DescriptorSettings]())
		golem.Within(rules, UpdateDescriptorSettings).CanUpdate(golem.All[DescriptorSettings]())
	}
}
