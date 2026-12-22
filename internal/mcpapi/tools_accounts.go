package mcpapi

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/store"
)

const (
	latestBalanceWindow = 20
	maxBalanceRows      = 2000
	balanceRangeMessage = "the date range holds too many balances; use a shorter range"
)

type balanceView struct {
	Type     string `json:"type"`
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
	AsOf     string `json:"as_of"`
}

type accountView struct {
	ID              string        `json:"id"`
	IBAN            string        `json:"iban"`
	Name            string        `json:"name"`
	Type            string        `json:"type"`
	Currency        string        `json:"currency"`
	Bank            string        `json:"bank"`
	ConnectionState string        `json:"connection_state"`
	LatestBalances  []balanceView `json:"latest_balances"`
	accountID       golem.UUID
}

type bankConnectionView struct {
	ID           string `json:"id"`
	Bank         string `json:"bank"`
	Country      string `json:"country"`
	State        string `json:"state"`
	Current      bool   `json:"current"`
	ValidUntil   string `json:"valid_until"`
	AccountCount int    `json:"account_count"`
}

type listAccountsInput struct {
	IncludeInactive bool `json:"include_inactive,omitempty" jsonschema:"also list accounts whose bank connection expired or was revoked"`
}

type listAccountsOutput struct {
	Accounts []accountView `json:"accounts"`
}

type balanceHistoryInput struct {
	AccountID string `json:"account_id" jsonschema:"id of the account, from list_accounts"`
	From      string `json:"from" jsonschema:"first day, YYYY-MM-DD"`
	To        string `json:"to" jsonschema:"last day, YYYY-MM-DD; at most 366 days after from"`
}

type balanceHistoryOutput struct {
	Balances []balanceView `json:"balances"`
}

type listBankConnectionsInput struct{}

type listBankConnectionsOutput struct {
	Connections []bankConnectionView `json:"connections"`
}

func (s *server) addAccountTools() {
	register(s, toolSpec{name: "list_accounts", description: "List the bank accounts with their bank connection state and latest balances."}, listAccounts)
	register(s, toolSpec{name: "get_balance_history", description: "List the daily balances of one account over a date range of at most 366 days."}, getBalanceHistory)
	register(s, toolSpec{name: "list_bank_connections", description: "List the bank connections with their state (active, expiring, expired or revoked), whether each is the current one for its bank, its expiry and number of accounts."}, listBankConnections)
}

func listAccounts(ctx context.Context, caller *store.Caller[store.Principal], input listAccountsInput) (listAccountsOutput, error) {
	sessions, err := loadSessions(ctx, caller)
	if err != nil {
		return listAccountsOutput{}, err
	}
	names, err := store.AccountNames(ctx, caller)
	if err != nil {
		return listAccountsOutput{}, err
	}
	rows, err := caller.Accounts.FindMany(ctx,
		store.Accounts.Where(golem.All[store.Account]()),
		store.Accounts.Select(store.Accounts.ID, store.Accounts.BankSessionID, store.Accounts.IBAN, store.Accounts.AccountType, store.Accounts.Currency),
		store.Accounts.OrderBy(store.Accounts.ID.Asc()),
	)
	if err != nil {
		return listAccountsOutput{}, err
	}
	accounts := make([]accountView, 0, len(rows))
	accountCurrencies := make(map[golem.UUID]string, len(rows))
	for _, row := range rows {
		reader := readerOf(row)
		id := read(reader, store.Accounts.ID)
		session := sessions[read(reader, store.Accounts.BankSessionID)]
		view := accountView{
			ID:              id.String(),
			IBAN:            read(reader, store.Accounts.IBAN),
			Name:            names[id].DisplayName,
			Type:            read(reader, store.Accounts.AccountType),
			Currency:        read(reader, store.Accounts.Currency),
			Bank:            names[id].Bank,
			ConnectionState: string(session.State),
			accountID:       id,
		}
		if err := reader.err(); err != nil {
			return listAccountsOutput{}, err
		}
		if !session.State.Usable() && !input.IncludeInactive {
			continue
		}
		accounts = append(accounts, view)
		accountCurrencies[id] = view.Currency
	}
	fillerOnly, err := store.FillerOnlyAccounts(ctx, caller, accountCurrencies)
	if err != nil {
		return listAccountsOutput{}, err
	}
	for i, account := range accounts {
		accounts[i].LatestBalances, err = latestBalances(ctx, caller, account.accountID, fillerOnly[account.accountID])
		if err != nil {
			return listAccountsOutput{}, err
		}
	}
	slices.SortStableFunc(accounts, func(a, b accountView) int { return cmp.Compare(a.Name, b.Name) })
	return listAccountsOutput{Accounts: accounts}, nil
}

func latestBalances(ctx context.Context, caller *store.Caller[store.Principal], accountID golem.UUID, fillerOnly bool) ([]balanceView, error) {
	if fillerOnly {
		return []balanceView{}, nil
	}
	rows, err := caller.Balances.FindMany(ctx,
		store.Balances.Where(store.Balances.AccountID.Eq(accountID)),
		store.Balances.Select(balanceColumns()...),
		store.Balances.OrderBy(store.Balances.AsOf.Desc(), store.Balances.BalanceType.Asc()),
		store.Balances.Take(latestBalanceWindow),
	)
	if err != nil {
		return nil, err
	}
	balances, err := balanceViews(rows)
	if err != nil {
		return nil, err
	}
	return newestPerType(balances), nil
}

func newestPerType(newestFirst []balanceView) []balanceView {
	seen := make(map[string]bool, len(newestFirst))
	latest := make([]balanceView, 0, len(newestFirst))
	for _, balance := range newestFirst {
		if seen[balance.Type] {
			continue
		}
		seen[balance.Type] = true
		latest = append(latest, balance)
	}
	return latest
}

func getBalanceHistory(ctx context.Context, caller *store.Caller[store.Principal], input balanceHistoryInput) (balanceHistoryOutput, error) {
	const tool = "get_balance_history"
	accountID, err := parseID(tool, "account_id", input.AccountID)
	if err != nil {
		return balanceHistoryOutput{}, err
	}
	days, err := parseBoundedDayRange(tool, input.From, input.To)
	if err != nil {
		return balanceHistoryOutput{}, err
	}
	rows, err := caller.Balances.FindMany(ctx,
		store.Balances.Where(golem.And(store.Balances.AccountID.Eq(accountID), store.Balances.AsOf.GTE(days.from), store.Balances.AsOf.LTE(days.to))),
		store.Balances.Select(balanceColumns()...),
		store.Balances.OrderBy(store.Balances.AsOf.Asc(), store.Balances.BalanceType.Asc()),
		store.Balances.Take(maxBalanceRows+1),
	)
	if err != nil {
		return balanceHistoryOutput{}, err
	}
	if len(rows) > maxBalanceRows {
		return balanceHistoryOutput{}, invalidInput(tool, "to", balanceRangeMessage)
	}
	balances, err := balanceViews(rows)
	if err != nil {
		return balanceHistoryOutput{}, err
	}
	return balanceHistoryOutput{Balances: balances}, nil
}

func balanceColumns() []golem.Selection[store.Balance] {
	return []golem.Selection[store.Balance]{store.Balances.BalanceType, store.Balances.Amount, store.Balances.Currency, store.Balances.AsOf}
}

func balanceViews(rows []golem.Row[store.Balance]) ([]balanceView, error) {
	views := make([]balanceView, 0, len(rows))
	for _, row := range rows {
		reader := readerOf(row)
		view := balanceView{
			Type:     read(reader, store.Balances.BalanceType),
			Amount:   formatAmount(read(reader, store.Balances.Amount)),
			Currency: read(reader, store.Balances.Currency),
			AsOf:     read(reader, store.Balances.AsOf).String(),
		}
		if err := reader.err(); err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

func listBankConnections(ctx context.Context, caller *store.Caller[store.Principal], _ listBankConnectionsInput) (listBankConnectionsOutput, error) {
	sessions, err := loadSessions(ctx, caller)
	if err != nil {
		return listBankConnectionsOutput{}, err
	}
	counts, err := accountCountsBySession(ctx, caller)
	if err != nil {
		return listBankConnectionsOutput{}, err
	}
	connections := make([]bankConnectionView, 0, len(sessions))
	for id, session := range sessions {
		connections = append(connections, bankConnectionView{
			ID:           id.String(),
			Bank:         session.Bank,
			Country:      session.Country,
			State:        string(session.State),
			Current:      session.IsCurrent,
			ValidUntil:   session.ValidUntil.UTC().Format(time.RFC3339),
			AccountCount: counts[id],
		})
	}
	sortConnections(connections)
	return listBankConnectionsOutput{Connections: connections}, nil
}

func loadSessions(ctx context.Context, caller *store.Caller[store.Principal]) (map[golem.UUID]store.ConnectionStanding, error) {
	standings, err := store.ConnectionStandings(ctx, caller)
	if err != nil {
		return nil, err
	}
	sessions := make(map[golem.UUID]store.ConnectionStanding, len(standings))
	for _, standing := range standings {
		sessions[standing.SessionID] = standing
	}
	return sessions, nil
}

func accountCountsBySession(ctx context.Context, caller *store.Caller[store.Principal]) (map[golem.UUID]int, error) {
	rows, err := caller.Accounts.FindMany(ctx,
		store.Accounts.Where(golem.All[store.Account]()),
		store.Accounts.Select(store.Accounts.BankSessionID),
	)
	if err != nil {
		return nil, err
	}
	counts := make(map[golem.UUID]int)
	for _, row := range rows {
		reader := readerOf(row)
		counts[read(reader, store.Accounts.BankSessionID)]++
		if err := reader.err(); err != nil {
			return nil, err
		}
	}
	return counts, nil
}

func sortConnections(connections []bankConnectionView) {
	slices.SortFunc(connections, func(a, b bankConnectionView) int {
		return cmp.Or(cmp.Compare(a.Bank, b.Bank), cmp.Compare(a.ID, b.ID))
	})
}
