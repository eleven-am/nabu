package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

// ConnectionState is the standing of a bank connection as the user sees it: how
// its consent stands at a moment in time.
type ConnectionState string

const (
	// ConnectionActive is a connection whose consent is valid and not close to its
	// end.
	ConnectionActive ConnectionState = "active"
	// ConnectionExpiring is a connection whose consent is still valid but ends within
	// the warning window.
	ConnectionExpiring ConnectionState = "expiring"
	// ConnectionExpired is a connection whose consent has ended.
	ConnectionExpired ConnectionState = "expired"
	// ConnectionRevoked is a connection that was revoked or replaced by a newer one.
	ConnectionRevoked ConnectionState = "revoked"
)

// GolemEnum defines the GraphQL enum of connection states.
func (ConnectionState) GolemEnum() golem.EnumSpec[ConnectionState] {
	return golem.DefineEnum(
		golem.EnumValue(ConnectionActive, golem.GraphQLValue("active")),
		golem.EnumValue(ConnectionExpiring, golem.GraphQLValue("expiring")),
		golem.EnumValue(ConnectionExpired, golem.GraphQLValue("expired")),
		golem.EnumValue(ConnectionRevoked, golem.GraphQLValue("revoked")),
	)
}

// Usable reports whether the connection can still be used to sync: it is active
// or expiring.
func (state ConnectionState) Usable() bool {
	return state == ConnectionActive || state == ConnectionExpiring
}

// liveness ranks states for choosing between connections to the same bank: 0 for
// usable, 1 for expired, 2 for revoked. Lower is better.
func (state ConnectionState) liveness() int {
	switch state {
	case ConnectionActive, ConnectionExpiring:
		return 0
	case ConnectionExpired:
		return 1
	default:
		return 2
	}
}

// connectionStateOf derives the state of a connection at now. A revoked or
// replaced session is revoked, an expired session or one whose validity has
// passed is expired, one ending within warnWindow is expiring, anything else is
// active.
func connectionStateOf(status SessionStatus, validUntil, now time.Time, warnWindow time.Duration) ConnectionState {
	switch {
	case status == SessionRevoked || status == SessionReplaced:
		return ConnectionRevoked
	case status == SessionExpired || !validUntil.After(now):
		return ConnectionExpired
	case validUntil.Before(now.Add(warnWindow)):
		return ConnectionExpiring
	default:
		return ConnectionActive
	}
}

// connectionStateChanges lists the future moments the state will change by the
// passing of time alone: when the warning window starts for an active connection
// and when consent ends. It is empty for connections that no longer change.
func connectionStateChanges(state ConnectionState, validUntil time.Time, warnWindow time.Duration) []time.Time {
	switch state {
	case ConnectionActive:
		return []time.Time{validUntil.Add(-warnWindow), validUntil}
	case ConnectionExpiring:
		return []time.Time{validUntil}
	default:
		return []time.Time{}
	}
}

// usableSession selects sessions that are active and whose validity is still in
// the future.
func usableSession(now time.Time) golem.Predicate[BankSession] {
	return BankSessions.Status.Eq(SessionActive).And(BankSessions.ValidUntil.GT(now))
}

// expiringSession selects usable sessions whose validity ends within warnWindow.
func expiringSession(now time.Time, warnWindow time.Duration) golem.Predicate[BankSession] {
	return usableSession(now).And(BankSessions.ValidUntil.LT(now.Add(warnWindow)))
}

// lapsedActiveSession selects sessions still marked active whose validity has
// passed.
func lapsedActiveSession(now time.Time) golem.Predicate[BankSession] {
	return BankSessions.Status.Eq(SessionActive).And(BankSessions.ValidUntil.LTE(now))
}

// bankConnection is the part of a bank session needed to judge its standing: its
// owner, bank, country, status and validity.
type bankConnection struct {
	id         golem.UUID
	userID     golem.UUID
	bank       string
	country    string
	status     SessionStatus
	validUntil time.Time
}

// bankConnectionColumns lists the session columns bankConnectionOf reads.
func bankConnectionColumns() []golem.Selection[BankSession] {
	return []golem.Selection[BankSession]{BankSessions.ID, BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil}
}

// bankConnectionOf reads a bankConnection from a row selected with
// bankConnectionColumns, returning errIncompleteRow when a column is missing.
func bankConnectionOf(row golem.Row[BankSession]) (bankConnection, error) {
	id, idOK := golem.Value(row, BankSessions.ID).Get()
	userID, userOK := golem.Value(row, BankSessions.UserID).Get()
	bank, bankOK := golem.Value(row, BankSessions.AspspName).Get()
	country, countryOK := golem.Value(row, BankSessions.AspspCountry).Get()
	status, statusOK := golem.Value(row, BankSessions.Status).Get()
	validUntil, validOK := golem.Value(row, BankSessions.ValidUntil).Get()
	if !idOK || !userOK || !bankOK || !countryOK || !statusOK || !validOK {
		return bankConnection{}, errIncompleteRow
	}
	return bankConnection{id: id, userID: userID, bank: bank, country: country, status: status, validUntil: validUntil}, nil
}

// bankConnectionsOf reads bankConnections from rows, keeping their order.
func bankConnectionsOf(rows []golem.Row[BankSession]) ([]bankConnection, error) {
	connections := make([]bankConnection, len(rows))
	for i, row := range rows {
		connection, err := bankConnectionOf(row)
		if err != nil {
			return nil, err
		}
		connections[i] = connection
	}
	return connections, nil
}

// stateAt returns the connection's state at now for the given warning window.
func (connection bankConnection) stateAt(now time.Time, warnWindow time.Duration) ConnectionState {
	return connectionStateOf(connection.status, connection.validUntil, now, warnWindow)
}

// bankAccess is what a user needs to know about their access to a bank: its
// state, when consent ends and when the state next changes.
type bankAccess struct {
	state      ConnectionState
	validUntil time.Time
	changes    []time.Time
}

// accessAt returns the connection's bankAccess at now.
func (connection bankConnection) accessAt(now time.Time, warnWindow time.Duration) bankAccess {
	state := connection.stateAt(now, warnWindow)
	return bankAccess{state: state, validUntil: connection.validUntil, changes: connectionStateChanges(state, connection.validUntil, warnWindow)}
}

// bankKey identifies the bank a connection is to: the owner, the country and the
// bank name, ignoring case and surrounding spaces. Connections with the same key
// are successive connections to one bank.
func (connection bankConnection) bankKey() string {
	return connection.userID.String() + "|" + strings.ToUpper(strings.TrimSpace(connection.country)) + "|" + strings.ToLower(strings.TrimSpace(connection.bank))
}

// outranks reports whether this connection is a better current connection to its
// bank than the other: a more usable state first, then the later validity, then
// the greater ID.
func (connection bankConnection) outranks(other bankConnection, now time.Time) bool {
	mine, theirs := connection.stateAt(now, 0).liveness(), other.stateAt(now, 0).liveness()
	if mine != theirs {
		return mine < theirs
	}
	if !connection.validUntil.Equal(other.validUntil) {
		return connection.validUntil.After(other.validUntil)
	}
	return connection.id.String() > other.id.String()
}

// bankCurrents maps each session to the session that is the current connection to
// the same bank.
type bankCurrents map[golem.UUID]golem.UUID

// currentOfEachBank picks, among the connections to each bank, the one that
// outranks the others at now, and maps every connection to its bank's pick.
func currentOfEachBank(connections []bankConnection, now time.Time) bankCurrents {
	winners := make(map[string]bankConnection, len(connections))
	for _, connection := range connections {
		key := connection.bankKey()
		if winner, seen := winners[key]; !seen || connection.outranks(winner, now) {
			winners[key] = connection
		}
	}
	currents := make(bankCurrents, len(connections))
	for _, connection := range connections {
		currents[connection.id] = winners[connection.bankKey()].id
	}
	return currents
}

// isCurrent reports whether the session is known and is its bank's current
// connection.
func (currents bankCurrents) isCurrent(sessionID golem.UUID) bool {
	current, known := currents[sessionID]
	return known && current == sessionID
}

// connectionsOfOwners reads every bank connection of the given owners, ordered by
// ID, through the given reader. It returns none for no owners.
func connectionsOfOwners(ctx context.Context, sessions bankSessionReader, owners []golem.UUID) ([]bankConnection, error) {
	if len(owners) == 0 {
		return nil, nil
	}
	rows, err := sessions.FindMany(ctx,
		BankSessions.Where(BankSessions.UserID.In(owners...)),
		BankSessions.OrderBy(BankSessions.ID.Asc()),
		BankSessions.Select(bankConnectionColumns()...),
	)
	if err != nil {
		return nil, err
	}
	return bankConnectionsOf(rows)
}

// ConnectionStanding is one bank session as the caller sees it: the bank, when
// consent ends, its state and whether it is the current connection to that bank.
type ConnectionStanding struct {
	SessionID  golem.UUID
	Bank       string
	Country    string
	ValidUntil time.Time
	State      ConnectionState
	IsCurrent  bool
}

// ConnectionStandings returns the standing of every bank session visible to the
// caller, ordered by session ID, with states judged at the installed clock and
// consent warning window. It fails with ErrDependenciesNotInstalled or a read
// failure.
func ConnectionStandings(ctx context.Context, caller *Caller[Principal]) ([]ConnectionStanding, error) {
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	rows, err := caller.BankSessions.FindMany(ctx,
		BankSessions.Where(golem.All[BankSession]()),
		BankSessions.OrderBy(BankSessions.ID.Asc()),
		BankSessions.Select(bankConnectionColumns()...),
	)
	if err != nil {
		return nil, err
	}
	connections, err := bankConnectionsOf(rows)
	if err != nil {
		return nil, err
	}
	now := deps.Now()
	currents := currentOfEachBank(connections, now)
	standings := make([]ConnectionStanding, len(connections))
	for i, connection := range connections {
		standings[i] = ConnectionStanding{
			SessionID:  connection.id,
			Bank:       connection.bank,
			Country:    connection.country,
			ValidUntil: connection.validUntil,
			State:      connection.stateAt(now, deps.Policy.ConsentWarnWindow),
			IsCurrent:  currents.isCurrent(connection.id),
		}
	}
	return standings, nil
}

// State resolves the BankSession state field for one session at the installed
// clock. It returns errIncompleteRow when the status or validity was not
// selected.
func (BankSession) State(_ context.Context, row golem.Row[BankSession], _ BankSessionFieldArgs) (ConnectionState, error) {
	deps, err := installed()
	if err != nil {
		return "", err
	}
	status, statusOK := golem.Value(row, BankSessions.Status).Get()
	validUntil, validOK := golem.Value(row, BankSessions.ValidUntil).Get()
	if !statusOK || !validOK {
		return "", errIncompleteRow
	}
	return connectionStateOf(status, validUntil, deps.Now(), deps.Policy.ConsentWarnWindow), nil
}

// banksAround holds the connections of the owners of some sessions, and which of
// them is current for each, so a session can be judged against the other sessions
// to its bank.
type banksAround struct {
	connections map[golem.UUID]bankConnection
	currents    bankCurrents
}

// loadBanksAround reads, through the bound system, all connections of the owners
// of the given sessions and computes the current connection of each bank at now.
// It returns empty banksAround for no sessions.
func loadBanksAround(ctx context.Context, sessionIDs []golem.UUID, now time.Time) (banksAround, error) {
	if len(sessionIDs) == 0 {
		return banksAround{}, nil
	}
	system, err := boundSystem()
	if err != nil {
		return banksAround{}, err
	}
	asked, err := system.BankSessions.FindMany(ctx, BankSessions.Where(BankSessions.ID.In(sessionIDs...)), BankSessions.Select(BankSessions.UserID))
	if err != nil {
		return banksAround{}, err
	}
	owners := make([]golem.UUID, 0, len(asked))
	for _, row := range asked {
		owner, ok := golem.Value(row, BankSessions.UserID).Get()
		if !ok {
			return banksAround{}, errIncompleteRow
		}
		if !slices.Contains(owners, owner) {
			owners = append(owners, owner)
		}
	}
	connections, err := connectionsOfOwners(ctx, system.BankSessions, owners)
	if err != nil {
		return banksAround{}, err
	}
	byID := make(map[golem.UUID]bankConnection, len(connections))
	for _, connection := range connections {
		byID[connection.id] = connection
	}
	return banksAround{connections: byID, currents: currentOfEachBank(connections, now)}, nil
}

// currentOf returns the current connection to the same bank as the session, and
// whether the session is known.
func (banks banksAround) currentOf(sessionID golem.UUID) (bankConnection, bool) {
	current, known := banks.currents[sessionID]
	if !known {
		return bankConnection{}, false
	}
	connection, found := banks.connections[current]
	return connection, found
}

// LoadBankSessionCurrents is the batched loader of the BankSession
// currentSessionId GraphQL field. It returns, for each known session, the ID of
// the current session to the same bank.
func LoadBankSessionCurrents(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID]golem.UUID, error) {
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	banks, err := loadBanksAround(ctx, sessionIDs, deps.Now())
	if err != nil {
		return nil, err
	}
	currents := make(map[golem.UUID]golem.UUID, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		if current, known := banks.currentOf(sessionID); known {
			currents[sessionID] = current.id
		}
	}
	return currents, nil
}

// bankAccessOfEach returns one value of the bank access of the current
// connection for each session, so every session of a bank shows the state of the
// bank. It returns errIncompleteRow for a session that cannot be found.
func bankAccessOfEach[V any](ctx context.Context, sessionIDs []golem.UUID, pick func(bankAccess) V) (map[golem.UUID]V, error) {
	deps, err := installed()
	if err != nil {
		return nil, err
	}
	now := deps.Now()
	banks, err := loadBanksAround(ctx, sessionIDs, now)
	if err != nil {
		return nil, err
	}
	picked := make(map[golem.UUID]V, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		current, known := banks.currentOf(sessionID)
		if !known {
			return nil, errIncompleteRow
		}
		picked[sessionID] = pick(current.accessAt(now, deps.Policy.ConsentWarnWindow))
	}
	return picked, nil
}

// LoadBankSessionBankStates is the batched loader of the BankSession bankState
// GraphQL field: the state of the current connection to each session's bank.
func LoadBankSessionBankStates(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID]ConnectionState, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) ConnectionState { return access.state })
}

// LoadBankSessionBankValidUntils is the batched loader of the BankSession
// bankValidUntil GraphQL field: when consent of the current connection to each
// session's bank ends.
func LoadBankSessionBankValidUntils(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID]time.Time, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) time.Time { return access.validUntil })
}

// LoadBankSessionBankStateChanges is the batched loader of the BankSession
// bankStateChanges GraphQL field: when the state of the current connection to
// each session's bank next changes.
func LoadBankSessionBankStateChanges(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID][]time.Time, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) []time.Time { return access.changes })
}

// LoadBankSessionIsCurrent is the batched loader of the BankSession isCurrent
// GraphQL field: whether each session is the current connection to its bank.
func LoadBankSessionIsCurrent(ctx context.Context, sessionIDs []golem.UUID, args BankSessionFieldArgs) (map[golem.UUID]bool, error) {
	currents, err := LoadBankSessionCurrents(ctx, sessionIDs, args)
	if err != nil {
		return nil, err
	}
	flags := make(map[golem.UUID]bool, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		flags[sessionID] = bankCurrents(currents).isCurrent(sessionID)
	}
	return flags, nil
}
