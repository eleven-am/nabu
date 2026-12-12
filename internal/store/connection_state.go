package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
)

type ConnectionState string

const (
	ConnectionActive   ConnectionState = "active"
	ConnectionExpiring ConnectionState = "expiring"
	ConnectionExpired  ConnectionState = "expired"
	ConnectionRevoked  ConnectionState = "revoked"
)

func (ConnectionState) GolemEnum() golem.EnumSpec[ConnectionState] {
	return golem.DefineEnum(
		golem.EnumValue(ConnectionActive, golem.GraphQLValue("active")),
		golem.EnumValue(ConnectionExpiring, golem.GraphQLValue("expiring")),
		golem.EnumValue(ConnectionExpired, golem.GraphQLValue("expired")),
		golem.EnumValue(ConnectionRevoked, golem.GraphQLValue("revoked")),
	)
}

func (state ConnectionState) Usable() bool {
	return state == ConnectionActive || state == ConnectionExpiring
}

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

func usableSession(now time.Time) golem.Predicate[BankSession] {
	return BankSessions.Status.Eq(SessionActive).And(BankSessions.ValidUntil.GT(now))
}

func expiringSession(now time.Time, warnWindow time.Duration) golem.Predicate[BankSession] {
	return usableSession(now).And(BankSessions.ValidUntil.LT(now.Add(warnWindow)))
}

func lapsedActiveSession(now time.Time) golem.Predicate[BankSession] {
	return BankSessions.Status.Eq(SessionActive).And(BankSessions.ValidUntil.LTE(now))
}

type bankConnection struct {
	id         golem.UUID
	userID     golem.UUID
	bank       string
	country    string
	status     SessionStatus
	validUntil time.Time
}

func bankConnectionColumns() []golem.Selection[BankSession] {
	return []golem.Selection[BankSession]{BankSessions.ID, BankSessions.UserID, BankSessions.AspspName, BankSessions.AspspCountry, BankSessions.Status, BankSessions.ValidUntil}
}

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

func (connection bankConnection) stateAt(now time.Time, warnWindow time.Duration) ConnectionState {
	return connectionStateOf(connection.status, connection.validUntil, now, warnWindow)
}

type bankAccess struct {
	state      ConnectionState
	validUntil time.Time
	changes    []time.Time
}

func (connection bankConnection) accessAt(now time.Time, warnWindow time.Duration) bankAccess {
	state := connection.stateAt(now, warnWindow)
	return bankAccess{state: state, validUntil: connection.validUntil, changes: connectionStateChanges(state, connection.validUntil, warnWindow)}
}

func (connection bankConnection) bankKey() string {
	return connection.userID.String() + "|" + strings.ToUpper(strings.TrimSpace(connection.country)) + "|" + strings.ToLower(strings.TrimSpace(connection.bank))
}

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

type bankCurrents map[golem.UUID]golem.UUID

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

func (currents bankCurrents) isCurrent(sessionID golem.UUID) bool {
	current, known := currents[sessionID]
	return known && current == sessionID
}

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

type ConnectionStanding struct {
	SessionID  golem.UUID
	Bank       string
	Country    string
	ValidUntil time.Time
	State      ConnectionState
	IsCurrent  bool
}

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

type banksAround struct {
	connections map[golem.UUID]bankConnection
	currents    bankCurrents
}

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

func (banks banksAround) currentOf(sessionID golem.UUID) (bankConnection, bool) {
	current, known := banks.currents[sessionID]
	if !known {
		return bankConnection{}, false
	}
	connection, found := banks.connections[current]
	return connection, found
}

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

func LoadBankSessionBankStates(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID]ConnectionState, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) ConnectionState { return access.state })
}

func LoadBankSessionBankValidUntils(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID]time.Time, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) time.Time { return access.validUntil })
}

func LoadBankSessionBankStateChanges(ctx context.Context, sessionIDs []golem.UUID, _ BankSessionFieldArgs) (map[golem.UUID][]time.Time, error) {
	return bankAccessOfEach(ctx, sessionIDs, func(access bankAccess) []time.Time { return access.changes })
}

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
