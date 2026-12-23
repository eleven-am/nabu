package store

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type viewerZoneKey struct{}

// WithViewerZone returns a context that makes the viewer's time zone the zone.
func WithViewerZone(ctx context.Context, zone *time.Location) context.Context {
	return context.WithValue(ctx, viewerZoneKey{}, zone)
}

// ViewerZone returns the viewer's time zone from the context, falling back to the
// application zone.
func (d Dependencies) ViewerZone(ctx context.Context) *time.Location {
	if zone, ok := ctx.Value(viewerZoneKey{}).(*time.Location); ok {
		return zone
	}
	return d.Zone
}

// ViewerNow returns the current time in the viewer's zone.
func (d Dependencies) ViewerNow(ctx context.Context) time.Time {
	return d.Now().In(d.ViewerZone(ctx))
}

// ViewerToday returns today's date in the viewer's zone.
func (d Dependencies) ViewerToday(ctx context.Context) (golem.Date, error) {
	return golem.DateFromTime(d.ViewerNow(ctx))
}

// ApplicationNow returns the current time in the application zone.
func (d Dependencies) ApplicationNow() time.Time {
	return d.Now().In(d.Zone)
}

// ApplicationToday returns today's date in the application zone.
func (d Dependencies) ApplicationToday() (golem.Date, error) {
	return d.ApplicationDayOf(d.Now())
}

// ApplicationDayOf returns the date of the instant in the application zone.
func (d Dependencies) ApplicationDayOf(at time.Time) (golem.Date, error) {
	return golem.DateFromTime(at.In(d.Zone))
}

// ApplicationMidnightAfter returns the instant the day after the given one starts
// in the application zone.
func (d Dependencies) ApplicationMidnightAfter(day golem.Date) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, d.Zone)
}

// viewerToday returns today's date in the viewer's zone using the installed
// dependencies, or ErrDependenciesNotInstalled.
func viewerToday(ctx context.Context) (golem.Date, error) {
	deps, err := installed()
	if err != nil {
		return golem.Date{}, err
	}
	return deps.ViewerToday(ctx)
}

// applicationToday returns today's date in the application zone using the
// installed dependencies, or ErrDependenciesNotInstalled.
func applicationToday() (golem.Date, error) {
	deps, err := installed()
	if err != nil {
		return golem.Date{}, err
	}
	return deps.ApplicationToday()
}
