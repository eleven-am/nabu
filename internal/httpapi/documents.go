package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"

	"github.com/eleven-am/nabu/internal/pdfdocs"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	// AllAccountsStatementPath is the route of the statement of all accounts; the
	// patterns below are the routes of the other PDF documents. All are GET routes
	// that take from and to (statements) as YYYY-MM-DD query parameters.
	AllAccountsStatementPath = "/v1/statements/all.pdf"

	accountStatementPattern = "GET /v1/accounts/{id}/statement.pdf"
	receiptPattern          = "GET /v1/transactions/{id}/receipt.pdf"
	tabDocumentPattern      = "GET /v1/tabs/{file}"
	pdfExtension            = ".pdf"
	periodOperation         = "statement"

	documentWriteWindow = 10 * time.Minute
)

// errUnknownDocument reports a document route whose subject does not exist or is not addressable; it is answered 404.
var errUnknownDocument = errors.New("no such document")

// documentBuilder produces the PDF for a request on behalf of the caller.
type documentBuilder func(ctx context.Context, caller *store.Caller[store.Principal], r *http.Request) (pdfdocs.File, error)

// AccountStatementPath returns the route of an account's PDF statement.
func AccountStatementPath(accountID golem.UUID) string {
	return "/v1/accounts/" + accountID.String() + "/statement.pdf"
}

// ReceiptPath returns the route of a transaction's PDF receipt.
func ReceiptPath(eventID golem.UUID) string {
	return "/v1/transactions/" + eventID.String() + "/receipt.pdf"
}

// TabDocumentPath returns the route of a tab's PDF.
func TabDocumentPath(tabID golem.UUID) string {
	return "/v1/tabs/" + tabID.String() + pdfExtension
}

// documentRoutes returns the PDF routes: all-accounts statement, account
// statement, transaction receipt and tab document.
func (h *host) documentRoutes() []Route {
	return []Route{
		{Pattern: "GET " + AllAccountsStatementPath, Handler: h.document(allAccountsStatement)},
		{Pattern: accountStatementPattern, Handler: h.document(accountStatement)},
		{Pattern: receiptPattern, Handler: h.document(receipt)},
		{Pattern: tabDocumentPattern, Handler: h.document(tabDocument)},
	}
}

// document serves a document to a signed-in principal. Built-in mode accepts
// session JWTs and API keys, OIDC mode accepts Nabu session JWTs, and proxy mode
// resolves a gateway assertion. The timezone query parameter selects the
// viewer's time zone.
func (h *host) document(build documentBuilder) http.Handler {
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.serveDocument(w, r, build) })
	return h.assumeOwnOriginForSameOriginFetch(h.authenticated(store.CredentialJWT, store.CredentialAPIKey)(rejectAnonymous(withViewerZoneParam(serve))))
}

// serveDocument builds the document as the authenticated user and sends it as an
// attachment with no-store caching. It extends the response write deadline to ten
// minutes. Failures are answered by refuseDocument or as 500.
func (h *host) serveDocument(w http.ResponseWriter, r *http.Request, build documentBuilder) {
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(documentWriteWindow)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		h.failDocument(w, r, "extend the document write deadline", err)
		return
	}
	principal, _ := principalFromContext(r.Context())
	caller, err := h.app.ForPrincipal(r.Context(), principal)
	if err != nil {
		h.failDocument(w, r, "open caller for document", err)
		return
	}
	file, err := build(r.Context(), caller, r)
	if err != nil {
		h.refuseDocument(w, r, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", pdfdocs.ContentType)
	header.Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, file.Name))
	header.Set("Content-Length", strconv.Itoa(len(file.Content)))
	header.Set("Cache-Control", "no-store")
	if _, err := w.Write(file.Content); err != nil {
		h.log.ErrorContext(r.Context(), "document download broke off", "error", err)
	}
}

// refuseDocument answers a build failure: an unknown document or a subject the
// user may not see gives 404 (the two are not distinguished), a bad-input refusal
// 400 with its message, anything else is logged and answered 500.
func (h *host) refuseDocument(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errUnknownDocument) || store.RefusedAsUnknownDocumentSubject(err) {
		http.NotFound(w, r)
		return
	}
	var public *golem.Error
	if errors.As(err, &public) && public.Code == golem.CodeBadUserInput {
		http.Error(w, public.Message, http.StatusBadRequest)
		return
	}
	h.failDocument(w, r, "build document", err)
}

// failDocument logs a document failure and answers 500.
func (h *host) failDocument(w http.ResponseWriter, r *http.Request, action string, err error) {
	h.log.ErrorContext(r.Context(), "document failed", "action", action, "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// allAccountsStatement builds the statement of all accounts for the requested period.
func allAccountsStatement(ctx context.Context, caller *store.Caller[store.Principal], r *http.Request) (pdfdocs.File, error) {
	from, to, err := periodOf(r.URL.Query())
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.AllAccountsStatement(ctx, caller, from, to)
}

// accountStatement builds one account's statement for the requested period; a
// malformed id is an unknown document.
func accountStatement(ctx context.Context, caller *store.Caller[store.Principal], r *http.Request) (pdfdocs.File, error) {
	accountID, err := pathID(r.PathValue("id"))
	if err != nil {
		return pdfdocs.File{}, err
	}
	from, to, err := periodOf(r.URL.Query())
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.AccountStatement(ctx, caller, accountID, from, to)
}

// receipt builds the receipt of a transaction; a malformed id is an unknown document.
func receipt(ctx context.Context, caller *store.Caller[store.Principal], r *http.Request) (pdfdocs.File, error) {
	eventID, err := pathID(r.PathValue("id"))
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.Receipt(ctx, caller, eventID)
}

// tabDocument builds the PDF of a tab named {id}.pdf; any other name or a
// malformed id is an unknown document.
func tabDocument(ctx context.Context, caller *store.Caller[store.Principal], r *http.Request) (pdfdocs.File, error) {
	name, isPDF := strings.CutSuffix(r.PathValue("file"), pdfExtension)
	if !isPDF {
		return pdfdocs.File{}, errUnknownDocument
	}
	tabID, err := pathID(name)
	if err != nil {
		return pdfdocs.File{}, err
	}
	return pdfdocs.Tab(ctx, caller, tabID)
}

// pathID parses a UUID path segment; a malformed one is an unknown document.
func pathID(value string) (golem.UUID, error) {
	id, err := golem.ParseUUID(value)
	if err != nil {
		return golem.UUID{}, errUnknownDocument
	}
	return id, nil
}

// periodOf reads the from and to query parameters as days.
func periodOf(query url.Values) (golem.Date, golem.Date, error) {
	from, err := periodDay(query, "from")
	if err != nil {
		return golem.Date{}, golem.Date{}, err
	}
	to, err := periodDay(query, "to")
	return from, to, err
}

// periodDay parses one required YYYY-MM-DD query parameter, reporting a bad-input error naming it.
func periodDay(query url.Values, name string) (golem.Date, error) {
	day, err := golem.ParseDate(query.Get(name))
	if err != nil {
		return golem.Date{}, golem.InputError(golem.ReasonInvalidValue, periodOperation, name, name+" must be a date as YYYY-MM-DD", nil)
	}
	return day, nil
}
