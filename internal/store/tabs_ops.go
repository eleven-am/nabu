package store

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"
)

const (
	createTabOperation     = "createTab"
	updateTabOperation     = "updateTab"
	deleteTabOperation     = "deleteTab"
	addToTabOperation      = "addToTab"
	removeFromTabOperation = "removeFromTab"

	maxTabNameLength      = 80
	maxTabNoteLength      = 280
	maxTabEventsPerChange = 500
	maxEventTabs          = 200
	tabConflictRetries    = 3
	tabListRevision       = "created-at-desc-id-asc-1"
)

// TabsArgs is the argument type of the tab list, which takes none.
type TabsArgs struct{}

// TabArgs names one tab by ID.
type TabArgs struct {
	// ID identifies the tab to display.
	ID golem.UUID `golem:"graphql=id"`
}

// TabTransactionsArgs names the tab whose transactions are listed.
type TabTransactionsArgs struct {
	// TabID identifies the tab whose transactions should be listed.
	TabID golem.UUID `golem:"graphql=tabId"`
}

// TabSuggestionsArgs names the tab to suggest transactions for and the first and last
// dates, inclusive, of the transactions to consider.
type TabSuggestionsArgs struct {
	// TabID identifies the tab to exclude when suggesting transactions.
	TabID golem.UUID `golem:"graphql=tabId"`
	// From is the first transaction date to consider, inclusive.
	From golem.Date `golem:"graphql=from"`
	// To is the last transaction date to consider, inclusive.
	To golem.Date `golem:"graphql=to"`
}

// EventTabsArgs names the event whose tabs are listed.
type EventTabsArgs struct {
	// EventID identifies the transaction whose tab memberships should be listed.
	EventID golem.UUID `golem:"graphql=eventId"`
}

// CreateTabArgs gives the name, 1 to 80 characters, and optional note, up to 280
// characters, of a new tab.
type CreateTabArgs struct {
	// Name is the display name for the new tab.
	Name string `golem:"graphql=name"`
	// Note is an optional note describing the purpose of the tab.
	Note golem.InputValue[string] `golem:"graphql=note"`
}

// UpdateTabArgs names the tab to change and its new values. A name left out is kept and
// null is refused; a note left out is kept, and a null or empty note clears it.
type UpdateTabArgs struct {
	// ID identifies the tab to edit.
	ID golem.UUID `golem:"graphql=id"`
	// Name replaces the tab name when supplied.
	Name golem.InputValue[string] `golem:"graphql=name"`
	// Note changes or clears the tab note when supplied.
	Note golem.InputValue[string] `golem:"graphql=note"`
}

// DeleteTabArgs names the tab to delete.
type DeleteTabArgs struct {
	// ID identifies the tab to remove without deleting its transactions.
	ID golem.UUID `golem:"graphql=id"`
}

// TabEventsArgs names a tab and the events to add to it or remove from it.
type TabEventsArgs struct {
	// TabID identifies the tab whose memberships will change.
	TabID golem.UUID `golem:"graphql=tabId"`
	// EventIDs identifies the transactions to add or remove.
	EventIDs []golem.UUID `golem:"graphql=eventIds"`
}

// TabTotal is the money spent and received in one currency by the events of a tab.
type TabTotal struct {
	// Currency is the currency of the tab amounts.
	Currency string `golem:"graphql=currency"`
	// Spent is how much was spent in this currency.
	Spent golem.Decimal `golem:"graphql=spent"`
	// Received is how much was received in this currency.
	Received golem.Decimal `golem:"graphql=received"`
}

// TabView is a tab with a summary of its events: the dates of the first and last, their
// count, the number of days spanned, and totals per currency. First and Last are nil for an
// empty tab.
type TabView struct {
	// ID identifies the tab.
	ID golem.UUID `golem:"graphql=id"`
	// Name is the display name of the tab.
	Name string `golem:"graphql=name"`
	// Note is the optional note attached to the tab.
	Note *string `golem:"graphql=note"`
	// CreatedAt is when the tab was created.
	CreatedAt time.Time `golem:"graphql=createdAt"`
	// UpdatedAt is when the tab was last updated.
	UpdatedAt time.Time `golem:"graphql=updatedAt"`
	// First is the earliest transaction date in the tab, if any.
	First *golem.Date `golem:"graphql=first"`
	// Last is the most recent transaction date in the tab, if any.
	Last *golem.Date `golem:"graphql=last"`
	// Count counts the transactions in the tab.
	Count int32 `golem:"graphql=count"`
	// Days is the number of days covered by the tab’s transactions.
	Days int32 `golem:"graphql=days"`
	// Totals lists spent and received amounts by currency.
	Totals []TabTotal `golem:"graphql=totals"`
}

var tabsNewestFirst = rowKeyset[Tab, time.Time]{
	operation: "tabs",
	leading:   Tabs.CreatedAt,
	id:        Tabs.ID,
	order:     Tabs.OrderBy(Tabs.CreatedAt.Desc(), Tabs.ID.Asc()),
	text:      timeText,
}

func tabFields() golem.Projection[Tab] {
	return Tabs.Select(Tabs.ID, Tabs.Name, Tabs.Note, Tabs.CreatedAt, Tabs.UpdatedAt)
}

// EventsInTab returns the predicate matching the events that have a record in the tab
// tabID. It does not check that the tab belongs to the caller; callers read through a
// user-scoped client.
func EventsInTab(tabID golem.UUID) golem.Predicate[Event] {
	return Events.Records.Some(Records.TabMembers.Some(TabMembers.TabID.Eq(tabID)))
}

// ListTabs pages through the calling user's tabs, newest first with ID as the tie-break,
// each with its summary, using keyset paging over request. It only reads, through the
// Principal caller.
func ListTabs(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[TabsArgs]) (golem.PageBatch[TabView], error) {
	page, err := tabsNewestFirst.rows(request.State(), int(request.Take()), ownTabRows(ctx, caller))
	if err != nil {
		return golem.PageBatch[TabView]{}, err
	}
	views, err := tabViewsOf(ctx, caller, page.items)
	if err != nil {
		return golem.PageBatch[TabView]{}, err
	}
	return pageItemsOf(page, views), nil
}

// NewestTabs returns up to limit of the calling user's newest tabs with their summaries, and
// whether there are more. It only reads, through the Principal caller.
func NewestTabs(ctx context.Context, caller *Caller[Principal], limit int) ([]TabView, bool, error) {
	page, err := tabsNewestFirst.rows(nil, limit, ownTabRows(ctx, caller))
	if err != nil {
		return nil, false, err
	}
	views, err := tabViewsOf(ctx, caller, page.items)
	return views, page.next != nil, err
}

func ownTabRows(ctx context.Context, caller *Caller[Principal]) rowFinder[Tab] {
	return func(options ...golem.ReadOption[Tab]) ([]golem.Row[Tab], error) {
		return caller.Tabs.FindMany(ctx, append(options, tabFields())...)
	}
}

// ViewTab returns the calling user's tab args.ID with its summary, or nil when there is no
// such tab. It only reads, through the Principal caller.
func ViewTab(ctx context.Context, caller *Caller[Principal], args TabArgs) (*TabView, error) {
	rows, err := caller.Tabs.FindMany(ctx, Tabs.Where(Tabs.ID.Eq(args.ID)), Tabs.Take(1), tabFields())
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	view, err := tabViewOf(ctx, caller, rows[0])
	if err != nil {
		return nil, err
	}
	return &view, nil
}

// TabTransactions pages through the events of the tab request's TabID in transaction feed
// order, using keyset paging over request. It only reads, through the Principal caller.
func TabTransactions(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[TabTransactionsArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	rows, next, err := TransactionFeedPage(ctx, caller, EventsInTab(request.Arguments().TabID), request.State(), int(request.Take()))
	if err != nil {
		return golem.PageBatch[golem.Row[Event]]{}, err
	}
	return golem.PageItems(rows, uint32(len(rows)), next), nil
}

// TabSuggestions pages through the calling user's events dated between args.From and args.To
// that are not in the tab args.TabID, as candidates to add. A tab that is not the caller's
// yields an empty page. It only reads, through the Principal caller.
func TabSuggestions(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[TabSuggestionsArgs]) (golem.PageBatch[golem.Row[Event]], error) {
	args := request.Arguments()
	visible, err := caller.Tabs.Count(ctx, Tabs.Where(Tabs.ID.Eq(args.TabID)))
	if err != nil || visible == 0 {
		return golem.PageBatch[golem.Row[Event]]{}, err
	}
	outside := golem.And(Events.Date.GTE(args.From), Events.Date.LTE(args.To), golem.Not(EventsInTab(args.TabID)))
	rows, next, err := TransactionFeedPage(ctx, caller, outside, request.State(), int(request.Take()))
	if err != nil {
		return golem.PageBatch[golem.Row[Event]]{}, err
	}
	return golem.PageItems(rows, uint32(len(rows)), next), nil
}

// EventTabs returns the IDs of the calling user's tabs, newest first and at most 200, that
// contain the event args.EventID. It only reads, through the Principal caller.
func EventTabs(ctx context.Context, caller *Caller[Principal], args EventTabsArgs) ([]golem.UUID, error) {
	rows, err := caller.Tabs.FindMany(ctx,
		Tabs.Where(Tabs.Members.Some(TabMembers.Record.Is(Records.EventID.Eq(args.EventID)))),
		tabsNewestFirst.order, Tabs.Take(maxEventTabs), Tabs.Select(Tabs.ID))
	if err != nil {
		return nil, err
	}
	return rowIDs(rows, Tabs.ID), nil
}

func tabViewsOf(ctx context.Context, caller *Caller[Principal], rows []golem.Row[Tab]) ([]TabView, error) {
	views := make([]TabView, len(rows))
	for i, row := range rows {
		var err error
		if views[i], err = tabViewOf(ctx, caller, row); err != nil {
			return nil, err
		}
	}
	return views, nil
}

func tabViewOf(ctx context.Context, caller *Caller[Principal], row golem.Row[Tab]) (TabView, error) {
	var view TabView
	var err error
	if view.ID, err = selectedValue(row, Tabs.ID); err != nil {
		return TabView{}, err
	}
	if view.Name, err = selectedValue(row, Tabs.Name); err != nil {
		return TabView{}, err
	}
	if view.CreatedAt, err = selectedValue(row, Tabs.CreatedAt); err != nil {
		return TabView{}, err
	}
	if view.UpdatedAt, err = selectedValue(row, Tabs.UpdatedAt); err != nil {
		return TabView{}, err
	}
	note, err := nullableValue(row, Tabs.Note)
	if err != nil {
		return TabView{}, err
	}
	if note.Valid {
		view.Note = &note.Value
	}
	flows, err := currencyFlowGroups(ctx, caller, EventsInTab(view.ID), false)
	if err != nil {
		return TabView{}, err
	}
	return view.summarising(flows), nil
}

func (view TabView) summarising(flows []currencyFlowGroup) TabView {
	if span, spanned := flowSpanOf(flows); spanned {
		view.First, view.Last, view.Count, view.Days = &span.first, &span.last, span.count, daysSpanned(span.first, span.last)
	}
	view.Totals = make([]TabTotal, len(flows))
	for i, flow := range flows {
		view.Totals[i] = TabTotal{Currency: flow.currency, Spent: flow.paid, Received: flow.received}
	}
	return view
}

func refuseInvalidTabName(operation string) error {
	return refusal{"INVALID_TAB_NAME", operation, "name", "name must be 1 to 80 characters"}.err(nil)
}

func refuseInvalidTabNote(operation string) error {
	return refusal{"INVALID_TAB_NOTE", operation, "note", "note must be at most 280 characters"}.err(nil)
}

func refuseTooManyTabEvents(operation string) error {
	return refusal{"TOO_MANY_EVENTS", operation, "eventIds", "change at most 500 transactions at once"}.err(nil)
}

func refuseUnknownTabEvents(operation string) error {
	return refusal{"EVENT_NOT_FOUND", operation, "eventIds", "every transaction must be one of yours"}.err(nil)
}

func validatedTabName(operation, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if length := utf8.RuneCountInString(name); length == 0 || length > maxTabNameLength {
		return "", refuseInvalidTabName(operation)
	}
	return name, nil
}

func validatedTabNote(operation, raw string) (golem.Null[string], error) {
	note := strings.TrimSpace(raw)
	if utf8.RuneCountInString(note) > maxTabNoteLength {
		return golem.Null[string]{}, refuseInvalidTabNote(operation)
	}
	return golem.Null[string]{Value: note, Valid: note != ""}, nil
}

// CreateTab creates a tab for the calling user and returns it with its summary. The name is
// trimmed and must be 1 to 80 characters (INVALID_TAB_NAME); a note is trimmed, may be
// empty, and is at most 280 characters (INVALID_TAB_NOTE). The user must be under the tab
// limit. It needs a read_write credential. Rows written: one tab, with conflict retries.
func CreateTab(ctx context.Context, caller *Caller[Principal], args CreateTabArgs) (TabView, error) {
	if err := requireWritable(ctx, createTabOperation); err != nil {
		return TabView{}, err
	}
	name, err := validatedTabName(createTabOperation, args.Name)
	if err != nil {
		return TabView{}, err
	}
	raw, _ := args.Note.Get()
	note, err := validatedTabNote(createTabOperation, raw)
	if err != nil {
		return TabView{}, err
	}
	noteValue := Tabs.Note.CreateNull()
	if note.Valid {
		noteValue = Tabs.Note.Create(note.Value)
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	var created golem.Row[Tab]
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		if err := requireTabSlot(ctx, tx, userID); err != nil {
			return err
		}
		var createErr error
		created, createErr = tx.Tabs.Create(ctx, Tabs.Create(
			Tabs.UserID.Create(userID),
			Tabs.Name.Create(name),
			noteValue,
		), tabFields())
		return createErr
	}, golem.RetryConflicts(tabConflictRetries))
	if err != nil {
		return TabView{}, err
	}
	return tabViewOf(ctx, caller, created)
}

// UpdateTab renames the calling user's tab args.ID and/or changes its note, and returns
// it with its summary. Validation is as in CreateTab; a null name is refused with
// INVALID_VALUE and a null or empty note clears the note. With no changes the tab is
// returned as is. It needs a read_write credential. Rows written: the one tab.
func UpdateTab(ctx context.Context, caller *Caller[Principal], args UpdateTabArgs) (TabView, error) {
	if err := requireWritable(ctx, updateTabOperation); err != nil {
		return TabView{}, err
	}
	changes, err := tabChanges(args)
	if err != nil {
		return TabView{}, err
	}
	var updated golem.Row[Tab]
	if len(changes) == 0 {
		updated, err = caller.Tabs.FindUnique(ctx, Tabs.ByID.Value(args.ID), tabFields())
	} else {
		updated, err = caller.Tabs.Update(ctx, Tabs.ByID.Value(args.ID), Tabs.Update(changes[0], changes[1:]...), tabFields())
	}
	if err != nil {
		return TabView{}, err
	}
	return tabViewOf(ctx, caller, updated)
}

func tabChanges(args UpdateTabArgs) ([]golem.UpdateValue[Tab], error) {
	var changes []golem.UpdateValue[Tab]
	if args.Name.IsNull() {
		return nil, refuseNullField(updateTabOperation, "name")
	}
	if raw, given := args.Name.Get(); given {
		name, err := validatedTabName(updateTabOperation, raw)
		if err != nil {
			return nil, err
		}
		changes = append(changes, Tabs.Name.Set(name))
	}
	if args.Note.IsNull() {
		changes = append(changes, Tabs.Note.Null())
	}
	if raw, given := args.Note.Get(); given {
		note, err := validatedTabNote(updateTabOperation, raw)
		if err != nil {
			return nil, err
		}
		if note.Valid {
			changes = append(changes, Tabs.Note.Set(note.Value))
		} else {
			changes = append(changes, Tabs.Note.Null())
		}
	}
	return changes, nil
}

// DeleteTab deletes the calling user's tab args.ID and returns true. It fails when the tab
// is not the caller's. It needs a read_write credential. Rows written: the tab is deleted.
func DeleteTab(ctx context.Context, caller *Caller[Principal], args DeleteTabArgs) (bool, error) {
	if err := requireWritable(ctx, deleteTabOperation); err != nil {
		return false, err
	}
	if _, err := caller.Tabs.Delete(ctx, Tabs.ByID.Value(args.ID)); err != nil {
		return false, err
	}
	return true, nil
}

// AddToTab puts the events args.EventIDs into the tab args.TabID by adding all of their
// records, skipping records already in the tab, and returns true. At most 500 events can be
// changed at once (TOO_MANY_EVENTS) and every event must be the caller's (EVENT_NOT_FOUND).
// The tab must be the caller's. It needs a read_write credential. Rows written: tab members,
// in one transaction under a per-tab lock with conflict retries.
func AddToTab(ctx context.Context, caller *Caller[Principal], args TabEventsArgs) (bool, error) {
	return changeTabMembers(ctx, caller, addToTabOperation, args, addTabMembers)
}

// RemoveFromTab takes the events args.EventIDs out of the tab args.TabID by removing all of
// their records, and returns true. Limits, ownership and errors are as for AddToTab. It needs
// a read_write credential. Rows written: tab members are deleted.
func RemoveFromTab(ctx context.Context, caller *Caller[Principal], args TabEventsArgs) (bool, error) {
	return changeTabMembers(ctx, caller, removeFromTabOperation, args, removeTabMembers)
}

type tabMembership struct {
	userID    golem.UUID
	tabID     golem.UUID
	recordIDs []golem.UUID
}

type tabMembershipChange func(ctx context.Context, tx *CallerTx[Principal], membership tabMembership) error

func changeTabMembers(ctx context.Context, caller *Caller[Principal], operation string, args TabEventsArgs, change tabMembershipChange) (bool, error) {
	if err := requireWritable(ctx, operation); err != nil {
		return false, err
	}
	if len(args.EventIDs) > maxTabEventsPerChange {
		return false, refuseTooManyTabEvents(operation)
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	_, err := runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		if _, err := tx.Tabs.FindUnique(ctx, Tabs.ByID.Value(args.TabID), Tabs.Select(Tabs.ID)); err != nil {
			return err
		}
		if err := tx.LockKeys(ctx, golem.MustLockKey("tab-members", args.TabID.String())); err != nil {
			return err
		}
		recordIDs, err := recordsOfOwnEvents(ctx, tx, operation, args.EventIDs)
		if err != nil {
			return err
		}
		return change(ctx, tx, tabMembership{userID: userID, tabID: args.TabID, recordIDs: recordIDs})
	}, golem.RetryConflicts(tabConflictRetries))
	return err == nil, err
}

func recordsOfOwnEvents(ctx context.Context, tx *CallerTx[Principal], operation string, eventIDs []golem.UUID) ([]golem.UUID, error) {
	if len(eventIDs) == 0 {
		return nil, nil
	}
	owned, err := tx.Events.Count(ctx, Events.Where(Events.ID.In(eventIDs...)))
	if err != nil {
		return nil, err
	}
	asked := make(map[golem.UUID]struct{}, len(eventIDs))
	for _, id := range eventIDs {
		asked[id] = struct{}{}
	}
	if owned != int64(len(asked)) {
		return nil, refuseUnknownTabEvents(operation)
	}
	rows, err := tx.Records.FindMany(ctx, Records.Where(Records.EventID.In(eventIDs...)), Records.Select(Records.ID))
	if err != nil {
		return nil, err
	}
	return rowIDs(rows, Records.ID), nil
}

func addTabMembers(ctx context.Context, tx *CallerTx[Principal], membership tabMembership) error {
	if len(membership.recordIDs) == 0 {
		return nil
	}
	rows, err := tx.TabMembers.FindMany(ctx,
		TabMembers.Where(TabMembers.TabID.Eq(membership.tabID).And(TabMembers.RecordID.In(membership.recordIDs...))),
		TabMembers.Select(TabMembers.RecordID))
	if err != nil {
		return err
	}
	present := rowIDs(rows, TabMembers.RecordID)
	for _, recordID := range membership.recordIDs {
		if slices.Contains(present, recordID) {
			continue
		}
		if _, err := tx.TabMembers.Create(ctx, TabMembers.Create(
			TabMembers.UserID.Create(membership.userID),
			TabMembers.TabID.Create(membership.tabID),
			TabMembers.RecordID.Create(recordID),
		)); err != nil {
			return err
		}
	}
	return nil
}

func removeTabMembers(ctx context.Context, tx *CallerTx[Principal], membership tabMembership) error {
	if len(membership.recordIDs) == 0 {
		return nil
	}
	_, err := tx.TabMembers.DeleteMany(ctx, TabMembers.TabID.Eq(membership.tabID).And(TabMembers.RecordID.In(membership.recordIDs...)))
	return err
}
