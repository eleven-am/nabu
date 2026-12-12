package server

import (
	"context"
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	_ "github.com/ncruces/go-sqlite3/driver"

	"github.com/eleven-am/nabu/internal/config"
	"github.com/eleven-am/nabu/internal/server/servertest"
)

const (
	schemaBeforeRecordSourceRemoval = "testdata/schema-0002.sql"

	seededUser          = "8bb68576-3566-45cf-b030-4a2ba66c5477"
	seededGroceries     = "8f0e5686-dda8-4010-9b6e-5adc11d138cd"
	seededSubscriptions = "c3c1725d-2583-4930-bd42-99a93d5894a5"
	legacyCardRecord    = "cf74ef45-8074-4ff2-a93a-d93cfedfca08"
	legacyNamedRecord   = "cdf081c2-ae6e-4924-b5f5-8f9bf13b25b9"
	syncedManualRecord  = "ae972acb-aa29-462f-9bfe-792f850f8a77"
	knownNameCardEvent  = "5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f01"
	knownNameOnlyEvent  = "5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f02"
	manualEvent         = "5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f03"
	tabMember           = "7a1e2b3c-4d5e-4f60-8172-93a4b5c6d7e8"
)

var upgradedTables = []string{"records", "events", "tabs", "tab_members"}

const legacyLedgerRows = `
INSERT INTO users (id, username, password_hash, role, created_at, updated_at)
VALUES ('8bb68576-3566-45cf-b030-4a2ba66c5477', 'alice', 'hash', 'admin', 1793664000000000, 1793664000000000);
INSERT INTO bank_sessions (id, user_id, external_session_id, aspsp_name, aspsp_country, valid_until, created_at, updated_at)
VALUES ('29199eb3-3342-48e2-b7d0-64f05e67c9b5', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'session-1', 'Boursorama', 'FR', 1809388800000000, 1793664000000000, 1793664000000000);
INSERT INTO accounts (id, user_id, bank_session_id, account_key, external_id, iban, name, currency, account_type, created_at, updated_at)
VALUES ('6d7dae5f-c70b-4624-901e-a6385ab42e8c', '8bb68576-3566-45cf-b030-4a2ba66c5477', '29199eb3-3342-48e2-b7d0-64f05e67c9b5',
        'current', 'acc-1', 'FR7612345678901234567890123', 'Current', 'EUR', 'CACC', 1793664000000000, 1793664000000000);
INSERT INTO categories (id, user_id, name, color, builtin_key, created_at, updated_at) VALUES
('8f0e5686-dda8-4010-9b6e-5adc11d138cd', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'Groceries', 'olive', 'groceries', 1793664000000000, 1793664000000000),
('c3c1725d-2583-4930-bd42-99a93d5894a5', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'Subscriptions', 'terracotta', 'subscriptions', 1793664000000000, 1793664000000000);
INSERT INTO events (id, user_id, kind, move_kind, date, week, month, amount, currency, direction, account_id, face_record_id, counter_label,
                    payee_key, category_id, category_reason, grouped_by, doubt, status, description, counted, spend, received) VALUES
('5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f01', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'purchase', 'none', '2026-11-03', '2026-11-02', '2026-11-01', 12500, 'EUR', 'DBIT',
 '6d7dae5f-c70b-4624-901e-a6385ab42e8c', 'cf74ef45-8074-4ff2-a93a-d93cfedfca08', '', 'carrefour', '8f0e5686-dda8-4010-9b6e-5adc11d138cd', 'known_name',
 'otherMoneyOut', 'none', 'booked', 'Carrefour', 1, 12500, 0),
('5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f02', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'purchase', 'none', '2026-11-04', '2026-11-02', '2026-11-01', 13990, 'EUR', 'DBIT',
 '6d7dae5f-c70b-4624-901e-a6385ab42e8c', 'cdf081c2-ae6e-4924-b5f5-8f9bf13b25b9', '', 'netflix', 'c3c1725d-2583-4930-bd42-99a93d5894a5', 'known_name',
 'otherMoneyOut', 'none', 'booked', 'Netflix', 1, 13990, 0),
('5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f03', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'purchase', 'none', '2026-11-05', '2026-11-02', '2026-11-01', 4000, 'EUR', 'DBIT',
 '6d7dae5f-c70b-4624-901e-a6385ab42e8c', 'ae972acb-aa29-462f-9bfe-792f850f8a77', '', 'sncf', '8f0e5686-dda8-4010-9b6e-5adc11d138cd', 'manual',
 'otherMoneyOut', 'none', 'booked', 'SNCF', 1, 4000, 0);
INSERT INTO records (id, user_id, account_id, entry_reference, transaction_id, status, booking_date, amount, currency, direction, balance_after_currency,
                     creditor_name, debtor_name, creditor_iban, debtor_iban, creditor_account_other, debtor_account_other, creditor_agent_bic,
                     creditor_agent_name, debtor_agent_bic, debtor_agent_name, bank_code, bank_sub_code, bank_code_description,
                     merchant_category_code, reference_number, reference_number_schema, remittance_information, exchange_rate,
                     instructed_currency, note, raw, source, identity_key, effective_date, event_id, created_at, updated_at) VALUES
('cf74ef45-8074-4ff2-a93a-d93cfedfca08', '8bb68576-3566-45cf-b030-4a2ba66c5477', '6d7dae5f-c70b-4624-901e-a6385ab42e8c', '', 'TX-1', 'booked', '2026-11-03',
 12500, 'EUR', 'DBIT', '', 'Carrefour', '', '', '', '', '', '', '', '', '', '', '', '', '5411', '', '', 'CARTE 03/11/26 CARREFOUR', '', '', '',
 '{}', 'legacy', 'txn:TX-1', '2026-11-03', '5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f01', 1793664000000000, 1793664000000000),
('cdf081c2-ae6e-4924-b5f5-8f9bf13b25b9', '8bb68576-3566-45cf-b030-4a2ba66c5477', '6d7dae5f-c70b-4624-901e-a6385ab42e8c', '', 'TX-2', 'booked', '2026-11-04',
 13990, 'EUR', 'DBIT', '', 'Netflix', '', '', '', '', '', '', '', '', '', '', '', '', '', '', '', 'CARTE 04/11/26 NETFLIX.COM', '', '', '',
 '{}', 'legacy', 'txn:TX-2', '2026-11-04', '5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f02', 1793664000000000, 1793664000000000),
('ae972acb-aa29-462f-9bfe-792f850f8a77', '8bb68576-3566-45cf-b030-4a2ba66c5477', '6d7dae5f-c70b-4624-901e-a6385ab42e8c', 'ER-3', '', 'booked', '2026-11-05',
 4000, 'EUR', 'DBIT', '', 'SNCF', '', '', '', '', '', '', '', '', '', '', '', '', '', '', '', 'CARTE 05/11/26 SNCF', '', '', '',
 '{}', 'sync', 'ref:ER-3', '2026-11-05', '5d0c4f3e-9b1a-4c7e-8f2d-1a6b3c9e7f03', 1793664000000000, 1793664000000000);
INSERT INTO tabs (id, user_id, name, created_at, updated_at)
VALUES ('7a1e2b3c-4d5e-4f60-8172-93a4b5c6d7e0', '8bb68576-3566-45cf-b030-4a2ba66c5477', 'Weekend away', 1793664000000000, 1793664000000000);
INSERT INTO tab_members (id, user_id, tab_id, record_id, created_at)
VALUES ('7a1e2b3c-4d5e-4f60-8172-93a4b5c6d7e8', '8bb68576-3566-45cf-b030-4a2ba66c5477', '7a1e2b3c-4d5e-4f60-8172-93a4b5c6d7e0',
        'cf74ef45-8074-4ff2-a93a-d93cfedfca08', 1793664000000000);
`

type upgradedEvent struct {
	id       string
	category sql.NullString
	reason   string
}

func TestUpgradingALedgerWithLegacyRecordsClearsKnownNameReasonsAndKeepsEveryRow(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "nabu.db")
	seedDatabase(t, databasePath, schemaBeforeRecordSourceRemoval, legacyLedgerRows)
	before := rowCounts(t, databasePath)

	if err := applyMigrations(context.Background(), newLogger(&servertest.LogBuffer{}), servertest.GolemBin(t), databasePath, config.SQLiteLocal); err != nil {
		t.Fatalf("upgrade the database: %v", err)
	}

	if after := rowCounts(t, databasePath); !maps.Equal(after, before) {
		t.Errorf("row counts after the upgrade = %v, want %v", after, before)
	}
	raw := openRaw(t, databasePath)
	var tabbedRecord string
	if err := raw.QueryRow(`SELECT record_id FROM tab_members WHERE id = ?`, tabMember).Scan(&tabbedRecord); err != nil || tabbedRecord != legacyCardRecord {
		t.Errorf("tab member after the upgrade holds %q (err %v), want record %s", tabbedRecord, err, legacyCardRecord)
	}
	if columns := columnsOf(t, raw, "records"); slices.Contains(columns, "source") {
		t.Errorf("records columns after the upgrade = %v, want no source", columns)
	}
	want := []upgradedEvent{
		{id: knownNameCardEvent, category: sql.NullString{String: seededGroceries, Valid: true}, reason: "none"},
		{id: knownNameOnlyEvent, category: sql.NullString{String: seededSubscriptions, Valid: true}, reason: "none"},
		{id: manualEvent, category: sql.NullString{String: seededGroceries, Valid: true}, reason: "manual"},
	}
	if got := upgradedEvents(t, raw); !slices.Equal(got, want) {
		t.Errorf("events after the upgrade = %+v, want %+v", got, want)
	}
	links := map[string]string{legacyCardRecord: knownNameCardEvent, legacyNamedRecord: knownNameOnlyEvent, syncedManualRecord: manualEvent}
	for record, event := range links {
		var linked sql.NullString
		if err := raw.QueryRow(`SELECT event_id FROM records WHERE id = ?`, record).Scan(&linked); err != nil || linked.String != event {
			t.Errorf("record %s links to %v (err %v), want event %s", record, linked, err, event)
		}
	}
}

func seedDatabase(t *testing.T, databasePath, schemaFixture, rows string) {
	t.Helper()
	schema, err := os.ReadFile(schemaFixture)
	if err != nil {
		t.Fatalf("read the schema fixture: %v", err)
	}
	raw := openRaw(t, databasePath)
	if _, err := raw.Exec(string(schema)); err != nil {
		t.Fatalf("load the schema fixture: %v", err)
	}
	if _, err := raw.Exec(rows); err != nil {
		t.Fatalf("seed the ledger rows: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close the seeded database: %v", err)
	}
}

func rowCounts(t *testing.T, databasePath string) map[string]int {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+databasePath)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = raw.Close() }()
	counts := make(map[string]int, len(upgradedTables))
	for _, table := range upgradedTables {
		var count int
		if err := raw.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&count); err != nil {
			t.Fatalf("count the rows of %s: %v", table, err)
		}
		counts[table] = count
	}
	return counts
}

func openRaw(t *testing.T, databasePath string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite3", "file:"+databasePath)
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return raw
}

func columnsOf(t *testing.T, raw *sql.DB, table string) []string {
	t.Helper()
	rows, err := raw.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		t.Fatalf("read the columns of %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			t.Fatalf("scan a column of %s: %v", table, err)
		}
		columns = append(columns, column)
	}
	return columns
}

func upgradedEvents(t *testing.T, raw *sql.DB) []upgradedEvent {
	t.Helper()
	rows, err := raw.Query(`SELECT id, category_id, category_reason FROM events WHERE user_id = ? ORDER BY id`, seededUser)
	if err != nil {
		t.Fatalf("read the upgraded events: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var events []upgradedEvent
	for rows.Next() {
		var event upgradedEvent
		if err := rows.Scan(&event.id, &event.category, &event.reason); err != nil {
			t.Fatalf("scan an upgraded event: %v", err)
		}
		events = append(events, event)
	}
	return events
}
