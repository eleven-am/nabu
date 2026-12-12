package categories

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

func Categories() []BuiltinCategory {
	categories := make([]BuiltinCategory, len(builtinCategories))
	copy(categories, builtinCategories[:])
	return categories
}

const (
	IncomeKey    = "income"
	TransfersKey = "transfers"
	FeesKey      = "fees"
	PeopleKey    = "people"
	LoansKey     = "loans"
)

type Reason string

const (
	ReasonManual             Reason = "manual"
	ReasonMerchantHistory    Reason = "merchant_history"
	ReasonBankWording        Reason = "bank_wording"
	ReasonPerson             Reason = "person"
	ReasonDescriptorCategory Reason = "descriptor_category"
	ReasonCardCategory       Reason = "card_category"
	ReasonIncome             Reason = "income"
	ReasonNone               Reason = "none"
)

type Match struct {
	Key    string
	Reason Reason
}
