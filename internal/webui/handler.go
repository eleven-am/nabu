package webui

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const (
	indexFile           = "index.html"
	assetsDir           = "assets"
	cacheImmutable      = "public, max-age=31536000, immutable"
	cacheRevalidate     = "no-cache"
	allowedMethodsValue = "GET, HEAD"
)

// ErrBundleMissing is returned by NewHandler when the bundle has no index.html.
var ErrBundleMissing = errors.New("ui bundle is missing its index.html")

type handler struct {
	bundle fs.FS
}

// NewHandler returns an http.Handler serving the single-page web app held in bundle.
// It wraps ErrBundleMissing when bundle is nil or has no index.html at its root.
//
// The handler answers GET and HEAD only. A request for an existing file serves that
// file; a request for a missing path under assets/ or with a file extension is a 404;
// any other path serves index.html so the client-side router can resolve it. Files
// under assets/ are cached as immutable; everything else must be revalidated.
func NewHandler(bundle fs.FS) (http.Handler, error) {
	if bundle == nil {
		return nil, ErrBundleMissing
	}
	info, err := fs.Stat(bundle, indexFile)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(ErrBundleMissing, err)
	}
	return &handler{bundle: bundle}, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", allowedMethodsValue)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	name := bundleName(r.URL.Path)
	switch {
	case h.isFile(name):
		h.serve(w, r, name)
	case isAssetRequest(name):
		http.NotFound(w, r)
	default:
		h.serve(w, r, indexFile)
	}
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request, name string) {
	w.Header().Set("Cache-Control", cacheControl(name))
	http.ServeFileFS(w, r, h.bundle, name)
}

func (h *handler) isFile(name string) bool {
	info, err := fs.Stat(h.bundle, name)
	return err == nil && info.Mode().IsRegular()
}

func bundleName(requestPath string) string {
	name := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
	if name == "" {
		return indexFile
	}
	return name
}

func isAssetRequest(name string) bool {
	return isUnderAssets(name) || path.Ext(name) != ""
}

func cacheControl(name string) string {
	if isUnderAssets(name) {
		return cacheImmutable
	}
	return cacheRevalidate
}

func isUnderAssets(name string) bool {
	return name == assetsDir || strings.HasPrefix(name, assetsDir+"/")
}
