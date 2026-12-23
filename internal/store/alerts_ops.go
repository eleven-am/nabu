package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/recurring"
)

const (
	priceAlertWindow           = 30 * 24 * time.Hour
	alertListOperation         = "alerts"
	alertListRevision          = "changed-on-desc-id-asc-1"
	markAlertsReadOperation    = "markAlertsRead"
	dismissAlertOperation      = "dismissAlert"
	updatePreferencesOperation = "updateNotificationPreferences"
)

type alertCreator interface {
	Create(ctx context.Context, input AlertCreateInput, projection ...golem.Projection[Alert]) (golem.Row[Alert], error)
}

type alertWriter interface {
	alertCreator
	FindFirst(ctx context.Context, options ...golem.ReadOption[Alert]) (golem.Row[Alert], bool, error)
	UpdateMany(ctx context.Context, where golem.Predicate[Alert], input AlertUpdateManyInput) (int64, error)
}

func raisePriceAlerts(ctx context.Context, tx recurringTx, userID golem.UUID, today golem.Date) error {
	records, err := loadSeriesRecords(ctx, tx.series, RecurringSerieses.UserID.Eq(userID).And(RecurringSerieses.Status.Eq(RecurringActive)))
	if err != nil {
		return err
	}
	for _, record := range records {
		change := record.priceChange
		if !change.Valid || !change.Value.Increased() || dayStart(today).Sub(dayStart(change.Value.ChangedOn)) > priceAlertWindow {
			continue
		}
		if err := raisePriceAlert(ctx, tx.alerts, userID, record, change.Value); err != nil {
			return err
		}
	}
	return nil
}

var alertsNewestFirst = rowKeyset[Alert, golem.Date]{
	operation: alertListOperation,
	leading:   Alerts.ChangedOn,
	id:        Alerts.ID,
	order:     Alerts.OrderBy(Alerts.ChangedOn.Desc(), Alerts.ID.Asc()),
	text:      dateText,
}

// ListAlerts pages through the calling user's alerts that have not been dismissed, newest
// ChangedOn first with ID ascending as the tie-break, using keyset paging over request.
// It reads through the Principal caller only and writes nothing.
func ListAlerts(ctx context.Context, caller *Caller[Principal], request golem.PageRequest[AlertListArgs]) (golem.PageBatch[golem.Row[Alert]], error) {
	return alertsNewestFirst.page(request.State(), int(request.Take()), func(options ...golem.ReadOption[Alert]) ([]golem.Row[Alert], error) {
		return caller.Alerts.FindMany(ctx, append(options,
			Alerts.Where(Alerts.DismissedAt.IsNull()),
			Alerts.Select(Alerts.ID, Alerts.UserID, Alerts.Kind, Alerts.SeriesID, Alerts.FromAmount, Alerts.ToAmount, Alerts.Currency, Alerts.InviteEmail, Alerts.ChangedOn, Alerts.ReadAt),
		)...)
	})
}

// WatchOwnAlerts is the live-query scope for ListAlerts: it limits an actor's subscription
// to alerts owned by that actor. It never fails.
func WatchOwnAlerts(_ context.Context, actor Actor, _ AlertListArgs) (golem.Predicate[Alert], error) {
	return Alerts.UserID.Eq(actor.UserID), nil
}

// AlertUnreadCount returns how many of the calling user's alerts are neither dismissed
// nor read. The error is whatever the count query returns.
func AlertUnreadCount(ctx context.Context, caller *Caller[Principal], _ AlertListArgs) (int32, error) {
	unread, err := caller.Alerts.Count(ctx, Alerts.Where(Alerts.DismissedAt.IsNull().And(Alerts.ReadAt.IsNull())))
	return int32(unread), err
}

// WatchAlertPayeeIdentities is the live-query scope for the payee identities shown on
// alerts; it is the same scope the recurring list uses.
func WatchAlertPayeeIdentities(ctx context.Context, actor Actor, _ AlertListArgs) (golem.Predicate[PayeeIdentity], error) {
	return WatchOwnPayeeIdentities(ctx, actor, RecurringListArgs{})
}

// WatchAlertLogoImages is the live-query scope for the logo images shown on alerts; it is
// the same scope the recurring list uses.
func WatchAlertLogoImages(ctx context.Context, actor Actor, _ AlertListArgs) (golem.Predicate[LogoImage], error) {
	return WatchLogoImages(ctx, actor, RecurringListArgs{})
}

// MarkAlertsRead stamps every unread alert of the calling user with the current time and
// returns true on success. It needs a read_write credential (a not-granted error
// otherwise) and installed store dependencies (ErrDependenciesNotInstalled otherwise).
// Rows written: ReadAt on each unread alert.
func MarkAlertsRead(ctx context.Context, caller *Caller[Principal], _ MarkAlertsReadArgs) (bool, error) {
	if err := requireWritable(ctx, markAlertsReadOperation); err != nil {
		return false, err
	}
	deps, err := installed()
	if err != nil {
		return false, err
	}
	_, err = caller.Alerts.UpdateMany(ctx, Alerts.ReadAt.IsNull(), Alerts.UpdateMany(Alerts.ReadAt.Set(deps.Now())))
	return err == nil, err
}

// DismissAlert hides the alert args.AlertID from the calling user's alert list by stamping
// DismissedAt with the current time, and returns true on success. It needs a read_write
// credential (a not-granted error otherwise) and installed store dependencies
// (ErrDependenciesNotInstalled otherwise). The update fails if the alert is not one the
// caller can see. Rows written: one alert.
func DismissAlert(ctx context.Context, caller *Caller[Principal], args DismissAlertArgs) (bool, error) {
	if err := requireWritable(ctx, dismissAlertOperation); err != nil {
		return false, err
	}
	deps, err := installed()
	if err != nil {
		return false, err
	}
	_, err = caller.Alerts.Update(ctx, Alerts.ByID.Value(args.AlertID), Alerts.Update(Alerts.DismissedAt.Set(deps.Now())), Alerts.Select(Alerts.ID))
	return err == nil, err
}

// ViewNotificationPreferences returns the calling user's notification preferences. A
// user who has never saved preferences gets PriceAlertEmails enabled. It returns
// errIncompleteRow if the stored row lacks the selected column. It writes nothing.
func ViewNotificationPreferences(ctx context.Context, caller *Caller[Principal], _ NotificationPreferencesArgs) (NotificationPreferencesView, error) {
	row, found, err := caller.NotificationPreferences.FindFirst(ctx, NotificationPreferences.Select(NotificationPreferences.PriceAlertEmails))
	if err != nil || !found {
		return NotificationPreferencesView{PriceAlertEmails: true}, err
	}
	emails, ok := golem.Value(row, NotificationPreferences.PriceAlertEmails).Get()
	if !ok {
		return NotificationPreferencesView{}, errIncompleteRow
	}
	return NotificationPreferencesView{PriceAlertEmails: emails}, nil
}

// UpdateNotificationPreferences saves args.PriceAlertEmails as the calling user's
// preference, creating the row on first use, and returns the saved view. It needs a
// read_write credential (a not-granted error otherwise). Rows written: one
// notification preferences row.
func UpdateNotificationPreferences(ctx context.Context, caller *Caller[Principal], args UpdateNotificationPreferencesArgs) (NotificationPreferencesView, error) {
	if err := requireWritable(ctx, updatePreferencesOperation); err != nil {
		return NotificationPreferencesView{}, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	_, err := caller.NotificationPreferences.Upsert(ctx, NotificationPreferences.ByUserID.Value(userID),
		NotificationPreferences.Create(NotificationPreferences.UserID.Create(userID), NotificationPreferences.PriceAlertEmails.Create(args.PriceAlertEmails)),
		NotificationPreferences.Update(NotificationPreferences.PriceAlertEmails.Set(args.PriceAlertEmails)),
		NotificationPreferences.Select(NotificationPreferences.ID))
	return NotificationPreferencesView(args), err
}

type alertDraft struct {
	userID      golem.UUID
	kind        AlertKind
	changedOn   golem.Date
	seriesID    golem.UUID
	change      recurring.PriceChange
	currency    string
	inviteEmail string
}

func priceIncreaseDraft(userID golem.UUID, record seriesRecord, change recurring.PriceChange) alertDraft {
	return alertDraft{userID: userID, kind: AlertPriceIncrease, changedOn: change.ChangedOn, seriesID: record.id, change: change, currency: record.currency}
}

func inviteLockedDraft(userID golem.UUID, inviteEmail string, today golem.Date) alertDraft {
	return alertDraft{userID: userID, kind: AlertInviteLocked, changedOn: today, inviteEmail: inviteEmail}
}

func (d alertDraft) input() AlertCreateInput {
	if d.kind == AlertInviteLocked {
		return Alerts.Create(
			Alerts.UserID.Create(d.userID), Alerts.Kind.Create(d.kind), Alerts.ChangedOn.Create(d.changedOn),
			Alerts.SeriesID.CreateNull(), Alerts.FromAmount.CreateNull(), Alerts.ToAmount.CreateNull(), Alerts.Currency.CreateNull(),
			Alerts.InviteEmail.Create(d.inviteEmail),
		)
	}
	return Alerts.Create(
		Alerts.UserID.Create(d.userID), Alerts.Kind.Create(d.kind), Alerts.ChangedOn.Create(d.changedOn),
		Alerts.SeriesID.Create(d.seriesID), Alerts.FromAmount.Create(d.change.From), Alerts.ToAmount.Create(d.change.To), Alerts.Currency.Create(d.currency),
		Alerts.InviteEmail.CreateNull(),
	)
}

func createAlert(ctx context.Context, alerts alertCreator, draft alertDraft) error {
	_, err := alerts.Create(ctx, draft.input(), Alerts.Select(Alerts.ID))
	return err
}

func raisePriceAlert(ctx context.Context, alerts alertWriter, userID golem.UUID, record seriesRecord, change recurring.PriceChange) error {
	existing, found, err := alerts.FindFirst(ctx,
		Alerts.Where(Alerts.UserID.Eq(userID).And(Alerts.SeriesID.Eq(record.id)).And(Alerts.ChangedOn.Eq(change.ChangedOn))),
		Alerts.Select(Alerts.ID),
	)
	if err != nil {
		return err
	}
	if found {
		id, _ := golem.Value(existing, Alerts.ID).Get()
		_, err = alerts.UpdateMany(ctx, Alerts.ID.Eq(id), Alerts.UpdateMany(Alerts.ToAmount.Set(change.To)))
		return err
	}
	return createAlert(ctx, alerts, priceIncreaseDraft(userID, record, change))
}
