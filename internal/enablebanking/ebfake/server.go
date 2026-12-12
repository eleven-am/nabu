package ebfake

import (
	"bytes"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/eleven-am/nabu/internal/enablebanking"
)

type Endpoint string

const (
	StartAuth       Endpoint = "StartAuth"
	CreateSession   Endpoint = "CreateSession"
	DeleteSession   Endpoint = "DeleteSession"
	GetAccounts     Endpoint = "GetAccounts"
	GetTransactions Endpoint = "GetTransactions"
	GetBalances     Endpoint = "GetBalances"
	ListASPSPs      Endpoint = "ListASPSPs"
)

type Request struct {
	Path   string
	Query  url.Values
	Header http.Header
	Body   []byte
}

type Fault struct {
	Status     int
	RetryAfter time.Duration
	Body       string
	Times      int
}

type TransactionPage struct {
	Transactions    []enablebanking.TransactionEntry
	ContinuationKey string
}

type Server struct {
	http   *httptest.Server
	appID  string
	pubKey *rsa.PublicKey

	mu           sync.Mutex
	authURL      string
	sessions     map[string]enablebanking.SessionResponse
	transactions map[string]map[string]TransactionPage
	balances     map[string]enablebanking.BalancesResponse
	aspsps       map[string][]enablebanking.ASPSPEntry
	faults       map[string]*Fault
	requests     map[Endpoint][]Request
	callHooks    map[Endpoint]func()
}

func New(t testing.TB, appID string, publicKey *rsa.PublicKey) *Server {
	t.Helper()
	s := &Server{
		appID:        appID,
		pubKey:       publicKey,
		authURL:      "https://bank.example.test/authorize",
		sessions:     make(map[string]enablebanking.SessionResponse),
		transactions: make(map[string]map[string]TransactionPage),
		balances:     make(map[string]enablebanking.BalancesResponse),
		aspsps:       make(map[string][]enablebanking.ASPSPEntry),
		faults:       make(map[string]*Fault),
		requests:     make(map[Endpoint][]Request),
		callHooks:    make(map[Endpoint]func()),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth", s.endpoint(StartAuth, s.startAuth))
	mux.HandleFunc("POST /sessions", s.endpoint(CreateSession, s.createSession))
	mux.HandleFunc("DELETE /sessions/{id}", s.endpoint(DeleteSession, s.deleteSession))
	mux.HandleFunc("GET /sessions/{id}/accounts", s.endpoint(GetAccounts, s.getAccounts))
	mux.HandleFunc("GET /accounts/{id}/transactions", s.endpoint(GetTransactions, s.getTransactions))
	mux.HandleFunc("GET /accounts/{id}/balances", s.endpoint(GetBalances, s.getBalances))
	mux.HandleFunc("GET /aspsps", s.endpoint(ListASPSPs, s.listASPSPs))

	s.http = httptest.NewServer(mux)
	t.Cleanup(s.http.Close)
	return s
}

func (s *Server) Config() enablebanking.Config {
	return enablebanking.Config{BaseURL: s.http.URL}
}

func (s *Server) SetAuthURL(authURL string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.authURL = authURL
}

func (s *Server) AddSession(code string, session enablebanking.SessionResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[code] = session
}

func (s *Server) SetTransactions(accountID string, pages ...TransactionPage) {
	byKey := make(map[string]TransactionPage, len(pages))
	requestKey := ""
	for _, page := range pages {
		byKey[requestKey] = page
		requestKey = page.ContinuationKey
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transactions[accountID] = byKey
}

func (s *Server) SetBalances(accountID string, balances ...enablebanking.BalanceEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.balances[accountID] = enablebanking.BalancesResponse{Balances: balances}
}

func (s *Server) SetASPSPs(country string, entries ...enablebanking.ASPSPEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aspsps[country] = entries
}

func (s *Server) Fail(path string, fault Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults[path] = &fault
}

func (s *Server) ClearFault(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.faults, path)
}

func (s *Server) OnCall(endpoint Endpoint, hook func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callHooks[endpoint] = hook
}

func (s *Server) callHook(endpoint Endpoint) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.callHooks[endpoint]
}

func (s *Server) Calls(endpoint Endpoint) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests[endpoint])
}

func (s *Server) Requests(endpoint Endpoint) []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests[endpoint]...)
}

func (s *Server) endpoint(endpoint Endpoint, handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.verifyToken(r); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.record(endpoint, Request{Path: r.URL.Path, Query: r.URL.Query(), Header: r.Header.Clone(), Body: body})
		if hook := s.callHook(endpoint); hook != nil {
			hook()
		}
		if fault, ok := s.takeFault(r.URL.Path); ok {
			writeFault(w, fault)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		handle(w, r)
	}
}

func (s *Server) verifyToken(r *http.Request) error {
	raw, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		return errMissingBearerToken
	}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer("enablebanking.com"),
		jwt.WithAudience("api.enablebanking.com"),
		jwt.WithExpirationRequired(),
	)
	_, err := parser.Parse(raw, func(token *jwt.Token) (any, error) {
		if token.Header["kid"] != s.appID {
			return nil, jwt.ErrTokenUnverifiable
		}
		return s.pubKey, nil
	})
	return err
}

func (s *Server) record(endpoint Endpoint, request Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[endpoint] = append(s.requests[endpoint], request)
}

func (s *Server) takeFault(path string) (Fault, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fault, ok := s.faults[path]
	if !ok {
		return Fault{}, false
	}
	applied := *fault
	if fault.Times > 0 {
		fault.Times--
		if fault.Times == 0 {
			delete(s.faults, path)
		}
	}
	return applied, true
}

func writeFault(w http.ResponseWriter, fault Fault) {
	if fault.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(fault.RetryAfter/time.Second)))
	}
	w.WriteHeader(fault.Status)
	_, _ = io.WriteString(w, fault.Body)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) startAuth(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	authURL := s.authURL
	s.mu.Unlock()
	writeJSON(w, enablebanking.AuthResponse{URL: authURL})
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req enablebanking.SessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	session, ok := s.sessions[req.Code]
	s.mu.Unlock()
	if !ok {
		http.Error(w, "unknown authorization code", http.StatusNotFound)
		return
	}
	writeJSON(w, session)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	for code, session := range s.sessions {
		if session.SessionID == sessionID {
			delete(s.sessions, code)
			writeJSON(w, map[string]string{"message": "OK"})
			return
		}
	}
	http.Error(w, "unknown session", http.StatusNotFound)
}

func (s *Server) getAccounts(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, session := range s.sessions {
		if session.SessionID == sessionID {
			writeJSON(w, map[string][]enablebanking.AccountResponse{"accounts": session.Accounts})
			return
		}
	}
	http.Error(w, "unknown session", http.StatusNotFound)
}

func (s *Server) getTransactions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	pages, known := s.transactions[r.PathValue("id")]
	s.mu.Unlock()
	if !known {
		http.Error(w, "unknown account", http.StatusNotFound)
		return
	}
	page, found := pages[r.URL.Query().Get("continuation_key")]
	if !found {
		http.Error(w, "unknown continuation key", http.StatusBadRequest)
		return
	}
	writeJSON(w, enablebanking.TransactionsResponse{
		Transactions: page.Transactions,
		Continuation: page.ContinuationKey,
	})
}

func (s *Server) getBalances(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	balances, known := s.balances[r.PathValue("id")]
	s.mu.Unlock()
	if !known {
		http.Error(w, "unknown account", http.StatusNotFound)
		return
	}
	writeJSON(w, balances)
}

func (s *Server) listASPSPs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	country := r.URL.Query().Get("country")
	if country != "" {
		writeJSON(w, enablebanking.ListASPSPsResponse{ASPSPs: s.aspsps[country]})
		return
	}
	var entries []enablebanking.ASPSPEntry
	for _, code := range slices.Sorted(maps.Keys(s.aspsps)) {
		entries = append(entries, s.aspsps[code]...)
	}
	writeJSON(w, enablebanking.ListASPSPsResponse{ASPSPs: entries})
}

var errMissingBearerToken = errors.New("missing bearer token")
