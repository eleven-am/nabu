package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	// viewerZoneHeader and viewerZoneParam name the request header and query parameter that carry the viewer's IANA time zone.
	viewerZoneHeader = "X-Nabu-Timezone"
	viewerZoneParam  = "timezone"
)

// liveConnectionParams is the payload of a live (WebSocket) connection initialisation; Timezone is the viewer's zone.
type liveConnectionParams struct {
	Timezone string `json:"timezone"`
}

// withViewerZoneHeader is middleware that records the time zone named in the X-Nabu-Timezone header, if valid, on the request context.
func withViewerZoneHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withViewerZone(r.Context(), r.Header.Get(viewerZoneHeader))))
	})
}

// withViewerZoneParam is middleware that records the time zone named in the timezone query parameter, if valid, on the request context.
func withViewerZoneParam(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withViewerZone(r.Context(), r.URL.Query().Get(viewerZoneParam))))
	})
}

// withLiveConnectionZone records the time zone from a live connection's initialisation payload. A payload that cannot be read is ignored.
func withLiveConnectionZone(ctx context.Context, payload json.RawMessage) (context.Context, error) {
	var params liveConnectionParams
	if err := json.Unmarshal(payload, &params); err != nil {
		return ctx, nil
	}
	return withViewerZone(ctx, params.Timezone), nil
}

// withViewerZone returns ctx with the named viewer zone; an empty, "Local" or unknown name leaves ctx unchanged.
func withViewerZone(ctx context.Context, name string) context.Context {
	if name == "" || name == "Local" {
		return ctx
	}
	zone, ok := viewerZoneNamed(name)
	if !ok {
		return ctx
	}
	return store.WithViewerZone(ctx, zone)
}

// loadedViewerZones caches loaded time zones by name.
var loadedViewerZones sync.Map

// viewerZoneNamed returns the cached time zone with the given name, loading it on first use.
func viewerZoneNamed(name string) (*time.Location, bool) {
	if loaded, ok := loadedViewerZones.Load(name); ok {
		return loaded.(*time.Location), true
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	loaded, _ := loadedViewerZones.LoadOrStore(name, zone)
	return loaded.(*time.Location), true
}
