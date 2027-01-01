package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/graphql"
)

const mcpApprovalLifetime = 15 * time.Minute

// ErrMCPApprovalMissing indicates an unavailable approval or receipt.
var ErrMCPApprovalMissing = errors.New("MCP approval or receipt is unavailable")

// MCPApproval records a single consent decision and its durable write outcome.
type MCPApproval struct {
	_ struct{} `golem:"model;id=nabu.MCPApproval;table=mcp_approvals"`
	_ struct{} `golem:"unique=uq_mcp_approvals_key(key_hash)"`

	// ID is the approval and receipt reference.
	ID golem.UUID `db:"id" golem:"pk;default=uuid"`
	// UserID is the user who can review this approval.
	UserID golem.UUID `db:"user_id"`
	// KeyHash identifies the proposal without storing its write key.
	KeyHash string `db:"key_hash" golem:"type=varchar(64)"`
	// Binding covers the verified credential, reviewed tool, schema and normalized input.
	Binding string `db:"binding" golem:"type=varchar(64)"`
	// Credential identifies the verified requester for receipt access.
	Credential string `db:"credential" golem:"type=varchar(64)"`
	// Tool is the proposed tool name.
	Tool string `db:"tool" golem:"type=varchar(128)"`
	// SealedArguments holds the encrypted input shown before approval.
	SealedArguments []byte `db:"sealed_arguments"`
	// ExpiresAt bounds the period for approval and execution.
	ExpiresAt time.Time `db:"expires_at"`
	// Approved records the user's consent.
	Approved bool `db:"approved" golem:"default=false"`
	// Committed records the receipt in the same transaction as the write.
	Committed bool `db:"committed" golem:"default=false"`
	// User is the owner of the approval.
	User *User `db:"-" golem:"internal;relation=belongs_to;fields=user_id;references=id"`
}

// GolemModel declares private approval storage.
func (MCPApproval) GolemModel() golem.ModelSpec[MCPApproval] {
	return golem.DefineModel(golem.RelationOptions(MCPApprovals.User).OnDelete(golem.Cascade),
		golem.GraphQL[MCPApproval](golem.GraphQLOperations()))
}

// DefinePolicy reserves approvals and receipts for trusted server operations.
func (MCPApproval) DefinePolicy(*golem.Rules[MCPApproval], Actor) {}

// MCPApprovalView is the request presented to the signed-in user for consent.
type MCPApprovalView struct {
	Tool      string
	Arguments string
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

// HasMCPWriteCredential reports whether the request can bind consent to its credential.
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

func mcpBinding(principal Principal, attempt graphql.MCPWriteAttempt) string {
	data, _ := json.Marshal([]any{mcpCredential(principal), attempt.Tool, attempt.CatalogDigest, attempt.OperationDigest, attempt.Arguments})
	return mcpHash(data)
}

// ProposeMCPWrite stores a prepared operation without approving or executing it.
func ProposeMCPWrite(ctx context.Context, system System[Principal], deps Dependencies, principal Principal, attempt graphql.MCPWriteAttempt) (golem.UUID, error) {
	if !principal.HasMCPWriteCredential() {
		return golem.UUID{}, ErrMCPApprovalMissing
	}
	sealed, err := deps.Sealer.Seal(attempt.Arguments, []byte(principal.UserID.String()))
	if err != nil {
		return golem.UUID{}, err
	}
	row, err := system.MCPApprovals.Create(ctx, MCPApprovals.Create(
		MCPApprovals.UserID.Create(principal.UserID), MCPApprovals.KeyHash.Create(mcpHash([]byte(attempt.IdempotencyKey))),
		MCPApprovals.Binding.Create(mcpBinding(principal, attempt)), MCPApprovals.Credential.Create(mcpCredential(principal)),
		MCPApprovals.Tool.Create(attempt.Tool), MCPApprovals.SealedArguments.Create(sealed),
		MCPApprovals.ExpiresAt.Create(deps.Now().Add(mcpApprovalLifetime)),
	), MCPApprovals.Select(MCPApprovals.ID))
	if err != nil {
		return golem.UUID{}, err
	}
	return selectedValue(row, MCPApprovals.ID)
}

// ViewMCPApproval reads a pending proposal for its browser owner.
func ViewMCPApproval(ctx context.Context, system System[Principal], deps Dependencies, principal Principal, id golem.UUID) (MCPApprovalView, error) {
	row, found, err := system.MCPApprovals.FindFirst(ctx, MCPApprovals.Where(mcpPendingApproval(deps, principal, id)),
		MCPApprovals.Select(MCPApprovals.Tool, MCPApprovals.SealedArguments))
	if err != nil {
		return MCPApprovalView{}, err
	}
	if !found {
		return MCPApprovalView{}, ErrMCPApprovalMissing
	}
	fields := &rowFields[MCPApproval]{row: row}
	tool, sealed := required(fields, MCPApprovals.Tool), required(fields, MCPApprovals.SealedArguments)
	if fields.err != nil {
		return MCPApprovalView{}, fields.err
	}
	input, err := deps.Sealer.Open(sealed, []byte(principal.UserID.String()))
	return MCPApprovalView{Tool: tool, Arguments: string(input)}, err
}

func mcpPendingApproval(deps Dependencies, principal Principal, id golem.UUID) golem.Predicate[MCPApproval] {
	return golem.And(MCPApprovals.ID.Eq(id), MCPApprovals.UserID.Eq(principal.UserID), MCPApprovals.ExpiresAt.GT(deps.Now()),
		MCPApprovals.Approved.Eq(false), MCPApprovals.Committed.Eq(false))
}

// ApproveMCPWrite records browser consent for an unexpired caller-owned proposal.
func ApproveMCPWrite(ctx context.Context, system System[Principal], deps Dependencies, principal Principal, id golem.UUID) error {
	count, err := system.MCPApprovals.UpdateMany(ctx, mcpPendingApproval(deps, principal, id),
		MCPApprovals.UpdateMany(MCPApprovals.Approved.Set(true), MCPApprovals.SealedArguments.Set([]byte{})))
	if err == nil && count == 0 {
		return ErrMCPApprovalMissing
	}
	return err
}

// MCPReceiptCommitted reports the outcome to the credential that proposed it.
func MCPReceiptCommitted(ctx context.Context, system System[Principal], principal Principal, id golem.UUID) (bool, error) {
	if !principal.HasMCPWriteCredential() {
		return false, ErrMCPApprovalMissing
	}
	row, found, err := system.MCPApprovals.FindFirst(ctx, MCPApprovals.Where(golem.And(MCPApprovals.ID.Eq(id),
		MCPApprovals.UserID.Eq(principal.UserID), MCPApprovals.Credential.Eq(mcpCredential(principal)))),
		MCPApprovals.Select(MCPApprovals.Committed))
	if err != nil {
		return false, err
	}
	if !found {
		return false, ErrMCPApprovalMissing
	}
	return selectedValue(row, MCPApprovals.Committed)
}

// MCPConsentHooks binds the approved tool and normalized arguments to the admitted transaction.
func MCPConsentHooks(deps Dependencies) graphql.MCPWriteHooks[Principal, *CallerTx[Principal]] {
	return graphql.MCPWriteHooks[Principal, *CallerTx[Principal]]{
		Claim: func(ctx context.Context, principal Principal, tx *CallerTx[Principal], attempt graphql.MCPWriteAttempt) (graphql.MCPWriteClaim, error) {
			return claimMCPApproval(ctx, deps, principal, tx, attempt)
		},
		Record: recordMCPReceipt,
	}
}

func claimMCPApproval(ctx context.Context, deps Dependencies, principal Principal, tx *CallerTx[Principal], attempt graphql.MCPWriteAttempt) (graphql.MCPWriteClaim, error) {
	refused := graphql.MCPWriteClaim{State: graphql.MCPWriteDenied}
	if !principal.HasMCPWriteCredential() {
		return refused, nil
	}
	row, found, err := SystemEscape(tx).MCPApprovals.FindFirst(ctx,
		MCPApprovals.Where(golem.And(MCPApprovals.KeyHash.Eq(mcpHash([]byte(attempt.IdempotencyKey))),
			MCPApprovals.UserID.Eq(principal.UserID), MCPApprovals.Binding.Eq(mcpBinding(principal, attempt)), MCPApprovals.Approved.Eq(true))),
		MCPApprovals.Select(MCPApprovals.ID, MCPApprovals.Committed, MCPApprovals.ExpiresAt))
	if err != nil || !found {
		return refused, err
	}
	fields := &rowFields[MCPApproval]{row: row}
	id, committed, expiry := required(fields, MCPApprovals.ID), required(fields, MCPApprovals.Committed), required(fields, MCPApprovals.ExpiresAt)
	if fields.err != nil {
		return refused, fields.err
	}
	if committed {
		return graphql.MCPWriteClaim{State: graphql.MCPWriteCommitted, Receipt: id.String()}, nil
	}
	if !deps.Now().Before(expiry) {
		return refused, nil
	}
	return graphql.MCPWriteClaim{Execute: true, Receipt: id.String()}, nil
}

func recordMCPReceipt(ctx context.Context, principal Principal, tx *CallerTx[Principal], _ graphql.MCPWriteAttempt, receipt string) error {
	id, err := golem.ParseUUID(receipt)
	if err != nil {
		return err
	}
	count, err := SystemEscape(tx).MCPApprovals.UpdateMany(ctx, golem.And(MCPApprovals.ID.Eq(id), MCPApprovals.UserID.Eq(principal.UserID),
		MCPApprovals.Approved.Eq(true), MCPApprovals.Committed.Eq(false)), MCPApprovals.UpdateMany(MCPApprovals.Committed.Set(true)))
	if err == nil && count != 1 {
		return ErrMCPApprovalMissing
	}
	return err
}

const mcpReceiptRetention = 30 * 24 * time.Hour

// PurgeExpiredMCPRecords removes elapsed approvals, retained receipts and bank requests in bounded pages.
func PurgeExpiredMCPRecords(ctx context.Context, system System[Principal], deps Dependencies) error {
	now := deps.Now()
	approvalExpired := golem.Or(
		MCPApprovals.Committed.Eq(false).And(MCPApprovals.ExpiresAt.LTE(now)),
		MCPApprovals.ExpiresAt.LTE(now.Add(-mcpReceiptRetention)),
	)
	for {
		rows, err := system.MCPApprovals.FindMany(ctx, MCPApprovals.Where(approvalExpired),
			MCPApprovals.Take(oauthPurgePage), MCPApprovals.Select(MCPApprovals.ID))
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		if _, err := system.MCPApprovals.DeleteMany(ctx, approvalExpired.And(MCPApprovals.ID.In(rowIDs(rows, MCPApprovals.ID)...))); err != nil {
			return err
		}
	}
	for {
		rows, err := system.MCPBankRequests.FindMany(ctx, MCPBankRequests.Where(MCPBankRequests.ExpiresAt.LTE(now)),
			MCPBankRequests.Take(oauthPurgePage), MCPBankRequests.Select(MCPBankRequests.ID))
		if err != nil || len(rows) == 0 {
			return err
		}
		if _, err := system.MCPBankRequests.DeleteMany(ctx, MCPBankRequests.ID.In(rowIDs(rows, MCPBankRequests.ID)...)); err != nil {
			return err
		}
	}
}
