package categories

import (
	"testing"
)

const minimumTaxonomyCoverage = 75

type taxonomyEntry struct {
	category      string
	subcategories []string
}

var descriptorTaxonomy = []taxonomyEntry{
	{"food_and_dining", []string{"restaurants", "fast_food", "cafes", "food_delivery", "bars_and_nightlife", "bakeries_and_desserts", "catering"}},
	{"groceries", []string{"supermarkets", "convenience_stores", "specialty_food", "liquor_stores"}},
	{"transportation", []string{"ride_hailing", "taxis", "public_transit", "tolls_and_parking", "car_rental", "micromobility", "trains", "buses_and_coaches", "courier_and_shipping"}},
	{"travel", []string{"airlines", "hotels", "travel_agencies", "vacation_rentals", "duty_free", "cruises"}},
	{"shopping", []string{"marketplaces", "department_stores", "home_and_furniture", "books_and_stationery", "sporting_goods", "toys_and_kids", "beauty_and_cosmetics", "general_retail", "hardware_and_diy", "garden_centers", "florists", "gifts_and_souvenirs", "office_supplies", "music_instruments", "tobacco_and_vape", "second_hand"}},
	{"electronics", []string{"electronics_stores", "mobile_phones", "computers"}},
	{"fashion", []string{"clothing", "footwear", "jewelry_and_watches", "fashion_accessories", "tailoring"}},
	{"health", []string{"pharmacies", "hospitals_and_clinics", "dental", "optical", "fitness_and_gyms", "doctors", "medical_labs"}},
	{"personal_care", []string{"salons_and_barbers", "spas_and_massage", "nails_and_beauty_services"}},
	{"pets", []string{"pet_stores", "veterinary"}},
	{"entertainment", []string{"cinemas", "events_and_tickets", "theme_parks", "attractions", "sports_and_recreation", "bowling_and_arcades"}},
	{"subscriptions_and_streaming", []string{"video_streaming", "music_streaming", "news_and_magazines", "other_subscriptions"}},
	{"utilities", []string{"electricity_and_water", "gas_supply", "district_cooling"}},
	{"telecom", []string{"mobile_operators", "internet_providers"}},
	{"education", []string{"schools", "universities", "online_learning", "tutoring", "childcare", "driving_schools"}},
	{"government", []string{"government_services", "fines_and_penalties", "visas_and_immigration", "taxes", "postal_services", "court_fees"}},
	{"financial_services", []string{"banks", "payments_and_wallets", "buy_now_pay_later", "investments", "currency_exchange", "crypto", "atm_withdrawals"}},
	{"insurance", []string{"health_insurance", "motor_insurance", "life_insurance", "general_insurance"}},
	{"real_estate", []string{"rent", "property_management", "real_estate_agencies"}},
	{"home_services", []string{"cleaning", "maintenance_and_repairs", "laundry", "moving", "pest_control", "gardening_and_landscaping"}},
	{"professional_services", []string{"legal_services", "accounting", "advertising_and_marketing", "consulting", "printing_and_copying", "photography", "business_services"}},
	{"fuel", []string{"fuel_stations", "ev_charging"}},
	{"automotive", []string{"car_dealers", "car_service_and_parts", "car_wash", "car_parts"}},
	{"gaming", []string{"video_games", "in_game_purchases", "gaming_platforms", "betting_and_lottery"}},
	{"software_and_saas", []string{"productivity", "developer_tools", "cloud_and_hosting", "design_tools", "ai_tools", "app_stores"}},
	{"charity", []string{"donations", "zakat_and_sadaqah", "religious_organizations"}},
	{"transfers", []string{"p2p_transfers", "remittances", "salary_and_payroll"}},
	{"other", []string{"uncategorized"}},
}

func builtinKeys() map[string]bool {
	keys := map[string]bool{}
	for _, category := range Categories() {
		keys[category.Key] = true
	}
	return keys
}

func TestDescriptorCategoriesMapOntoBuiltinCategories(t *testing.T) {
	builtin := builtinKeys()
	mapped, total := 0, 0
	for _, entry := range descriptorTaxonomy {
		for _, subcategory := range entry.subcategories {
			total++
			key, found := descriptorCategoryKey(entry.category, subcategory)
			if !found {
				continue
			}
			mapped++
			if !builtin[key] {
				t.Errorf("%s/%s maps to %q, which is not a built-in category", entry.category, subcategory, key)
			}
		}
	}
	if mapped*100 < total*minimumTaxonomyCoverage {
		t.Fatalf("mapped %d of %d taxonomy subcategories, want at least %d%%", mapped, total, minimumTaxonomyCoverage)
	}
	t.Logf("descriptor taxonomy coverage: %d of %d subcategories", mapped, total)
}

func TestDescriptorSubcategoryOverridesItsCategory(t *testing.T) {
	cases := []struct {
		category, subcategory string
		want                  string
		found                 bool
	}{
		{"food_and_dining", "restaurants", "dining", true},
		{"food_and_dining", "bakeries_and_desserts", "groceries", true},
		{"shopping", "home_and_furniture", "housing", true},
		{"pets", "veterinary", "health", true},
		{"financial_services", "atm_withdrawals", "cash", true},
		{"financial_services", "banks", "", false},
		{"transfers", "salary_and_payroll", "transfers", true},
		{"transportation", "courier_and_shipping", "", false},
		{"other", "uncategorized", "", false},
		{"unheard_of", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range cases {
		key, found := descriptorCategoryKey(tc.category, tc.subcategory)
		if key != tc.want || found != tc.found {
			t.Errorf("descriptorCategoryKey(%q, %q) = %q, %v; want %q, %v", tc.category, tc.subcategory, key, found, tc.want, tc.found)
		}
	}
}

func TestCardMerchantCodesMapOntoBuiltinCategories(t *testing.T) {
	builtin := builtinKeys()
	for _, span := range merchantCategoryRanges {
		if !builtin[span.key] {
			t.Errorf("range %d-%d maps to %q, which is not a built-in category", span.from, span.to, span.key)
		}
		if span.from > span.to || span.from < 0 || span.to > 9999 {
			t.Errorf("range %d-%d is not a valid four-digit span", span.from, span.to)
		}
	}
}

func TestMerchantCategoryCodeUsesTheNarrowestMatchingRange(t *testing.T) {
	cases := []struct {
		code  string
		want  string
		found bool
	}{
		{"5411", "groceries", true},
		{"5812", "dining", true},
		{"5814", "dining", true},
		{"4511", "travel", true},
		{"3100", "travel", true},
		{"3400", "travel", true},
		{"3351", "travel", true},
		{"3500", "travel", true},
		{"7512", "travel", true},
		{"7513", "transport", true},
		{"5734", "shopping", true},
		{"3700", "travel", true},
		{"5912", "health", true},
		{"5975", "health", true},
		{"5940", "shopping", true},
		{"5983", "utilities", true},
		{"7997", "health", true},
		{"7996", "entertainment", true},
		{"6011", "cash", true},
		{"0780", "housing", true},
		{" 5411 ", "groceries", true},
		{"5555", "", false},
		{"", "", false},
		{"54", "", false},
		{"abcd", "", false},
		{"54110", "", false},
		{"+411", "", false},
		{"-411", "", false},
	}
	for _, tc := range cases {
		key, found := merchantCategoryKey(tc.code)
		if key != tc.want || found != tc.found {
			t.Errorf("merchantCategoryKey(%q) = %q, %v; want %q, %v", tc.code, key, found, tc.want, tc.found)
		}
	}
}
