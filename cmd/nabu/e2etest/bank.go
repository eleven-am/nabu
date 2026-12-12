package e2etest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/eleven-am/nabu/internal/enablebanking"
	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
)

const (
	bankAppID    = "dev-app"
	bankPageSize = 50
)

type Bank struct {
	fake   *ebfake.Server
	keyPEM string
}

func NewBank(t testing.TB) *Bank {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate bank key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal bank key: %v", err)
	}
	return &Bank{
		fake:   ebfake.New(t, bankAppID, &key.PublicKey),
		keyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	}
}

func (b *Bank) BaseURL() string {
	return b.fake.Config().BaseURL
}

func (b *Bank) publish(l *ledger) {
	b.fake.SetTransactions(l.accountUID, l.pages()...)
}

func (b *Bank) publishClosingBalance(l *ledger) {
	b.fake.SetBalances(l.accountUID, enablebanking.BalanceEntry{
		BalanceType:   closingBalanceType,
		BalanceAmount: enablebanking.Amount{Amount: l.closing().String(), Currency: l.currency},
	})
}
