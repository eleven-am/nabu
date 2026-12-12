package webui_test

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/eleven-am/nabu/internal/webui"
)

const (
	indexBody = "<html>shell</html>"
	assetBody = "console.log('app')"
)

func newBundle() fs.FS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(indexBody)},
		"assets/app-3f9a1c.js": {Data: []byte(assetBody)},
		"site.webmanifest":     {Data: []byte("{}")},
	}
}

func serve(t *testing.T, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	handler, err := webui.NewHandler(newBundle())
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestShellIsServedWithoutCachingAtTheRootAndAtClientRoutes(t *testing.T) {
	for _, target := range []string{"/", "/transactions", "/consent", "/settings/api-keys", "/terms", "/privacy", "/tos"} {
		response := serve(t, http.MethodGet, target)

		if response.Code != http.StatusOK || response.Body.String() != indexBody {
			t.Fatalf("%s: status %d body %q, want the shell", target, response.Code, response.Body.String())
		}
		if cache := response.Header().Get("Cache-Control"); cache != "no-cache" {
			t.Fatalf("%s: Cache-Control = %q, want no-cache", target, cache)
		}
	}
}

func TestHashedAssetsAreServedAsImmutable(t *testing.T) {
	response := serve(t, http.MethodGet, "/assets/app-3f9a1c.js")

	if response.Code != http.StatusOK || response.Body.String() != assetBody {
		t.Fatalf("status %d body %q, want the asset", response.Code, response.Body.String())
	}
	if cache := response.Header().Get("Cache-Control"); !strings.Contains(cache, "immutable") || !strings.Contains(cache, "max-age=31536000") {
		t.Fatalf("Cache-Control = %q, want a year-long immutable policy", cache)
	}
}

func TestUnhashedStaticFilesAreRevalidated(t *testing.T) {
	response := serve(t, http.MethodGet, "/site.webmanifest")

	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d Cache-Control %q, want 200 and no-cache", response.Code, response.Header().Get("Cache-Control"))
	}
}

func TestMissingFilesAndAssetDirectoriesAreNotAnsweredWithTheShell(t *testing.T) {
	for _, target := range []string{"/assets/gone.js", "/assets", "/assets/", "/favicon.ico", "/robots.txt"} {
		response := serve(t, http.MethodGet, target)

		if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), indexBody) {
			t.Fatalf("%s: status %d body %q, want 404 without the shell", target, response.Code, response.Body.String())
		}
	}
}

func TestPathTraversalCannotEscapeTheBundle(t *testing.T) {
	response := serve(t, http.MethodGet, "/assets/../../go.mod")

	if response.Code != http.StatusNotFound {
		t.Fatalf("status %d body %q, want the traversal resolved inside the bundle and not found", response.Code, response.Body.String())
	}
}

func TestHeadReturnsHeadersWithoutBody(t *testing.T) {
	response := serve(t, http.MethodHead, "/transactions")

	if response.Code != http.StatusOK || response.Body.Len() != 0 || response.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d body %q Cache-Control %q, want 200, empty body and no-cache", response.Code, response.Body.String(), response.Header().Get("Cache-Control"))
	}
}

func TestOtherMethodsAreRejected(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		response := serve(t, method, "/transactions")

		if response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") != "GET, HEAD" {
			t.Fatalf("%s: status %d Allow %q, want 405 with GET, HEAD", method, response.Code, response.Header().Get("Allow"))
		}
	}
}

func TestHandlerRefusesABundleWithoutIndex(t *testing.T) {
	cases := map[string]fs.FS{
		"no bundle":         nil,
		"empty bundle":      fstest.MapFS{},
		"index is a folder": fstest.MapFS{"index.html/inner": {Data: []byte("x")}},
	}
	for name, bundle := range cases {
		t.Run(name, func(t *testing.T) {
			handler, err := webui.NewHandler(bundle)

			if !errors.Is(err, webui.ErrBundleMissing) || handler != nil {
				t.Fatalf("handler %v error %v, want ErrBundleMissing", handler, err)
			}
		})
	}
}

func TestEmbeddedBundleContainsTheBuiltShell(t *testing.T) {
	bundle, err := webui.Bundle()
	if err != nil {
		t.Fatalf("open embedded bundle: %v", err)
	}

	if _, err := webui.NewHandler(bundle); err != nil {
		t.Fatalf("embedded bundle is unusable: %v", err)
	}
}
