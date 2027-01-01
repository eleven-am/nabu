package store

import (
	"context"
	"encoding/base64"
	"errors"

	"github.com/eleven-am/golem/go/golem"
)

const mcpPDFMediaType = "application/pdf"

// PDFFile carries the filename and bytes produced by the application renderer.
type PDFFile struct {
	Name    string
	Content []byte
}

// MCPDocumentRenderer provides the caller-scoped document rendering operations.
type MCPDocumentRenderer struct {
	Receipt              func(context.Context, *Caller[Principal], golem.UUID) (PDFFile, error)
	Tab                  func(context.Context, *Caller[Principal], golem.UUID) (PDFFile, error)
	AccountStatement     func(context.Context, *Caller[Principal], golem.UUID, golem.Date, golem.Date) (PDFFile, error)
	AllAccountsStatement func(context.Context, *Caller[Principal], golem.Date, golem.Date) (PDFFile, error)
}

type mcpDocumentRendererKey struct{}

// WithMCPDocumentRenderer supplies the renderer for the private MCP query runtime.
func WithMCPDocumentRenderer(ctx context.Context, renderer MCPDocumentRenderer) context.Context {
	return context.WithValue(ctx, mcpDocumentRendererKey{}, renderer)
}

func mcpDocumentRendererOf(ctx context.Context) (MCPDocumentRenderer, error) {
	renderer, ok := ctx.Value(mcpDocumentRendererKey{}).(MCPDocumentRenderer)
	if !ok {
		return MCPDocumentRenderer{}, errors.New("MCP document renderer is unavailable")
	}
	return renderer, nil
}

// MCPDocumentResource holds an embedded PDF.
type MCPDocumentResource struct {
	// URI identifies the document in the response.
	URI string `golem:"graphql=uri"`
	// MIMEType specifies the PDF media type.
	MIMEType string `golem:"graphql=mimeType"`
	// Blob is the base64 encoding of the PDF.
	Blob string
}

// MCPDocument describes a rendered PDF and its embedded content.
type MCPDocument struct {
	// Filename is the suggested download name.
	Filename string
	// MIMEType is the media type of the file.
	MIMEType string `golem:"graphql=mime_type"`
	// SizeBytes is the decoded file length.
	SizeBytes int32 `golem:"graphql=size_bytes"`
	// Resource is the embedded document.
	Resource MCPDocumentResource
}

// MCPReceiptArgs identify the transaction to print.
type MCPReceiptArgs struct {
	// EventID is the transaction from list_transactions.
	EventID golem.UUID `golem:"graphql=event_id"`
}

// MCPTabPDFArgs identify the tab to print.
type MCPTabPDFArgs struct {
	// TabID is the tab from list_tabs.
	TabID golem.UUID `golem:"graphql=tab_id"`
}

// MCPStatementArgs select an inclusive statement period and an optional account.
type MCPStatementArgs struct {
	// From is the first day of the statement.
	From golem.Date
	// To is the last day of the statement.
	To golem.Date
	// AccountID restricts the statement to one account when supplied.
	AccountID golem.InputValue[golem.UUID] `golem:"graphql=account_id"`
}

// MCPReceipt renders a PDF receipt for a caller-visible transaction.
func MCPReceipt(ctx context.Context, caller *Caller[Principal], args MCPReceiptArgs) (MCPDocument, error) {
	renderer, err := mcpDocumentRendererOf(ctx)
	if err != nil {
		return MCPDocument{}, err
	}
	return embedMCPDocument(renderer.Receipt(ctx, caller, args.EventID))
}

// MCPTabPDF renders the caller's tab as a PDF.
func MCPTabPDF(ctx context.Context, caller *Caller[Principal], args MCPTabPDFArgs) (MCPDocument, error) {
	renderer, err := mcpDocumentRendererOf(ctx)
	if err != nil {
		return MCPDocument{}, err
	}
	return embedMCPDocument(renderer.Tab(ctx, caller, args.TabID))
}

// MCPStatement renders a PDF statement for one or all caller-visible accounts.
func MCPStatement(ctx context.Context, caller *Caller[Principal], args MCPStatementArgs) (MCPDocument, error) {
	renderer, err := mcpDocumentRendererOf(ctx)
	if err != nil {
		return MCPDocument{}, err
	}
	if account, present := args.AccountID.Get(); present {
		return embedMCPDocument(renderer.AccountStatement(ctx, caller, account, args.From, args.To))
	}
	return embedMCPDocument(renderer.AllAccountsStatement(ctx, caller, args.From, args.To))
}

func embedMCPDocument(file PDFFile, err error) (MCPDocument, error) {
	if err != nil {
		return MCPDocument{}, err
	}
	return MCPDocument{
		Filename: file.Name, MIMEType: mcpPDFMediaType, SizeBytes: int32(len(file.Content)),
		Resource: MCPDocumentResource{URI: "nabu://documents/" + file.Name, MIMEType: mcpPDFMediaType, Blob: base64.StdEncoding.EncodeToString(file.Content)},
	}, nil
}
