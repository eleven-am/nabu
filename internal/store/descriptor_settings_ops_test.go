package store_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

func descriptorSettingsAfterSaving(t *testing.T, descriptor *fakeDescriptor, key string) store.DescriptorSettingsView {
	t.Helper()
	f := newPayeeFixture(t, descriptor)
	admin := f.env.AddUser(t, "root", store.RoleAdmin)
	ctx := context.Background()
	if _, err := store.Mutate(ctx, f.env.Caller(t, admin, store.ScopeReadWrite), store.UpdateDescriptorSettings, store.UpdateDescriptorSettingsArgs{APIKey: golem.InputValueOf(key)}); err != nil {
		t.Fatalf("save key: %v", err)
	}
	view, err := store.Query(ctx, f.env.Caller(t, admin, store.ScopeRead), store.ViewDescriptorSettings, store.DescriptorSettingsArgs{})
	if err != nil {
		t.Fatalf("view settings: %v", err)
	}
	return view
}

func TestDescriptorSettingsReportTheHealthOfTheSavedKey(t *testing.T) {
	t.Run("a key DescriptorAPI accepts is healthy", func(t *testing.T) {
		view := descriptorSettingsAfterSaving(t, newFakeDescriptor(t, nil), descriptorAPIKey)
		if !view.Configured || view.Health == nil || *view.Health != store.DescriptorHealthy || view.RemainingLookups == nil {
			t.Fatalf("view = %+v, want configured, ok and with remaining lookups", view)
		}
	})

	t.Run("a key DescriptorAPI refuses is reported as rejected", func(t *testing.T) {
		view := descriptorSettingsAfterSaving(t, newFakeDescriptor(t, nil), "sk_wrong_key")
		if !view.Configured || view.Health == nil || *view.Health != store.DescriptorKeyRejected || view.RemainingLookups != nil {
			t.Fatalf("view = %+v, want configured with a rejected key and no remaining lookups", view)
		}
	})

	t.Run("an unanswered usage check is reported as unreachable", func(t *testing.T) {
		descriptor := newFakeDescriptor(t, nil)
		descriptor.config.BaseURL = "http://127.0.0.1:1"
		view := descriptorSettingsAfterSaving(t, descriptor, descriptorAPIKey)
		if !view.Configured || view.Health == nil || *view.Health != store.DescriptorUnreachable || view.RemainingLookups != nil {
			t.Fatalf("view = %+v, want configured and unreachable", view)
		}
	})

	t.Run("a usage check that hangs is reported as unreachable long before the client timeout", func(t *testing.T) {
		answer := make(chan struct{})
		hanging := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
			select {
			case <-answer:
			case <-request.Context().Done():
			}
		}))
		t.Cleanup(hanging.Close)
		t.Cleanup(func() { close(answer) })
		descriptor := newFakeDescriptor(t, nil)
		descriptor.config.BaseURL = hanging.URL
		descriptor.config.Timeout = 30 * time.Second
		started := time.Now()
		view := descriptorSettingsAfterSaving(t, descriptor, descriptorAPIKey)
		if elapsed := time.Since(started); elapsed > 15*time.Second {
			t.Fatalf("saving and reading the settings took %s, want the health check cut short", elapsed)
		}
		if !view.Configured || view.Health == nil || *view.Health != store.DescriptorUnreachable || view.RemainingLookups != nil {
			t.Fatalf("view = %+v, want configured and unreachable", view)
		}
	})

	t.Run("no key has no health", func(t *testing.T) {
		f := newPayeeFixture(t, newFakeDescriptor(t, nil))
		admin := f.env.AddUser(t, "root", store.RoleAdmin)
		view, err := store.Query(context.Background(), f.env.Caller(t, admin, store.ScopeRead), store.ViewDescriptorSettings, store.DescriptorSettingsArgs{})
		if err != nil || view.Configured || view.Health != nil {
			t.Fatalf("view = %+v, %v; want unconfigured without health", view, err)
		}
	})
}
