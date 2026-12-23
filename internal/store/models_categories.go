package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// CategoryColor is a swatch from the fixed category palette. The interface maps each name to the actual shades, so the stored value stays valid across theme changes.
type CategoryColor string

const (
	// ColorOlive is the olive swatch.
	ColorOlive CategoryColor = "olive"
	// ColorAmber is the amber swatch.
	ColorAmber CategoryColor = "amber"
	// ColorSlate is the slate swatch.
	ColorSlate CategoryColor = "slate"
	// ColorUmber is the umber swatch.
	ColorUmber CategoryColor = "umber"
	// ColorPewter is the pewter swatch.
	ColorPewter CategoryColor = "pewter"
	// ColorLavender is the lavender swatch.
	ColorLavender CategoryColor = "lavender"
	// ColorTerracotta is the terracotta swatch.
	ColorTerracotta CategoryColor = "terracotta"
	// ColorOchre is the ochre swatch.
	ColorOchre CategoryColor = "ochre"
	// ColorEucalyptus is the eucalyptus swatch.
	ColorEucalyptus CategoryColor = "eucalyptus"
	// ColorDusk is the dusk swatch.
	ColorDusk CategoryColor = "dusk"
	// ColorLagoon is the lagoon swatch.
	ColorLagoon CategoryColor = "lagoon"
	// ColorMulberry is the mulberry swatch.
	ColorMulberry CategoryColor = "mulberry"
	// ColorMoss is the moss swatch.
	ColorMoss CategoryColor = "moss"
	// ColorStone is the stone swatch.
	ColorStone CategoryColor = "stone"
	// ColorSand is the sand swatch.
	ColorSand CategoryColor = "sand"
	// ColorOxblood is the oxblood swatch.
	ColorOxblood CategoryColor = "oxblood"
	// ColorInk is the ink swatch.
	ColorInk CategoryColor = "ink"
	// ColorForest is the forest swatch.
	ColorForest CategoryColor = "forest"
	// ColorAsh is the ash swatch.
	ColorAsh CategoryColor = "ash"
	// ColorCobalt is the cobalt swatch.
	ColorCobalt CategoryColor = "cobalt"
	// ColorRose is the rose swatch.
	ColorRose CategoryColor = "rose"
)

// GolemEnum declares the GraphQL values of CategoryColor.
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

// Category is a label a user files events under, such as groceries or rent. Each user has their own set: the built-in defaults are copied into the user's categories the first time they are needed, and the user can rename, recolour, delete or add to them.
//
// Names are unique per user, and so is the built-in key.
type Category struct {
	_ struct{} `golem:"model;id=nabu.Category;table=categories;graphql=Category"`
	_ struct{} `golem:"unique=uq_categories_user_name(user_id,name)"`
	_ struct{} `golem:"unique=uq_categories_user_builtin(user_id,builtin_key)"`

	// ID identifies the category.
	ID golem.UUID `db:"id" golem:"id=nabu.Category.ID;pk;default=uuid"`
	// UserID is the user who owns the category.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// Name is the label shown to the user; unique per user.
	Name string `db:"name" golem:"type=varchar(60)"`
	// Color is the palette swatch used to draw the category.
	Color CategoryColor `db:"color"`
	// BuiltinKey is the key of the built-in default this category was created from, which lets automatic categorisation target it even after a rename; null for a category the user created.
	BuiltinKey golem.Null[string] `db:"builtin_key" golem:"immutable;type=varchar(32)"`
	// CreatedAt is when the category was created.
	CreatedAt time.Time `db:"created_at" golem:"default=now;readonly"`
	// UpdatedAt is when the category was last changed.
	UpdatedAt time.Time `db:"updated_at" golem:"updated;readonly"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, and the GraphQL find operations for Category.
func (Category) GolemModel() golem.ModelSpec[Category] {
	return golem.DefineModel(
		golem.Subscriptions[Category](
			golem.DeleteSnapshot(Categories.UserID, Categories.Name, Categories.Color),
		),
		golem.GraphQL[Category](golem.GraphQLOperations(golem.GraphQLFindOne, golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own categories. A read-write credential may create, update and delete them through CreateCategory, UpdateCategory and DeleteCategory.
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

// CategoryReason records why an Event has the category it has, or why it has none. The first two reasons are the user's own decisions and are never overridden by automatic rules; the others name the automatic rule that applied.
type CategoryReason string

const (
	// CategoryReasonManual is a category the user chose on the payment itself.
	CategoryReasonManual CategoryReason = "manual"
	// CategoryReasonMerchantHistory is the user's category for the payee.
	CategoryReasonMerchantHistory CategoryReason = "merchant_history"
	// CategoryReasonBankWording is a category read from the bank's wording of the line, such as a loan or tax payment.
	CategoryReasonBankWording CategoryReason = "bank_wording"
	// CategoryReasonPerson is a transfer to a person rather than a business.
	CategoryReasonPerson CategoryReason = "person"
	// CategoryReasonDescriptorCategory is the category given by the merchant descriptor lookup.
	CategoryReasonDescriptorCategory CategoryReason = "descriptor_category"
	// CategoryReasonCardCategory is a category derived from a card merchant category code.
	CategoryReasonCardCategory CategoryReason = "card_category"
	// CategoryReasonIncome is an income event.
	CategoryReasonIncome CategoryReason = "income"
	// CategoryReasonNone means no rule applied and the event is uncategorised.
	CategoryReasonNone CategoryReason = "none"
)

// GolemEnum declares the GraphQL values of CategoryReason.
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

// DeletedBuiltinCategory remembers that a user deleted a built-in category, so the default is not copied back into their categories later. There is one row per user and built-in key.
type DeletedBuiltinCategory struct {
	_ struct{} `golem:"model;id=nabu.DeletedBuiltinCategory;table=deleted_builtin_categories"`
	_ struct{} `golem:"unique=uq_deleted_builtin_categories_user_key(user_id,builtin_key)"`

	// ID identifies the row.
	ID golem.UUID `db:"id" golem:"id=nabu.DeletedBuiltinCategory.ID;pk;default=uuid"`
	// UserID is the user who deleted the built-in category.
	UserID golem.UUID `db:"user_id" golem:"immutable"`
	// BuiltinKey is the key of the deleted built-in default.
	BuiltinKey string `db:"builtin_key" golem:"immutable;type=varchar(32)"`
}

// GolemModel exposes no GraphQL operations for DeletedBuiltinCategory.
func (DeletedBuiltinCategory) GolemModel() golem.ModelSpec[DeletedBuiltinCategory] {
	return golem.DefineModel(
		golem.GraphQL[DeletedBuiltinCategory](golem.GraphQLOperations()),
	)
}

// DefinePolicy grants no access: rows are reached only through the server's own category operations.
func (DeletedBuiltinCategory) DefinePolicy(*golem.Rules[DeletedBuiltinCategory], Actor) {}
