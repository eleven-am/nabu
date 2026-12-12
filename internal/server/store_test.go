package server

import (
	"context"
	"testing"

	"github.com/eleven-am/nabu/internal/server/servertest"
)

func TestOpenStoreReleasesEverythingSoItCanBeOpenedAgain(t *testing.T) {
	cfg := loadConfig(t, servertest.NewEnvironment(t, "http://bank.test"))
	log := newLogger(&servertest.LogBuffer{})

	for round := range 2 {
		opened, err := OpenStore(context.Background(), cfg, log)
		if err != nil {
			t.Fatalf("round %d: open store: %v", round+1, err)
		}
		if err := opened.Close(); err != nil {
			t.Fatalf("round %d: close store: %v", round+1, err)
		}
	}
}
