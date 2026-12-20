package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/server"
	"github.com/ahmadmirzamasood/zeroblocks/internal/updater"
)

func TestAdminUpdateCheckerEndpoint(t *testing.T) {
	ghStub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v1.5.0",
			"html_url":     "https://github.com/ahmadmirzamasood/zeroblocks/releases/tag/v1.5.0",
			"published_at": "2026-12-20T12:00:00Z",
		})
	}))
	defer ghStub.Close()

	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, SessionTTL: config.DefaultSessionTTL}
	database, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	key, err := auth.LoadOrCreateMasterKey("phase6-update-test-key", dir)
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	store := db.NewStore(database)
	authSvc, err := auth.NewService(auth.ServiceOptions{
		Store:      store,
		SecretBox:  box,
		SessionTTL: cfg.SessionTTL,
	})
	if err != nil {
		t.Fatalf("auth service: %v", err)
	}

	checker := updater.NewChecker(updater.Options{
		CurrentVersion: "v1.0.0",
		APIURL:         ghStub.URL,
		HTTPClient:     ghStub.Client(),
	})

	srv, err := server.New(server.Options{
		Config:  cfg,
		Store:   store,
		Auth:    authSvc,
		Updater: checker,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// 1. Unauthenticated -> 401.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/updates", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	// 2. Setup initial admin and log in.
	setupBody := bytes.NewBufferString(`{"username":"admin","email":"admin@example.com","password":"StrongPassword123!","site_title":"ZeroBlocks"}`)
	setupReq := httptest.NewRequest(http.MethodPost, "/api/setup", setupBody)
	setupReq.Header.Set("Content-Type", "application/json")
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup status = %d, want 201: %s", setupRec.Code, setupRec.Body.String())
	}
	var adminCookie *http.Cookie
	for _, c := range setupRec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			adminCookie = c
			break
		}
	}
	if adminCookie == nil {
		t.Fatalf("missing session cookie after setup")
	}

	// 3. Admin -> 200 with update_available=true.
	adminReq := httptest.NewRequest(http.MethodGet, "/api/admin/updates", nil)
	adminReq.AddCookie(adminCookie)
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200: %s", adminRec.Code, adminRec.Body.String())
	}
	var status updater.Status
	if err := json.NewDecoder(adminRec.Body).Decode(&status); err != nil {
		t.Fatalf("decode update status: %v", err)
	}
	if !status.UpdateAvailable || status.LatestVersion != "v1.5.0" || status.CurrentVersion != "v1.0.0" {
		t.Fatalf("unexpected update status: %+v", status)
	}
}
