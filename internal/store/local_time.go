package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type viewerZoneKey struct{}

func WithViewerZone(ctx context.Context, zone *time.Location) context.Context {
	return context.WithValue(ctx, viewerZoneKey{}, zone)
}

func (d Dependencies) ViewerZone(ctx context.Context) *time.Location {
	if zone, ok := ctx.Value(viewerZoneKey{}).(*time.Location); ok {
		return zone
	}
	return d.Zone
}

func (d Dependencies) ViewerNow(ctx context.Context) time.Time {
	return d.Now().In(d.ViewerZone(ctx))
}

func (d Dependencies) ViewerToday(ctx context.Context) (golem.Date, error) {
	return golem.DateFromTime(d.ViewerNow(ctx))
}

func (d Dependencies) ApplicationNow() time.Time {
	return d.Now().In(d.Zone)
}

func (d Dependencies) ApplicationToday() (golem.Date, error) {
	return d.ApplicationDayOf(d.Now())
}

func (d Dependencies) ApplicationDayOf(at time.Time) (golem.Date, error) {
	return golem.DateFromTime(at.In(d.Zone))
}

func (d Dependencies) ApplicationMidnightAfter(day golem.Date) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, d.Zone)
}

func viewerToday(ctx context.Context) (golem.Date, error) {
	deps, err := installed()
	if err != nil {
		return golem.Date{}, err
	}
	return deps.ViewerToday(ctx)
}

func applicationToday() (golem.Date, error) {
	deps, err := installed()
	if err != nil {
		return golem.Date{}, err
	}
	return deps.ApplicationToday()
}
