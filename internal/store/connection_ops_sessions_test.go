package store_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

const newestSessionsWithAccountsQuery = `query NewestSessionsWithAccounts($take: Int!) {
  bankSessions(where: { accounts: { some: { all: true } } }, orderBy: [{ createdAt: desc }, { id: desc }], take: $take) {
    accounts { iban }
  }
}`

func TestSessionsFilteredToThoseWithAccountsReachTheCurrentAccountPastManyEmptiedReconnects(t *testing.T) {
	f := newConnectionFixture(t)
	const reconnects = 22
	for i := range reconnects {
		f.mustConnect(t, fmt.Sprintf("code-%d", i), bankSession(fmt.Sprintf("s-%d", i), bankAccount("a1", "FR761", "EUR", "Main")))
		f.env.Clock.Advance(time.Minute)
	}

	response := graphQLResponse(t, f.env, f.user, newestSessionsWithAccountsQuery, map[string]any{"take": 20})

	var body struct {
		Data struct {
			BankSessions []struct {
				Accounts []struct {
					IBAN string `json:"iban"`
				} `json:"accounts"`
			} `json:"bankSessions"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(response), &body); err != nil {
		t.Fatalf("decode %s: %v", response, err)
	}
	var ibans []string
	for _, session := range body.Data.BankSessions {
		for _, account := range session.Accounts {
			ibans = append(ibans, account.IBAN)
		}
	}
	if len(ibans) != 1 || ibans[0] != "FR761" {
		t.Fatalf("accounts listed %v, want the reconnected FR761 once (response %s)", ibans, response)
	}
}
