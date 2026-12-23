package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/banking"
	"github.com/eleven-am/nabu/internal/enablebanking"
)

const (
	startBankConnectionOperation = "startBankConnection"
	banksOperation               = "banks"
	bankCountriesOperation       = "bankCountries"

	pendingConnectionLifetime = 15 * time.Minute
	bankAccessMonths          = 3
	connectionStateBytes      = 32
	personalPSUType           = "personal"
	maxAspspNameLength        = 255
	purgePageSize             = 500
	connectionConflictRetries = 3
)

var (
	refuseInvalidBank = refusal{"INVALID_BANK", startBankConnectionOperation, "aspspName", "aspspName must be 1 to 255 characters"}.err
)

var (
	// ErrUnknownConnectionState is returned by CompleteConnection when no live
	// pending connection matches the callback state: it never existed, expired or was
	// already used.
	ErrUnknownConnectionState = errors.New("unknown, expired or used connection state")
	// ErrConnectionOfAnotherUser is returned by CompleteConnection when the callback
	// state belongs to a connection another user started.
	ErrConnectionOfAnotherUser = errors.New("the connection was started by another user")
	// ErrAccountKeysCollide is returned by CompleteConnection when two accounts of the
	// bank's session resolve to the same account key, so they cannot be told apart.
	ErrAccountKeysCollide = errors.New("accounts of the bank session share an account key")
	errNoBankCredentials  = errors.New("banking credentials are not configured")
)

// pendingConnection is a bank connection a user started and has not yet
// completed: who started it and which bank it targets.
type pendingConnection struct {
	userID golem.UUID
	bank   Bank
}

// bankLink is a completed bank authorisation ready to be stored: the pending
// connection, the bank's session and its accounts.
type bankLink struct {
	pendingConnection
	session  *enablebanking.SessionResponse
	accounts []linkedAccount
}

// linkedAccount is a bank account of a session with its identity, its account key
// and the older keys the same account used to be stored under.
type linkedAccount struct {
	enablebanking.AccountResponse
	identity       banking.AccountIdentity
	key            string
	supersededKeys []string
}

// StartBankConnection begins linking a bank for the signed-in user. It needs a
// read_write credential and configured banking credentials. It validates the bank
// name and country, records a pending connection that lasts
// pendingConnectionLifetime, then asks the bank service for an authorisation URL
// carrying a fresh random state. It refuses with INVALID_BANK, INVALID_COUNTRY,
// NO_CREDENTIALS, BANK_REJECTED (the service answered 4xx) or
// BANK_CONNECTION_COOLDOWN (the user started one within BankConnectionCooldown).
// When the bank service fails, the pending connection is released again.
func StartBankConnection(ctx context.Context, caller *Caller[Principal], args StartBankConnectionArgs) (BankAuthorization, error) {
	if err := requireWritable(ctx, startBankConnectionOperation); err != nil {
		return BankAuthorization{}, err
	}
	deps, err := installed()
	if err != nil {
		return BankAuthorization{}, err
	}
	bank, err := validatedBank(args)
	if err != nil {
		return BankAuthorization{}, err
	}
	state, err := newConnectionState()
	if err != nil {
		return BankAuthorization{}, err
	}
	client, err := callerBankClient(ctx, deps, startBankConnectionOperation)
	if err != nil {
		return BankAuthorization{}, err
	}
	if err := recordPendingConnection(ctx, caller, deps, state, bank); err != nil {
		return BankAuthorization{}, err
	}
	authorization, err := client.StartAuth(ctx, enablebanking.AuthRequest{
		Access:     enablebanking.AuthAccess{ValidUntil: deps.Now().AddDate(0, bankAccessMonths, 0).UTC().Format(time.RFC3339)},
		ASPSP:      enablebanking.ASPSP{Name: bank.Name, Country: bank.Country},
		State:      state,
		RedirectTo: deps.Endpoints.BankRedirect,
		PSUType:    personalPSUType,
	})
	if err != nil {
		if abandoned := abandonPendingConnection(ctx, caller, state); abandoned != nil {
			deps.Log.WarnContext(ctx, "the failed bank connection start could not be released", "user", golem.ActorFrom[Actor](ctx).UserID.String(), "error", abandoned)
		}
		return BankAuthorization{}, bankRequestFailure(startBankConnectionOperation, err)
	}
	return BankAuthorization{AuthorizationURL: authorization.URL}, nil
}

// Banks lists the banks the bank service offers in a country, optionally
// filtered by a search text. It needs a signed-in user and configured banking
// credentials; it writes nothing. It refuses with INVALID_COUNTRY, INVALID_SEARCH
// (a search over 80 characters), NO_CREDENTIALS or BANK_REJECTED.
func Banks(ctx context.Context, _ *Caller[Principal], args BanksArgs) ([]Bank, error) {
	if !golem.ActorFrom[Actor](ctx).Authenticated {
		return nil, notGranted(banksOperation, banksOperation+" needs a signed-in user")
	}
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	country, err := validatedCountry(banksOperation, args.Country)
	if err != nil {
		return nil, err
	}
	search, err := validatedBankSearch(args.Search)
	if err != nil {
		return nil, err
	}
	client, err := callerBankCatalogueClient(ctx, deps, banksOperation)
	if err != nil {
		return nil, err
	}
	entries, err := deps.BankLists.ASPSPs(ctx, client, country, deps.Now())
	if err != nil {
		return nil, bankRequestFailure(banksOperation, err)
	}
	banks := make([]Bank, 0, len(entries))
	for _, entry := range entries {
		if bankNameMatches(entry.Name, search) {
			banks = append(banks, Bank{Name: entry.Name, Country: entry.Country})
		}
	}
	return banks, nil
}

// BankCountries lists the country codes the bank service offers banks in, sorted,
// marking as default the country where the caller already has most connections
// (the first offered one when they have none). It needs a signed-in user and
// configured banking credentials; it writes nothing. It refuses with
// NO_CREDENTIALS or BANK_REJECTED.
func BankCountries(ctx context.Context, caller *Caller[Principal], _ BankCountriesArgs) ([]BankCountry, error) {
	if !golem.ActorFrom[Actor](ctx).Authenticated {
		return nil, notGranted(bankCountriesOperation, bankCountriesOperation+" needs a signed-in user")
	}
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	client, err := callerBankCatalogueClient(ctx, deps, bankCountriesOperation)
	if err != nil {
		return nil, err
	}
	entries, err := deps.BankLists.ASPSPs(ctx, client, "", deps.Now())
	if err != nil {
		return nil, bankRequestFailure(bankCountriesOperation, err)
	}
	codes := map[string]struct{}{}
	for _, entry := range entries {
		if code, err := validatedCountry(bankCountriesOperation, entry.Country); err == nil {
			codes[code] = struct{}{}
		}
	}
	offered := slices.Sorted(maps.Keys(codes))
	preferred, err := preferredBankCountry(ctx, caller, offered)
	if err != nil {
		return nil, err
	}
	countries := make([]BankCountry, len(offered))
	for i, code := range offered {
		countries[i] = BankCountry{Code: code, Default: code == preferred}
	}
	return countries, nil
}

// CompleteConnection finishes a bank connection when the bank redirects the user
// back. The system calls it with the user the callback was authenticated as, the
// state and the authorisation code. It consumes the pending connection, opens a
// bank session with the code and stores the session and its accounts, marking the
// user's other active sessions without accounts as replaced and queueing a sync
// run for the user. It returns
// ErrUnknownConnectionState, ErrConnectionOfAnotherUser or ErrAccountKeysCollide,
// or a wrapped failure of the bank service or the store. When the session cannot
// be stored, it is deleted at the bank again.
func CompleteConnection(ctx context.Context, system System[Principal], deps Dependencies, userID golem.UUID, state, code string) error {
	pending, err := claimPendingConnection(ctx, system, deps.Now(), userID, state)
	if err != nil {
		return err
	}
	client, err := sharedBankClient(ctx, system, deps)
	if err != nil {
		return fmt.Errorf("open bank client for pending connection: %w", err)
	}
	session, err := client.CreateSession(ctx, code)
	if err != nil {
		return fmt.Errorf("create bank session: %w", err)
	}
	if err := saveBankSession(ctx, system, deps, pending, session); err != nil {
		return abandonBankSession(ctx, client, session.SessionID, err)
	}
	return nil
}

// saveBankSession validates the bank's session response and stores it with its
// accounts.
func saveBankSession(ctx context.Context, system System[Principal], deps Dependencies, pending pendingConnection, session *enablebanking.SessionResponse) error {
	link, err := newBankLink(pending, session)
	if err != nil {
		return err
	}
	return recordBankLink(ctx, system, deps, link)
}

// abandonBankSession deletes a session at the bank that could not be stored, and
// returns the cause, joined with the deletion failure when that fails too.
func abandonBankSession(ctx context.Context, client *enablebanking.Client, sessionID string, cause error) error {
	if sessionID == "" {
		return cause
	}
	if err := client.DeleteSession(context.WithoutCancel(ctx), sessionID); err != nil {
		return errors.Join(cause, fmt.Errorf("delete the bank session that could not be saved: %w", err))
	}
	return cause
}

// PurgeExpiredConnections deletes every pending connection whose expiry has
// passed, page by page. The system calls it on a schedule. It returns the first
// read or delete failure.
func PurgeExpiredConnections(ctx context.Context, system System[Principal], deps Dependencies) error {
	expired := PendingConnections.ExpiresAt.LTE(deps.Now())
	for {
		page, err := system.PendingConnections.FindMany(ctx, PendingConnections.Where(expired), PendingConnections.Select(PendingConnections.State), golem.Take[PendingConnection](purgePageSize))
		if err != nil {
			return fmt.Errorf("list expired pending connections: %w", err)
		}
		states := make([]string, len(page))
		for i, row := range page {
			state, err := bankingValue(row, PendingConnections.State)
			if err != nil {
				return err
			}
			states[i] = state
		}
		if len(states) > 0 {
			if _, err := system.PendingConnections.DeleteMany(ctx, PendingConnections.State.In(states...)); err != nil {
				return fmt.Errorf("delete expired pending connections: %w", err)
			}
		}
		if len(page) < purgePageSize {
			return nil
		}
	}
}

// validatedBank checks the bank name (1 to 255 characters after trimming) and
// country of a start request. It refuses with INVALID_BANK or INVALID_COUNTRY.
func validatedBank(args StartBankConnectionArgs) (Bank, error) {
	name := strings.TrimSpace(args.AspspName)
	if name == "" || len(name) > maxAspspNameLength {
		return Bank{}, refuseInvalidBank(nil)
	}
	country, err := validatedCountry(startBankConnectionOperation, args.Country)
	if err != nil {
		return Bank{}, err
	}
	return Bank{Name: name, Country: country}, nil
}

// validatedCountry upper-cases and checks a two letter country code, refusing
// with INVALID_COUNTRY for the given operation otherwise.
func validatedCountry(operation, raw string) (string, error) {
	country := strings.ToUpper(strings.TrimSpace(raw))
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return "", refusal{"INVALID_COUNTRY", operation, "country", "country must be a two letter country code"}.err(nil)
	}
	return country, nil
}

// newConnectionState returns a random URL-safe state for one connection attempt.
func newConnectionState() (string, error) {
	raw := make([]byte, connectionStateBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate connection state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// callerBankClient builds the bank service client from the stored banking
// credentials, for an operation run on behalf of a user. It refuses with
// NO_CREDENTIALS when none are stored.
func callerBankClient(ctx context.Context, deps Dependencies, operation string) (*enablebanking.Client, error) {
	credentialRow, err := callerBankCredential(ctx, operation)
	if err != nil {
		return nil, err
	}
	return validatedBankClient(deps.BankClient(credentialRow))
}

// callerBankCatalogueClient is callerBankClient for the bank catalogue endpoint.
func callerBankCatalogueClient(ctx context.Context, deps Dependencies, operation string) (*enablebanking.Client, error) {
	credentialRow, err := callerBankCredential(ctx, operation)
	if err != nil {
		return nil, err
	}
	return validatedBankClient(deps.BankCatalogueClient(credentialRow))
}

// callerBankCredential reads the stored banking credential through the bound
// system, refusing with NO_CREDENTIALS when none are stored.
func callerBankCredential(ctx context.Context, operation string) (golem.Row[BankingCredential], error) {
	system, err := boundSystem()
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	credentialRow, err := sharedBankCredential(ctx, system)
	if errors.Is(err, errNoBankCredentials) {
		return golem.Row[BankingCredential]{}, refusal{"NO_CREDENTIALS", operation, "", "banking credentials are not configured"}.err(nil)
	}
	return credentialRow, err
}

// sharedBankClient builds the bank service client for system work. It returns
// errNoBankCredentials when no credentials are stored.
func sharedBankClient(ctx context.Context, system System[Principal], deps Dependencies) (*enablebanking.Client, error) {
	credentialRow, err := sharedBankCredential(ctx, system)
	if err != nil {
		return nil, err
	}
	return validatedBankClient(deps.BankClient(credentialRow))
}

// bankClients holds the data client and the catalogue client built from the same
// credentials.
type bankClients struct {
	data      *enablebanking.Client
	catalogue *enablebanking.Client
}

// sharedBankClients builds both bank service clients for system work. It returns
// errNoBankCredentials when no credentials are stored.
func sharedBankClients(ctx context.Context, system System[Principal], deps Dependencies) (bankClients, error) {
	credentialRow, err := sharedBankCredential(ctx, system)
	if err != nil {
		return bankClients{}, err
	}
	data, err := validatedBankClient(deps.BankClient(credentialRow))
	if err != nil {
		return bankClients{}, err
	}
	catalogue, err := validatedBankClient(deps.BankCatalogueClient(credentialRow))
	if err != nil {
		return bankClients{}, err
	}
	return bankClients{data: data, catalogue: catalogue}, nil
}

// sharedBankCredential reads the single stored banking credential, returning
// errNoBankCredentials when it is absent.
func sharedBankCredential(ctx context.Context, system System[Principal]) (golem.Row[BankingCredential], error) {
	row, found, err := system.BankingCredentials.FindFirst(ctx,
		BankingCredentials.Where(BankingCredentials.ID.Eq(bankingCredentialID)),
		BankingCredentials.Select(BankingCredentials.AppID, BankingCredentials.SealedPrivateKey),
	)
	if err != nil {
		return golem.Row[BankingCredential]{}, err
	}
	if !found {
		return golem.Row[BankingCredential]{}, errNoBankCredentials
	}
	return row, nil
}

// validatedBankClient passes a built client through. A sealing failure is
// returned as it is; any other build failure is wrapped in errCredentialsInvalid.
func validatedBankClient(client *enablebanking.Client, err error) (*enablebanking.Client, error) {
	if isSealingFailure(err) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errCredentialsInvalid, err)
	}
	return client, nil
}

// recordPendingConnection checks the user's connection cooldown and stores the
// pending connection for the state in one transaction, retrying conflicts.
func recordPendingConnection(ctx context.Context, caller *Caller[Principal], deps Dependencies, state string, bank Bank) error {
	userID := golem.ActorFrom[Actor](ctx).UserID
	now := deps.Now()
	return caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		if err := requireBankConnectionCooldownElapsed(ctx, tx, userID, now); err != nil {
			return err
		}
		_, err := tx.PendingConnections.Create(ctx, PendingConnections.Create(
			PendingConnections.State.Create(state),
			PendingConnections.UserID.Create(userID),
			PendingConnections.AspspName.Create(bank.Name),
			PendingConnections.AspspCountry.Create(bank.Country),
			PendingConnections.ExpiresAt.Create(now.Add(pendingConnectionLifetime)),
		))
		return err
	}, golem.RetryConflicts(connectionConflictRetries))
}

// abandonPendingConnection deletes the caller's pending connection for the state.
// It runs even when the request was cancelled, so a failed start does not keep
// the cooldown.
func abandonPendingConnection(ctx context.Context, caller *Caller[Principal], state string) error {
	ctx = context.WithoutCancel(ctx)
	userID := golem.ActorFrom[Actor](ctx).UserID
	return caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		return deletePendingConnection(ctx, SystemEscape(tx), userID, state)
	}, golem.RetryConflicts(connectionConflictRetries))
}

// ReleasePendingConnection deletes the user's pending connection for the state.
// The system calls it when the bank redirects back without a code, so the user
// can start again at once. Deleting nothing is not an error.
func ReleasePendingConnection(ctx context.Context, system System[Principal], userID golem.UUID, state string) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		return deletePendingConnection(ctx, tx, userID, state)
	}, golem.RetryConflicts(connectionConflictRetries))
}

// deletePendingConnection deletes the pending connection of the user for the
// state within a transaction.
func deletePendingConnection(ctx context.Context, system *SystemTx[Principal], userID golem.UUID, state string) error {
	_, err := system.PendingConnections.DeleteMany(ctx, PendingConnections.State.Eq(state).And(PendingConnections.UserID.Eq(userID)))
	return err
}

// bankRequestFailure turns a bank service failure into the operation's error: a
// 4xx answer becomes the BANK_REJECTED refusal, anything else a wrapped error.
func bankRequestFailure(operation string, err error) error {
	var apiErr *enablebanking.APIError
	if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 {
		return refusal{"BANK_REJECTED", operation, "", "the bank connection service rejected the request"}.err(err)
	}
	return fmt.Errorf("%s: %w", operation, err)
}

// claimPendingConnection takes the live pending connection for a state: it reads
// it, checks it belongs to the user and deletes it so it cannot be used twice. It
// returns ErrUnknownConnectionState when none is live or it was claimed
// concurrently, and ErrConnectionOfAnotherUser when another user started it.
func claimPendingConnection(ctx context.Context, system System[Principal], now time.Time, userID golem.UUID, state string) (pendingConnection, error) {
	live := PendingConnections.State.Eq(state).And(PendingConnections.ExpiresAt.GT(now))
	row, found, err := system.PendingConnections.FindFirst(ctx,
		PendingConnections.Where(live),
		PendingConnections.Select(PendingConnections.UserID, PendingConnections.AspspName, PendingConnections.AspspCountry),
	)
	if err != nil {
		return pendingConnection{}, fmt.Errorf("read pending connection: %w", err)
	}
	if !found {
		return pendingConnection{}, ErrUnknownConnectionState
	}
	pending, err := pendingConnectionOf(row)
	if err != nil {
		return pendingConnection{}, err
	}
	if pending.userID != userID {
		return pendingConnection{}, ErrConnectionOfAnotherUser
	}
	claimed, err := system.PendingConnections.DeleteMany(ctx, live.And(PendingConnections.UserID.Eq(userID)))
	if err != nil {
		return pendingConnection{}, fmt.Errorf("claim pending connection: %w", err)
	}
	if claimed != 1 {
		return pendingConnection{}, ErrUnknownConnectionState
	}
	return pending, nil
}

func pendingConnectionOf(row golem.Row[PendingConnection]) (pendingConnection, error) {
	userID, err := bankingValue(row, PendingConnections.UserID)
	if err != nil {
		return pendingConnection{}, err
	}
	name, err := bankingValue(row, PendingConnections.AspspName)
	if err != nil {
		return pendingConnection{}, err
	}
	country, err := bankingValue(row, PendingConnections.AspspCountry)
	if err != nil {
		return pendingConnection{}, err
	}
	return pendingConnection{userID: userID, bank: Bank{Name: name, Country: country}}, nil
}

func bankingValue[M, V any](row golem.Row[M], field golem.ScalarColumn[M, V]) (V, error) {
	value, ok := golem.Value(row, field).Get()
	if !ok {
		return value, errors.New("row does not carry a selected field")
	}
	return value, nil
}

// newBankLink validates a bank session response and derives the account identity
// and key of each account. It returns ErrAccountKeysCollide when two accounts
// share a key, and a plain error when the session or an account lacks an id.
func newBankLink(pending pendingConnection, session *enablebanking.SessionResponse) (bankLink, error) {
	if session.SessionID == "" || session.Access.ValidUntil.IsZero() {
		return bankLink{}, errors.New("bank session response lacks a session id or validity")
	}
	for _, account := range session.Accounts {
		if account.UID == "" {
			return bankLink{}, errors.New("bank session response has an account without an id")
		}
	}
	identities := make([]banking.AccountIdentity, len(session.Accounts))
	for i, account := range session.Accounts {
		identities[i] = banking.AccountIdentityOf(pending.bank.Name, pending.bank.Country, account)
	}
	keys := banking.AccountKeys(identities)
	if key, collides := collidingKey(keys); collides {
		return bankLink{}, fmt.Errorf("%w: %s", ErrAccountKeysCollide, key)
	}
	accounts := make([]linkedAccount, len(session.Accounts))
	for i, account := range session.Accounts {
		accounts[i] = linkedAccount{AccountResponse: account, identity: identities[i], key: keys[i], supersededKeys: banking.SupersededAccountKeys(identities[i])}
	}
	return bankLink{pendingConnection: pending, session: session, accounts: accounts}, nil
}

// collidingKey returns the first key that appears twice and whether there is one.
func collidingKey(keys []string) (string, bool) {
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, duplicate := seen[key]; duplicate {
			return key, true
		}
		seen[key] = struct{}{}
	}
	return "", false
}

// recordBankLink stores the bank session and its accounts, marks the user's other
// active sessions without accounts as replaced and queues a sync run for the user, all in one
// transaction.
func recordBankLink(ctx context.Context, system System[Principal], deps Dependencies, link bankLink) error {
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		sessionID, err := createBankSession(ctx, tx, link)
		if err != nil {
			return err
		}
		for _, account := range link.accounts {
			if err := linkAccount(ctx, tx, link, sessionID, account); err != nil {
				return err
			}
		}
		if err := replaceEmptySessions(ctx, tx, link.userID, sessionID); err != nil {
			return err
		}
		_, err = enqueueSyncRun(ctx, tx, tx.SyncRuns, deps, link.userID, TriggerConnection, allBanks, nil)
		return err
	}, golem.RetryConflicts(3))
}

// createBankSession inserts the bank session row and returns its ID.
func createBankSession(ctx context.Context, tx *SystemTx[Principal], link bankLink) (golem.UUID, error) {
	row, err := tx.BankSessions.Create(ctx, BankSessions.Create(
		BankSessions.UserID.Create(link.userID),
		BankSessions.ExternalSessionID.Create(link.session.SessionID),
		BankSessions.AspspName.Create(link.bank.Name),
		BankSessions.AspspCountry.Create(link.bank.Country),
		BankSessions.ValidUntil.Create(link.session.Access.ValidUntil),
	), BankSessions.Select(BankSessions.ID))
	if err != nil {
		return golem.UUID{}, fmt.Errorf("create bank session row: %w", err)
	}
	return bankingValue(row, BankSessions.ID)
}

// linkAccount stores one account of a new session. It reuses the row of an account
// the user already has under the same key, and may reuse one stored under a
// superseded key when MayBeRelinkedAs allows it.
func linkAccount(ctx context.Context, tx *SystemTx[Principal], link bankLink, sessionID golem.UUID, account linkedAccount) error {
	accountID, found, err := existingAccountOf(ctx, tx, link, sessionID, account)
	if err != nil {
		return err
	}
	currency, usable := banking.ChooseAccountCurrency([]string{account.Currency}, nil)
	if !found {
		_, err = tx.Accounts.Create(ctx, Accounts.Create(
			Accounts.UserID.Create(link.userID),
			Accounts.BankSessionID.Create(sessionID),
			Accounts.AccountKey.Create(account.key),
			Accounts.ExternalID.Create(account.UID),
			Accounts.IBAN.Create(account.AccountID.IBAN),
			Accounts.OtherID.Create(account.identity.OtherID),
			Accounts.Name.Create(account.Name),
			Accounts.Currency.Create(currency),
			Accounts.AccountType.Create(account.CashAccountType),
		))
		return err
	}
	if _, err = tx.Accounts.Update(ctx, Accounts.ByID.Value(accountID), Accounts.Update(Accounts.BankSessionID.Set(sessionID))); err != nil {
		return fmt.Errorf("repoint account to bank session: %w", err)
	}
	details := []golem.UpdateValue[Account]{
		Accounts.AccountKey.Set(account.key),
		Accounts.ExternalID.Set(account.UID),
		Accounts.IBAN.Set(account.AccountID.IBAN),
		Accounts.OtherID.Set(account.identity.OtherID),
		Accounts.Name.Set(account.Name),
		Accounts.AccountType.Set(account.CashAccountType),
	}
	if usable {
		details = append(details, Accounts.Currency.Set(currency))
	}
	if _, err = tx.Accounts.Update(ctx, Accounts.ByID.Value(accountID), Accounts.Update(details[0], details[1:]...)); err != nil {
		return fmt.Errorf("refresh account details: %w", err)
	}
	return nil
}

func existingAccountOf(ctx context.Context, tx *SystemTx[Principal], link bankLink, sessionID golem.UUID, account linkedAccount) (golem.UUID, bool, error) {
	current, found, err := storedAccountKeyed(ctx, tx, link.userID, account.key)
	if err != nil || found {
		return current.id, found, err
	}
	for _, superseded := range account.supersededKeys {
		if link.keysAnAccount(superseded) {
			continue
		}
		previous, found, err := storedAccountKeyed(ctx, tx, link.userID, superseded)
		if err != nil {
			return golem.UUID{}, false, err
		}
		if found && previous.sessionID != sessionID && previous.identity.MayBeRelinkedAs(account.identity) {
			return previous.id, true, nil
		}
	}
	return golem.UUID{}, false, nil
}

func (link bankLink) keysAnAccount(key string) bool {
	return slices.ContainsFunc(link.accounts, func(account linkedAccount) bool { return account.key == key })
}

type storedAccount struct {
	id        golem.UUID
	sessionID golem.UUID
	identity  banking.AccountIdentity
}

func storedAccountKeyed(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, key string) (storedAccount, bool, error) {
	row, found, err := tx.Accounts.FindFirst(ctx,
		Accounts.Where(Accounts.UserID.Eq(userID).And(Accounts.AccountKey.Eq(key))),
		Accounts.Select(Accounts.ID, Accounts.BankSessionID, Accounts.OtherID, Accounts.Currency),
	)
	if err != nil {
		return storedAccount{}, false, fmt.Errorf("find account by key: %w", err)
	}
	if !found {
		return storedAccount{}, false, nil
	}
	id, idOK := golem.Value(row, Accounts.ID).Get()
	sessionID, sessionOK := golem.Value(row, Accounts.BankSessionID).Get()
	otherID, otherOK := golem.Value(row, Accounts.OtherID).Get()
	currency, currencyOK := golem.Value(row, Accounts.Currency).Get()
	if !idOK || !sessionOK || !otherOK || !currencyOK {
		return storedAccount{}, false, errIncompleteRow
	}
	session, err := tx.BankSessions.FindUnique(ctx, BankSessions.ByID.Value(sessionID), BankSessions.Select(BankSessions.AspspName, BankSessions.AspspCountry))
	if err != nil {
		return storedAccount{}, false, fmt.Errorf("find the bank session of an account: %w", err)
	}
	bankName, nameOK := golem.Value(session, BankSessions.AspspName).Get()
	bankCountry, countryOK := golem.Value(session, BankSessions.AspspCountry).Get()
	if !nameOK || !countryOK {
		return storedAccount{}, false, errIncompleteRow
	}
	identity := banking.AccountIdentity{BankName: bankName, BankCountry: bankCountry, OtherID: otherID, Currency: currency}
	return storedAccount{id: id, sessionID: sessionID, identity: identity}, true, nil
}

func replaceEmptySessions(ctx context.Context, tx *SystemTx[Principal], userID, currentSessionID golem.UUID) error {
	emptyOthers := BankSessions.UserID.Eq(userID).
		And(BankSessions.Status.Eq(SessionActive)).
		And(BankSessions.ID.Ne(currentSessionID)).
		And(BankSessions.Accounts.None(golem.All[Account]()))
	rows, err := tx.BankSessions.FindMany(ctx, BankSessions.Where(emptyOthers), BankSessions.Select(BankSessions.ID))
	if err != nil {
		return fmt.Errorf("find bank sessions left without accounts: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]golem.UUID, len(rows))
	for i, row := range rows {
		if ids[i], err = bankingValue(row, BankSessions.ID); err != nil {
			return err
		}
	}
	_, err = tx.BankSessions.UpdateMany(ctx, BankSessions.ID.In(ids...), BankSessions.UpdateMany(BankSessions.Status.Set(SessionReplaced)))
	return err
}
