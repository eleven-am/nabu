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

// SetBankingCredentials stores or replaces the application's banking
// credentials, which every user's bank connections share. Only an administrator
// using a browser session may call it. It validates the app ID (1 to 100
// characters) and that the private key is PEM, seals the key and upserts the
// single credential row, returning it without the key. It refuses with
// INVALID_APP_ID or INVALID_PRIVATE_KEY.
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

// validatedAppID trims the app ID and refuses with INVALID_APP_ID unless it is 1
// to 100 characters.
func validatedAppID(raw string) (string, error) {
	appID := strings.TrimSpace(raw)
	if appID == "" || len(appID) > maxAppIDLength {
		return "", refuseInvalidAppID(nil)
	}
	return appID, nil
}

// validatedPrivateKeyPEM returns the key bytes when they parse as a private key,
// refusing with INVALID_PRIVATE_KEY otherwise.
func validatedPrivateKeyPEM(raw string) ([]byte, error) {
	privateKeyPEM := []byte(raw)
	if _, err := enablebanking.ParsePrivateKey(privateKeyPEM); err != nil {
		return nil, refuseInvalidPrivateKey(err)
	}
	return privateKeyPEM, nil
}
