package mcpapi_test

import (
	"strings"
	"testing"

	"github.com/eleven-am/nabu/internal/store"
	"github.com/eleven-am/nabu/internal/store/storetest"
)

type tabResult struct {
	Tab struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Note         string `json:"note"`
		First        string `json:"first"`
		Last         string `json:"last"`
		Transactions int    `json:"transactions"`
		Totals       []struct {
			Currency string `json:"currency"`
			Spent    string `json:"spent"`
		} `json:"totals"`
	} `json:"tab"`
}

type tabList struct {
	Tabs []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Transactions int    `json:"transactions"`
	} `json:"tabs"`
	Truncated bool `json:"truncated"`
}

func TestATabIsCreatedFilledListedPrintedAndEmptied(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	l := seedLedger(t, env, alice, "Checking")
	l.post(t, env, booking{external: "t1", date: "2026-11-28", amount: "182.60", direction: store.DirectionDebit, merchant: "RH Paris"})
	l.post(t, env, booking{external: "t2", date: "2026-12-02", amount: "102.70", direction: store.DirectionDebit, merchant: "Tower of London"})
	c := connect(t, env, alice, store.ScopeReadWrite)
	var page namedTransactionPage
	c.succeed(t, "list_transactions", map[string]any{"from": "2026-11-01", "to": "2026-12-31"}, &page)
	events := []string{page.Transactions[0].EventID, page.Transactions[1].EventID}

	var created tabResult
	c.succeed(t, "create_tab", map[string]any{"name": "London & Paris", "note": "Trip"}, &created)
	var filled tabResult
	c.succeed(t, "add_to_tab", map[string]any{"tab_id": created.Tab.ID, "event_ids": events}, &filled)
	if filled.Tab.Transactions != 2 || filled.Tab.First != "2026-11-28" || filled.Tab.Last != "2026-12-02" || filled.Tab.Totals[0].Spent != "285.300" {
		t.Fatalf("filled tab = %+v", filled.Tab)
	}
	var listed tabList
	c.succeed(t, "list_tabs", nil, &listed)
	if len(listed.Tabs) != 1 || listed.Tabs[0].Name != "London & Paris" || listed.Truncated {
		t.Fatalf("list_tabs = %+v", listed)
	}
	resource, info := c.document(t, "get_tab_pdf", map[string]any{"tab_id": created.Tab.ID})
	requirePDFResource(t, "tab", resource, info, "nabu-tab-london-paris.pdf")
	var emptied tabResult
	c.succeed(t, "remove_from_tab", map[string]any{"tab_id": created.Tab.ID, "event_ids": events}, &emptied)
	if emptied.Tab.Transactions != 0 {
		t.Fatalf("emptied tab still holds %d transactions", emptied.Tab.Transactions)
	}
	if text := c.refused(t, "get_tab_pdf", map[string]any{"tab_id": created.Tab.ID}); !strings.Contains(text, "no transactions to print") {
		t.Errorf("an empty tab printed, refusal %q", text)
	}
}

func TestTabWritesNeedReadWriteAndStayWithTheirOwner(t *testing.T) {
	env := storetest.New(t)
	alice := env.AddUser(t, "alice", store.RoleMember)
	bob := env.AddUser(t, "bob", store.RoleMember)
	var created tabResult
	connect(t, env, alice, store.ScopeReadWrite).succeed(t, "create_tab", map[string]any{"name": "Mine"}, &created)

	if text := connect(t, env, alice, store.ScopeRead).refused(t, "create_tab", map[string]any{"name": "Nope"}); !strings.Contains(text, "read_write") {
		t.Errorf("read credential refused with %q", text)
	}
	asBob := connect(t, env, bob, store.ScopeReadWrite)
	var listed tabList
	asBob.succeed(t, "list_tabs", nil, &listed)
	if len(listed.Tabs) != 0 {
		t.Errorf("bob sees alice's tabs: %+v", listed.Tabs)
	}
	asBob.refused(t, "get_tab_pdf", map[string]any{"tab_id": created.Tab.ID})
	asBob.refused(t, "add_to_tab", map[string]any{"tab_id": created.Tab.ID, "event_ids": []string{}})
}
