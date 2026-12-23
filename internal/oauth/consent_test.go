package oauth_test

import (
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/oauth"
	"github.com/eleven-am/nabu/internal/store"
)

func TestConsentRequestNamesTheDynamicClientAndTheRedirectHost(t *testing.T) {
	f := newFixture(t)
	handle := f.startConsent(f.registerClient())

	response := f.consentRequest(handle)

	view := decodeBody[consentRequestReply](t, response)
	if view.Client.Name != "Claude" || view.Client.Kind != "dynamic" || view.Client.Host != "" || view.RedirectHost != "claude.ai" || view.RequestedScope != "read_write" {
		t.Fatalf("view = %+v, want the dynamic client, redirect host and requested scope", view)
	}
	expires, err := time.Parse(time.RFC3339, view.ExpiresAt)
	if err != nil || !expires.After(f.env.Clock.Now()) {
		t.Fatalf("expiresAt = %q (%v), want a future time", view.ExpiresAt, err)
	}
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache control = %q, want no-store", response.Header.Get("Cache-Control"))
	}
}

func TestConsentRequestForAnUnknownOrExpiredHandleIsRefused(t *testing.T) {
	f := newFixture(t)
	handle := f.startConsent(f.registerClient())

	requireConsentFailure(t, f.consentRequest("nbo_unknown"), http.StatusBadRequest, "request_expired")
	f.env.Clock.Advance(11 * time.Minute)
	requireConsentFailure(t, f.consentRequest(handle), http.StatusBadRequest, "request_expired")
}

func TestConsentApprovalReturnsTheClientRedirectWithACodeStateAndIssuer(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())

	response := f.decide(handle, "approve", "read_write")

	target := redirectOf(t, response)
	query := target.Query()
	if target.Host != "claude.ai" || target.Path != "/api/mcp/auth_callback" || query.Get("code") == "" || query.Get("state") != "state-xyz" || query.Get("iss") != f.web.URL {
		t.Fatalf("redirect = %s, want the client callback with code, state and iss", target)
	}
	if response.Header.Get("Location") != "" {
		t.Fatalf("approval answered with a Location header %q, want a JSON body only", response.Header.Get("Location"))
	}
}

func TestConsentApprovalWithoutASessionIsRefusedAndIssuesNoCode(t *testing.T) {
	f := newFixture(t)
	handle := f.startConsent(f.registerClient())

	response := f.decide(handle, "approve", "read_write")

	requireConsentFailure(t, response, http.StatusUnauthorized, "signin_required")
	f.signIn()
	if retry := f.decide(handle, "approve", "read_write"); retry.StatusCode != http.StatusOK {
		t.Fatalf("approval after sign in status = %d, want the pending request to survive the refusal", retry.StatusCode)
	}
}

func TestConsentApprovalWithAnAPIKeyCredentialIsRefused(t *testing.T) {
	f := newFixture(t)
	handle := f.startConsent(f.registerClient())
	created, err := store.Mutate(t.Context(), f.env.Caller(t, f.user, store.ScopeReadWrite), store.CreateApiKey, store.CreateApiKeyArgs{Name: "script", Scope: golem.InputValueOf(store.ScopeReadWrite)})
	if err != nil {
		t.Fatalf("create api key: %v", err)
	}
	headers := f.ownOrigin()
	headers["Authorization"] = "Bearer " + created.Key

	response := f.decideWith(handle, "approve", "read_write", headers)

	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for a credential that is not an app session", response.StatusCode)
	}
}

func TestConsentDecisionRefusesAForeignOrMissingOrigin(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	cases := []struct {
		name     string
		decision string
		headers  map[string]string
	}{
		{"foreign origin approve", "approve", map[string]string{"Origin": "https://evil.test"}},
		{"foreign origin deny", "deny", map[string]string{"Origin": "https://evil.test"}},
		{"no origin approve", "approve", map[string]string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := f.decideWith(handle, tc.decision, "read", tc.headers)
			if response.StatusCode != http.StatusForbidden || response.Header.Get("Location") != "" {
				t.Fatalf("status = %d, want 403", response.StatusCode)
			}
		})
	}
	if accepted := f.decide(handle, "approve", "read"); accepted.StatusCode != http.StatusOK {
		t.Fatalf("own origin status = %d, want the request still pending", accepted.StatusCode)
	}
}

func TestConsentDenialNeedsNoSessionAndRedirectsWithAccessDenied(t *testing.T) {
	f := newFixture(t)
	handle := f.startConsent(f.registerClient())

	response := f.decide(handle, "deny", "")

	target := redirectOf(t, response)
	query := target.Query()
	if target.Host != "claude.ai" || query.Get("error") != "access_denied" || query.Get("state") != "state-xyz" || query.Get("iss") != f.web.URL || query.Get("error_description") == "" {
		t.Fatalf("redirect = %s, want access_denied with state and iss on the client's redirect uri", target)
	}
	f.signIn()
	requireConsentFailure(t, f.decide(handle, "approve", "read"), http.StatusBadRequest, "request_expired")
}

func TestConsentApprovalMayLowerTheScope(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	clientID := f.registerClient()
	handle := f.startConsent(clientID)
	code := redirectOf(t, f.decide(handle, "approve", "read")).Query().Get("code")

	response := f.postForm("/oauth/token", f.codeExchangeForm(clientID, code))

	if tokens := decodeBody[tokenReply](t, response); tokens.Scope != "read" {
		t.Fatalf("granted scope = %q, want read", tokens.Scope)
	}
}

func TestConsentApprovalCannotWidenTheRequestedScope(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	clientID := f.registerClient()
	values := f.authorizeValues(clientID)
	values.Set("scope", "read")
	handle := locationOf(t, f.authorize(values)).Query().Get("request")

	response := f.decide(handle, "approve", "read_write")

	requireConsentFailure(t, response, http.StatusBadRequest, "scope_rejected")
	if narrowed := f.decide(handle, "approve", "read"); narrowed.StatusCode != http.StatusOK {
		t.Fatalf("narrowed approval status = %d, want the request still pending", narrowed.StatusCode)
	}
}

func TestConsentApprovalRefusesAMissingOrUnknownScope(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())

	for _, scope := range []string{"", "admin", "read admin"} {
		requireConsentFailure(t, f.decide(handle, "approve", scope), http.StatusBadRequest, "scope_rejected")
	}
}

func TestConsentApprovalCannotBeReplayed(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	if first := f.decide(handle, "approve", "read_write"); first.StatusCode != http.StatusOK {
		t.Fatalf("first approval status = %d", first.StatusCode)
	}

	replay := f.decide(handle, "approve", "read_write")

	requireConsentFailure(t, replay, http.StatusBadRequest, "request_expired")
}

func TestConsentApprovalOfAnExpiredRequestIsRefused(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	f.env.Clock.Advance(11 * time.Minute)

	requireConsentFailure(t, f.decide(handle, "approve", "read"), http.StatusBadRequest, "request_expired")
	requireConsentFailure(t, f.decide(handle, "deny", ""), http.StatusBadRequest, "request_expired")
}

func TestConsentDecisionRefusesABodyThatIsNotJSON(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	form := f.consentFormBody(handle)

	response, err := f.browser.Post(f.url("/oauth/consent"), "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatalf("post form: %v", err)
	}
	f.t.Cleanup(func() { closeBody(t, response.Body) })

	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.StatusCode)
	}
	requireConsentFailure(t, f.decide(handle, "maybe", "read"), http.StatusBadRequest, "invalid_decision")
}

func TestNewRefusesAnIncompleteConfiguration(t *testing.T) {
	f := newFixture(t)
	if _, err := oauth.New(oauth.Config{App: f.env.App, Deps: f.env.Deps, Logger: slog.Default()}); err != nil {
		t.Fatalf("complete configuration refused: %v", err)
	}

	cases := map[string]oauth.Config{
		"no app":    {Deps: f.env.Deps, Logger: slog.Default()},
		"no logger": {App: f.env.App, Deps: f.env.Deps},
		"no url":    {App: f.env.App, Logger: slog.Default()},
	}
	for name, config := range cases {
		if _, err := oauth.New(config); err == nil {
			t.Errorf("%s: configuration accepted", name)
		}
	}
}

func TestConsentRoutesAreThrottledAndSessionGuardedAsTheContractRequires(t *testing.T) {
	f := newFixture(t)

	for _, route := range f.oauth.Routes() {
		want := httpapi.BucketOAuth
		session := false
		switch route.Pattern {
		case "POST /oauth/consent":
			want, session = httpapi.BucketLogin, true
		case "POST /oauth/register":
			want = httpapi.BucketRegistration
		case "GET /.well-known/oauth-authorization-server", "OPTIONS /.well-known/oauth-authorization-server":
			want = httpapi.BucketNone
		}
		if route.Bucket != want || route.Session != session {
			t.Errorf("route %q bucket = %d session = %t, want %d and %t", route.Pattern, route.Bucket, route.Session, want, session)
		}
	}
}

func TestConsentDecisionsAreThrottledPerClientAfterARapidBurst(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	const burstCeiling = httpapi.AnonymousBurst
	for attempt := 1; attempt <= burstCeiling+1; attempt++ {
		response := f.decide(handle, "maybe", "")
		if response.StatusCode == http.StatusTooManyRequests {
			if response.Header.Get("Retry-After") == "" {
				t.Fatal("throttled decision carries no Retry-After")
			}
			return
		}
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("attempt %d status = %d, want 400 until the bucket is empty", attempt, response.StatusCode)
		}
	}
	t.Fatalf("%d rapid decisions from one client were never throttled", burstCeiling+1)
}

func TestConsentDecisionFromTheSignedInOwnOriginSessionNeedsNoFormToken(t *testing.T) {
	f := newFixture(t)
	f.signIn()
	handle := f.startConsent(f.registerClient())
	if view := bodyOf(t, f.consentRequest(handle)); strings.Contains(view, "csrf") {
		t.Fatalf("consent request view %s still hands out a form token", view)
	}

	response := f.sendJSON(http.MethodPost, "/oauth/consent", `{"request":"`+handle+`","decision":"approve","scope":"read"}`, f.ownOrigin())

	if target := redirectOf(t, response); target.Query().Get("code") == "" {
		t.Fatalf("redirect %s carries no code", target)
	}
}
