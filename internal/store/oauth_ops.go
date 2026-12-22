package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/credential"
)

const (
	oauthRequestLifetime           = 10 * time.Minute
	oauthCodeLifetime              = time.Minute
	oauthAccessTokenLifetime       = time.Hour
	oauthRefreshTokenLifetime      = 30 * 24 * time.Hour
	oauthGrantTouchInterval        = time.Minute
	oauthDynamicClientLimit        = 1000
	oauthPendingRequestLimit       = 1000
	oauthDynamicClientIdleLifetime = 24 * time.Hour
	oauthMetadataCacheGrace        = 24 * time.Hour
	oauthExpiredRecordGrace        = time.Hour
	oauthPurgePage                 = 500
	oauthConflictRetries           = 3
	oauthDynamicClientPrefix       = "dcr_"
	oauthDynamicClientIDBytes      = 16
)

var (
	ErrOAuthInvalidGrant      = errors.New("oauth grant is invalid, expired or already used")
	ErrOAuthInvalidTarget     = errors.New("oauth resource is not the mcp resource")
	ErrOAuthScopeExceeded     = errors.New("oauth scope exceeds what was requested or granted")
	ErrOAuthRequestNotFound   = errors.New("oauth authorization request is unknown or expired")
	ErrOAuthRegistrationLimit = errors.New("oauth dynamic client limit reached")
	ErrOAuthRequestLimit      = errors.New("oauth pending request limit reached")
)

func scopeCovers(ceiling, wanted Scope) bool {
	return ceiling == ScopeReadWrite || ceiling == wanted
}

func newDynamicClientID() (string, error) {
	random := make([]byte, oauthDynamicClientIDBytes)
	if _, err := rand.Read(random); err != nil {
		return "", fmt.Errorf("generate oauth client id: %w", err)
	}
	return oauthDynamicClientPrefix + base64.RawURLEncoding.EncodeToString(random), nil
}

func pkceMatches(challenge, verifier string) bool {
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

type OAuthClientInfo struct {
	ClientID          string
	Kind              OAuthClientKind
	Name              string
	RedirectURIs      []string
	MetadataExpiresAt time.Time
}

type DynamicOAuthClient struct {
	Name         string
	RedirectURIs []string
}

type MetadataOAuthClient struct {
	ClientID     string
	Name         string
	RedirectURIs []string
	ExpiresAt    time.Time
}

func oauthClientProjection() golem.Projection[OAuthClient] {
	return OAuthClients.Select(OAuthClients.ClientID, OAuthClients.Kind, OAuthClients.ClientName, OAuthClients.RedirectURIs, OAuthClients.MetadataExpiresAt)
}

func oauthClientInfo(row golem.Row[OAuthClient]) OAuthClientInfo {
	info := OAuthClientInfo{}
	info.ClientID, _ = golem.Value(row, OAuthClients.ClientID).Get()
	info.Kind, _ = golem.Value(row, OAuthClients.Kind).Get()
	info.Name, _ = golem.Value(row, OAuthClients.ClientName).Get()
	redirects, _ := golem.Value(row, OAuthClients.RedirectURIs).Get()
	info.RedirectURIs = []string(redirects)
	info.MetadataExpiresAt, _ = golem.Value(row, OAuthClients.MetadataExpiresAt).Get()
	return info
}

func FindOAuthClient(ctx context.Context, system System[Principal], clientID string) (OAuthClientInfo, bool, error) {
	row, found, err := system.OAuthClients.FindFirst(ctx, OAuthClients.Where(OAuthClients.ClientID.Eq(clientID)), oauthClientProjection())
	if err != nil || !found {
		return OAuthClientInfo{}, false, err
	}
	return oauthClientInfo(row), true, nil
}

func RegisterDynamicOAuthClient(ctx context.Context, system System[Principal], deps Dependencies, client DynamicOAuthClient) (OAuthClientInfo, error) {
	var registered OAuthClientInfo
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		existing, err := tx.OAuthClients.Count(ctx, OAuthClients.Where(OAuthClients.Kind.Eq(OAuthClientDCR)))
		if err != nil {
			return err
		}
		if existing >= oauthDynamicClientLimit {
			return ErrOAuthRegistrationLimit
		}
		clientID, err := newDynamicClientID()
		if err != nil {
			return err
		}
		row, err := tx.OAuthClients.Create(ctx, OAuthClients.Create(
			OAuthClients.ClientID.Create(clientID),
			OAuthClients.Kind.Create(OAuthClientDCR),
			OAuthClients.CreatedAt.Create(deps.Now()),
			OAuthClients.ClientName.Create(client.Name),
			OAuthClients.RedirectURIs.Create(client.RedirectURIs),
		), oauthClientProjection())
		if err != nil {
			return err
		}
		registered = oauthClientInfo(row)
		return nil
	}, golem.RetryConflicts(oauthConflictRetries))
	return registered, err
}

func CacheMetadataOAuthClient(ctx context.Context, system System[Principal], deps Dependencies, client MetadataOAuthClient) (OAuthClientInfo, error) {
	row, err := system.OAuthClients.Upsert(ctx, OAuthClients.ByClientID.Value(client.ClientID),
		OAuthClients.Create(
			OAuthClients.ClientID.Create(client.ClientID),
			OAuthClients.Kind.Create(OAuthClientCIMD),
			OAuthClients.CreatedAt.Create(deps.Now()),
			OAuthClients.ClientName.Create(client.Name),
			OAuthClients.RedirectURIs.Create(client.RedirectURIs),
			OAuthClients.MetadataExpiresAt.Create(client.ExpiresAt),
		),
		OAuthClients.Update(
			OAuthClients.ClientName.Set(client.Name),
			OAuthClients.RedirectURIs.Set(client.RedirectURIs),
			OAuthClients.MetadataExpiresAt.Set(client.ExpiresAt),
		),
		oauthClientProjection(),
	)
	if err != nil {
		return OAuthClientInfo{}, err
	}
	return oauthClientInfo(row), nil
}

type OAuthAuthorizationRequest struct {
	ClientID      string
	RedirectURI   string
	State         string
	CodeChallenge string
	Resource      string
	Scope         Scope
	ExpiresAt     time.Time
}

type OAuthApproval struct {
	Handle string
	UserID golem.UUID
	Scope  Scope
}

type OAuthAuthorizationCode struct {
	Code        string
	RedirectURI string
	State       string
}

type oauthCodeReader interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[OAuthCode]) (golem.Row[OAuthCode], bool, error)
}

type oauthCodeRecord struct {
	id            golem.UUID
	userID        golem.UUID
	clientID      string
	redirectURI   string
	state         string
	codeChallenge string
	resource      string
	scope         Scope
	expiresAt     time.Time
	usedAt        time.Time
	used          bool
}

func oauthCodeProjection() golem.Projection[OAuthCode] {
	return OAuthCodes.Select(
		OAuthCodes.ID, OAuthCodes.UserID, OAuthCodes.ClientID, OAuthCodes.RedirectURI, OAuthCodes.State,
		OAuthCodes.CodeChallenge, OAuthCodes.Resource, OAuthCodes.Scope, OAuthCodes.ExpiresAt, OAuthCodes.UsedAt,
	)
}

func oauthCodeRecordOf(row golem.Row[OAuthCode]) oauthCodeRecord {
	record := oauthCodeRecord{}
	record.id, _ = golem.Value(row, OAuthCodes.ID).Get()
	record.userID, _ = golem.Value(row, OAuthCodes.UserID).Get()
	record.clientID, _ = golem.Value(row, OAuthCodes.ClientID).Get()
	record.redirectURI, _ = golem.Value(row, OAuthCodes.RedirectURI).Get()
	record.state, _ = golem.Value(row, OAuthCodes.State).Get()
	record.codeChallenge, _ = golem.Value(row, OAuthCodes.CodeChallenge).Get()
	record.resource, _ = golem.Value(row, OAuthCodes.Resource).Get()
	record.scope, _ = golem.Value(row, OAuthCodes.Scope).Get()
	record.expiresAt, _ = golem.Value(row, OAuthCodes.ExpiresAt).Get()
	record.usedAt, record.used = golem.Value(row, OAuthCodes.UsedAt).Get()
	return record
}

func (record oauthCodeRecord) request() OAuthAuthorizationRequest {
	return OAuthAuthorizationRequest{
		ClientID:      record.clientID,
		RedirectURI:   record.redirectURI,
		State:         record.state,
		CodeChallenge: record.codeChallenge,
		Resource:      record.resource,
		Scope:         record.scope,
		ExpiresAt:     record.expiresAt,
	}
}

func findOAuthCode(ctx context.Context, codes oauthCodeReader, status OAuthCodeStatus, raw string) (oauthCodeRecord, bool, error) {
	row, found, err := codes.FindFirst(ctx,
		OAuthCodes.Where(golem.And(OAuthCodes.SecretHash.Eq(credential.HashOAuthSecret(raw)), OAuthCodes.Status.Eq(status))),
		oauthCodeProjection(),
	)
	if err != nil || !found {
		return oauthCodeRecord{}, false, err
	}
	return oauthCodeRecordOf(row), true, nil
}

func findPendingOAuthRequest(ctx context.Context, codes oauthCodeReader, now time.Time, handle string) (oauthCodeRecord, error) {
	record, found, err := findOAuthCode(ctx, codes, OAuthCodePending, handle)
	if err != nil {
		return oauthCodeRecord{}, err
	}
	if !found || !record.expiresAt.After(now) {
		return oauthCodeRecord{}, ErrOAuthRequestNotFound
	}
	return record, nil
}

func CreateOAuthAuthorizationRequest(ctx context.Context, system System[Principal], deps Dependencies, request OAuthAuthorizationRequest) (string, error) {
	if request.Resource != deps.Endpoints.MCPResource {
		return "", ErrOAuthInvalidTarget
	}
	now := deps.Now()
	var handle string
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		pending, err := tx.OAuthCodes.Count(ctx, OAuthCodes.Where(golem.And(
			OAuthCodes.Status.Eq(OAuthCodePending),
			OAuthCodes.ExpiresAt.GT(now),
		)))
		if err != nil {
			return err
		}
		if pending >= oauthPendingRequestLimit {
			return ErrOAuthRequestLimit
		}
		secret, err := credential.NewOAuthSecret()
		if err != nil {
			return err
		}
		_, err = tx.OAuthCodes.Create(ctx, OAuthCodes.Create(
			OAuthCodes.Status.Create(OAuthCodePending),
			OAuthCodes.SecretHash.Create(secret.Hash),
			OAuthCodes.ClientID.Create(request.ClientID),
			OAuthCodes.RedirectURI.Create(request.RedirectURI),
			OAuthCodes.State.Create(request.State),
			OAuthCodes.CodeChallenge.Create(request.CodeChallenge),
			OAuthCodes.Resource.Create(request.Resource),
			OAuthCodes.Scope.Create(request.Scope),
			OAuthCodes.ExpiresAt.Create(now.Add(oauthRequestLifetime)),
		))
		handle = secret.Raw
		return err
	}, golem.RetryConflicts(oauthConflictRetries))
	return handle, err
}

func FindOAuthAuthorizationRequest(ctx context.Context, system System[Principal], deps Dependencies, handle string) (OAuthAuthorizationRequest, error) {
	record, err := findPendingOAuthRequest(ctx, system.OAuthCodes, deps.Now(), handle)
	if err != nil {
		return OAuthAuthorizationRequest{}, err
	}
	return record.request(), nil
}

func DenyOAuthAuthorization(ctx context.Context, system System[Principal], deps Dependencies, handle string) (OAuthAuthorizationRequest, error) {
	var denied OAuthAuthorizationRequest
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		record, err := findPendingOAuthRequest(ctx, tx.OAuthCodes, deps.Now(), handle)
		if err != nil {
			return err
		}
		removed, err := tx.OAuthCodes.DeleteMany(ctx, OAuthCodes.ID.Eq(record.id))
		if err != nil {
			return err
		}
		if removed != 1 {
			return ErrOAuthRequestNotFound
		}
		denied = record.request()
		return nil
	}, golem.RetryConflicts(oauthConflictRetries))
	return denied, err
}

func ApproveOAuthAuthorization(ctx context.Context, system System[Principal], deps Dependencies, approval OAuthApproval) (OAuthAuthorizationCode, error) {
	now := deps.Now()
	var approved OAuthAuthorizationCode
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		record, err := findPendingOAuthRequest(ctx, tx.OAuthCodes, now, approval.Handle)
		if err != nil {
			return err
		}
		if !scopeCovers(record.scope, approval.Scope) {
			return ErrOAuthScopeExceeded
		}
		code, err := credential.NewOAuthSecret()
		if err != nil {
			return err
		}
		_, err = tx.OAuthCodes.Update(ctx, OAuthCodes.ByID.Value(record.id), OAuthCodes.Update(
			OAuthCodes.Status.Set(OAuthCodeIssued),
			OAuthCodes.SecretHash.Set(code.Hash),
			OAuthCodes.UserID.Set(approval.UserID),
			OAuthCodes.Scope.Set(approval.Scope),
			OAuthCodes.ExpiresAt.Set(now.Add(oauthCodeLifetime)),
		))
		if err != nil {
			return err
		}
		approved = OAuthAuthorizationCode{Code: code.Raw, RedirectURI: record.redirectURI, State: record.state}
		return nil
	}, golem.RetryConflicts(oauthConflictRetries))
	return approved, err
}

type OAuthTokenSet struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    time.Duration
	Scope        Scope
}

type OAuthCodeExchange struct {
	Code         string
	ClientID     string
	RedirectURI  string
	CodeVerifier string
	Resource     string
}

type OAuthRefresh struct {
	RefreshToken string
	ClientID     string
	Resource     string
	Scope        Scope
}

type oauthTokenOutcome struct {
	tokens  OAuthTokenSet
	refusal error
}

func refuseOAuth(refusal error) (oauthTokenOutcome, error) {
	return oauthTokenOutcome{refusal: refusal}, nil
}

func (outcome oauthTokenOutcome) result() (OAuthTokenSet, error) {
	if outcome.refusal != nil {
		return OAuthTokenSet{}, outcome.refusal
	}
	return outcome.tokens, nil
}

func ExchangeOAuthCode(ctx context.Context, system System[Principal], deps Dependencies, exchange OAuthCodeExchange) (OAuthTokenSet, error) {
	var outcome oauthTokenOutcome
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		outcome, err = exchangeOAuthCode(ctx, tx, deps, exchange)
		return err
	}, golem.RetryConflicts(oauthConflictRetries))
	if err != nil {
		return OAuthTokenSet{}, err
	}
	return outcome.result()
}

func exchangeOAuthCode(ctx context.Context, tx *SystemTx[Principal], deps Dependencies, exchange OAuthCodeExchange) (oauthTokenOutcome, error) {
	now := deps.Now()
	code, found, err := findOAuthCode(ctx, tx.OAuthCodes, OAuthCodeIssued, exchange.Code)
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if !found {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	if code.used {
		if err := revokeGrantOf(ctx, tx, code.userID, code.clientID, now); err != nil {
			return oauthTokenOutcome{}, err
		}
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	switch {
	case !code.expiresAt.After(now):
		return refuseOAuth(ErrOAuthInvalidGrant)
	case code.clientID != exchange.ClientID || code.redirectURI != exchange.RedirectURI:
		return refuseOAuth(ErrOAuthInvalidGrant)
	case code.resource != exchange.Resource:
		return refuseOAuth(ErrOAuthInvalidTarget)
	case !pkceMatches(code.codeChallenge, exchange.CodeVerifier):
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	claimed, err := tx.OAuthCodes.UpdateMany(ctx,
		golem.And(OAuthCodes.ID.Eq(code.id), OAuthCodes.UsedAt.IsNull()),
		OAuthCodes.UpdateMany(OAuthCodes.UsedAt.Set(now)),
	)
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if claimed != 1 {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	client, known, err := tx.OAuthClients.FindFirst(ctx, OAuthClients.Where(OAuthClients.ClientID.Eq(code.clientID)), oauthClientProjection())
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if !known {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	grantID, err := upsertOAuthGrant(ctx, tx, code, oauthClientInfo(client).Name)
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if err := revokeOAuthTokensBeyond(ctx, tx, grantID, code.scope, now); err != nil {
		return oauthTokenOutcome{}, err
	}
	tokens, err := issueOAuthTokens(ctx, tx, grantID, code.scope, code.resource, now)
	return oauthTokenOutcome{tokens: tokens}, err
}

func upsertOAuthGrant(ctx context.Context, tx *SystemTx[Principal], code oauthCodeRecord, clientName string) (golem.UUID, error) {
	row, err := tx.OAuthGrants.Upsert(ctx, OAuthGrants.UserID_ClientID.Value(code.userID, code.clientID),
		OAuthGrants.Create(
			OAuthGrants.UserID.Create(code.userID),
			OAuthGrants.ClientID.Create(code.clientID),
			OAuthGrants.ClientName.Create(clientName),
			OAuthGrants.Scope.Create(code.scope),
		),
		OAuthGrants.Update(OAuthGrants.Scope.Set(code.scope), OAuthGrants.RevokedAt.Null()),
		OAuthGrants.Select(OAuthGrants.ID),
	)
	if err != nil {
		return golem.UUID{}, err
	}
	id, _ := golem.Value(row, OAuthGrants.ID).Get()
	return id, nil
}

func issueOAuthTokens(ctx context.Context, tx *SystemTx[Principal], grantID golem.UUID, scope Scope, resource string, now time.Time) (OAuthTokenSet, error) {
	access, err := credential.NewOAuthSecret()
	if err != nil {
		return OAuthTokenSet{}, err
	}
	refresh, err := credential.NewOAuthSecret()
	if err != nil {
		return OAuthTokenSet{}, err
	}
	issued := []struct {
		secret    credential.OAuthSecret
		kind      OAuthTokenKind
		expiresAt time.Time
	}{
		{access, OAuthTokenAccess, now.Add(oauthAccessTokenLifetime)},
		{refresh, OAuthTokenRefresh, now.Add(oauthRefreshTokenLifetime)},
	}
	for _, token := range issued {
		_, err := tx.OAuthTokens.Create(ctx, OAuthTokens.Create(
			OAuthTokens.GrantID.Create(grantID),
			OAuthTokens.Kind.Create(token.kind),
			OAuthTokens.TokenHash.Create(token.secret.Hash),
			OAuthTokens.Resource.Create(resource),
			OAuthTokens.Scope.Create(scope),
			OAuthTokens.ExpiresAt.Create(token.expiresAt),
		))
		if err != nil {
			return OAuthTokenSet{}, err
		}
	}
	return OAuthTokenSet{AccessToken: access.Raw, RefreshToken: refresh.Raw, ExpiresIn: oauthAccessTokenLifetime, Scope: scope}, nil
}

type oauthTokenRecord struct {
	id        golem.UUID
	grantID   golem.UUID
	kind      OAuthTokenKind
	resource  string
	scope     Scope
	expiresAt time.Time
	revoked   bool
	rotated   bool
}

func oauthTokenProjection() golem.Projection[OAuthToken] {
	return OAuthTokens.Select(OAuthTokens.ID, OAuthTokens.GrantID, OAuthTokens.Kind, OAuthTokens.Resource, OAuthTokens.Scope, OAuthTokens.ExpiresAt, OAuthTokens.RevokedAt, OAuthTokens.RotatedAt)
}

func oauthTokenRecordOf(row golem.Row[OAuthToken]) oauthTokenRecord {
	record := oauthTokenRecord{}
	record.id, _ = golem.Value(row, OAuthTokens.ID).Get()
	record.grantID, _ = golem.Value(row, OAuthTokens.GrantID).Get()
	record.kind, _ = golem.Value(row, OAuthTokens.Kind).Get()
	record.resource, _ = golem.Value(row, OAuthTokens.Resource).Get()
	record.scope, _ = golem.Value(row, OAuthTokens.Scope).Get()
	record.expiresAt, _ = golem.Value(row, OAuthTokens.ExpiresAt).Get()
	record.revoked = golem.Value(row, OAuthTokens.RevokedAt).IsPresent()
	record.rotated = golem.Value(row, OAuthTokens.RotatedAt).IsPresent()
	return record
}

type oauthTokenReader interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[OAuthToken]) (golem.Row[OAuthToken], bool, error)
}

func findOAuthToken(ctx context.Context, tokens oauthTokenReader, predicate golem.Predicate[OAuthToken]) (oauthTokenRecord, bool, error) {
	row, found, err := tokens.FindFirst(ctx, OAuthTokens.Where(predicate), oauthTokenProjection())
	if err != nil || !found {
		return oauthTokenRecord{}, false, err
	}
	return oauthTokenRecordOf(row), true, nil
}

func tokenWithHash(kind OAuthTokenKind, raw string) golem.Predicate[OAuthToken] {
	return golem.And(OAuthTokens.TokenHash.Eq(credential.HashOAuthSecret(raw)), OAuthTokens.Kind.Eq(kind))
}

type oauthGrantRecord struct {
	id         golem.UUID
	userID     golem.UUID
	clientID   string
	lastUsedAt time.Time
	touched    bool
	revoked    bool
}

func oauthGrantProjection() golem.Projection[OAuthGrant] {
	return OAuthGrants.Select(OAuthGrants.ID, OAuthGrants.UserID, OAuthGrants.ClientID, OAuthGrants.LastUsedAt, OAuthGrants.RevokedAt)
}

func oauthGrantRecordOf(row golem.Row[OAuthGrant]) oauthGrantRecord {
	record := oauthGrantRecord{}
	record.id, _ = golem.Value(row, OAuthGrants.ID).Get()
	record.userID, _ = golem.Value(row, OAuthGrants.UserID).Get()
	record.clientID, _ = golem.Value(row, OAuthGrants.ClientID).Get()
	record.lastUsedAt, record.touched = golem.Value(row, OAuthGrants.LastUsedAt).Get()
	record.revoked = golem.Value(row, OAuthGrants.RevokedAt).IsPresent()
	return record
}

type oauthGrantReader interface {
	FindFirst(ctx context.Context, options ...golem.ReadOption[OAuthGrant]) (golem.Row[OAuthGrant], bool, error)
}

func findOAuthGrant(ctx context.Context, grants oauthGrantReader, predicate golem.Predicate[OAuthGrant]) (oauthGrantRecord, bool, error) {
	row, found, err := grants.FindFirst(ctx, OAuthGrants.Where(predicate), oauthGrantProjection())
	if err != nil || !found {
		return oauthGrantRecord{}, false, err
	}
	return oauthGrantRecordOf(row), true, nil
}

func RefreshOAuthToken(ctx context.Context, system System[Principal], deps Dependencies, refresh OAuthRefresh) (OAuthTokenSet, error) {
	var outcome oauthTokenOutcome
	err := system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		var err error
		outcome, err = refreshOAuthToken(ctx, tx, deps, refresh)
		return err
	}, golem.RetryConflicts(oauthConflictRetries))
	if err != nil {
		return OAuthTokenSet{}, err
	}
	return outcome.result()
}

func refreshOAuthToken(ctx context.Context, tx *SystemTx[Principal], deps Dependencies, refresh OAuthRefresh) (oauthTokenOutcome, error) {
	now := deps.Now()
	token, found, err := findOAuthToken(ctx, tx.OAuthTokens, tokenWithHash(OAuthTokenRefresh, refresh.RefreshToken))
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if !found {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	grant, found, err := findOAuthGrant(ctx, tx.OAuthGrants, OAuthGrants.ID.Eq(token.grantID))
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if !found || grant.clientID != refresh.ClientID {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	if token.rotated {
		if err := revokeOAuthGrantAndTokens(ctx, tx, grant.id, now); err != nil {
			return oauthTokenOutcome{}, err
		}
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	switch {
	case token.revoked || grant.revoked || !token.expiresAt.After(now):
		return refuseOAuth(ErrOAuthInvalidGrant)
	case refresh.Resource != "" && refresh.Resource != token.resource:
		return refuseOAuth(ErrOAuthInvalidTarget)
	}
	scope := token.scope
	if refresh.Scope != "" {
		if !scopeCovers(token.scope, refresh.Scope) {
			return refuseOAuth(ErrOAuthScopeExceeded)
		}
		scope = refresh.Scope
	}
	rotated, err := tx.OAuthTokens.UpdateMany(ctx,
		golem.And(OAuthTokens.ID.Eq(token.id), OAuthTokens.RotatedAt.IsNull()),
		OAuthTokens.UpdateMany(OAuthTokens.RotatedAt.Set(now)),
	)
	if err != nil {
		return oauthTokenOutcome{}, err
	}
	if rotated != 1 {
		return refuseOAuth(ErrOAuthInvalidGrant)
	}
	tokens, err := issueOAuthTokens(ctx, tx, grant.id, scope, token.resource, now)
	return oauthTokenOutcome{tokens: tokens}, err
}

func RevokeOAuthToken(ctx context.Context, system System[Principal], deps Dependencies, raw string) error {
	now := deps.Now()
	return system.Transaction(ctx, func(tx *SystemTx[Principal]) error {
		token, found, err := findOAuthToken(ctx, tx.OAuthTokens, OAuthTokens.TokenHash.Eq(credential.HashOAuthSecret(raw)))
		if err != nil || !found {
			return err
		}
		if token.kind == OAuthTokenRefresh {
			return revokeOAuthGrantAndTokens(ctx, tx, token.grantID, now)
		}
		_, err = tx.OAuthTokens.UpdateMany(ctx,
			golem.And(OAuthTokens.ID.Eq(token.id), OAuthTokens.RevokedAt.IsNull()),
			OAuthTokens.UpdateMany(OAuthTokens.RevokedAt.Set(now)),
		)
		return err
	}, golem.RetryConflicts(oauthConflictRetries))
}

func revokeGrantOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, clientID string, now time.Time) error {
	grant, found, err := findOAuthGrant(ctx, tx.OAuthGrants, golem.And(OAuthGrants.UserID.Eq(userID), OAuthGrants.ClientID.Eq(clientID)))
	if err != nil || !found {
		return err
	}
	return revokeOAuthGrantAndTokens(ctx, tx, grant.id, now)
}

func revokeGrantsOf(ctx context.Context, tx *SystemTx[Principal], userID golem.UUID, now time.Time) error {
	grants, err := tx.OAuthGrants.FindMany(ctx,
		OAuthGrants.Where(golem.And(OAuthGrants.UserID.Eq(userID), OAuthGrants.RevokedAt.IsNull())),
		OAuthGrants.Select(OAuthGrants.ID),
	)
	if err != nil {
		return err
	}
	for _, grant := range grants {
		grantID, present := golem.Value(grant, OAuthGrants.ID).Get()
		if !present {
			return errIncompleteRow
		}
		if err := revokeOAuthGrantAndTokens(ctx, tx, grantID, now); err != nil {
			return err
		}
	}
	return nil
}

func revokeOAuthGrantAndTokens(ctx context.Context, tx *SystemTx[Principal], grantID golem.UUID, now time.Time) error {
	if _, err := tx.OAuthGrants.UpdateMany(ctx,
		golem.And(OAuthGrants.ID.Eq(grantID), OAuthGrants.RevokedAt.IsNull()),
		OAuthGrants.UpdateMany(OAuthGrants.RevokedAt.Set(now)),
	); err != nil {
		return err
	}
	return revokeLiveOAuthTokens(ctx, tx, grantID, now)
}

func revokeLiveOAuthTokens(ctx context.Context, tx *SystemTx[Principal], grantID golem.UUID, now time.Time) error {
	return revokeOAuthTokens(ctx, tx, liveOAuthTokensOf(grantID, now), now)
}

func revokeOAuthTokensBeyond(ctx context.Context, tx *SystemTx[Principal], grantID golem.UUID, grantScope Scope, now time.Time) error {
	if scopeCovers(grantScope, ScopeReadWrite) {
		return nil
	}
	return revokeOAuthTokens(ctx, tx, golem.And(liveOAuthTokensOf(grantID, now), OAuthTokens.Scope.Ne(grantScope)), now)
}

func liveOAuthTokensOf(grantID golem.UUID, now time.Time) golem.Predicate[OAuthToken] {
	return golem.And(
		OAuthTokens.GrantID.Eq(grantID),
		OAuthTokens.RevokedAt.IsNull(),
		OAuthTokens.RotatedAt.IsNull(),
		OAuthTokens.ExpiresAt.GT(now),
	)
}

func revokeOAuthTokens(ctx context.Context, tx *SystemTx[Principal], revoked golem.Predicate[OAuthToken], now time.Time) error {
	_, err := tx.OAuthTokens.UpdateMany(ctx, revoked, OAuthTokens.UpdateMany(OAuthTokens.RevokedAt.Set(now)))
	return err
}

func RevokeOAuthGrant(ctx context.Context, caller *Caller[Principal], args RevokeOAuthGrantArgs) (golem.Row[OAuthGrant], error) {
	if err := requireWritable(ctx, "revokeOAuthGrant"); err != nil {
		return golem.Row[OAuthGrant]{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.Row[OAuthGrant]{}, err
	}
	now := deps.Now()
	returned := OAuthGrants.Select(OAuthGrants.ID)
	var revoked golem.Row[OAuthGrant]
	err = caller.Transaction(ctx, func(tx *CallerTx[Principal]) error {
		grant, err := tx.OAuthGrants.FindUnique(ctx, OAuthGrants.ByID.Value(args.ID), OAuthGrants.Select(OAuthGrants.ID, OAuthGrants.RevokedAt))
		if err != nil {
			return err
		}
		if golem.Value(grant, OAuthGrants.RevokedAt).IsPresent() {
			revoked, err = tx.OAuthGrants.FindUnique(ctx, OAuthGrants.ByID.Value(args.ID), returned)
			return err
		}
		revoked, err = tx.OAuthGrants.Update(ctx, OAuthGrants.ByID.Value(args.ID), OAuthGrants.Update(OAuthGrants.RevokedAt.Set(now)), returned)
		if err != nil {
			return err
		}
		return revokeLiveOAuthTokens(ctx, SystemEscape(tx), args.ID, now)
	}, golem.RetryConflicts(oauthConflictRetries))
	return revoked, err
}

func authenticateOAuthToken(ctx context.Context, system System[Principal], deps Dependencies, raw string) (Principal, Credential, error) {
	token, grant, err := liveOAuthToken(ctx, system, deps, tokenWithHash(OAuthTokenAccess, raw))
	if err != nil {
		return Principal{}, Credential{}, err
	}
	now := deps.Now()
	if !grant.touched || now.Sub(grant.lastUsedAt) >= oauthGrantTouchInterval {
		if err := touchOAuthGrant(ctx, system, grant.id, now); err != nil {
			return Principal{}, Credential{}, err
		}
	}
	principal := Principal{UserID: grant.userID, Scope: token.scope, Authenticated: true, Credential: CredentialOAuth, CredentialID: token.id}
	return principal, Credential{Kind: CredentialOAuth, ExpiresAt: token.expiresAt}, nil
}

func liveOAuthGrant(ctx context.Context, system System[Principal], deps Dependencies, identifies golem.Predicate[OAuthToken]) (oauthGrantRecord, error) {
	_, grant, err := liveOAuthToken(ctx, system, deps, golem.And(identifies, OAuthTokens.Kind.Eq(OAuthTokenAccess)))
	return grant, err
}

func liveOAuthToken(ctx context.Context, system System[Principal], deps Dependencies, identifies golem.Predicate[OAuthToken]) (oauthTokenRecord, oauthGrantRecord, error) {
	token, found, err := findOAuthToken(ctx, system.OAuthTokens, identifies)
	if err != nil {
		return oauthTokenRecord{}, oauthGrantRecord{}, err
	}
	switch {
	case !found:
		return oauthTokenRecord{}, oauthGrantRecord{}, fmt.Errorf("%w: unknown oauth token", ErrCredentialRejected)
	case token.revoked:
		return oauthTokenRecord{}, oauthGrantRecord{}, fmt.Errorf("%w: oauth token revoked", ErrCredentialRejected)
	case !token.expiresAt.After(deps.Now()):
		return oauthTokenRecord{}, oauthGrantRecord{}, fmt.Errorf("%w: oauth token expired", ErrCredentialRejected)
	case token.resource != deps.Endpoints.MCPResource:
		return oauthTokenRecord{}, oauthGrantRecord{}, fmt.Errorf("%w: oauth token is for another resource", ErrCredentialRejected)
	}
	grant, found, err := findOAuthGrant(ctx, system.OAuthGrants, OAuthGrants.ID.Eq(token.grantID))
	if err != nil {
		return oauthTokenRecord{}, oauthGrantRecord{}, err
	}
	if !found || grant.revoked {
		return oauthTokenRecord{}, oauthGrantRecord{}, fmt.Errorf("%w: oauth grant revoked", ErrCredentialRejected)
	}
	return token, grant, nil
}

func touchOAuthGrant(ctx context.Context, system System[Principal], grantID golem.UUID, now time.Time) error {
	_, err := system.OAuthGrants.UpdateMany(ctx,
		golem.And(
			OAuthGrants.ID.Eq(grantID),
			golem.Or(OAuthGrants.LastUsedAt.IsNull(), OAuthGrants.LastUsedAt.LT(now.Add(-oauthGrantTouchInterval))),
		),
		OAuthGrants.UpdateMany(OAuthGrants.LastUsedAt.Set(now)),
	)
	return err
}

func PurgeStaleOAuthClients(ctx context.Context, system System[Principal], deps Dependencies) error {
	now := deps.Now()
	if err := purgeExpiredMetadataClients(ctx, system, now); err != nil {
		return err
	}
	return purgeIdleDynamicClients(ctx, system, now)
}

func purgeExpiredMetadataClients(ctx context.Context, system System[Principal], now time.Time) error {
	stale := golem.And(OAuthClients.Kind.Eq(OAuthClientCIMD), OAuthClients.MetadataExpiresAt.LT(now.Add(-oauthMetadataCacheGrace)))
	for {
		rows, err := system.OAuthClients.FindMany(ctx, OAuthClients.Where(stale), OAuthClients.Take(oauthPurgePage), OAuthClients.Select(OAuthClients.ID))
		if err != nil || len(rows) == 0 {
			return err
		}
		if _, err := system.OAuthClients.DeleteMany(ctx, OAuthClients.ID.In(rowIDs(rows, OAuthClients.ID)...)); err != nil {
			return err
		}
	}
}

func purgeIdleDynamicClients(ctx context.Context, system System[Principal], now time.Time) error {
	idle := golem.And(OAuthClients.Kind.Eq(OAuthClientDCR), OAuthClients.CreatedAt.LT(now.Add(-oauthDynamicClientIdleLifetime)))
	kept := 0
	for {
		rows, err := system.OAuthClients.FindMany(ctx,
			OAuthClients.Where(idle), OAuthClients.OrderBy(OAuthClients.ID.Asc()),
			OAuthClients.Skip(kept), OAuthClients.Take(oauthPurgePage),
			OAuthClients.Select(OAuthClients.ID, OAuthClients.ClientID),
		)
		if err != nil || len(rows) == 0 {
			return err
		}
		var unused []golem.UUID
		for _, row := range rows {
			clientID, _ := golem.Value(row, OAuthClients.ClientID).Get()
			grants, err := system.OAuthGrants.Count(ctx, OAuthGrants.Where(OAuthGrants.ClientID.Eq(clientID)))
			if err != nil {
				return err
			}
			if grants > 0 {
				kept++
				continue
			}
			id, _ := golem.Value(row, OAuthClients.ID).Get()
			unused = append(unused, id)
		}
		if len(unused) == 0 {
			continue
		}
		if _, err := system.OAuthClients.DeleteMany(ctx, OAuthClients.ID.In(unused...)); err != nil {
			return err
		}
	}
}

func PurgeExpiredOAuthRecords(ctx context.Context, system System[Principal], deps Dependencies) error {
	cutoff := deps.Now().Add(-oauthExpiredRecordGrace)
	if err := purgeExpiredOAuthCodes(ctx, system, cutoff); err != nil {
		return err
	}
	return purgeExpiredOAuthTokens(ctx, system, cutoff)
}

func purgeExpiredOAuthCodes(ctx context.Context, system System[Principal], cutoff time.Time) error {
	for {
		rows, err := system.OAuthCodes.FindMany(ctx, OAuthCodes.Where(OAuthCodes.ExpiresAt.LT(cutoff)), OAuthCodes.Take(oauthPurgePage), OAuthCodes.Select(OAuthCodes.ID))
		if err != nil || len(rows) == 0 {
			return err
		}
		if _, err := system.OAuthCodes.DeleteMany(ctx, OAuthCodes.ID.In(rowIDs(rows, OAuthCodes.ID)...)); err != nil {
			return err
		}
	}
}

func purgeExpiredOAuthTokens(ctx context.Context, system System[Principal], cutoff time.Time) error {
	for {
		rows, err := system.OAuthTokens.FindMany(ctx, OAuthTokens.Where(OAuthTokens.ExpiresAt.LT(cutoff)), OAuthTokens.Take(oauthPurgePage), OAuthTokens.Select(OAuthTokens.ID))
		if err != nil || len(rows) == 0 {
			return err
		}
		if _, err := system.OAuthTokens.DeleteMany(ctx, OAuthTokens.ID.In(rowIDs(rows, OAuthTokens.ID)...)); err != nil {
			return err
		}
	}
}

func rowIDs[M any](rows []golem.Row[M], id golem.ScalarColumn[M, golem.UUID]) []golem.UUID {
	ids := make([]golem.UUID, 0, len(rows))
	for _, row := range rows {
		value, _ := golem.Value(row, id).Get()
		ids = append(ids, value)
	}
	return ids
}
