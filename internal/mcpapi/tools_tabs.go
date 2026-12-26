package mcpapi

import (
	"context"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

// maxListedTabs caps how many tabs list_tabs returns.
const maxListedTabs = 200

// tabTotalView is what a tab spent and received in one currency.
type tabTotalView struct {
	Currency string `json:"currency"`
	Spent    string `json:"spent"`
	Received string `json:"received"`
}

// tabView is a named group of transactions with its date span, size and totals.
type tabView struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Note         string         `json:"note,omitempty"`
	First        string         `json:"first,omitempty" jsonschema:"date of the tab's earliest transaction"`
	Last         string         `json:"last,omitempty" jsonschema:"date of the tab's latest transaction"`
	Transactions int32          `json:"transactions"`
	Totals       []tabTotalView `json:"totals" jsonschema:"what was spent and received, per currency"`
}

type listTabsInput struct{}

// listTabsOutput lists tabs, newest first; Truncated is set when more exist than were returned.
type listTabsOutput struct {
	Tabs      []tabView `json:"tabs"`
	Truncated bool      `json:"truncated" jsonschema:"true when there are more tabs than were listed"`
}

type createTabInput struct {
	Name string `json:"name" jsonschema:"tab name, 1 to 80 characters"`
	Note string `json:"note,omitempty" jsonschema:"an optional note, at most 280 characters"`
}

// tabEventsInput names a tab and the transactions to add to or remove from it.
type tabEventsInput struct {
	TabID    string   `json:"tab_id" jsonschema:"id of the tab, from list_tabs"`
	EventIDs []string `json:"event_ids" jsonschema:"event_ids of transactions, from list_transactions; at most 500"`
}

type tabOutput struct {
	Tab tabView `json:"tab"`
}

// addTabTools registers list_tabs (read-only) and the write tools create_tab,
// add_to_tab and remove_from_tab.
func (s *server) addTabTools() {
	register(s, toolSpec{name: "list_tabs", description: "Tabs, newest first: the user's own named groups of transactions, such as a trip or a project, with their date span, transaction count and totals per currency."}, listTabs)
	register(s, toolSpec{name: "create_tab", description: "Create an empty tab with a name and an optional note. Needs a read_write credential.", write: true}, createTab)
	register(s, toolSpec{name: "add_to_tab", description: "Add transactions to a tab by their event_ids; transactions already in the tab stay as they are. Needs a read_write credential.", write: true}, addToTab)
	register(s, toolSpec{name: "remove_from_tab", description: "Remove transactions from a tab by their event_ids; the transactions themselves are kept. Needs a read_write credential.", write: true}, removeFromTab)
}

// listTabs is the list_tabs tool (read-only): up to 200 newest tabs.
func listTabs(ctx context.Context, caller *store.Caller[store.Principal], _ listTabsInput) (listTabsOutput, error) {
	tabs, more, err := store.NewestTabs(ctx, caller, maxListedTabs)
	if err != nil {
		return listTabsOutput{}, err
	}
	output := listTabsOutput{Tabs: make([]tabView, len(tabs)), Truncated: more}
	for i, tab := range tabs {
		output.Tabs[i] = tabViewOf(tab)
	}
	return output, nil
}

// createTab is the create_tab tool (write): creates an empty tab with a name and optional note.
func createTab(ctx context.Context, caller *store.Caller[store.Principal], input createTabInput) (tabOutput, error) {
	args := store.CreateTabArgs{Name: input.Name}
	if input.Note != "" {
		args.Note = golem.InputValueOf(input.Note)
	}
	tab, err := store.Mutate(ctx, caller, store.CreateTab, args)
	if err != nil {
		return tabOutput{}, err
	}
	return tabOutput{Tab: tabViewOf(tab)}, nil
}

// addToTab is the add_to_tab tool (write); see changeTab.
func addToTab(ctx context.Context, caller *store.Caller[store.Principal], input tabEventsInput) (tabOutput, error) {
	return changeTab(ctx, caller, "add_to_tab", input, store.AddToTab)
}

// removeFromTab is the remove_from_tab tool (write); see changeTab.
func removeFromTab(ctx context.Context, caller *store.Caller[store.Principal], input tabEventsInput) (tabOutput, error) {
	return changeTab(ctx, caller, "remove_from_tab", input, store.RemoveFromTab)
}

// changeTab applies change (add or remove) of the given transactions to a tab
// and returns the tab as it now stands. Ids are parsed first, so nothing changes
// if any is malformed; a tab that cannot be found afterwards is an
// UNKNOWN_TAB input error.
func changeTab(ctx context.Context, caller *store.Caller[store.Principal], tool string, input tabEventsInput, change func(context.Context, *store.Caller[store.Principal], store.TabEventsArgs) (bool, error)) (tabOutput, error) {
	args := store.TabEventsArgs{EventIDs: make([]golem.UUID, len(input.EventIDs))}
	var err error
	if args.TabID, err = parseID(tool, "tab_id", input.TabID); err != nil {
		return tabOutput{}, err
	}
	for i, value := range input.EventIDs {
		if args.EventIDs[i], err = parseID(tool, "event_ids", value); err != nil {
			return tabOutput{}, err
		}
	}
	if _, err := store.Mutate(ctx, caller, change, args); err != nil {
		return tabOutput{}, err
	}
	tab, err := store.Query(ctx, caller, store.ViewTab, store.TabArgs{ID: args.TabID})
	if err != nil {
		return tabOutput{}, err
	}
	if tab == nil {
		return tabOutput{}, golem.InputError("UNKNOWN_TAB", tool, "tab_id", "the tab does not exist", nil)
	}
	return tabOutput{Tab: tabViewOf(*tab)}, nil
}

// tabViewOf converts a store tab to a view.
func tabViewOf(tab store.TabView) tabView {
	view := tabView{ID: tab.ID.String(), Name: tab.Name, Transactions: tab.Count, Totals: make([]tabTotalView, len(tab.Totals))}
	if tab.Note != nil {
		view.Note = *tab.Note
	}
	if tab.First != nil && tab.Last != nil {
		view.First, view.Last = tab.First.String(), tab.Last.String()
	}
	for i, total := range tab.Totals {
		view.Totals[i] = tabTotalView{Currency: total.Currency, Spent: formatAmount(total.Spent), Received: formatAmount(total.Received)}
	}
	return view
}
