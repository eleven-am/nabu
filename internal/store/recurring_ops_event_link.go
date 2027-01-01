package store

import (
	"context"
	"slices"

	"github.com/eleven-am/golem/go/golem"
)

// EventRecurringLink identifies the recurring charge that owns a transaction.
type EventRecurringLink struct {
	// ID is the recurring series identifier.
	ID golem.UUID
	// Name is the series display name.
	Name string
	// Frequency is the tracked recurrence.
	Frequency RecurringFrequency
}

// LoadEventRecurringLinks batches the series lookup for already authorised event IDs.
func LoadEventRecurringLinks(ctx context.Context, eventIDs []golem.UUID, _ EventFieldArgs) (map[golem.UUID]*EventRecurringLink, error) {
	system, err := boundSystem()
	if err != nil {
		return nil, err
	}
	holding, err := seriesHoldingEvents(ctx, system.Events, system.RecurringSerieses, eventIDs)
	if err != nil {
		return nil, err
	}
	links := make(map[golem.UUID]*EventRecurringLink, len(eventIDs))
	for _, id := range eventIDs {
		links[id] = nil
	}
	if len(holding) == 0 {
		return links, nil
	}
	seriesIDs := make([]golem.UUID, 0, len(holding))
	for _, id := range holding {
		if !slices.Contains(seriesIDs, id) {
			seriesIDs = append(seriesIDs, id)
		}
	}
	names, err := LoadRecurringSeriesNames(ctx, seriesIDs, RecurringSeriesFieldArgs{})
	if err != nil {
		return nil, err
	}
	rows, err := system.RecurringSerieses.FindMany(ctx,
		RecurringSerieses.Where(RecurringSerieses.ID.In(seriesIDs...)),
		RecurringSerieses.Select(RecurringSerieses.ID, RecurringSerieses.Frequency))
	if err != nil {
		return nil, err
	}
	bySeries := make(map[golem.UUID]*EventRecurringLink, len(rows))
	for _, row := range rows {
		fields := &rowFields[RecurringSeries]{row: row}
		id, frequency := required(fields, RecurringSerieses.ID), required(fields, RecurringSerieses.Frequency)
		if fields.err != nil {
			return nil, fields.err
		}
		bySeries[id] = &EventRecurringLink{ID: id, Name: names[id], Frequency: frequency}
	}
	for eventID, seriesID := range holding {
		links[eventID] = bySeries[seriesID]
	}
	return links, nil
}
