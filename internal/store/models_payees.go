package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type PayeeNameSource string

const (
	PayeeNamedByBank       PayeeNameSource = "bank"
	PayeeNamedByDescriptor PayeeNameSource = "descriptor"
)

func (PayeeNameSource) GolemEnum() golem.EnumSpec[PayeeNameSource] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeNamedByBank, golem.GraphQLValue("bank")),
		golem.EnumValue(PayeeNamedByDescriptor, golem.GraphQLValue("descriptor")),
	)
}

type PayeeDomainSource string

const (
	PayeeDomainNone       PayeeDomainSource = "none"
	PayeeDomainDescriptor PayeeDomainSource = "descriptor"
	PayeeDomainSearch     PayeeDomainSource = "search"
	PayeeDomainUser       PayeeDomainSource = "user"
)

func (PayeeDomainSource) GolemEnum() golem.EnumSpec[PayeeDomainSource] {
	return golem.DefineEnum(
		golem.EnumValue(PayeeDomainNone, golem.GraphQLValue("none")),
		golem.EnumValue(PayeeDomainDescriptor, golem.GraphQLValue("descriptor")),
		golem.EnumValue(PayeeDomainSearch, golem.GraphQLValue("search")),
		golem.EnumValue(PayeeDomainUser, golem.GraphQLValue("user")),
	)
}

type PayeeIdentity struct {
	_ struct{} `golem:"model;id=nabu.PayeeIdentity;table=payee_identities"`
	_ struct{} `golem:"unique=uq_payee_identities_user_payee(user_id,payee_key)"`

	ID                             golem.UUID            `db:"id" golem:"id=nabu.PayeeIdentity.ID;pk;default=uuid"`
	UserID                         golem.UUID            `db:"user_id" golem:"internal;immutable"`
	PayeeKey                       string                `db:"payee_key" golem:"immutable;type=varchar(255)"`
	DisplayName                    string                `db:"display_name"`
	NameSource                     PayeeNameSource       `db:"name_source"`
	Domain                         string                `db:"domain" golem:"type=varchar(255)"`
	DomainSource                   PayeeDomainSource     `db:"domain_source" golem:"default=none"`
	DescriptorCheckedAt            golem.Null[time.Time] `db:"descriptor_checked_at"`
	SearchCheckedAt                golem.Null[time.Time] `db:"search_checked_at"`
	DescriptorName                 golem.Null[string]    `db:"descriptor_name" golem:"internal"`
	DescriptorWebsite              golem.Null[string]    `db:"descriptor_website" golem:"internal"`
	DescriptorNormalized           golem.Null[string]    `db:"descriptor_normalized" golem:"internal"`
	DescriptorKind                 golem.Null[string]    `db:"descriptor_kind" golem:"internal;type=varchar(32)"`
	DescriptorConfidence           golem.Null[int32]     `db:"descriptor_confidence" golem:"internal"`
	DescriptorVerified             golem.Null[bool]      `db:"descriptor_verified" golem:"internal"`
	DescriptorProcessor            golem.Null[string]    `db:"descriptor_processor" golem:"internal;type=varchar(160)"`
	DescriptorCategory             golem.Null[string]    `db:"descriptor_category" golem:"internal;type=varchar(160)"`
	DescriptorSubcategory          golem.Null[string]    `db:"descriptor_subcategory" golem:"internal;type=varchar(160)"`
	DescriptorMerchantCategoryCode golem.Null[string]    `db:"descriptor_merchant_category_code" golem:"internal;type=varchar(8)"`
	UpdatedAt                      time.Time             `db:"updated_at" golem:"updated;readonly"`
	User                           *User                 `db:"-" golem:"relation=belongs_to;fields=user_id;references=id;internal"`
}

func (PayeeIdentity) GolemModel() golem.ModelSpec[PayeeIdentity] {
	return golem.DefineModel(
		golem.Subscriptions[PayeeIdentity](
			golem.DeleteSnapshot(PayeeIdentities.UserID, PayeeIdentities.DisplayName, PayeeIdentities.Domain, PayeeIdentities.DescriptorNormalized),
		),
		golem.RelationOptions(PayeeIdentities.User).OnDelete(golem.Cascade),
		golem.GraphQL[PayeeIdentity](golem.GraphQLOperations()),
	)
}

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

type DescriptorSettings struct {
	_ struct{} `golem:"model;id=nabu.DescriptorSettings;table=descriptor_settings"`

	ID           int32     `db:"id" golem:"id=nabu.DescriptorSettings.ID;pk"`
	SealedAPIKey []byte    `db:"sealed_api_key" golem:"internal"`
	UpdatedAt    time.Time `db:"updated_at" golem:"updated;readonly"`
}

func (DescriptorSettings) GolemModel() golem.ModelSpec[DescriptorSettings] {
	return golem.DefineModel(
		golem.GraphQL[DescriptorSettings](golem.GraphQLOperations()),
	)
}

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
