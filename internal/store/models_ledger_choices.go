package store

import (
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// CorrectionKind is the sort of override a user applied to how records are grouped or classified.
type CorrectionKind string

const (
	// CorrectionTogether joins two records into one event.
	CorrectionTogether CorrectionKind = "together"
	// CorrectionApart keeps a record out of any event it would otherwise be joined to.
	CorrectionApart CorrectionKind = "apart"
	// CorrectionMove marks a record as a move between the user's own accounts.
	CorrectionMove CorrectionKind = "move"
	// CorrectionNotMove marks a record as not a move.
	CorrectionNotMove CorrectionKind = "notMove"
	// CorrectionRefund marks a record as a refund.
	CorrectionRefund CorrectionKind = "refund"
	// CorrectionIncome marks a record as income.
	CorrectionIncome CorrectionKind = "income"
	// CorrectionCategory assigns a category to the event that holds a record.
	CorrectionCategory CorrectionKind = "category"
)

// GolemEnum declares the GraphQL values of CorrectionKind.
func (CorrectionKind) GolemEnum() golem.EnumSpec[CorrectionKind] {
	return golem.DefineEnum(
		golem.EnumValue(CorrectionTogether, golem.GraphQLValue("together")),
		golem.EnumValue(CorrectionApart, golem.GraphQLValue("apart")),
		golem.EnumValue(CorrectionMove, golem.GraphQLValue("move")),
		golem.EnumValue(CorrectionNotMove, golem.GraphQLValue("notMove")),
		golem.EnumValue(CorrectionRefund, golem.GraphQLValue("refund")),
		golem.EnumValue(CorrectionIncome, golem.GraphQLValue("income")),
		golem.EnumValue(CorrectionCategory, golem.GraphQLValue("category")),
	)
}

// Correction is one override a user made to the automatic grouping or classification. Regrouping reads every correction as input, so a correction survives resyncs and later regrouping. When a line is handed over to a new record or merged after the bank changes its ID, its corrections are deleted and recreated against the surviving record. Corrections are written only by the correction operations, each of which replaces conflicting earlier ones.
type Correction struct {
	_ struct{} `golem:"model;id=nabu.Correction;table=corrections"`
	_ struct{} `golem:"index=idx_corrections_user_record(user_id,record_id)"`

	ID golem.UUID `db:"id" golem:"id=nabu.Correction.ID;pk;default=uuid"`
	// UserID is the user who made the correction.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// RecordID is the record the correction is about.
	RecordID golem.UUID `db:"record_id" golem:"immutable"`
	// Kind is the sort of override.
	Kind CorrectionKind `db:"kind" golem:"immutable"`
	// OtherRecordID is the second record of a CorrectionTogether; null for other kinds.
	OtherRecordID golem.Null[golem.UUID] `db:"other_record_id" golem:"immutable"`
	// AccountID is the user's other account for a CorrectionMove; null when none was named.
	AccountID golem.Null[golem.UUID] `db:"account_id" golem:"immutable"`
	// CategoryID is the category of a CorrectionCategory; null for other kinds.
	CategoryID golem.Null[golem.UUID] `db:"category_id" golem:"immutable"`
	CreatedAt  time.Time              `db:"created_at" golem:"default=now;readonly"`
	// Category is the category a CorrectionCategory assigns. Deleting the category deletes the correction.
	Category *Category `db:"-" golem:"internal;relation=belongs_to;fields=category_id;references=id"`
}

// GolemModel declares the relation that deletes a correction when its category is deleted, and no GraphQL operations.
func (Correction) GolemModel() golem.ModelSpec[Correction] {
	return golem.DefineModel(
		golem.RelationOptions(Corrections.Category).OnDelete(golem.Cascade),
		golem.GraphQL[Correction](golem.GraphQLOperations()),
	)
}

// DefinePolicy lets an authenticated user read their own corrections. A read-write credential may create and delete corrections only through the grouping and categorisation operations that own each kind.
func (Correction) DefinePolicy(rules *golem.Rules[Correction], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := Corrections.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, MergeRecords).CanCreate(own)
		golem.Within(rules, MergeRecords).CanDelete(own)
		golem.Within(rules, SplitRecord).CanCreate(own)
		golem.Within(rules, SplitRecord).CanDelete(own)
		golem.Within(rules, MarkMove).CanCreate(own)
		golem.Within(rules, MarkMove).CanDelete(own)
		golem.Within(rules, MarkNotMove).CanCreate(own)
		golem.Within(rules, MarkNotMove).CanDelete(own)
		golem.Within(rules, MarkRefund).CanCreate(own)
		golem.Within(rules, MarkRefund).CanDelete(own)
		golem.Within(rules, MarkIncome).CanCreate(own)
		golem.Within(rules, MarkIncome).CanDelete(own)
		golem.Within(rules, AssignCategory).CanCreate(own)
		golem.Within(rules, MCPAssignCategory).CanCreate(own)
		golem.Within(rules, AssignCategory).CanDelete(own)
		golem.Within(rules, MCPAssignCategory).CanDelete(own)
		golem.Within(rules, ResetCategory).CanDelete(own)
		golem.Within(rules, MCPResetCategory).CanDelete(own)
	}
}

// AliasSource says where a payee alias came from, which decides whether it may be overridden automatically.
type AliasSource string

const (
	// AliasNone is the value for a payee with no alias.
	AliasNone AliasSource = "none"
	// AliasWebsite is an alias inferred because two payees share a website; it may be revised when that evidence changes.
	AliasWebsite AliasSource = "website"
	// AliasUser is an alias the user chose; automatic merging never overrides it.
	AliasUser AliasSource = "user"
)

// GolemEnum declares the GraphQL values of AliasSource.
func (AliasSource) GolemEnum() golem.EnumSpec[AliasSource] {
	return golem.DefineEnum(
		golem.EnumValue(AliasNone, golem.GraphQLValue("none")),
		golem.EnumValue(AliasWebsite, golem.GraphQLValue("website")),
		golem.EnumValue(AliasUser, golem.GraphQLValue("user")),
	)
}

// PayeeRule is what a user has decided about one payee, identified by the event PayeeKey: its category, whether it is the same payee as another, and whether it is one of the user's own accounts. There is at most one rule per user and payee. A rule applies to every past and future event of that payee.
type PayeeRule struct {
	_ struct{} `golem:"model;id=nabu.PayeeRule;table=payee_rules"`
	_ struct{} `golem:"unique=uq_payee_rules_user_payee(user_id,payee_key)"`
	_ struct{} `golem:"index=idx_payee_rules_account(account_id)"`

	// ID identifies this payee rule.
	ID golem.UUID `db:"id" golem:"id=nabu.PayeeRule.ID;pk;default=uuid"`
	// UserID is the user who owns the rule.
	UserID golem.UUID `db:"user_id" golem:"internal;immutable"`
	// PayeeKey is the payee the rule is about; unique per user.
	PayeeKey string `db:"payee_key" golem:"immutable;type=varchar(255)"`
	// CategoryID is the category given to the payee's events; null when none. Deleting the category clears it.
	CategoryID golem.Null[golem.UUID] `db:"category_id"`
	// SameAs is the payee key this payee is merged into, so both are treated as one payee; null when not merged.
	SameAs golem.Null[string] `db:"same_as" golem:"type=varchar(255)"`
	// SameAsSource is who established SameAs.
	SameAsSource AliasSource `db:"same_as_source" golem:"default=none"`
	// OwnAccount is whether the payee is one of the user's own accounts, so payments to it are moves.
	OwnAccount bool `db:"own_account" golem:"default=false"`
	// AccountID is the user's account the payee stands for when OwnAccount is set; null when the account was not named. Deleting the account clears it.
	AccountID golem.Null[golem.UUID] `db:"account_id"`
	// Category is the category given to the payee.
	Category *Category `db:"-" golem:"internal;relation=belongs_to;fields=category_id;references=id"`
	// Account is the user's account the payee stands for.
	Account *Account `db:"-" golem:"internal;relation=belongs_to;fields=account_id;references=id"`
}

// GolemModel declares live subscriptions, including the fields kept on delete, the relations that clear the category and account when they are deleted, and the list GraphQL operation.
func (PayeeRule) GolemModel() golem.ModelSpec[PayeeRule] {
	return golem.DefineModel(
		golem.Subscriptions[PayeeRule](
			golem.DeleteSnapshot(PayeeRules.UserID, PayeeRules.PayeeKey, PayeeRules.CategoryID, PayeeRules.SameAs, PayeeRules.SameAsSource),
		),
		golem.RelationOptions(PayeeRules.Category).OnDelete(golem.SetNull),
		golem.RelationOptions(PayeeRules.Account).OnDelete(golem.SetNull),
		golem.GraphQL[PayeeRule](golem.GraphQLOperations(golem.GraphQLFindMany)),
	)
}

// DefinePolicy lets an authenticated user read their own rules. A read-write credential may create and change rules only through the move, categorisation and same-payee operations.
func (PayeeRule) DefinePolicy(rules *golem.Rules[PayeeRule], actor Actor) {
	if !actor.Authenticated {
		return
	}
	own := PayeeRules.UserID.Eq(actor.UserID)
	rules.CanRead(own)
	if writable(actor) {
		golem.Within(rules, MarkMove).CanCreate(own)
		golem.Within(rules, MarkMove).CanUpdate(own)
		golem.Within(rules, AssignCategory).CanCreate(own)
		golem.Within(rules, MCPAssignCategory).CanCreate(own)
		golem.Within(rules, AssignCategory).CanUpdate(own)
		golem.Within(rules, MCPAssignCategory).CanUpdate(own)
		golem.Within(rules, AssignCategoryToPayees).CanCreate(own)
		golem.Within(rules, AssignCategoryToPayees).CanUpdate(own)
		golem.Within(rules, AssignCategoryToSimilarPayees).CanCreate(own)
		golem.Within(rules, AssignCategoryToSimilarPayees).CanUpdate(own)
		golem.Within(rules, ResetCategory).CanUpdate(own)
		golem.Within(rules, MCPResetCategory).CanUpdate(own)
		golem.Within(rules, SamePayee).CanCreate(own)
		golem.Within(rules, SamePayee).CanUpdate(own)
		golem.Within(rules, LinkPayeeByName).CanCreate(own)
		golem.Within(rules, LinkPayeeByName).CanUpdate(own)
		golem.Within(rules, NotSamePayee).CanCreate(own)
		golem.Within(rules, NotSamePayee).CanUpdate(own)
	}
}
