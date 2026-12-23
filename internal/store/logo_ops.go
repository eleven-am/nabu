package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"unicode/utf8"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/ledger"
	"github.com/eleven-am/nabu/internal/merchants"
)

const (
	LogoPathPrefix = "/v1/logo/"

	bankLogoOperation                 = "bankLogo"
	setMerchantWebsiteOperation       = "setMerchantWebsite"
	updateLogoSettingsOperation       = "updateLogoSettings"
	logoSettingsQueryOperation        = "logoSettings"
	logoSettingsID              int32 = 1
	maxMerchantKeyLength              = 255
)

var (
	ErrBankCatalogueUnavailable = errors.New("bank catalogue is unavailable")

	logoKeyOwner = []byte("logo-settings")

	refuseInvalidDomain     = refusal{"INVALID_DOMAIN", setMerchantWebsiteOperation, "domain", "domain must be a bare hostname such as example.com"}.err
	refuseInvalidLogoAPIKey = refusal{"INVALID_API_KEY", updateLogoSettingsOperation, "apiKey", "apiKey must be 1 to 200 characters, or null to remove the key"}.err
)

func LogoPath(domain string) string {
	return LogoPathPrefix + url.PathEscape(domain)
}

type LogoContent struct {
	Bytes       []byte
	ContentType string
	ETag        string
}

func FindLogoContent(ctx context.Context, caller *Caller[Principal], domain string) (LogoContent, bool, error) {
	domain, err := merchants.NormalizeDomain(domain)
	if err != nil {
		return LogoContent{}, false, nil
	}
	row, found, err := caller.LogoImages.FindFirst(ctx,
		LogoImages.Where(LogoImages.Domain.Compare(golem.DefaultComparison()).Eq(domain).And(LogoImages.Status.Eq(LogoFound))),
		LogoImages.Select(LogoImages.Image, LogoImages.ContentType, LogoImages.ETag),
	)
	if err != nil || !found {
		return LogoContent{}, false, err
	}
	image, imageOK := golem.Value(row, LogoImages.Image).Get()
	contentType, typeOK := golem.Value(row, LogoImages.ContentType).Get()
	etag, etagOK := golem.Value(row, LogoImages.ETag).Get()
	if !imageOK || !typeOK || !etagOK {
		return LogoContent{}, false, errIncompleteRow
	}
	return LogoContent{Bytes: image, ContentType: contentType, ETag: etag}, true, nil
}

type BankLogoEntry struct {
	Name    string
	LogoURL string
}

func BankLogoEntries(ctx context.Context, country string) ([]BankLogoEntry, error) {
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	country, err = validatedCountry(bankLogoOperation, country)
	if err != nil {
		return nil, err
	}
	client, err := callerBankCatalogueClient(ctx, deps, bankLogoOperation)
	if err != nil {
		return nil, err
	}
	entries, err := deps.BankLists.ASPSPs(ctx, client, country, deps.Now())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBankCatalogueUnavailable, err)
	}
	logos := make([]BankLogoEntry, len(entries))
	for i, entry := range entries {
		logos[i] = BankLogoEntry{Name: entry.Name, LogoURL: entry.Logo}
	}
	return logos, nil
}

func SetMerchantWebsite(ctx context.Context, caller *Caller[Principal], args SetMerchantWebsiteArgs) (bool, error) {
	if err := requireWritable(ctx, setMerchantWebsiteOperation); err != nil {
		return false, err
	}
	deps, err := installed()
	if err != nil {
		return false, err
	}
	payeeKey, err := validatedMerchantKey(setMerchantWebsiteOperation, args.MerchantKey)
	if err != nil {
		return false, err
	}
	domain, err := websiteDomain(args.Domain)
	if err != nil {
		return false, err
	}
	userID := golem.ActorFrom[Actor](ctx).UserID
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		if err := writePayeeWebsite(ctx, tx, userID, payeeKey, domain); err != nil {
			return err
		}
		return enqueuePayeeIdentification(ctx, tx, deps, userID)
	}, golem.RetryConflicts(payeeConflictRetries))
	if err != nil {
		return false, err
	}
	system, err := boundSystem()
	if err != nil {
		return false, err
	}
	_, err = mergePayeesAndRegroup(ctx, system, userID, leavePayeeKeyChanges)
	reportCommittedRecountFailure(ctx, deps, setMerchantWebsiteOperation, userID, err)
	return true, nil
}

func validatedMerchantKey(operation, raw string) (string, error) {
	key := ledger.NameKey(raw)
	if key == "" || utf8.RuneCountInString(key) > maxMerchantKeyLength {
		return "", refusal{"INVALID_MERCHANT_KEY", operation, "merchantKey", "merchantKey must name a merchant"}.err(nil)
	}
	return key, nil
}

func websiteDomain(input golem.InputValue[string]) (string, error) {
	raw, present := input.Get()
	if !present {
		return "", nil
	}
	domain, err := merchants.NormalizeDomain(raw)
	if err != nil {
		return "", refuseInvalidDomain(err)
	}
	return domain, nil
}

func writePayeeWebsite(ctx context.Context, tx *CallerTx[Principal], userID golem.UUID, payeeKey, domain string) error {
	if domain == "" {
		_, err := tx.PayeeIdentities.UpdateMany(ctx, ownPayee(userID, payeeKey), PayeeIdentities.UpdateMany(
			PayeeIdentities.Domain.Set(""), PayeeIdentities.DomainSource.Set(PayeeDomainNone), PayeeIdentities.SearchCheckedAt.Null(),
		))
		return err
	}
	_, err := tx.PayeeIdentities.Upsert(ctx, PayeeIdentities.UserID_PayeeKey.Value(userID, payeeKey),
		PayeeIdentities.Create(
			PayeeIdentities.UserID.Create(userID),
			PayeeIdentities.PayeeKey.Create(payeeKey),
			PayeeIdentities.DisplayName.Create(payeeKey),
			PayeeIdentities.NameSource.Create(PayeeNamedByBank),
			PayeeIdentities.Domain.Create(domain),
			PayeeIdentities.DomainSource.Create(PayeeDomainUser),
		),
		PayeeIdentities.Update(PayeeIdentities.Domain.Set(domain), PayeeIdentities.DomainSource.Set(PayeeDomainUser)),
	)
	return err
}

func ViewLogoSettings(ctx context.Context, caller *Caller[Principal], _ LogoSettingsArgs) (LogoSettingsView, error) {
	if err := requireAdmin(ctx, logoSettingsQueryOperation); err != nil {
		return LogoSettingsView{}, err
	}
	row, found, err := caller.LogoSettingses.FindFirst(ctx, LogoSettingses.Select(LogoSettingses.SealedAPIKey))
	if err != nil || !found {
		return LogoSettingsView{}, err
	}
	sealed, ok := golem.Value(row, LogoSettingses.SealedAPIKey).Get()
	if !ok {
		return LogoSettingsView{}, errIncompleteRow
	}
	return LogoSettingsView{Configured: len(sealed) > 0}, nil
}

func UpdateLogoSettings(ctx context.Context, caller *Caller[Principal], args UpdateLogoSettingsArgs) (LogoSettingsView, error) {
	if err := requireAdmin(ctx, updateLogoSettingsOperation); err != nil {
		return LogoSettingsView{}, err
	}
	if err := requireBrowserSession(ctx, updateLogoSettingsOperation); err != nil {
		return LogoSettingsView{}, err
	}
	deps, err := installed()
	if err != nil {
		return LogoSettingsView{}, err
	}
	sealed, err := sealedSettingsKey(deps, args.APIKey, logoKeyOwner, refuseInvalidLogoAPIKey)
	if err != nil {
		return LogoSettingsView{}, err
	}
	users, err := usersToIdentifyAfterKeySaved(ctx, sealed)
	if err != nil {
		return LogoSettingsView{}, err
	}
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		_, err := tx.LogoSettingses.Upsert(ctx, LogoSettingses.ByID.Value(logoSettingsID),
			LogoSettingses.Create(LogoSettingses.ID.Create(logoSettingsID), LogoSettingses.SealedAPIKey.Create(sealed)),
			LogoSettingses.Update(LogoSettingses.SealedAPIKey.Set(sealed)),
		)
		if err != nil {
			return err
		}
		return enqueuePayeeIdentifications(ctx, tx, deps, users)
	}, golem.RetryConflicts(payeeConflictRetries))
	if err != nil {
		return LogoSettingsView{}, err
	}
	return LogoSettingsView{Configured: len(sealed) > 0}, nil
}
