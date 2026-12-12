package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type CategoryColor string

const (
	ColorOlive      CategoryColor = "olive"
	ColorAmber      CategoryColor = "amber"
	ColorSlate      CategoryColor = "slate"
	ColorUmber      CategoryColor = "umber"
	ColorPewter     CategoryColor = "pewter"
	ColorLavender   CategoryColor = "lavender"
	ColorTerracotta CategoryColor = "terracotta"
	ColorOchre      CategoryColor = "ochre"
	ColorEucalyptus CategoryColor = "eucalyptus"
	ColorDusk       CategoryColor = "dusk"
	ColorLagoon     CategoryColor = "lagoon"
	ColorMulberry   CategoryColor = "mulberry"
	ColorMoss       CategoryColor = "moss"
	ColorStone      CategoryColor = "stone"
	ColorSand       CategoryColor = "sand"
	ColorOxblood    CategoryColor = "oxblood"
	ColorInk        CategoryColor = "ink"
	ColorForest     CategoryColor = "forest"
	ColorAsh        CategoryColor = "ash"
	ColorCobalt     CategoryColor = "cobalt"
	ColorRose       CategoryColor = "rose"
)

func (CategoryColor) GolemEnum() golem.EnumSpec[CategoryColor] {
	return golem.DefineEnum(
		golem.EnumValue(ColorOlive, golem.GraphQLValue("olive")),
		golem.EnumValue(ColorAmber, golem.GraphQLValue("amber")),
		golem.EnumValue(ColorSlate, golem.GraphQLValue("slate")),
		golem.EnumValue(ColorUmber, golem.GraphQLValue("umber")),
		golem.EnumValue(ColorPewter, golem.GraphQLValue("pewter")),
		golem.EnumValue(ColorLavender, golem.GraphQLValue("lavender")),
		golem.EnumValue(ColorTerracotta, golem.GraphQLValue("terracotta")),
		golem.EnumValue(ColorOchre, golem.GraphQLValue("ochre")),
		golem.EnumValue(ColorEucalyptus, golem.GraphQLValue("eucalyptus")),
		golem.EnumValue(ColorDusk, golem.GraphQLValue("dusk")),
		golem.EnumValue(ColorLagoon, golem.GraphQLValue("lagoon")),
		golem.EnumValue(ColorMulberry, golem.GraphQLValue("mulberry")),
		golem.EnumValue(ColorMoss, golem.GraphQLValue("moss")),
		golem.EnumValue(ColorStone, golem.GraphQLValue("stone")),
		golem.EnumValue(ColorSand, golem.GraphQLValue("sand")),
		golem.EnumValue(ColorOxblood, golem.GraphQLValue("oxblood")),
		golem.EnumValue(ColorInk, golem.GraphQLValue("ink")),
		golem.EnumValue(ColorForest, golem.GraphQLValue("forest")),
		golem.EnumValue(ColorAsh, golem.GraphQLValue("ash")),
		golem.EnumValue(ColorCobalt, golem.GraphQLValue("cobalt")),
		golem.EnumValue(ColorRose, golem.GraphQLValue("rose")),
	)
}

type Category struct {
	_ struct{} `golem:"model;id=nabu.Category;table=categories;graphql=Category"`
	_ struct{} `golem:"unique=uq_categories_user_name(user_id,name)"`
	_ struct{} `golem:"unique=uq_categories_user_builtin(user_id,builtin_key)"`

	ID         golem.UUID         `db:"id" golem:"id=nabu.Category.ID;pk;default=uuid"`
	UserID     golem.UUID         `db:"user_id" golem:"internal;immutable"`
	Name       string             `db:"name" golem:"type=varchar(60)"`
	Color      CategoryColor      `db:"color"`
	BuiltinKey golem.Null[string] `db:"builtin_key" golem:"immutable;type=varchar(32)"`
	CreatedAt  time.Time          `db:"created_at" golem:"default=now;readonly"`
	UpdatedAt  time.Time          `db:"updated_at" golem:"updated;readonly"`
}

func (Category) GolemModel() golem.ModelSpec[Category] {
	return golem.DefineModel(
		golem.Subscriptions[Category](
			golem.DeleteSnapshot(Categories.UserID, Categories.Name, Categories.Color),
		),
		golem.GraphQL[Category](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

func (Category) DefinePolicy(rules *golem.Rules[Category], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Categories.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, CreateCategory).CanCreate(own)
		golem.Within(rules, UpdateCategory).CanUpdate(own)
		golem.Within(rules, DeleteCategory).CanDelete(own)
	}
}

type CategoryReason string

const (
	CategoryReasonManual             CategoryReason = "manual"
	CategoryReasonMerchantHistory    CategoryReason = "merchant_history"
	CategoryReasonBankWording        CategoryReason = "bank_wording"
	CategoryReasonPerson             CategoryReason = "person"
	CategoryReasonDescriptorCategory CategoryReason = "descriptor_category"
	CategoryReasonCardCategory       CategoryReason = "card_category"
	CategoryReasonIncome             CategoryReason = "income"
	CategoryReasonNone               CategoryReason = "none"
)

func (CategoryReason) GolemEnum() golem.EnumSpec[CategoryReason] {
	return golem.DefineEnum(
		golem.EnumValue(CategoryReasonManual, golem.GraphQLValue("manual")),
		golem.EnumValue(CategoryReasonMerchantHistory, golem.GraphQLValue("merchantHistory")),
		golem.EnumValue(CategoryReasonBankWording, golem.GraphQLValue("bankWording")),
		golem.EnumValue(CategoryReasonPerson, golem.GraphQLValue("person")),
		golem.EnumValue(CategoryReasonDescriptorCategory, golem.GraphQLValue("descriptorCategory")),
		golem.EnumValue(CategoryReasonCardCategory, golem.GraphQLValue("cardCategory")),
		golem.EnumValue(CategoryReasonIncome, golem.GraphQLValue("income")),
		golem.EnumValue(CategoryReasonNone, golem.GraphQLValue("none")),
	)
}

type DeletedBuiltinCategory struct {
	_ struct{} `golem:"model;id=nabu.DeletedBuiltinCategory;table=deleted_builtin_categories"`
	_ struct{} `golem:"unique=uq_deleted_builtin_categories_user_key(user_id,builtin_key)"`

	ID         golem.UUID `db:"id" golem:"id=nabu.DeletedBuiltinCategory.ID;pk;default=uuid"`
	UserID     golem.UUID `db:"user_id" golem:"immutable"`
	BuiltinKey string     `db:"builtin_key" golem:"immutable;type=varchar(32)"`
}

func (DeletedBuiltinCategory) GolemModel() golem.ModelSpec[DeletedBuiltinCategory] {
	return golem.DefineModel(
		golem.GraphQL[DeletedBuiltinCategory](golem.GraphQLOperations()),
	)
}

func (DeletedBuiltinCategory) DefinePolicy(*golem.Rules[DeletedBuiltinCategory], Actor) {}
