package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func newWebStaticTestServer(t *testing.T, webDir string) (*api.Server, error) {
	t.Helper()
	store := memory.NewStore()
	cache := memory.NewCache()
	broker := memory.NewBroker()
	drivers := &ports.Drivers{Store: store, Cache: cache, Broker: broker}
	k, err := kernel.New(drivers, kernel.Config{})
	if err != nil {
		t.Fatalf("kernel.New: %v", err)
	}
	t.Cleanup(func() { _ = k.Close() })

	a, err := auth.NewAuthenticator(store, []byte("test-secret-for-web-static-32b!!"), false)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir: t.TempDir(),
		WebDir:      webDir,
	})
	if err == nil {
		t.Cleanup(func() { _ = srv.Close() })
	}
	return srv, err
}

func TestWebStaticHosting(t *testing.T) {
	parent := t.TempDir()
	outsideSecret := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outsideSecret, []byte("TOP_SECRET_OUTSIDE"), 0o600); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}

	webDir := filepath.Join(parent, "web")
	if err := os.MkdirAll(filepath.Join(webDir, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir webDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<!doctype html><title>AgenticIM</title>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "main.dart.js"), []byte("console.log('agentic-im');"), 0o644); err != nil {
		t.Fatalf("write main.dart.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(webDir, "assets", "note.txt"), []byte("asset-ok"), 0o644); err != nil {
		t.Fatalf("write asset: %v", err)
	}

	srv, err := newWebStaticTestServer(t, webDir)
	if err != nil {
		t.Fatalf("newWebStaticTestServer failed: %v", err)
	}

	t.Run("ServesRootAndJoinQueryWithNoCache", func(t *testing.T) {
		for _, target := range []string{"/", "/?join=INVITE123"} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
			srv.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", target, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "<title>AgenticIM</title>") {
				t.Fatalf("GET %s unexpected body: %q", target, rec.Body.String())
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
				t.Fatalf("GET %s Cache-Control = %q, want no-cache", target, got)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Fatalf("GET %s X-Content-Type-Options = %q, want nosniff", target, got)
			}
		}
	})

	t.Run("ServesMainDartJSNoCacheAndStaticAssetsCacheable", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/main.dart.js", nil)
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("main.dart.js: code=%d cache=%q", rec.Code, rec.Header().Get("Cache-Control"))
		}

		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/assets/note.txt", nil)
		srv.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusOK || rec2.Body.String() != "asset-ok" {
			t.Fatalf("asset: code=%d body=%q", rec2.Code, rec2.Body.String())
		}
		if !strings.Contains(rec2.Header().Get("Cache-Control"), "max-age=") {
			t.Fatalf("asset Cache-Control = %q, want max-age", rec2.Header().Get("Cache-Control"))
		}
	})

	t.Run("SPAFallbackVsMissingAssetsAndUnknownAPI", func(t *testing.T) {
		// Extensionless route -> SPA index.html
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rooms/demo", nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>AgenticIM</title>") {
			t.Fatalf("SPA fallback failed: code=%d body=%q", rec.Code, rec.Body.String())
		}

		// Missing file with extension -> 404 (not index.html)
		for _, missing := range []string{"/demo_camp_map.html", "/missing.js", "/v1/unknown-endpoint"} {
			recM := httptest.NewRecorder()
			srv.ServeHTTP(recM, httptest.NewRequest(http.MethodGet, missing, nil))
			if recM.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d, want 404", missing, recM.Code)
			}
		}

		// /healthz remains JSON
		recH := httptest.NewRecorder()
		srv.ServeHTTP(recH, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if recH.Code != http.StatusOK || !strings.Contains(recH.Body.String(), `"agentic-im-server"`) {
			t.Fatalf("GET /healthz = %d %q", recH.Code, recH.Body.String())
		}
	})

	t.Run("BlocksPathTraversalOutsideWebDir", func(t *testing.T) {
		for _, evil := range []string{"/../outside.txt", "/assets/../../outside.txt", "/%2e%2e/outside.txt", "/assets/%2e%2e/%2e%2e/outside.txt"} {
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, evil, nil))
			if strings.Contains(rec.Body.String(), "TOP_SECRET_OUTSIDE") {
				t.Fatalf("SECURITY VIOLATION: leaked outside file via %s", evil)
			}
			if rec.Code == http.StatusMovedPermanently {
				loc := rec.Header().Get("Location")
				rec2 := httptest.NewRecorder()
				srv.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, loc, nil))
				if rec2.Code != http.StatusNotFound || strings.Contains(rec2.Body.String(), "TOP_SECRET_OUTSIDE") {
					t.Fatalf("traversal redirect %s -> %s returned %d (body=%q), want 404", evil, loc, rec2.Code, rec2.Body.String())
				}
				continue
			}
			if rec.Code != http.StatusNotFound {
				t.Fatalf("traversal %s returned %d (body=%q), want 404", evil, rec.Code, rec.Body.String())
			}
		}
	})
}

func TestWebStaticFailsFastOnInvalidDir(t *testing.T) {
	if _, err := newWebStaticTestServer(t, filepath.Join(t.TempDir(), "does-not-exist")); err == nil {
		t.Fatalf("expected error for non-existent WebDir")
	}
	emptyDir := t.TempDir()
	if _, err := newWebStaticTestServer(t, emptyDir); err == nil {
		t.Fatalf("expected error for WebDir missing index.html")
	}
}
