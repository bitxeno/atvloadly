package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
)

func TestStaticDocumentsDisableCaching(t *testing.T) {
	app := fiber.New()
	app.Use("/", preventDocumentCaching)
	app.Use("/", filesystem.New(filesystem.Config{Root: http.FS(StaticAssets())}))

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, requestPath := range []string{"/", "/index.html"} {
			response, err := app.Test(httptest.NewRequest(method, requestPath, nil))
			if err != nil {
				t.Fatalf("%s %s: %v", method, requestPath, err)
			}
			defer func() { _ = response.Body.Close() }()

			if got := response.Header.Get(fiber.HeaderCacheControl); got != documentCacheControl {
				t.Errorf("%s %s Cache-Control = %q, want %q", method, requestPath, got, documentCacheControl)
			}
		}
	}
}

func TestAssetsAreCachedAndCompressed(t *testing.T) {
	assets, err := fs.Glob(StaticAssets(), "assets/index.*.js")
	if err != nil || len(assets) == 0 {
		t.Fatalf("no assets in the frontend build: %v", err)
	}
	server, _ := newTestServer(t)
	get := func(path string) *http.Response {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set(fiber.HeaderAcceptEncoding, "gzip")
		response, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		return response
	}

	asset := get("/" + assets[0])
	if got := asset.Header.Get(fiber.HeaderCacheControl); got != "public, max-age=31536000, immutable" {
		t.Errorf("asset Cache-Control = %q", got)
	}
	if got := asset.Header.Get(fiber.HeaderContentEncoding); got != "gzip" {
		t.Errorf("asset Content-Encoding = %q, want gzip", got)
	}
	if missing := get("/assets/missing.js"); missing.StatusCode != http.StatusNotFound || missing.Header.Get(fiber.HeaderCacheControl) != "" {
		t.Errorf("missing asset: status %d, Cache-Control %q", missing.StatusCode, missing.Header.Get(fiber.HeaderCacheControl))
	}
	if got := get("/api/version").Header.Get(fiber.HeaderContentEncoding); got != "" {
		t.Errorf("API Content-Encoding = %q, want none", got)
	}
}
