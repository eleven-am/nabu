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
	viewerZoneHeader = "X-Nabu-Timezone"
	viewerZoneParam  = "timezone"
)

type liveConnectionParams struct {
	Timezone string `json:"timezone"`
}

func withViewerZoneHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withViewerZone(r.Context(), r.Header.Get(viewerZoneHeader))))
	})
}

func withViewerZoneParam(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withViewerZone(r.Context(), r.URL.Query().Get(viewerZoneParam))))
	})
}

func withLiveConnectionZone(ctx context.Context, payload json.RawMessage) (context.Context, error) {
	var params liveConnectionParams
	if err := json.Unmarshal(payload, &params); err != nil {
		return ctx, nil
	}
	return withViewerZone(ctx, params.Timezone), nil
}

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

var loadedViewerZones sync.Map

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
