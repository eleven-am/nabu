package store

import (
	"context"
	"strings"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

const (
	setBankingCredentialsOperation = "setBankingCredentials"
	maxAppIDLength                 = 100
)

var (
	bankingCredentialID = golem.NewUUID([16]byte{15: 1})
	bankKeyOwner        = []byte("banking-credential")

	refuseInvalidAppID      = refusal{"INVALID_APP_ID", setBankingCredentialsOperation, "appId", "appId must be 1 to 100 characters"}.err
	refuseInvalidPrivateKey = refusal{"INVALID_PRIVATE_KEY", setBankingCredentialsOperation, "privateKeyPem", "privateKeyPem must be a PEM encoded RSA private key"}.err
)

func SetBankingCredentials(ctx context.Context, caller *Caller[Principal], args SetBankingCredentialsArgs) (golem.Row[BankingCredential], error) {
	if err := requireAdmin(ctx, setBankingCredentialsOperation); err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	if err := requireBrowserSession(ctx, setBankingCredentialsOperation); err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	appID, err := validatedAppID(args.AppID)
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	privateKeyPEM, err := validatedPrivateKeyPEM(args.PrivateKeyPEM)
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	sealed, err := deps.SealBankKey(privateKeyPEM)
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	return caller.BankingCredentials.Upsert(ctx, BankingCredentials.ByID.Value(bankingCredentialID),
		BankingCredentials.Create(
			BankingCredentials.ID.Create(bankingCredentialID),
			BankingCredentials.AppID.Create(appID),
			BankingCredentials.SealedPrivateKey.Create(sealed),
		),
		BankingCredentials.Update(
			BankingCredentials.AppID.Set(appID),
			BankingCredentials.SealedPrivateKey.Set(sealed),
		),
		BankingCredentials.Select(BankingCredentials.ID, BankingCredentials.AppID, BankingCredentials.CreatedAt, BankingCredentials.UpdatedAt),
	)
}

func validatedAppID(raw string) (string, error) {
	appID := strings.TrimSpace(raw)
	if appID == "" || len(appID) > maxAppIDLength {
		return "", refuseInvalidAppID(nil)
	}
	return appID, nil
}

func validatedPrivateKeyPEM(raw string) ([]byte, error) {
	privateKeyPEM := []byte(raw)
	if _, err := enablebanking.ParsePrivateKey(privateKeyPEM); err != nil {
		return nil, refuseInvalidPrivateKey(err)
	}
	return privateKeyPEM, nil
}
