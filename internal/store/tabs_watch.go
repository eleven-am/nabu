package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

// WatchOwnTabListTabs is the live-query scope for the tabs behind ListTabs: all of the
// actor's tabs. It never fails.
func WatchOwnTabListTabs(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabListTabMembers is the live-query scope for the tab memberships behind ListTabs: all of the
// actor's tab memberships. It never fails.
func WatchOwnTabListTabMembers(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabListRecords is the live-query scope for the records behind ListTabs: all of the
// actor's records. It never fails.
func WatchOwnTabListRecords(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabListEvents is the live-query scope for the events behind ListTabs: all of the
// actor's events. It never fails.
func WatchOwnTabListEvents(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabViewTabs is the live-query scope for the tabs behind ViewTab: all of the
// actor's tabs. It never fails.
func WatchOwnTabViewTabs(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabViewTabMembers is the live-query scope for the tab memberships behind ViewTab: all of the
// actor's tab memberships. It never fails.
func WatchOwnTabViewTabMembers(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabViewRecords is the live-query scope for the records behind ViewTab: all of the
// actor's records. It never fails.
func WatchOwnTabViewRecords(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabViewEvents is the live-query scope for the events behind ViewTab: all of the
// actor's events. It never fails.
func WatchOwnTabViewEvents(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnEventTabTabs is the live-query scope for the tabs behind EventTabs: all of the
// actor's tabs. It never fails.
func WatchOwnEventTabTabs(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

// WatchOwnEventTabTabMembers is the live-query scope for the tab memberships behind EventTabs: all of the
// actor's tab memberships. It never fails.
func WatchOwnEventTabTabMembers(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

// WatchOwnEventTabRecords is the live-query scope for the records behind EventTabs: all of the
// actor's records. It never fails.
func WatchOwnEventTabRecords(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionTabs is the live-query scope for the tabs behind TabTransactions: all of the
// actor's tabs. It never fails.
func WatchOwnTabTransactionTabs(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionTabMembers is the live-query scope for the tab memberships behind TabTransactions: all of the
// actor's tab memberships. It never fails.
func WatchOwnTabTransactionTabMembers(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionRecords is the live-query scope for the records behind TabTransactions: all of the
// actor's records. It never fails.
func WatchOwnTabTransactionRecords(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionEvents is the live-query scope for the events behind TabTransactions: all of the
// actor's events. It never fails.
func WatchOwnTabTransactionEvents(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionPayeeRules is the live-query scope for the payee rules behind TabTransactions: all of the
// actor's payee rules. It never fails.
func WatchOwnTabTransactionPayeeRules(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionCategories is the live-query scope for the categories behind TabTransactions: all of the
// actor's categories. It never fails.
func WatchOwnTabTransactionCategories(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionPayeeIdentities is the live-query scope for the payee identities behind TabTransactions: all of the
// actor's payee identities. It never fails.
func WatchOwnTabTransactionPayeeIdentities(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionSeries is the live-query scope for the recurring series behind TabTransactions: all of the
// actor's recurring series. It never fails.
func WatchOwnTabTransactionSeries(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionAccounts is the live-query scope for the accounts behind TabTransactions: all of the
// actor's accounts. It never fails.
func WatchOwnTabTransactionAccounts(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionBankSessions is the live-query scope for the bank sessions behind TabTransactions: all of the
// actor's bank sessions. It never fails.
func WatchOwnTabTransactionBankSessions(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabTransactionLogoImages is the live-query scope for the logo images behind TabTransactions: every logo image,
// since images are shared between users. It never fails.
func WatchOwnTabTransactionLogoImages(context.Context, Actor, TabTransactionsArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

// WatchOwnTabSuggestionTabs is the live-query scope for the tabs behind TabSuggestions: all of the
// actor's tabs. It never fails.
func WatchOwnTabSuggestionTabs(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionTabMembers is the live-query scope for the tab memberships behind TabSuggestions: all of the
// actor's tab memberships. It never fails.
func WatchOwnTabSuggestionTabMembers(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionRecords is the live-query scope for the records behind TabSuggestions: all of the
// actor's records. It never fails.
func WatchOwnTabSuggestionRecords(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionEvents is the live-query scope for the events behind TabSuggestions: all of the
// actor's events. It never fails.
func WatchOwnTabSuggestionEvents(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionPayeeRules is the live-query scope for the payee rules behind TabSuggestions: all of the
// actor's payee rules. It never fails.
func WatchOwnTabSuggestionPayeeRules(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionCategories is the live-query scope for the categories behind TabSuggestions: all of the
// actor's categories. It never fails.
func WatchOwnTabSuggestionCategories(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionPayeeIdentities is the live-query scope for the payee identities behind TabSuggestions: all of the
// actor's payee identities. It never fails.
func WatchOwnTabSuggestionPayeeIdentities(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionSeries is the live-query scope for the recurring series behind TabSuggestions: all of the
// actor's recurring series. It never fails.
func WatchOwnTabSuggestionSeries(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionAccounts is the live-query scope for the accounts behind TabSuggestions: all of the
// actor's accounts. It never fails.
func WatchOwnTabSuggestionAccounts(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionBankSessions is the live-query scope for the bank sessions behind TabSuggestions: all of the
// actor's bank sessions. It never fails.
func WatchOwnTabSuggestionBankSessions(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

// WatchOwnTabSuggestionLogoImages is the live-query scope for the logo images behind TabSuggestions: every logo image,
// since images are shared between users. It never fails.
func WatchOwnTabSuggestionLogoImages(context.Context, Actor, TabSuggestionsArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
