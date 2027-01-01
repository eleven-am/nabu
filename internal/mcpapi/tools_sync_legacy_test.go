package mcpapi

import (
	"context"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	defaultSyncStatusLimit = 5
	maxSyncStatusLimit     = 20
)

// syncRunView is one bank synchronisation run with its status and counts.
type syncRunView struct {
	ID                   string `json:"id"`
	Trigger              string `json:"trigger"`
	Status               string `json:"status"`
	RequestedAt          string `json:"requested_at"`
	StartedAt            string `json:"started_at,omitempty"`
	FinishedAt           string `json:"finished_at,omitempty"`
	AccountsSynced       int32  `json:"accounts_synced"`
	AccountsFailed       int32  `json:"accounts_failed"`
	TransactionsIngested int32  `json:"transactions_ingested"`
	EntriesSkipped       int32  `json:"entries_skipped"`
	ErrorCode            string `json:"error_code,omitempty"`
}

// syncStatusInput limits how many of the latest runs are returned.
type syncStatusInput struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many of the latest runs to return, default 5, at most 20"`
}

type syncStatusOutput struct {
	Runs []syncRunView `json:"runs"`
}

// requestSyncInput optionally restricts a sync to one bank connection.
type requestSyncInput struct {
	BankSessionID string `json:"bank_session_id,omitempty" jsonschema:"sync only this bank connection, as listed by list_bank_connections; leave out to sync every bank"`
}

type requestSyncOutput struct {
	Run syncRunView `json:"run"`
}

// startBankConnectionInput names the bank and its country, as list_banks returns them.
type startBankConnectionInput struct {
	AspspName string `json:"aspsp_name" jsonschema:"bank name exactly as returned by list_banks"`
	Country   string `json:"country" jsonschema:"two-letter country code of the bank"`
}

type startBankConnectionOutput struct {
	AuthorizationURL string `json:"authorization_url" jsonschema:"open this address in a browser to authorise the connection at the bank"`
}

// addSyncTools registers sync_status (read-only) and the write tools
// request_sync and start_bank_connection.
func (s *server) addSyncTools() {
	register(s, toolSpec{name: "sync_status", description: "Show the latest synchronisation runs with their status and counts."}, syncStatus)
	register(s, toolSpec{name: "request_sync", description: "Request a synchronisation now, of every connected bank or of one bank connection. Needs a read_write credential.", write: true}, requestSync)
	register(s, toolSpec{name: "start_bank_connection", description: "Start connecting a bank and return the authorization address to open. Needs a read_write credential.", write: true}, startBankConnection)
}

// syncStatus is the sync_status tool (read-only): the latest runs, newest
// first, 5 by default and at most 20.
func syncStatus(ctx context.Context, caller *store.Caller[store.Principal], input syncStatusInput) (syncStatusOutput, error) {
	limit, err := boundedLimit("sync_status", input.Limit, defaultSyncStatusLimit, maxSyncStatusLimit)
	if err != nil {
		return syncStatusOutput{}, err
	}
	rows, err := caller.SyncRuns.FindMany(ctx,
		store.SyncRuns.Where(golem.All[store.SyncRun]()),
		store.SyncRuns.Select(syncRunColumns()...),
		store.SyncRuns.OrderBy(store.SyncRuns.RequestedAt.Desc(), store.SyncRuns.ID.Desc()),
		store.SyncRuns.Take(limit),
	)
	if err != nil {
		return syncStatusOutput{}, err
	}
	runs := make([]syncRunView, 0, len(rows))
	for _, row := range rows {
		run, err := syncRunViewOf(row)
		if err != nil {
			return syncStatusOutput{}, err
		}
		runs = append(runs, run)
	}
	return syncStatusOutput{Runs: runs}, nil
}

// requestSync is the request_sync tool (write). It asks the store to start a
// synchronisation of every bank, or of one bank connection, and returns the run
// as recorded; it does not wait for the run to finish.
func requestSync(ctx context.Context, caller *store.Caller[store.Principal], input requestSyncInput) (requestSyncOutput, error) {
	var args store.RequestSyncArgs
	if input.BankSessionID != "" {
		session, err := parseID("request_sync", "bank_session_id", input.BankSessionID)
		if err != nil {
			return requestSyncOutput{}, err
		}
		args.BankSessionID = golem.InputValueOf(session)
	}
	row, err := store.Mutate(ctx, caller, store.RequestSync, args)
	if err != nil {
		return requestSyncOutput{}, err
	}
	run, err := syncRunViewOf(row)
	if err != nil {
		return requestSyncOutput{}, err
	}
	return requestSyncOutput{Run: run}, nil
}

// startBankConnection is the start_bank_connection tool (write). The store
// starts the bank authorisation and the tool returns the address the user must
// open to approve it at the bank.
func startBankConnection(ctx context.Context, caller *store.Caller[store.Principal], input startBankConnectionInput) (startBankConnectionOutput, error) {
	authorization, err := store.Mutate(ctx, caller, store.StartBankConnection, store.StartBankConnectionArgs{AspspName: input.AspspName, Country: input.Country})
	if err != nil {
		return startBankConnectionOutput{}, err
	}
	return startBankConnectionOutput{AuthorizationURL: authorization.AuthorizationURL}, nil
}

// syncRunColumns lists the run columns a syncRunView needs.
func syncRunColumns() []golem.Selection[store.SyncRun] {
	return []golem.Selection[store.SyncRun]{
		store.SyncRuns.ID, store.SyncRuns.Trigger, store.SyncRuns.Status, store.SyncRuns.RequestedAt,
		store.SyncRuns.StartedAt, store.SyncRuns.FinishedAt, store.SyncRuns.AccountsSynced, store.SyncRuns.AccountsFailed,
		store.SyncRuns.TransactionsIngested, store.SyncRuns.EntriesSkipped, store.SyncRuns.ErrorCode,
	}
}

// syncRunViewOf converts a run row to a view; start, finish and error code are set
// only when present.
func syncRunViewOf(row golem.Row[store.SyncRun]) (syncRunView, error) {
	reader := readerOf(row)
	view := syncRunView{
		ID:                   read(reader, store.SyncRuns.ID).String(),
		Trigger:              string(read(reader, store.SyncRuns.Trigger)),
		Status:               string(read(reader, store.SyncRuns.Status)),
		RequestedAt:          read(reader, store.SyncRuns.RequestedAt).UTC().Format(time.RFC3339),
		AccountsSynced:       read(reader, store.SyncRuns.AccountsSynced),
		AccountsFailed:       read(reader, store.SyncRuns.AccountsFailed),
		TransactionsIngested: read(reader, store.SyncRuns.TransactionsIngested),
		EntriesSkipped:       read(reader, store.SyncRuns.EntriesSkipped),
	}
	if startedAt, present := readOptional(reader, store.SyncRuns.StartedAt); present {
		view.StartedAt = startedAt.UTC().Format(time.RFC3339)
	}
	if finishedAt, present := readOptional(reader, store.SyncRuns.FinishedAt); present {
		view.FinishedAt = finishedAt.UTC().Format(time.RFC3339)
	}
	if code, present := readOptional(reader, store.SyncRuns.ErrorCode); present {
		view.ErrorCode = code
	}
	return view, reader.err()
}
