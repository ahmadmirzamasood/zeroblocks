package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
)

func TestHealthEndpoint(t *testing.T) {
	srv, err := New(Options{
		Config:  config.Config{Addr: ":0"},
		AdminFS: fstest.MapFS{"dist/.gitkeep": {Data: []byte("")}},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", got)
	}

	var resp healthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Status != "ok" {
		t.Errorf("status = %q, want %q", resp.Status, "ok")
	}
	if resp.Version != config.Version {
		t.Errorf("version = %q, want %q", resp.Version, config.Version)
	}
}

func TestUnknownAPIRouteReturnsStructuredJSONError(t *testing.T) {
	srv, err := New(Options{
		Config:  config.Config{Addr: ":0"},
		AdminFS: fstest.MapFS{"dist/.gitkeep": {Data: []byte("")}},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/does-not-exist", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	var resp apiErrorBody
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if resp.Error.Code != "not_found" {
		t.Errorf("error.code = %q, want %q", resp.Error.Code, "not_found")
	}
}

func TestAdminDevFallbackWhenDistNotBuilt(t *testing.T) {
	srv, err := New(Options{
		Config:  config.Config{Addr: ":0"},
		AdminFS: fstest.MapFS{"dist/.gitkeep": {Data: []byte("")}},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "embedded Admin SPA has not been built yet") {
		t.Errorf("unexpected dev fallback body: %s", rec.Body.String())
	}
}

func TestAdminEmbeddedSPAAndStaticAssets(t *testing.T) {
	mockFS := fstest.MapFS{
		"dist/index.html":    {Data: []byte("<html><body>ZeroBlocks Admin</body></html>")},
		"dist/assets/app.js": {Data: []byte("console.log('zeroblocks');")},
	}

	srv, err := New(Options{
		Config:  config.Config{Addr: ":0"},
		AdminFS: mockFS,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("serves static asset", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if !strings.Contains(rec.Body.String(), "zeroblocks") {
			t.Errorf("unexpected asset body: %s", rec.Body.String())
		}
	})

	t.Run("falls back to index.html for SPA routes", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/admin/settings", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if !strings.Contains(rec.Body.String(), "ZeroBlocks Admin") {
			t.Errorf("unexpected SPA fallback body: %s", rec.Body.String())
		}
	})
}
