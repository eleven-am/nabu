package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/graphql"
	"github.com/google/uuid"
)

const (
	// MCPRequestID names the ordinary tool argument used to retry a write.
	MCPRequestID = "request_id"
	// MCPRequestIDMaxLength bounds the length of a retry identifier.
	MCPRequestIDMaxLength = 128
	// MCPRequestIDPattern defines the allowed ASCII characters in a retry identifier.
	MCPRequestIDPattern = "^[A-Za-z0-9][A-Za-z0-9._:-]*$"

	mcpReceiptRetention = 30 * 24 * time.Hour
)

var mcpRequestIDPattern = regexp.MustCompile(MCPRequestIDPattern)

// MCPWriteReceipt records the durable outcome of one MCP write.
type MCPWriteReceipt struct {
	_ struct{} `golem:"model;id=nabu.MCPWriteReceipt;table=mcp_write_receipts"`
	_ struct{} `golem:"unique=uq_mcp_write_receipts_user_key(user_id,key_hash)"`

	// ID is the receipt returned to the original caller.
	ID golem.UUID `db:"id" golem:"pk;default=uuid"`
	// UserID owns the write and its retry key namespace.
	UserID golem.UUID `db:"user_id"`
	// KeyHash identifies the request without storing the raw retry key.
	KeyHash string `db:"key_hash" golem:"type=varchar(64)"`
	// Credential records the original verified requester without storing the raw token.
	Credential string `db:"credential" golem:"type=varchar(64)"`
	// Binding covers the tool, catalog, operation and normalized arguments within the user namespace.
	Binding string `db:"binding" golem:"type=varchar(64)"`
	// CreatedAt is when the write claimed the retry key.
	CreatedAt time.Time `db:"created_at"`
	// ExpiresAt is when the receipt becomes eligible for cleanup.
	ExpiresAt time.Time `db:"expires_at"`
	// User owns the receipt.
	User *User `db:"-" golem:"internal;relation=belongs_to;fields=user_id;references=id"`
}

// GolemModel declares private receipt storage.
func (MCPWriteReceipt) GolemModel() golem.ModelSpec[MCPWriteReceipt] {
	return golem.DefineModel(golem.RelationOptions(MCPWriteReceipts.User).OnDelete(golem.Cascade),
		golem.GraphQL[MCPWriteReceipt](golem.GraphQLOperations()))
}

// DefinePolicy reserves receipts for trusted server operations.
func (MCPWriteReceipt) DefinePolicy(*golem.Rules[MCPWriteReceipt], Actor) {}

type mcpWriteContextKey struct{}

type mcpWriteContext struct {
	receipt       golem.UUID
	catalogDigest string
}

// WithMCPWrite reserves a reference for an admitted write and its advertised catalog.
// Claim persists that reference only for a new key, in the operation transaction.
func WithMCPWrite(ctx context.Context, catalogDigest string) (context.Context, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	return context.WithValue(ctx, mcpWriteContextKey{}, mcpWriteContext{
		receipt: golem.NewUUID(id), catalogDigest: catalogDigest,
	}), nil
}

func mcpWriteFrom(ctx context.Context) (mcpWriteContext, error) {
	write, ok := ctx.Value(mcpWriteContextKey{}).(mcpWriteContext)
	if !ok {
		return mcpWriteContext{}, errors.New("MCP write requires a receipt reference and catalog binding")
	}
	return write, nil
}

func mcpHash(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

// WithMCPBearer binds an externally verified MCP request to its forwarded bearer.
func (principal Principal) WithMCPBearer(token string) Principal {
	if token != "" {
		principal.mcpBearerDigest = mcpHash([]byte(token))
	}
	return principal
}

// HasMCPWriteCredential reports whether the receipt can be bound to the verified credential.
func (principal Principal) HasMCPWriteCredential() bool {
	switch principal.Credential {
	case CredentialExternal:
		return principal.mcpBearerDigest != ""
	case CredentialAPIKey, CredentialOAuth:
		return principal.CredentialID != (golem.UUID{})
	default:
		return false
	}
}

func mcpCredential(principal Principal) string {
	data, _ := json.Marshal([]any{principal.UserID.String(), principal.Credential, principal.CredentialID.String(), principal.CredentialVersion, principal.mcpBearerDigest})
	return mcpHash(data)
}

func mcpBinding(attempt graphql.MCPWriteAttempt) (string, error) {
	data, err := json.Marshal([]any{attempt.Tool, attempt.CatalogDigest, attempt.OperationDigest, attempt.Arguments})
	if err != nil {
		return "", err
	}
	return mcpHash(data), nil
}

// MCPReceiptHooks claims retry keys and records receipts in the admitted write transaction.
func MCPReceiptHooks(deps Dependencies) graphql.MCPWriteHooks[Principal, *CallerTx[Principal]] {
	return graphql.MCPWriteHooks[Principal, *CallerTx[Principal]]{
		Claim:  deps.claimMCPReceipt,
		Record: recordMCPReceipt,
	}
}

func (deps Dependencies) claimMCPReceipt(ctx context.Context, principal Principal, tx *CallerTx[Principal], attempt graphql.MCPWriteAttempt) (graphql.MCPWriteClaim, error) {
	if !principal.HasMCPWriteCredential() {
		return graphql.MCPWriteClaim{}, &golem.Error{Code: golem.CodeForbidden, Message: "MCP write requires a verifiable credential"}
	}
	if len(attempt.IdempotencyKey) > MCPRequestIDMaxLength || !mcpRequestIDPattern.MatchString(attempt.IdempotencyKey) {
		return graphql.MCPWriteClaim{}, golem.InputError(golem.ReasonInvalidValue, attempt.Tool, MCPRequestID, "invalid MCP request ID", nil)
	}
	write, err := mcpWriteFrom(ctx)
	if err != nil {
		return graphql.MCPWriteClaim{}, err
	}
	attempt.CatalogDigest = write.catalogDigest
	binding, err := mcpBinding(attempt)
	if err != nil {
		return graphql.MCPWriteClaim{}, err
	}
	key := mcpHash([]byte(attempt.IdempotencyKey))
	receipts := SystemEscape(tx).MCPWriteReceipts
	row, found, err := receipts.FindFirst(ctx,
		MCPWriteReceipts.Where(MCPWriteReceipts.UserID.Eq(principal.UserID).And(MCPWriteReceipts.KeyHash.Eq(key))),
		MCPWriteReceipts.Select(MCPWriteReceipts.ID, MCPWriteReceipts.Binding))
	if err != nil {
		return graphql.MCPWriteClaim{}, err
	}
	if found {
		return replayMCPReceipt(row, binding)
	}

	now := deps.Now()
	_, err = receipts.Create(ctx, MCPWriteReceipts.Create(
		MCPWriteReceipts.ID.Create(write.receipt), MCPWriteReceipts.UserID.Create(principal.UserID),
		MCPWriteReceipts.KeyHash.Create(key), MCPWriteReceipts.Credential.Create(mcpCredential(principal)),
		MCPWriteReceipts.Binding.Create(binding), MCPWriteReceipts.CreatedAt.Create(now),
		MCPWriteReceipts.ExpiresAt.Create(now.Add(mcpReceiptRetention)),
	))
	if err != nil {
		return graphql.MCPWriteClaim{}, err
	}
	return graphql.MCPWriteClaim{Execute: true, Receipt: write.receipt.String()}, nil
}

// replayMCPReceipt checks a caller-owned retry key against the original tool and inputs.
func replayMCPReceipt(row golem.Row[MCPWriteReceipt], binding string) (graphql.MCPWriteClaim, error) {
	fields := &rowFields[MCPWriteReceipt]{row: row}
	id := required(fields, MCPWriteReceipts.ID)
	savedBinding := required(fields, MCPWriteReceipts.Binding)
	if fields.err != nil {
		return graphql.MCPWriteClaim{}, fields.err
	}
	if savedBinding != binding {
		return graphql.MCPWriteClaim{}, &golem.Error{Code: golem.CodeConflict, Message: "MCP request ID was already used for a different write"}
	}
	return graphql.MCPWriteClaim{State: graphql.MCPWriteCommitted, Receipt: id.String()}, nil
}

// recordMCPReceipt checks that the write boundary kept the original claim reference.
// Claim already inserted the receipt in the same transaction as the operation.
func recordMCPReceipt(ctx context.Context, _ Principal, _ *CallerTx[Principal], _ graphql.MCPWriteAttempt, receipt string) error {
	write, err := mcpWriteFrom(ctx)
	if err != nil {
		return err
	}
	if receipt != write.receipt.String() {
		return errors.New("MCP write receipt reference changed")
	}
	return nil
}

// PurgeExpiredMCPRecords removes elapsed receipts and bank requests in bounded pages.
func PurgeExpiredMCPRecords(ctx context.Context, system System[Principal], deps Dependencies) error {
	now := deps.Now()
	expired := MCPWriteReceipts.ExpiresAt.LTE(now)
	for {
		rows, err := system.MCPWriteReceipts.FindMany(ctx, MCPWriteReceipts.Where(expired),
			MCPWriteReceipts.Take(oauthPurgePage), MCPWriteReceipts.Select(MCPWriteReceipts.ID))
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		if _, err := system.MCPWriteReceipts.DeleteMany(ctx, expired.And(MCPWriteReceipts.ID.In(rowIDs(rows, MCPWriteReceipts.ID)...))); err != nil {
			return err
		}
	}
	return purgeExpiredMCPBankRequests(ctx, system, now)
}
