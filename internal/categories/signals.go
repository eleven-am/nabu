package categories

import (
	"strconv"

	"github.com/eleven-am/nabu/internal/banking"
)

// descriptorCategoryKeys maps the merchant lookup's categories to built-in category keys.
var descriptorCategoryKeys = map[string]string{
	"food_and_dining":             "dining",
	"groceries":                   "groceries",
	"transportation":              "transport",
	"travel":                      "travel",
	"shopping":                    "shopping",
	"electronics":                 "shopping",
	"fashion":                     "shopping",
	"health":                      "health",
	"pets":                        "shopping",
	"entertainment":               "entertainment",
	"subscriptions_and_streaming": "subscriptions",
	"utilities":                   "utilities",
	"telecom":                     "telecom",
	"education":                   "education",
	"insurance":                   "insurance",
	"real_estate":                 "housing",
	"home_services":               "housing",
	"fuel":                        "transport",
	"automotive":                  "transport",
	"gaming":                      "entertainment",
	"software_and_saas":           "subscriptions",
	"transfers":                   TransfersKey,
}

// descriptorSubcategoryKeys maps the merchant lookup's subcategories to built-in category keys. A
// subcategory listed here overrides its category, and an empty key only makes the lookup category
// signal give no answer: other rules, such as the card code or transfers to people, can still
// categorise the payment.
var descriptorSubcategoryKeys = map[string]string{
	"bakeries_and_desserts": "groceries",
	"courier_and_shipping":  "",
	"home_and_furniture":    "housing",
	"hardware_and_diy":      "housing",
	"garden_centers":        "housing",
	"veterinary":            "health",
	"fines_and_penalties":   "taxes",
	"taxes":                 "taxes",
	"court_fees":            "taxes",
	"payments_and_wallets":  TransfersKey,
	"currency_exchange":     TransfersKey,
	"crypto":                TransfersKey,
	"investments":           TransfersKey,
	"atm_withdrawals":       "cash",
}

// descriptorCategoryKey returns the built-in category key for a lookup category and subcategory. The
// subcategory is consulted first. It reports false when nothing maps.
func descriptorCategoryKey(category, subcategory string) (string, bool) {
	if key, listed := descriptorSubcategoryKeys[subcategory]; listed {
		return key, key != ""
	}
	key, found := descriptorCategoryKeys[category]
	return key, found
}

type merchantCategoryRange struct {
	from, to int
	key      string
}

// merchantCategoryRanges maps ranges of card merchant category codes to built-in category keys. Where
// ranges overlap, the narrowest wins.
var merchantCategoryRanges = [...]merchantCategoryRange{
	{3000, 3299, "travel"}, {3351, 3500, "travel"}, {3501, 3999, "travel"}, {4411, 4411, "travel"}, {4511, 4511, "travel"}, {4582, 4582, "travel"},
	{4722, 4723, "travel"}, {5309, 5309, "travel"}, {7011, 7012, "travel"}, {7512, 7512, "travel"},

	{4011, 4011, "transport"}, {4111, 4112, "transport"}, {4121, 4121, "transport"}, {4131, 4131, "transport"},
	{4784, 4784, "transport"}, {4789, 4789, "transport"}, {5541, 5542, "transport"}, {5552, 5552, "transport"}, {7513, 7513, "transport"},
	{7519, 7519, "transport"}, {7523, 7523, "transport"}, {7531, 7549, "transport"},

	{4900, 4900, "utilities"}, {5983, 5983, "utilities"},
	{4814, 4815, "telecom"},
	{4899, 4899, "subscriptions"}, {5815, 5815, "subscriptions"}, {5817, 5818, "subscriptions"}, {5968, 5968, "subscriptions"},
	{7372, 7372, "subscriptions"},
	{5816, 5816, "entertainment"}, {7829, 7832, "entertainment"}, {7841, 7841, "entertainment"}, {7911, 7999, "entertainment"},

	{5300, 5300, "groceries"}, {5411, 5411, "groceries"}, {5422, 5422, "groceries"}, {5441, 5441, "groceries"}, {5451, 5451, "groceries"},
	{5462, 5462, "groceries"}, {5499, 5499, "groceries"}, {5921, 5921, "groceries"},
	{5811, 5814, "dining"},

	{5310, 5311, "shopping"}, {5331, 5331, "shopping"}, {5399, 5399, "shopping"}, {5611, 5699, "shopping"}, {5732, 5734, "shopping"},
	{5045, 5045, "shopping"}, {5931, 5999, "shopping"},

	{780, 780, "housing"}, {1520, 1520, "housing"}, {1711, 1799, "housing"}, {5200, 5200, "housing"}, {5211, 5211, "housing"},
	{5231, 5231, "housing"}, {5251, 5251, "housing"}, {5261, 5261, "housing"}, {5712, 5719, "housing"}, {6513, 6513, "housing"},
	{7349, 7349, "housing"},

	{4119, 4119, "health"}, {5047, 5047, "health"}, {5122, 5122, "health"}, {5912, 5912, "health"}, {5975, 5976, "health"},
	{7997, 7997, "health"}, {8011, 8099, "health"},
	{6300, 6399, "insurance"},
	{8211, 8299, "education"}, {8351, 8351, "education"},
	{9211, 9211, "taxes"}, {9222, 9222, "taxes"}, {9311, 9311, "taxes"}, {9399, 9399, "taxes"},
	{6010, 6011, "cash"},
	{4829, 4829, "transfers"}, {6051, 6051, "transfers"}, {6538, 6538, "transfers"}, {6540, 6540, "transfers"},
}

// merchantCategoryKey returns the built-in category key for a four-digit card merchant category code.
// It reports false when the code is malformed or no range covers it.
func merchantCategoryKey(code string) (string, bool) {
	code = banking.NormalizeMerchantCategoryCode(code)
	if code == "" {
		return "", false
	}
	number, err := strconv.Atoi(code)
	if err != nil {
		return "", false
	}
	narrowest, found := merchantCategoryRange{}, false
	for _, candidate := range merchantCategoryRanges {
		if number < candidate.from || number > candidate.to {
			continue
		}
		if !found || candidate.to-candidate.from < narrowest.to-narrowest.from {
			narrowest, found = candidate, true
		}
	}
	return narrowest.key, found
}
