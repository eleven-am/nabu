package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func WatchOwnTabListTabs(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabListTabMembers(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabListRecords(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabListEvents(_ context.Context, actor Actor, _ TabsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabViewTabs(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabViewTabMembers(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabViewRecords(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabViewEvents(_ context.Context, actor Actor, _ TabArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnEventTabTabs(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

func WatchOwnEventTabTabMembers(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

func WatchOwnEventTabRecords(_ context.Context, actor Actor, _ EventTabsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionTabs(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionTabMembers(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionRecords(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionEvents(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionPayeeRules(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionCategories(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionPayeeIdentities(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionSeries(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionAccounts(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionBankSessions(_ context.Context, actor Actor, _ TabTransactionsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabTransactionLogoImages(context.Context, Actor, TabTransactionsArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}

func WatchOwnTabSuggestionTabs(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Tab], error) {
	return Tabs.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionTabMembers(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[TabMember], error) {
	return TabMembers.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionRecords(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Record], error) {
	return Records.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionEvents(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Event], error) {
	return Events.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionPayeeRules(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[PayeeRule], error) {
	return PayeeRules.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionCategories(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Category], error) {
	return Categories.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionPayeeIdentities(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[PayeeIdentity], error) {
	return PayeeIdentities.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionSeries(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[RecurringSeries], error) {
	return RecurringSerieses.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionAccounts(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[Account], error) {
	return Accounts.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionBankSessions(_ context.Context, actor Actor, _ TabSuggestionsArgs) (golem.Predicate[BankSession], error) {
	return BankSessions.UserID.Eq(actor.UserID), nil
}

func WatchOwnTabSuggestionLogoImages(context.Context, Actor, TabSuggestionsArgs) (golem.Predicate[LogoImage], error) {
	return golem.All[LogoImage](), nil
}
