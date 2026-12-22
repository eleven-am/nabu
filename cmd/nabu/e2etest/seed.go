package e2etest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/eleven-am/nabu/internal/enablebanking/ebfake"
	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store/gqlhandshake"
)

const (
	devPassword       = "correct horse battery"
	adminUsername     = "admin"
	memberUsername    = "member"
	settleTimeout     = 4 * time.Minute
	settlePoll        = 200 * time.Millisecond
	requestTimeout    = 30 * time.Second
	callbackCompleted = http.StatusNoContent
	tripFeedTake      = 50
	merchantFeedTake  = 60
)

var terminalSyncStatuses = []string{"succeeded", "partial", "failed"}

type Login struct {
	Username string
	Password string
}

type Result struct {
	Admin        Login
	Member       Login
	APIKey       string
	SyncStatuses []string
}

type seeder struct {
	bank     *Bank
	http     *graphQLClient
	base     string
	origin   string
	database string
	now      time.Time
}

func Seed(ctx context.Context, bank *Bank, baseURL, publicURL, databasePath string) (Result, error) {
	s := &seeder{bank: bank, http: newGraphQLClient(baseURL), base: baseURL, origin: publicURL, database: databasePath, now: time.Now()}
	return s.run(ctx)
}

func (s *seeder) run(ctx context.Context) (Result, error) {
	adminToken, err := s.signUp(ctx, adminUsername, "")
	if err != nil {
		return Result{}, fmt.Errorf("sign up admin: %w", err)
	}
	if err = s.inviteMember(ctx, adminToken); err != nil {
		return Result{}, fmt.Errorf("invite member: %w", err)
	}
	apiKey, err := s.createAPIKey(ctx, adminToken)
	if err != nil {
		return Result{}, fmt.Errorf("create api key: %w", err)
	}
	statuses, err := s.connectBanks(ctx, adminToken)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Admin:        Login{Username: adminUsername, Password: devPassword},
		Member:       Login{Username: memberUsername, Password: devPassword},
		APIKey:       apiKey,
		SyncStatuses: statuses,
	}, nil
}

func (s *seeder) signUp(ctx context.Context, username, inviteCode string) (string, error) {
	body, err := json.Marshal(map[string]string{"email": username + "@nabu.test", "username": username, "password": devPassword, "inviteCode": inviteCode})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+httpapi.SignUpPath, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", s.origin)
	response, err := s.http.client.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	cookies := response.Cookies()
	if response.StatusCode != http.StatusNoContent || len(cookies) != 1 {
		return "", fmt.Errorf("sign up answered status %d with %d cookies", response.StatusCode, len(cookies))
	}
	return cookies[0].Value, nil
}

func (s *seeder) inviteMember(ctx context.Context, adminToken string) error {
	var invite struct {
		CreateInvite struct{ Code string } `json:"createInvite"`
	}
	if err := s.http.do(ctx, adminToken, `mutation ($email: String!) { createInvite(email: $email) { code } }`,
		map[string]any{"email": memberUsername + "@nabu.test"}, &invite); err != nil {
		return err
	}
	_, err := s.signUp(ctx, memberUsername, invite.CreateInvite.Code)
	return err
}

func (s *seeder) createAPIKey(ctx context.Context, token string) (string, error) {
	var data struct {
		CreateApiKey struct{ Key string } `json:"createApiKey"`
	}
	err := s.http.do(ctx, token, `mutation { createApiKey(name: "dev-cli", scope: read) { key } }`, nil, &data)
	return data.CreateApiKey.Key, err
}

func (s *seeder) connectBanks(ctx context.Context, token string) ([]string, error) {
	s.bank.stageConnections(s.now)
	history := s.bank.stageHistory(s.now)
	err := s.http.do(ctx, token,
		`mutation ($appId: String!, $key: String!) { setBankingCredentials(appId: $appId, privateKeyPem: $key) { id } }`,
		map[string]any{"appId": bankAppID, "key": s.bank.keyPEM}, &struct{}{})
	if err != nil {
		return nil, fmt.Errorf("set banking credentials: %w", err)
	}
	if err = s.connectBothBeforeTheSyncRetries(ctx, token); err != nil {
		return nil, err
	}
	statuses, err := s.awaitSettledSync(ctx, token)
	if err != nil {
		return nil, err
	}
	if err = seedBalanceHistoryForDevelopment(ctx, s.database, s.now, history); err != nil {
		return nil, fmt.Errorf("seed balance history: %w", err)
	}
	if err = s.giveMerchantsTheirWebsites(ctx, token, history.euro.merchantsWithWebsites()); err != nil {
		return nil, fmt.Errorf("set merchant websites: %w", err)
	}
	if err = s.fileTrip(ctx, token, history.trip); err != nil {
		return nil, fmt.Errorf("file the %s tab: %w", history.trip.name, err)
	}
	s.bank.restorePoundTransactions()
	s.bank.stageSecondBatch(history, s.now)
	return statuses, nil
}

func (s *seeder) giveMerchantsTheirWebsites(ctx context.Context, token string, merchants []merchant) error {
	for _, shop := range merchants {
		payeeKey, err := s.payeeKeyOf(ctx, token, shop)
		if err != nil {
			return err
		}
		var set struct {
			SetMerchantWebsite bool `json:"setMerchantWebsite"`
		}
		if err = s.http.do(ctx, token, `mutation ($merchantKey: String!, $domain: String) { setMerchantWebsite(merchantKey: $merchantKey, domain: $domain) }`,
			map[string]any{"merchantKey": payeeKey, "domain": shop.website}, &set); err != nil {
			return fmt.Errorf("%s: %w", shop.name, err)
		}
		if !set.SetMerchantWebsite {
			return fmt.Errorf("%s: the website %s was refused", shop.name, shop.website)
		}
	}
	return nil
}

func (s *seeder) payeeKeyOf(ctx context.Context, token string, shop merchant) (string, error) {
	var feed struct {
		TransactionFeed struct {
			Items []struct {
				PayeeKey    string `json:"payeeKey"`
				PayeeName   string `json:"payeeName"`
				Description string `json:"description"`
			} `json:"items"`
		} `json:"transactionFeed"`
	}
	err := s.http.do(ctx, token,
		`query ($text: String, $take: Int) { transactionFeed(text: $text, take: $take) { items { payeeKey payeeName description } } }`,
		map[string]any{"text": shop.name, "take": merchantFeedTake}, &feed)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", shop.name, err)
	}
	for _, item := range feed.TransactionFeed.Items {
		if item.PayeeKey != "" && (strings.EqualFold(item.PayeeName, shop.name) || strings.EqualFold(item.Description, shop.name)) {
			return item.PayeeKey, nil
		}
	}
	return "", fmt.Errorf("no payee found for %s", shop.name)
}

func (s *seeder) fileTrip(ctx context.Context, token string, t trip) error {
	var feed struct {
		TransactionFeed struct {
			Items []struct{ ID string } `json:"items"`
		} `json:"transactionFeed"`
	}
	err := s.http.do(ctx, token,
		`query ($from: Date, $to: Date, $take: Int) { transactionFeed(from: $from, to: $to, take: $take) { items { id } } }`,
		map[string]any{"from": t.first.Format(time.DateOnly), "to": t.last.Format(time.DateOnly), "take": tripFeedTake}, &feed)
	if err != nil {
		return fmt.Errorf("read the trip's transactions: %w", err)
	}
	if len(feed.TransactionFeed.Items) != t.purchaseCount() {
		return fmt.Errorf("the trip has %d transactions, want %d", len(feed.TransactionFeed.Items), t.purchaseCount())
	}
	var created struct {
		CreateTab struct{ ID string } `json:"createTab"`
	}
	if err = s.http.do(ctx, token, `mutation ($name: String!, $note: String) { createTab(name: $name, note: $note) { id } }`,
		map[string]any{"name": t.name, "note": t.note}, &created); err != nil {
		return fmt.Errorf("create the tab: %w", err)
	}
	eventIDs := make([]string, len(feed.TransactionFeed.Items))
	for i, item := range feed.TransactionFeed.Items {
		eventIDs[i] = item.ID
	}
	var added struct {
		AddToTab bool `json:"addToTab"`
	}
	if err = s.http.do(ctx, token, `mutation ($tabId: UUID!, $eventIds: [UUID!]!) { addToTab(tabId: $tabId, eventIds: $eventIds) }`,
		map[string]any{"tabId": created.CreateTab.ID, "eventIds": eventIDs}, &added); err != nil {
		return fmt.Errorf("add the trip's transactions: %w", err)
	}
	if !added.AddToTab {
		return errors.New("the tab refused the trip's transactions")
	}
	return nil
}

func (s *seeder) connectBothBeforeTheSyncRetries(ctx context.Context, token string) error {
	all := connections(s.now)
	states := make([]string, len(all))
	for i, c := range all {
		state, err := s.startConnection(ctx, token, c)
		if err != nil {
			return fmt.Errorf("start %s connection: %w", c.aspspName, err)
		}
		states[i] = state
	}
	s.bank.refuseFrenchTransactions()
	if err := s.completeCallback(ctx, token, states[0], all[0].code); err != nil {
		return fmt.Errorf("complete %s connection: %w", all[0].aspspName, err)
	}
	if err := s.awaitFirstSyncAttempt(ctx); err != nil {
		return err
	}
	if err := s.completeCallback(ctx, token, states[1], all[1].code); err != nil {
		return fmt.Errorf("complete %s connection: %w", all[1].aspspName, err)
	}
	s.bank.restoreFrenchTransactions()
	s.bank.failPoundTransactions()
	return nil
}

func (s *seeder) awaitFirstSyncAttempt(ctx context.Context) error {
	deadline := time.Now().Add(settleTimeout)
	for s.bank.fake.Calls(ebfake.GetTransactions) < len(frenchAccountUIDs) {
		if time.Now().After(deadline) {
			return errors.New("the first sync never fetched the French accounts")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(settlePoll):
		}
	}
	return nil
}

func (s *seeder) startConnection(ctx context.Context, token string, c connection) (string, error) {
	var started struct {
		StartBankConnection struct{ AuthorizationURL string } `json:"startBankConnection"`
	}
	err := s.http.do(ctx, token,
		`mutation ($name: String!, $country: String!) { startBankConnection(aspspName: $name, country: $country) { authorizationUrl } }`,
		map[string]any{"name": c.aspspName, "country": c.country}, &started)
	if err != nil {
		return "", err
	}
	return s.latestAuthorizationState()
}

func (s *seeder) latestAuthorizationState() (string, error) {
	requests := s.bank.fake.Requests(ebfake.StartAuth)
	if len(requests) == 0 {
		return "", errors.New("the bank received no authorization request")
	}
	var body struct {
		State string `json:"state"`
	}
	if err := json.Unmarshal(requests[len(requests)-1].Body, &body); err != nil || body.State == "" {
		return "", fmt.Errorf("read the connection state sent to the bank: %w", err)
	}
	return body.State, nil
}

func (s *seeder) completeCallback(ctx context.Context, token, state, code string) error {
	body, err := json.Marshal(map[string]string{"state": state, "code": code})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.base+"/v1/auth/callback", bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", s.origin)
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := s.http.client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != callbackCompleted {
		return fmt.Errorf("bank callback answered status %d", response.StatusCode)
	}
	return nil
}

func (s *seeder) awaitSettledSync(ctx context.Context, token string) ([]string, error) {
	deadline := time.Now().Add(settleTimeout)
	for {
		var data struct {
			SyncRuns []struct{ Status string } `json:"syncRuns"`
		}
		if err := s.http.do(ctx, token, `query { syncRuns { status } }`, nil, &data); err != nil {
			return nil, fmt.Errorf("read sync runs: %w", err)
		}
		statuses := make([]string, len(data.SyncRuns))
		for i, run := range data.SyncRuns {
			statuses[i] = run.Status
		}
		if len(statuses) > 0 && allTerminal(statuses) {
			return statuses, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("sync runs never settled: %v", statuses)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(settlePoll):
		}
	}
}

func allTerminal(statuses []string) bool {
	return !slices.ContainsFunc(statuses, func(status string) bool {
		return !slices.Contains(terminalSyncStatuses, status)
	})
}

type graphQLClient struct {
	base        string
	client      *http.Client
	incarnation string
}

func newGraphQLClient(base string) *graphQLClient {
	return &graphQLClient{base: base, client: &http.Client{
		Timeout:       requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type graphQLReply struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message    string `json:"message"`
		Extensions struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		} `json:"extensions"`
	} `json:"errors"`
}

func (c *graphQLClient) post(ctx context.Context, token string, payload []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/graphql", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("graphql answered status %d: %s", response.StatusCode, strings.TrimSpace(string(content)))
	}
	return content, nil
}

func (c *graphQLClient) dataIncarnation(ctx context.Context, token string) (string, error) {
	if c.incarnation == "" {
		found, err := gqlhandshake.Discover(func(body []byte) ([]byte, error) { return c.post(ctx, token, body) })
		if err != nil {
			return "", fmt.Errorf("discover data incarnation: %w", err)
		}
		c.incarnation = found
	}
	return c.incarnation, nil
}

func (c *graphQLClient) do(ctx context.Context, token, query string, variables map[string]any, into any) error {
	incarnation, err := c.dataIncarnation(ctx, token)
	if err != nil {
		return err
	}
	payload, err := gqlhandshake.Body(incarnation, query, variables)
	if err != nil {
		return err
	}
	content, err := c.post(ctx, token, payload)
	if err != nil {
		return err
	}
	var reply graphQLReply
	if err = json.Unmarshal(content, &reply); err != nil {
		return fmt.Errorf("decode graphql reply: %w", err)
	}
	if len(reply.Errors) > 0 {
		first := reply.Errors[0]
		return fmt.Errorf("graphql failed: %s (%s %s)", first.Message, first.Extensions.Code, first.Extensions.Reason)
	}
	return json.Unmarshal(reply.Data, into)
}
