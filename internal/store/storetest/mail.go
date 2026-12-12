package storetest

import (
	"context"
	"testing"

	"github.com/eleven-am/nabu/internal/notify/smtpfake"
	"github.com/eleven-am/nabu/internal/store"
)

const MailFromAddress = "nabu@example.test"

func (e *Env) ConfigureMail(t *testing.T, admin TestUser, server *smtpfake.Server) {
	t.Helper()
	_, err := store.Mutate(context.Background(), e.Caller(t, admin, store.ScopeReadWrite), store.UpdateMailSettings, store.UpdateMailSettingsArgs{
		Host:        server.Host(),
		Port:        int32(server.Port()),
		FromAddress: MailFromAddress,
		Security:    store.MailSecurityNone,
	})
	if err != nil {
		t.Fatalf("configure mail: %v", err)
	}
}
