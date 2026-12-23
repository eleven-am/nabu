package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eleven-am/golem/go/golem"
	"golang.org/x/sync/singleflight"

	"github.com/eleven-am/nabu/internal/netaddr"
	"github.com/eleven-am/nabu/internal/store"
)

const (
	// BankLogoPathPrefix is the route prefix of bank logos (/v1/bank-logo/{country}/{name}).
	// The remaining constants set the cache lifetimes, download limits and the
	// Sec-Fetch-Site handling of the logo routes.
	BankLogoPathPrefix = "/v1/bank-logo/"

	logoPattern     = "GET " + store.LogoPathPrefix + "{domain}"
	bankLogoPattern = "GET " + BankLogoPathPrefix + "{country}/{name}"

	logoMaxAge        = 7 * 24 * time.Hour
	bankLogoMaxAge    = 24 * time.Hour
	bankLogoTimeout   = 15 * time.Second
	maxBankLogoBytes  = 512 << 10
	bankLogoCacheSize = 16 << 20
	bankLogoSizeParam = "s"
	bankLogoSize      = "64"
	maxBankNameLength = 200
	secFetchSite      = "Sec-Fetch-Site"
	sameOriginFetch   = "same-origin"
)

// servedImage is an image to serve: its bytes, media type and entity tag.
type servedImage struct {
	bytes       []byte
	contentType string
	etag        string
}

// logoRoutes returns the two logo routes, both open only to signed-in browser
// sessions: GET /v1/logo/{domain} for payee logos held by the store and
// GET /v1/bank-logo/{country}/{name} for bank logos fetched from the bank catalogue.
func (h *host) logoRoutes() []Route {
	banks := &bankLogos{host: h, client: h.bankLogoClient(), images: newBankLogoCache(bankLogoCacheSize, bankLogoMaxAge)}
	return []Route{
		{Pattern: logoPattern, Handler: h.viewerOnly(http.HandlerFunc(h.logo))},
		{Pattern: bankLogoPattern, Handler: h.viewerOnly(http.HandlerFunc(banks.serve))},
	}
}

// bankLogoClient returns the client for bank logo downloads: it uses the
// configured transport, or a public-only one, and refuses plain-http redirects,
// with bankLogoTimeout for the whole request.
func (h *host) bankLogoClient() *http.Client {
	transport := h.bankLogoTransport
	if transport == nil {
		transport = netaddr.PublicOnlyTransport(bankLogoTimeout)
	}
	return &http.Client{Timeout: bankLogoTimeout, Transport: netaddr.HTTPSOnly(transport)}
}

// viewerOnly guards a handler for the signed-in browser user: a same-origin fetch
// is accepted as the application's own origin and anonymous requests get 401. In
// built-in mode the credential must be a JWT; proxy mode authenticates by the
// proxy assertion, and OIDC mode accepts JWT only.
func (h *host) viewerOnly(next http.Handler) http.Handler {
	return h.assumeOwnOriginForSameOriginFetch(h.authenticated(store.CredentialJWT)(rejectAnonymous(next)))
}

// assumeOwnOriginForSameOriginFetch treats a request that has no Origin header
// but whose Sec-Fetch-Site is same-origin as coming from the application's own
// origin. Browsers omit Origin on same-origin GETs such as image loads.
func (h *host) assumeOwnOriginForSameOriginFetch(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") == "" && r.Header.Get(secFetchSite) == sameOriginFetch {
			r = r.Clone(r.Context())
			r.Header.Set("Origin", h.deps.Endpoints.Origin)
		}
		next.ServeHTTP(w, r)
	})
}

// rejectAnonymous answers 401 unless the request carries an authenticated principal.
func rejectAnonymous(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal, ok := principalFromContext(r.Context()); !ok || !principal.Authenticated {
			rejectCredential(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// logo handles GET /v1/logo/{domain}: it reads the stored logo for the domain as
// the signed-in user and serves it, answering 404 when there is none and 500 on failure.
func (h *host) logo(w http.ResponseWriter, r *http.Request) {
	principal, _ := principalFromContext(r.Context())
	caller, err := h.app.ForPrincipal(r.Context(), principal)
	if err != nil {
		h.failLogo(w, r, "open caller for logo", err)
		return
	}
	image, found, err := store.FindLogoContent(r.Context(), caller, r.PathValue("domain"))
	if err != nil {
		h.failLogo(w, r, "read logo", err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	serveImage(w, r, servedImage{bytes: image.Bytes, contentType: image.ContentType, etag: image.ETag}, logoMaxAge)
}

// failLogo logs a logo failure and answers 500.
func (h *host) failLogo(w http.ResponseWriter, r *http.Request, action string, err error) {
	h.log.ErrorContext(r.Context(), "logo route failed", "action", action, "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// serveImage writes an image with its ETag and a private cache lifetime of
// maxAge, and answers 304 when If-None-Match matches. Responses are marked nosniff
// and sandboxed by a content security policy.
func serveImage(w http.ResponseWriter, r *http.Request, image servedImage, maxAge time.Duration) {
	quoted := `"` + image.etag + `"`
	header := w.Header()
	header.Set("ETag", quoted)
	header.Set("Cache-Control", "private, max-age="+strconv.Itoa(int(maxAge/time.Second)))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if r.Header.Get("If-None-Match") == quoted {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	header.Set("Content-Type", image.contentType)
	header.Set("Content-Length", strconv.Itoa(len(image.bytes)))
	_, _ = w.Write(image.bytes)
}

// bankLogos serves bank logos: it looks the logo address up in the bank
// catalogue, downloads the image, and caches it. Concurrent requests for the same
// bank share one download.
type bankLogos struct {
	host     *host
	client   *http.Client
	images   *bankLogoCache
	fetching singleflight.Group
}

// errBankLogoDownload marks a failed or unusable logo download.
var errBankLogoDownload = errors.New("bank logo download failed")

// serve handles GET /v1/bank-logo/{country}/{name}. An empty or over-long name, a
// bank not in the catalogue or an invalid country gives 404; a catalogue or
// download failure gives 502; other failures 500; otherwise the image.
func (b *bankLogos) serve(w http.ResponseWriter, r *http.Request) {
	country := strings.ToUpper(r.PathValue("country"))
	name := r.PathValue("name")
	if name == "" || len(name) > maxBankNameLength {
		http.NotFound(w, r)
		return
	}
	image, err := b.logo(r, country, name)
	var refusal *golem.Error
	switch {
	case errors.Is(err, errBankUnknown), errors.As(err, &refusal) && refusal.Code == golem.CodeBadUserInput:
		http.NotFound(w, r)
	case errors.Is(err, store.ErrBankCatalogueUnavailable), errors.Is(err, errBankLogoDownload):
		b.host.log.WarnContext(r.Context(), "bank logo upstream failed", "country", country, "bank", name, "error", err)
		http.Error(w, "bad gateway", http.StatusBadGateway)
	case err != nil:
		b.host.failLogo(w, r, "resolve bank logo", err)
	default:
		serveImage(w, r, image, bankLogoMaxAge)
	}
}

// errBankUnknown reports a bank that is absent from the catalogue or has no logo.
var errBankUnknown = errors.New("bank is not in the catalogue")

// logo returns the bank's logo from the cache, or downloads it once for all
// concurrent callers. The download is not cancelled when the requesting client goes away.
func (b *bankLogos) logo(r *http.Request, country, name string) (servedImage, error) {
	key := bankLogoKey{country: country, name: strings.ToLower(name)}
	if image, cached := b.images.get(key, b.host.deps.Now()); cached {
		return image, nil
	}
	fetched, err, _ := b.fetching.Do(key.country+"/"+key.name, func() (any, error) {
		return b.fetch(context.WithoutCancel(r.Context()), key, name)
	})
	if err != nil {
		return servedImage{}, err
	}
	return fetched.(servedImage), nil
}

// fetch resolves the logo address from the catalogue, downloads the image and
// caches it, checking the cache again first.
func (b *bankLogos) fetch(ctx context.Context, key bankLogoKey, name string) (servedImage, error) {
	if image, cached := b.images.get(key, b.host.deps.Now()); cached {
		return image, nil
	}
	logoURL, err := b.logoURL(ctx, key.country, name)
	if err != nil {
		return servedImage{}, err
	}
	image, err := b.download(ctx, logoURL)
	if err != nil {
		return servedImage{}, err
	}
	b.images.put(key, image, b.host.deps.Now())
	return image, nil
}

// logoURL finds the logo address of the named bank (case-insensitive) in the
// country's catalogue; the address always comes from the catalogue, never from the request.
func (b *bankLogos) logoURL(ctx context.Context, country, name string) (string, error) {
	entries, err := store.BankLogoEntries(ctx, country)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name, name) && entry.LogoURL != "" {
			return entry.LogoURL, nil
		}
	}
	return "", errBankUnknown
}

// download fetches the image at logoURL at the standard size. It accepts only a
// 200 response with a non-empty body of at most 512 KiB and an image/* media
// type, and derives the ETag from the content.
func (b *bankLogos) download(ctx context.Context, logoURL string) (servedImage, error) {
	target, err := sizedLogoURL(logoURL)
	if err != nil {
		return servedImage{}, fmt.Errorf("%w: %w", errBankLogoDownload, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return servedImage{}, fmt.Errorf("%w: %w", errBankLogoDownload, err)
	}
	response, err := b.client.Do(request)
	if err != nil {
		return servedImage{}, fmt.Errorf("%w: %w", errBankLogoDownload, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return servedImage{}, fmt.Errorf("%w: status %d", errBankLogoDownload, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxBankLogoBytes+1))
	if err != nil || len(body) == 0 || len(body) > maxBankLogoBytes {
		return servedImage{}, fmt.Errorf("%w: unusable body", errBankLogoDownload)
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "image/") {
		return servedImage{}, fmt.Errorf("%w: not an image", errBankLogoDownload)
	}
	digest := sha256.Sum256(body)
	return servedImage{bytes: body, contentType: mediaType, etag: hex.EncodeToString(digest[:])}, nil
}

// sizedLogoURL requires an http or https address and sets its size query parameter.
func sizedLogoURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set(bankLogoSizeParam, bankLogoSize)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
