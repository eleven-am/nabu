package mcpapi

import (
	"context"
	"errors"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const uncategorisedName = "uncategorised"

var errCategoryWithoutID = errors.New("category total does not carry its category id")

type monthlySummaryInput struct {
	Year  int32 `json:"year" jsonschema:"calendar year, for example 2026"`
	Month int32 `json:"month" jsonschema:"calendar month, 1 to 12"`
}

type summaryEntryView struct {
	Direction string `json:"direction"`
	Currency  string `json:"currency"`
	Total     string `json:"total"`
	Count     int32  `json:"count"`
}

type categoryTotalView struct {
	Category string `json:"category" jsonschema:"the category name, or uncategorised"`
	Currency string `json:"currency"`
	Total    string `json:"total"`
	Count    int32  `json:"count"`
}

type monthlySummaryOutput struct {
	Year       int32               `json:"year"`
	Month      int32               `json:"month"`
	Entries    []summaryEntryView  `json:"entries"`
	Categories []categoryTotalView `json:"categories" jsonschema:"money out per category and currency"`
}

type listBanksInput struct {
	Country string `json:"country" jsonschema:"two-letter country code, for example FI"`
}

type bankView struct {
	Name    string `json:"name"`
	Country string `json:"country"`
}

type listBanksOutput struct {
	Banks []bankView `json:"banks"`
}

func (s *server) addInsightTools() {
	register(s, toolSpec{name: "monthly_summary", description: "Total money in and out for one calendar month, per direction and currency, and the money out per category."}, monthlySummary)
	register(s, toolSpec{name: "list_banks", description: "List the banks that can be connected in a country."}, listBanks)
}

func monthlySummary(ctx context.Context, caller *store.Caller[store.Principal], input monthlySummaryInput) (monthlySummaryOutput, error) {
	summary, err := store.Query(ctx, caller, store.MonthlySummary, store.MonthlySummaryArgs{Year: input.Year, Month: input.Month})
	if err != nil {
		return monthlySummaryOutput{}, err
	}
	entries := make([]summaryEntryView, 0, len(summary.Entries))
	for _, entry := range summary.Entries {
		entries = append(entries, summaryEntryView{
			Direction: string(entry.Direction),
			Currency:  entry.Currency,
			Total:     formatAmount(entry.Total),
			Count:     entry.Count,
		})
	}
	categories, err := categoryTotalViews(ctx, caller, summary.Categories)
	if err != nil {
		return monthlySummaryOutput{}, err
	}
	return monthlySummaryOutput{Year: summary.Year, Month: summary.Month, Entries: entries, Categories: categories}, nil
}

func categoryTotalViews(ctx context.Context, caller *store.Caller[store.Principal], totals []store.CategoryTotal) ([]categoryTotalView, error) {
	names, err := categoryNames(ctx, caller)
	if err != nil {
		return nil, err
	}
	views := make([]categoryTotalView, 0, len(totals))
	for _, total := range totals {
		name := uncategorisedName
		if total.Category != nil {
			id, ok := golem.Value(*total.Category, store.Categories.ID).Get()
			if !ok {
				return nil, errCategoryWithoutID
			}
			name = names[id]
		}
		views = append(views, categoryTotalView{Category: name, Currency: total.Currency, Total: formatAmount(total.Total), Count: total.Count})
	}
	return views, nil
}

func listBanks(ctx context.Context, caller *store.Caller[store.Principal], input listBanksInput) (listBanksOutput, error) {
	banks, err := store.Query(ctx, caller, store.Banks, store.BanksArgs{Country: input.Country})
	if err != nil {
		return listBanksOutput{}, err
	}
	views := make([]bankView, 0, len(banks))
	for _, bank := range banks {
		views = append(views, bankView{Name: bank.Name, Country: bank.Country})
	}
	return listBanksOutput{Banks: views}, nil
}
