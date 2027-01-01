package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"github.com/eleven-am/golem/go/queue"
)

const (
	bankAuthorizationQueued  = "queued"
	bankAuthorizationUnknown = "unknown"
	bankAuthorizationReady   = "ready"
	bankAuthorizationRefused = "refused"
)

// MCPBankRequest records the outcome of one queued bank authorization start.
type MCPBankRequest struct {
	_ struct{} `golem:"model;id=nabu.MCPBankRequest;table=mcp_bank_requests"`

	// ID identifies the bank authorization request.
	ID golem.UUID `db:"id" golem:"pk;default=uuid"`
	// UserID owns the request.
	UserID golem.UUID `db:"user_id"`
	// Bank is the provider name.
	Bank string `db:"bank" golem:"type=varchar(200)"`
	// Country is the provider country.
	Country string `db:"country" golem:"type=varchar(2)"`
	// State is the local outcome of the single provider attempt.
	State string `db:"state" golem:"type=varchar(16)"`
	// SealedURL is the encrypted authorization address.
	SealedURL []byte `db:"sealed_url"`
	// ExpiresAt bounds use of the request and its URL.
	ExpiresAt time.Time `db:"expires_at"`
	// User owns the request and its result.
	User *User `db:"-" golem:"internal;relation=belongs_to;fields=user_id;references=id"`
}

// GolemModel declares private, caller-owned authorization status.
func (MCPBankRequest) GolemModel() golem.ModelSpec[MCPBankRequest] {
	return golem.DefineModel(golem.RelationOptions(MCPBankRequests.User).OnDelete(golem.Cascade),
		golem.GraphQL[MCPBankRequest](golem.GraphQLOperations()))
}

// DefinePolicy reserves authorization state for the trusted server.
func (MCPBankRequest) DefinePolicy(*golem.Rules[MCPBankRequest], Actor) {}

// MCPBankPayload identifies the request queued atomically with the write receipt.
type MCPBankPayload struct {
	ID     string `json:"id"`
	UserID string `json:"user_id"`
}

// MCPBankStartArgs name the bank for the authorization request.
type MCPBankStartArgs struct {
	// AspspName is the bank name from list_banks.
	AspspName string `golem:"graphql=aspsp_name"`
	// Country is the bank's two-letter country code.
	Country string
}

// MCPStartBankConnection queues the provider call under the admitted MCP write.
func MCPStartBankConnection(ctx context.Context, caller *Caller[Principal], args MCPBankStartArgs) (golem.UUID, error) {
	if err := requireWritable(ctx, startBankConnectionOperation); err != nil {
		return golem.UUID{}, err
	}
	bank, err := validatedBank(StartBankConnectionArgs{AspspName: args.AspspName, Country: args.Country})
	if err != nil {
		return golem.UUID{}, err
	}
	deps, err := installed()
	if err != nil {
		return golem.UUID{}, err
	}
	user := golem.ActorFrom[Actor](ctx).UserID
	var id golem.UUID
	_, err = runInWriteTransaction(ctx, caller, func(ctx context.Context, tx *CallerTx[Principal]) error {
		row, err := SystemEscape(tx).MCPBankRequests.Create(ctx, MCPBankRequests.Create(
			MCPBankRequests.UserID.Create(user), MCPBankRequests.Bank.Create(bank.Name), MCPBankRequests.Country.Create(bank.Country),
			MCPBankRequests.State.Create(bankAuthorizationQueued), MCPBankRequests.SealedURL.Create([]byte{}),
			MCPBankRequests.ExpiresAt.Create(deps.Now().Add(pendingConnectionLifetime))), MCPBankRequests.Select(MCPBankRequests.ID))
		if err != nil {
			return err
		}
		id, err = selectedValue(row, MCPBankRequests.ID)
		if err != nil {
			return err
		}
		job, err := deps.MCPBankJob.New(MCPBankPayload{ID: id.String(), UserID: user.String()})
		if err != nil {
			return err
		}
		_, err = tx.Enqueue(ctx, job)
		return err
	})
	return id, err
}

// MCPBankStatusArgs identify one request returned by start_bank_connection.
type MCPBankStatusArgs struct {
	// RequestID identifies the bank authorization request.
	RequestID golem.UUID `golem:"graphql=request_id"`
}

// MCPBankStatus reports the provider attempt, including its URL once available.
type MCPBankStatus struct {
	// RequestID identifies the matching request.
	RequestID golem.UUID `golem:"graphql=request_id"`
	// State is queued, unknown, refused or ready.
	State string
	// AuthorizationURL can be opened by the user when state is ready.
	AuthorizationURL *string `golem:"graphql=authorization_url"`
}

// MCPBankConnectionStatus reads the authorization result of a caller-owned request.
func MCPBankConnectionStatus(ctx context.Context, _ *Caller[Principal], args MCPBankStatusArgs) (MCPBankStatus, error) {
	if err := requireWritable(ctx, "bank_connection_status"); err != nil {
		return MCPBankStatus{}, err
	}
	actor := golem.ActorFrom[Actor](ctx)
	deps, err := installed()
	if err != nil {
		return MCPBankStatus{}, err
	}
	system, err := boundSystem()
	if err != nil {
		return MCPBankStatus{}, err
	}
	visible := MCPBankRequests.ID.Eq(args.RequestID).And(MCPBankRequests.UserID.Eq(actor.UserID), MCPBankRequests.ExpiresAt.GT(deps.Now()))
	row, found, err := system.MCPBankRequests.FindFirst(ctx, MCPBankRequests.Where(visible),
		MCPBankRequests.Select(MCPBankRequests.ID, MCPBankRequests.State, MCPBankRequests.SealedURL))
	if err != nil {
		return MCPBankStatus{}, err
	}
	if !found {
		return MCPBankStatus{}, golem.InputError("UNKNOWN_BANK_REQUEST", "bank_connection_status", "request_id", "bank authorization request is unavailable", nil)
	}
	fields := &rowFields[MCPBankRequest]{row: row}
	status := MCPBankStatus{RequestID: required(fields, MCPBankRequests.ID), State: required(fields, MCPBankRequests.State)}
	sealed := required(fields, MCPBankRequests.SealedURL)
	if fields.err != nil {
		return MCPBankStatus{}, fields.err
	}
	if status.State == bankAuthorizationReady {
		value, err := deps.Sealer.Open(sealed, []byte(actor.UserID.String()))
		if err != nil {
			return MCPBankStatus{}, err
		}
		url := string(value)
		status.AuthorizationURL = &url
	}
	return status, nil
}

// RunMCPBankStart takes ownership before contacting the provider. A resumed or
// duplicated job cannot repeat a call whose outcome may already be external.
func RunMCPBankStart(ctx context.Context, system System[Principal], deps Dependencies, payload MCPBankPayload, start func(context.Context, Principal, StartBankConnectionArgs) (BankAuthorization, error)) error {
	id, err := golem.ParseUUID(payload.ID)
	if err != nil {
		return queue.Terminal(err)
	}
	user, err := golem.ParseUUID(payload.UserID)
	if err != nil {
		return queue.Terminal(err)
	}
	owned := golem.And(MCPBankRequests.ID.Eq(id), MCPBankRequests.UserID.Eq(user))
	row, found, err := system.MCPBankRequests.FindFirst(ctx, MCPBankRequests.Where(owned),
		MCPBankRequests.Select(MCPBankRequests.Bank, MCPBankRequests.Country))
	if err != nil || !found {
		return err
	}
	fields := &rowFields[MCPBankRequest]{row: row}
	args := StartBankConnectionArgs{AspspName: required(fields, MCPBankRequests.Bank), Country: required(fields, MCPBankRequests.Country)}
	if fields.err != nil {
		return fields.err
	}
	claimed, err := system.MCPBankRequests.UpdateMany(ctx, owned.And(MCPBankRequests.State.Eq(bankAuthorizationQueued), MCPBankRequests.ExpiresAt.GT(deps.Now())),
		MCPBankRequests.UpdateMany(MCPBankRequests.State.Set(bankAuthorizationUnknown)))
	if err != nil || claimed != 1 {
		return err
	}
	authorization, err := start(ctx, InternalPrincipal(user, ScopeReadWrite), args)
	if err != nil {
		return finishMCPBankRefusal(ctx, system, id, err)
	}
	sealed, err := deps.Sealer.Seal([]byte(authorization.AuthorizationURL), []byte(user.String()))
	if err != nil {
		return err
	}
	_, err = system.MCPBankRequests.Update(ctx, MCPBankRequests.ByID.Value(id),
		MCPBankRequests.Update(MCPBankRequests.State.Set(bankAuthorizationReady), MCPBankRequests.SealedURL.Set(sealed)))
	return err
}

func finishMCPBankRefusal(ctx context.Context, system System[Principal], id golem.UUID, cause error) error {
	var failure *golem.Error
	if !errors.As(cause, &failure) || !knownBankStartRefusal(failure.Reason) {
		return fmt.Errorf("bank authorization outcome is unknown: %w", cause)
	}
	_, err := system.MCPBankRequests.Update(ctx, MCPBankRequests.ByID.Value(id),
		MCPBankRequests.Update(MCPBankRequests.State.Set(bankAuthorizationRefused)))
	return err
}

func knownBankStartRefusal(reason golem.Reason) bool {
	switch reason {
	case "INVALID_BANK", "INVALID_COUNTRY", "NO_CREDENTIALS", "BANK_REJECTED", "BANK_CONNECTION_COOLDOWN":
		return true
	default:
		return false
	}
}

// purgeExpiredMCPBankRequests removes expired authorization records in bounded pages.
func purgeExpiredMCPBankRequests(ctx context.Context, system System[Principal], now time.Time) error {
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
