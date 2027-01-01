package mcpapi

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"net/http"

	"github.com/eleven-am/golem/go/golem"
	golemmcp "github.com/eleven-am/golem/go/mcp"

	"github.com/eleven-am/nabu/internal/httpapi"
	"github.com/eleven-am/nabu/internal/store"
)

const maxMCPProposalBody = 64 * 1024

var approvalPage = template.Must(template.New("approval").Parse(`<!doctype html>
<html lang="en"><meta charset="utf-8"><title>Approve an MCP write</title>
<h1>Approve {{.Tool}}</h1>
<p>Review the arguments before approving this one write.</p><pre>{{.Arguments}}</pre>
<form method="post"><button>Approve write</button></form></html>`))

type consentHandler struct {
	system   store.System[store.Principal]
	deps     store.Dependencies
	preparer *golemmcp.WritePreparer[store.Principal]
}

// NewCutoverHandlers constructs the declared MCP handler and the browser consent page.
func NewCutoverHandlers(app *store.App[store.Principal], deps store.Dependencies, log *slog.Logger) (http.Handler, http.Handler, error) {
	config, err := declaredConfig(app, log, store.MCPConsentHooks(deps))
	if err != nil {
		return nil, nil, err
	}
	preparer, err := golemmcp.NewWritePreparer(config)
	if err != nil {
		return nil, nil, err
	}
	transport, err := declaredTransport(config)
	if err != nil {
		return nil, nil, err
	}
	consent := consentHandler{system: app.System(), deps: deps, preparer: preparer}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Query().Get("action") == "prepare":
			consent.prepare(w, r)
		case r.Method == http.MethodGet && r.URL.Query().Get("receipt") != "":
			consent.receipt(w, r)
		default:
			transport.ServeHTTP(w, r)
		}
	}), http.HandlerFunc(consent.approve), nil
}

type proposedWrite struct {
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

func (handler consentHandler) prepare(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, ok := principalOf(r)
	if !ok || principal.Scope != store.ScopeReadWrite || !principal.HasMCPWriteCredential() {
		http.Error(w, "write access required", http.StatusForbidden)
		return
	}
	var proposal proposedWrite
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMCPProposalBody))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&proposal); err != nil || reader.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid write proposal", http.StatusBadRequest)
		return
	}
	key := rand.Text()
	attempt, failures := handler.preparer.Prepare(r.Context(), principal, proposal.Tool, proposal.Arguments, map[string]any{writeKeyMetadataField: key})
	if len(failures) != 0 {
		consentJSON(w, http.StatusBadRequest, map[string]any{"errors": failures})
		return
	}
	id, err := store.ProposeMCPWrite(r.Context(), handler.system, handler.deps, principal, attempt)
	if err != nil {
		consentFailure(w, r, handler.deps.Log, err)
		return
	}
	consentJSON(w, http.StatusCreated, map[string]string{
		"approval_url": handler.deps.Endpoints.Issuer + httpapi.MCPApprovalPath + id.String(),
		"receipt":      id.String(), "write_key": key,
	})
}

func (handler consentHandler) receipt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	principal, ok := principalOf(r)
	id, err := golem.ParseUUID(r.URL.Query().Get("receipt"))
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	committed, err := store.MCPReceiptCommitted(r.Context(), handler.system, principal, id)
	if err != nil {
		consentFailure(w, r, handler.deps.Log, err)
		return
	}
	consentJSON(w, http.StatusOK, map[string]bool{"committed": committed})
}

func (handler consentHandler) approve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	principal, ok := httpapi.MCPApprover(r.Context())
	id, err := golem.ParseUUID(r.PathValue("id"))
	if !ok || err != nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		if err := store.ApproveMCPWrite(r.Context(), handler.system, handler.deps, principal, id); err != nil {
			consentFailure(w, r, handler.deps.Log, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "Write approved. Return to your MCP client to execute it.")
		return
	}
	proposal, err := store.ViewMCPApproval(r.Context(), handler.system, handler.deps, principal, id)
	if err != nil {
		consentFailure(w, r, handler.deps.Log, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = approvalPage.Execute(w, proposal)
}

func consentJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func consentFailure(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	if errors.Is(err, store.ErrMCPApprovalMissing) {
		http.NotFound(w, r)
		return
	}
	log.ErrorContext(r.Context(), "MCP consent request failed", "error", err)
	http.Error(w, "MCP consent request failed", http.StatusInternalServerError)
}
