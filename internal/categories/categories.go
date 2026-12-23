package categories

// BuiltinCategory is one entry of the built-in catalogue: a stable key, a display name, and the named colour the app draws it in.
type BuiltinCategory struct {
	Key   string
	Name  string
	Color string
}

var builtinCategories = [...]BuiltinCategory{
	{Key: "groceries", Name: "Groceries", Color: "olive"},
	{Key: "dining", Name: "Dining", Color: "amber"},
	{Key: "transport", Name: "Transport", Color: "slate"},
	{Key: "housing", Name: "Housing", Color: "umber"},
	{Key: "utilities", Name: "Utilities", Color: "pewter"},
	{Key: "telecom", Name: "Telecom", Color: "lavender"},
	{Key: "subscriptions", Name: "Subscriptions", Color: "terracotta"},
	{Key: "shopping", Name: "Shopping", Color: "ochre"},
	{Key: "health", Name: "Health", Color: "eucalyptus"},
	{Key: "insurance", Name: "Insurance", Color: "dusk"},
	{Key: "travel", Name: "Travel", Color: "lagoon"},
	{Key: "entertainment", Name: "Entertainment", Color: "mulberry"},
	{Key: "education", Name: "Education", Color: "moss"},
	{Key: "transfers", Name: "Transfers", Color: "stone"},
	{Key: "cash", Name: "Cash", Color: "sand"},
	{Key: "fees", Name: "Fees", Color: "oxblood"},
	{Key: "taxes", Name: "Taxes", Color: "ink"},
	{Key: "income", Name: "Income", Color: "forest"},
	{Key: "people", Name: "People", Color: "rose"},
	{Key: "loans", Name: "Loans", Color: "cobalt"},
}

// Categories returns the built-in catalogue. The slice is a copy that callers may modify.
func Categories() []BuiltinCategory {
	categories := make([]BuiltinCategory, len(builtinCategories))
	copy(categories, builtinCategories[:])
	return categories
}

// IncomeKey, TransfersKey, FeesKey, PeopleKey and LoansKey are the keys of the built-in
// categories that rules assign by name.
const (
	IncomeKey    = "income"
	TransfersKey = "transfers"
	FeesKey      = "fees"
	PeopleKey    = "people"
	LoansKey     = "loans"
)

// Reason names the rule that produced a Decision.
type Reason string

const (
	// The Reasons a Decision can carry: a choice made on the payment (ReasonManual), the
	// person's category for the payee (ReasonMerchantHistory), the bank's wording
	// (ReasonBankWording), a transfer to a person (ReasonPerson), the merchant lookup's
	// category (ReasonDescriptorCategory), a card merchant code (ReasonCardCategory), an
	// income event (ReasonIncome), and no rule (ReasonNone).
	ReasonManual             Reason = "manual"
	ReasonMerchantHistory    Reason = "merchant_history"
	ReasonBankWording        Reason = "bank_wording"
	ReasonPerson             Reason = "person"
	ReasonDescriptorCategory Reason = "descriptor_category"
	ReasonCardCategory       Reason = "card_category"
	ReasonIncome             Reason = "income"
	ReasonNone               Reason = "none"
)

// Match is a built-in category found by a rule, with the Reason it was chosen.
type Match struct {
	Key    string
	Reason Reason
}
