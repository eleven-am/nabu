package store

import (
	"context"

	"github.com/eleven-am/golem/go/golem"
)

func alertSeriesIDs(ctx context.Context, alertIDs []golem.UUID) (map[golem.UUID]golem.UUID, error) {
	seriesOf := make(map[golem.UUID]golem.UUID, len(alertIDs))
	if len(alertIDs) == 0 {
		return seriesOf, nil
	}
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	rows, err := system.Alerts.FindMany(ctx, Alerts.Where(Alerts.ID.In(alertIDs...)), Alerts.Select(Alerts.ID, Alerts.SeriesID))
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id, hasID := golem.Value(row, Alerts.ID).Get()
		seriesID, hasSeries := golem.Value(row, Alerts.SeriesID).Get()
		if !hasID {
			return nil, errIncompleteRow
		}
		if hasSeries {
			seriesOf[id] = seriesID
		}
	}
	return seriesOf, nil
}

func seriesIDsOf(seriesOf map[golem.UUID]golem.UUID) []golem.UUID {
	ids := make([]golem.UUID, 0, len(seriesOf))
	for _, seriesID := range seriesOf {
		ids = append(ids, seriesID)
	}
	return ids
}

// LoadAlertNames is the batch loader for an alert's display name: for each alert ID it
// returns the name of the recurring series the alert is about, or an empty string for an
// alert without a series, such as an invite-locked alert. It reads as the System and
// returns ErrSystemNotBound when no system is bound. The args are unused.
func LoadAlertNames(ctx context.Context, alertIDs []golem.UUID, _ RecurringSeriesFieldArgs) (map[golem.UUID]string, error) {
	seriesOf, err := alertSeriesIDs(ctx, alertIDs)
	if err != nil {
		return nil, err
	}
	names, err := LoadRecurringSeriesNames(ctx, seriesIDsOf(seriesOf), RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	byAlert := make(map[golem.UUID]string, len(alertIDs))
	for _, alertID := range alertIDs {
		byAlert[alertID] = names[seriesOf[alertID]]
	}
	return byAlert, nil
}

// LoadAlertLogos is the batch loader for an alert's merchant logo: for each alert ID it
// returns the logo of the recurring series the alert is about, or nil when the alert has
// none. It reads as the System and returns ErrSystemNotBound when no system is bound.
func LoadAlertLogos(ctx context.Context, alertIDs []golem.UUID, args LogoFieldArgs) (map[golem.UUID]*MerchantLogoRef, error) {
	seriesOf, err := alertSeriesIDs(ctx, alertIDs)
	if err != nil {
		return nil, err
	}
	logos, err := LoadRecurringSeriesLogos(ctx, seriesIDsOf(seriesOf), args)
	if err != nil {
		return nil, err
	}
	byAlert := make(map[golem.UUID]*MerchantLogoRef, len(alertIDs))
	for _, alertID := range alertIDs {
		byAlert[alertID] = logos[seriesOf[alertID]]
	}
	return byAlert, nil
}
