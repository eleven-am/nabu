package store

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"

	"github.com/eleven-am/nabu/internal/descriptorapi"
	"github.com/eleven-am/nabu/internal/logodev"
)

const (
	descriptorRecheckDelay   = 90 * 24 * time.Hour
	descriptorRequestSize    = 20
	descriptorRequestsPerRun = 5
)

// identifyWithDescriptor asks the descriptor provider to identify the user's business payees whose
// statement text can be looked up. It does nothing when the provider has no key configured or nothing
// is due. It saves each batch's outcomes before issuing the next request, up to
// descriptorRequestsPerRun batches with up to descriptorRequestSize payees each.
// It stops on an error or partial submission. The pending flag is set when due
// payees remain after every allowed batch completed with a full submission.
func identifyWithDescriptor(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID, payees businessPayees) (providerRun, error) {
	client, configured, err := openDescriptorClient(ctx, system, deps)
	if err != nil || !configured {
		return providerRun{}, err
	}
	now := deps.Now()
	due, err := descriptorDuePayees(ctx, system, userID, payees, now)
	if err != nil || len(due) == 0 {
		return providerRun{}, err
	}
	var run providerRun
	for range descriptorRequestsPerRun {
		if len(due) == 0 {
			return run, nil
		}
		request := due[:min(len(due), descriptorRequestSize)]
		answered, err := askDescriptor(ctx, system, client, userID, request, now)
		run.identified = run.identified || answered > 0
		if err != nil || answered < len(request) {
			return run, err
		}
		due = due[len(request):]
	}
	run.pending = len(due) > 0
	return run, nil
}

// askDescriptor sends one request for payees, with each statement text and the country of its account,
// and saves the outcomes of the payees the provider took. When the request fails, the payees it may
// have charged for are marked as checked and the failure is returned. It returns the number of payees
// the provider took.
func askDescriptor(ctx context.Context, system System[Principal], client *descriptorapi.Client, userID golem.UUID, payees businessPayees, now time.Time) (int, error) {
	lookups, err := descriptorLookups(ctx, system, userID, payees)
	if err != nil {
		return 0, err
	}
	answered, err := client.Enrich(ctx, lookups)
	if err != nil {
		return 0, errors.Join(classifyDescriptorError(err), markPossiblyCharged(ctx, system, userID, payees[:answered.Submitted], now))
	}
	if answered.Submitted == 0 {
		return 0, nil
	}
	return answered.Submitted, saveDescriptorOutcomes(ctx, system, userID, payees[:answered.Submitted], answered.Results, now)
}

// markPossiblyCharged records that the payees named by the bank were checked, with no answer, after a
// failed request, so they wait out the recheck delay rather than being asked again at once.
func markPossiblyCharged(ctx context.Context, system System[Principal], userID golem.UUID, payees businessPayees, now time.Time) error {
	namedByBank := slices.DeleteFunc(slices.Clone(payees), func(payee businessPayee) bool {
		return payee.identity.nameSource == PayeeNamedByDescriptor
	})
	if len(namedByBank) == 0 {
		return nil
	}
	return saveDescriptorOutcomes(ctx, system, userID, namedByBank, nil, now)
}

// descriptorDuePayees returns the payees that have an identity, whose statement text can be looked up
// and that are waiting for an answer.
func descriptorDuePayees(ctx context.Context, system System[Principal], userID golem.UUID, payees businessPayees, now time.Time) (businessPayees, error) {
	identified, err := payees.identified(ctx, system, userID)
	if err != nil {
		return nil, err
	}
	var due businessPayees
	for _, payee := range identified {
		if payee.describable && payee.awaitsDescriptor(now) {
			due = append(due, payee)
		}
	}
	return due, nil
}

// awaitsDescriptor reports whether the payee should be sent to the provider at now. A payee never
// checked is. One whose name was not chosen by the bank is not. Otherwise it is when its stored claim
// still holds for the bank's name and statement text, or when 90 days have passed since its last
// check.
func (payee businessPayee) awaitsDescriptor(now time.Time) bool {
	identity := payee.identity
	switch {
	case !identity.descriptorCheckedAt.Valid:
		return true
	case identity.nameSource != PayeeNamedByBank:
		return false
	}
	return identity.storedClaim().holds(payee.bankName, payee.descriptor) || checkDue(identity.descriptorCheckedAt, now, descriptorRecheckDelay)
}

// descriptorLookups builds the provider's lookups for payees: each statement text with the country of
// the payee's account.
func descriptorLookups(ctx context.Context, system System[Principal], userID golem.UUID, payees businessPayees) ([]descriptorapi.Lookup, error) {
	accountIDs := make([]golem.UUID, len(payees))
	for i, payee := range payees {
		accountIDs[i] = payee.accountID
	}
	countries, err := accountCountries(ctx, system, userID, accountIDs)
	if err != nil {
		return nil, err
	}
	lookups := make([]descriptorapi.Lookup, len(payees))
	for i, payee := range payees {
		lookups[i] = descriptorapi.Lookup{Descriptor: payee.descriptor, Country: countries[payee.accountID]}
	}
	return lookups, nil
}

// saveDescriptorOutcomes saves the provider's results for payees in one transaction retried on payee
// conflicts. Results are matched to payees by position, and a payee beyond the results gets an empty
// one.
func saveDescriptorOutcomes(ctx context.Context, system System[Principal], userID golem.UUID, payees businessPayees, results []descriptorapi.Result, now time.Time) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		for i, payee := range payees {
			var result descriptorapi.Result
			if i < len(results) {
				result = results[i]
			}
			if err := saveDescriptorOutcome(ctx, tx, userID, payee, result, now); err != nil {
				return err
			}
		}
		return nil
	}, golem.RetryConflicts(payeeConflictRetries))
}

// saveDescriptorOutcome records the provider's result for one payee. It sets the check time and the
// stored answer; an empty answer for a payee named by the bank clears what was stored.
// When the claim is accepted the payee takes the provider's name and category fields, and the
// provider's website unless the user entered one. When it is not, a payee already named by the
// provider is left as it is if the provider gave no answer, and otherwise reverts to the bank's name.
func saveDescriptorOutcome(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, payee businessPayee, result descriptorapi.Result, now time.Time) error {
	identity := PayeeIdentities.UserID_PayeeKey.Value(userID, payee.key)
	answer := descriptorAnswer(result)
	if unanswered(result) && payee.identity.nameSource == PayeeNamedByBank {
		answer = forgottenDescriptorAnswer()
	}
	changes := append([]golem.UpdateValue[PayeeIdentity]{PayeeIdentities.DescriptorCheckedAt.Set(now)}, answer...)
	match, accepted := acceptDescriptorResult(result, payee.bankName, payee.descriptor)
	if accepted {
		changes = append(changes, PayeeIdentities.DisplayName.Set(match.name), PayeeIdentities.NameSource.Set(PayeeNamedByDescriptor),
			nullableText(PayeeIdentities.DescriptorCategory, match.category), nullableText(PayeeIdentities.DescriptorSubcategory, match.subcategory),
			nullableText(PayeeIdentities.DescriptorMerchantCategoryCode, match.mcc))
	}
	if _, err := tx.PayeeIdentities.Update(ctx, identity, PayeeIdentities.Update(changes[0], changes[1:]...)); err != nil {
		return err
	}
	if !accepted && unanswered(result) && payee.identity.nameSource == PayeeNamedByDescriptor {
		return nil
	}
	if !accepted {
		return revertToBankName(ctx, tx, userID, payee.key, payee.bankName)
	}
	if match.domain == "" {
		return nil
	}
	_, err := tx.PayeeIdentities.UpdateMany(ctx,
		ownPayee(userID, payee.key).And(PayeeIdentities.DomainSource.Ne(PayeeDomainUser)),
		PayeeIdentities.UpdateMany(PayeeIdentities.Domain.Set(match.domain), PayeeIdentities.DomainSource.Set(PayeeDomainDescriptor)),
	)
	return err
}

// revertToBankName makes the payee show the bank's name again: the display name and its source are
// reset, the provider's category fields are cleared and a website found by the descriptor is
// forgotten.
func revertToBankName(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, key, bankName string) error {
	_, err := tx.PayeeIdentities.UpdateMany(ctx, ownPayee(userID, key), PayeeIdentities.UpdateMany(
		PayeeIdentities.DisplayName.Set(bankName), PayeeIdentities.NameSource.Set(PayeeNamedByBank),
		PayeeIdentities.DescriptorCategory.Null(), PayeeIdentities.DescriptorSubcategory.Null(), PayeeIdentities.DescriptorMerchantCategoryCode.Null(),
	))
	if err != nil {
		return err
	}
	_, err = forgetWebsites(ctx, tx, ownPayee(userID, key), PayeeDomainDescriptor)
	return err
}

// forgetWebsites clears the website of the payees matching the predicate whose website came from one
// of sources, and returns how many it cleared.
func forgetWebsites(ctx context.Context, tx *SystemTx[Principal], payees golem.Predicate[PayeeIdentity], sources ...PayeeDomainSource) (int64, error) {
	return tx.PayeeIdentities.UpdateMany(ctx, payees.And(PayeeIdentities.DomainSource.In(sources...)),
		PayeeIdentities.UpdateMany(PayeeIdentities.Domain.Set(""), PayeeIdentities.DomainSource.Set(PayeeDomainNone)))
}

// ownPayee matches the payee key of the user, compared with the default comparison.
func ownPayee(userID golem.UUID, key string) golem.Predicate[PayeeIdentity] {
	return PayeeIdentities.UserID.Eq(userID).And(PayeeIdentities.PayeeKey.Compare(golem.DefaultComparison()).Eq(key))
}

// providerKeyRejected reports whether a provider refused the API key: an unauthorised or forbidden
// answer from the descriptor provider or a rejected key from the logo provider.
func providerKeyRejected(err error) bool {
	var descriptorFailure *descriptorapi.HTTPError
	if errors.As(err, &descriptorFailure) {
		return descriptorFailure.Status == http.StatusUnauthorized || descriptorFailure.Status == http.StatusForbidden
	}
	var logoFailure *logodev.APIError
	return errors.As(err, &logoFailure) && logoFailure.KeyRejected()
}

// classifyDescriptorError makes a client error from the descriptor provider terminal, so it is not
// retried, except for too many requests and a request timeout. Any other error is returned unchanged.
func classifyDescriptorError(err error) error {
	var failure *descriptorapi.HTTPError
	if errors.As(err, &failure) && failure.Status >= 400 && failure.Status < 500 && failure.Status != http.StatusTooManyRequests && failure.Status != http.StatusRequestTimeout {
		return queue.Terminal(err)
	}
	return err
}

// openDescriptorClient builds the descriptor client from the key sealed in the descriptor settings. It
// returns no client and false when there are no settings or no key is configured.
func openDescriptorClient(ctx context.Context, system System[Principal], deps Dependencies) (*descriptorapi.Client, bool, error) {
	row, found, err := system.DescriptorSettingses.FindFirst(ctx, DescriptorSettingses.Select(DescriptorSettingses.SealedAPIKey))
	if err != nil || !found {
		return nil, false, err
	}
	sealed, ok := golem.Value(row, DescriptorSettingses.SealedAPIKey).Get()
	if !ok {
		return nil, false, errIncompleteRow
	}
	key, configured, err := openSettingsKey(deps, sealed, descriptorKeyOwner)
	if err != nil || !configured {
		return nil, false, err
	}
	return descriptorapi.New(deps.Descriptor, key), true, nil
}

// accountCountries returns the country of the bank connection of each of the user's accounts, indexed
// by account ID. It returns nothing when there are no accounts.
func accountCountries(ctx context.Context, system System[Principal], userID golem.UUID, accountIDs []golem.UUID) (map[golem.UUID]string, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	accounts, err := system.Accounts.FindMany(ctx,
		Accounts.Where(Accounts.UserID.Eq(userID).And(Accounts.ID.In(accountIDs...))),
		Accounts.Select(Accounts.ID, Accounts.BankSessionID),
	)
	if err != nil {
		return nil, err
	}
	sessionByAccount := make(map[golem.UUID]golem.UUID, len(accounts))
	sessionIDs := make([]golem.UUID, 0, len(accounts))
	for _, account := range accounts {
		id, hasID := golem.Value(account, Accounts.ID).Get()
		sessionID, hasSession := golem.Value(account, Accounts.BankSessionID).Get()
		if !hasID || !hasSession {
			return nil, errIncompleteRow
		}
		sessionByAccount[id] = sessionID
		sessionIDs = append(sessionIDs, sessionID)
	}
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	sessions, err := system.BankSessions.FindMany(ctx,
		BankSessions.Where(BankSessions.UserID.Eq(userID).And(BankSessions.ID.In(sessionIDs...))),
		BankSessions.Select(BankSessions.ID, BankSessions.AspspCountry),
	)
	if err != nil {
		return nil, err
	}
	countryBySession := make(map[golem.UUID]string, len(sessions))
	for _, session := range sessions {
		id, hasID := golem.Value(session, BankSessions.ID).Get()
		country, hasCountry := golem.Value(session, BankSessions.AspspCountry).Get()
		if !hasID || !hasCountry {
			return nil, errIncompleteRow
		}
		countryBySession[id] = country
	}
	countries := make(map[golem.UUID]string, len(sessionByAccount))
	for accountID, sessionID := range sessionByAccount {
		countries[accountID] = countryBySession[sessionID]
	}
	return countries, nil
}

// unanswered reports whether the provider returned neither a descriptor nor an error for a lookup.
func unanswered(result descriptorapi.Result) bool {
	return result.Descriptor == "" && result.Error == nil
}

// descriptorAnswer returns the updates that store the provider's answer for a payee: normalised text,
// kind, processor, verification, confidence, merchant name and website. It returns nothing for an
// unanswered lookup.
func descriptorAnswer(result descriptorapi.Result) []golem.UpdateValue[PayeeIdentity] {
	if unanswered(result) {
		return nil
	}
	answer := []golem.UpdateValue[PayeeIdentity]{
		nullableText(PayeeIdentities.DescriptorNormalized, result.Normalized),
		nullableText(PayeeIdentities.DescriptorKind, result.Kind),
		nullableText(PayeeIdentities.DescriptorProcessor, safeProviderName(result.Processor)),
		PayeeIdentities.DescriptorVerified.Set(verifiedMerchant(result)),
	}
	if confidence := storedConfidence(result.Confidence); confidence.Valid {
		answer = append(answer, PayeeIdentities.DescriptorConfidence.Set(confidence.Value))
	} else {
		answer = append(answer, PayeeIdentities.DescriptorConfidence.Null())
	}
	var merchant descriptorapi.Merchant
	if result.Merchant != nil {
		merchant = *result.Merchant
	}
	return append(answer, nullableText(PayeeIdentities.DescriptorName, merchant.Name), nullableText(PayeeIdentities.DescriptorWebsite, merchant.Website))
}

// forgottenDescriptorAnswer returns the updates that clear the stored provider answer.
func forgottenDescriptorAnswer() []golem.UpdateValue[PayeeIdentity] {
	return []golem.UpdateValue[PayeeIdentity]{
		PayeeIdentities.DescriptorNormalized.Null(), PayeeIdentities.DescriptorKind.Null(), PayeeIdentities.DescriptorProcessor.Null(),
		PayeeIdentities.DescriptorVerified.Null(), PayeeIdentities.DescriptorConfidence.Null(),
		PayeeIdentities.DescriptorName.Null(), PayeeIdentities.DescriptorWebsite.Null(),
	}
}

// nullableTextField is a text field that can be set or cleared.
type nullableTextField interface {
	Set(string) golem.UpdateManyValue[PayeeIdentity]
	Null() golem.UpdateManyValue[PayeeIdentity]
}

// nullableText returns the update that sets the field to value, or clears it when value is empty.
func nullableText(field nullableTextField, value string) golem.UpdateValue[PayeeIdentity] {
	if value == "" {
		return field.Null()
	}
	return field.Set(value)
}
