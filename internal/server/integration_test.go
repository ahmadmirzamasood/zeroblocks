package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

type testEnv struct {
	srv *Server
	db  *db.DB
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	cfg := config.Config{
		Addr:       ":0",
		DataDir:    dataDir,
		SessionTTL: 24 * time.Hour,
	}

	database, err := db.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("db.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	key, err := auth.LoadOrCreateMasterKey("test-master-key", dataDir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey() error = %v", err)
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatalf("NewSecretBox() error = %v", err)
	}

	store := db.NewStore(database)
	authSvc, err := auth.NewService(auth.ServiceOptions{
		Store:       store,
		SecretBox:   box,
		RateLimiter: auth.NewRateLimiter(3, 15*time.Minute, 30*time.Second, 5*time.Minute),
		SessionTTL:  cfg.SessionTTL,
	})
	if err != nil {
		t.Fatalf("auth.NewService() error = %v", err)
	}
	settingsSvc, err := settings.NewService(store)
	if err != nil {
		t.Fatalf("settings.NewService() error = %v", err)
	}

	srv, err := New(Options{
		Config:   cfg,
		AdminFS:  fstest.MapFS{"dist/.gitkeep": {Data: []byte("")}},
		Auth:     authSvc,
		Settings: settingsSvc,
	})
	if err != nil {
		t.Fatalf("server.New() error = %v", err)
	}

	return &testEnv{srv: srv, db: database}
}

func (e *testEnv) doJSON(t *testing.T, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encoding request JSON: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(rec, req)
	return rec
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestSetupLockoutAndAuthCookies(t *testing.T) {
	env := newTestEnv(t)

	// 1. Fresh DB requires setup.
	rec := env.doJSON(t, http.MethodGet, "/api/setup/status", nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/setup/status = %d, want 200", rec.Code)
	}
	var statusResp struct {
		NeedsSetup bool `json:"needs_setup"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&statusResp)
	if !statusResp.NeedsSetup {
		t.Fatal("expected needs_setup == true on fresh DB")
	}

	// 2. Complete setup creates admin and sets HttpOnly + SameSite=Lax cookies.
	setupBody := map[string]string{
		"site_title":   "My ZeroBlocks Site",
		"site_url":     "https://example.com",
		"username":     "admin",
		"email":        "admin@example.com",
		"display_name": "Site Admin",
		"password":     "AdminPass123!",
	}
	rec = env.doJSON(t, http.MethodPost, "/api/setup", setupBody, nil, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/setup = %d, body = %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	sessCookie := findCookie(cookies, auth.SessionCookieName)
	csrfCookie := findCookie(cookies, auth.CSRFCookieName)
	if sessCookie == nil || csrfCookie == nil {
		t.Fatalf("expected both session and csrf cookies, got %v", cookies)
	}
	if !sessCookie.HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}
	if sessCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie SameSite = %v, want Lax", sessCookie.SameSite)
	}

	// 3. Subsequent /api/setup MUST be permanently locked (403).
	rec = env.doJSON(t, http.MethodPost, "/api/setup", setupBody, nil, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("second POST /api/setup = %d, want 403", rec.Code)
	}
	var errBody apiErrorBody
	_ = json.NewDecoder(rec.Body).Decode(&errBody)
	if errBody.Error.Code != "setup_locked" {
		t.Errorf("error.code = %q, want setup_locked", errBody.Error.Code)
	}

	// 4. Status now reports needs_setup: false.
	rec = env.doJSON(t, http.MethodGet, "/api/setup/status", nil, nil, nil)
	_ = json.NewDecoder(rec.Body).Decode(&statusResp)
	if statusResp.NeedsSetup {
		t.Fatal("expected needs_setup == false after setup")
	}
}

func TestCSRFRejectionAndAcceptance(t *testing.T) {
	env := newTestEnv(t)

	setupRec := env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "AdminPass123!",
	}, nil, nil)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", setupRec.Code)
	}
	cookies := setupRec.Result().Cookies()
	csrfCookie := findCookie(cookies, auth.CSRFCookieName)

	// Mutating request without CSRF header -> 403.
	rec := env.doJSON(t, http.MethodPut, "/api/profile", map[string]any{
		"display_name": "Updated Name",
		"bio":          "Hello world",
	}, cookies, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("PUT /api/profile without CSRF = %d, want 403", rec.Code)
	}

	// Mutating request with wrong CSRF header -> 403.
	rec = env.doJSON(t, http.MethodPut, "/api/profile", map[string]any{
		"display_name": "Updated Name",
		"bio":          "Hello world",
	}, cookies, map[string]string{auth.CSRFHeaderName: "wrong-token"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("PUT /api/profile with invalid CSRF = %d, want 403", rec.Code)
	}

	// Mutating request with valid CSRF header -> 200.
	rec = env.doJSON(t, http.MethodPut, "/api/profile", map[string]any{
		"display_name": "Updated Name",
		"bio":          "Hello world",
	}, cookies, map[string]string{auth.CSRFHeaderName: csrfCookie.Value})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/profile with valid CSRF = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestRBACEnforcementAndSettings(t *testing.T) {
	env := newTestEnv(t)

	// Unauthenticated admin endpoint -> 401.
	rec := env.doJSON(t, http.MethodGet, "/api/admin/users", nil, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/admin/users = %d, want 401", rec.Code)
	}

	// Setup admin.
	setupRec := env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "AdminPass123!",
	}, nil, nil)
	adminCookies := setupRec.Result().Cookies()
	adminCSRF := findCookie(adminCookies, auth.CSRFCookieName).Value

	// Admin updates general settings.
	rec = env.doJSON(t, http.MethodPut, "/api/admin/settings/general", map[string]any{
		"site_title": "Updated Brand",
	}, adminCookies, map[string]string{auth.CSRFHeaderName: adminCSRF})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin PUT settings = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Admin creates an author user.
	rec = env.doJSON(t, http.MethodPost, "/api/admin/users", map[string]string{
		"username":     "alice",
		"email":        "alice@example.com",
		"display_name": "Alice Author",
		"password":     "AuthorPass123!",
		"role":         auth.RoleAuthor,
	}, adminCookies, map[string]string{auth.CSRFHeaderName: adminCSRF})
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create author = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Author logs in.
	loginRec := env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]string{
		"identifier": "alice",
		"password":   "AuthorPass123!",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("author login = %d, body = %s", loginRec.Code, loginRec.Body.String())
	}
	authorCookies := loginRec.Result().Cookies()
	authorCSRF := findCookie(authorCookies, auth.CSRFCookieName).Value

	// Author CAN access own profile.
	rec = env.doJSON(t, http.MethodGet, "/api/auth/me", nil, authorCookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("author GET /api/auth/me = %d, want 200", rec.Code)
	}

	// Author CANNOT access admin users or settings -> 403.
	rec = env.doJSON(t, http.MethodGet, "/api/admin/users", nil, authorCookies, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("author GET /api/admin/users = %d, want 403", rec.Code)
	}
	rec = env.doJSON(t, http.MethodGet, "/api/admin/settings", nil, authorCookies, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("author GET /api/admin/settings = %d, want 403", rec.Code)
	}
	rec = env.doJSON(t, http.MethodPut, "/api/admin/settings/general", map[string]any{
		"site_title": "Hacked",
	}, authorCookies, map[string]string{auth.CSRFHeaderName: authorCSRF})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("author PUT /api/admin/settings/general = %d, want 403", rec.Code)
	}
}

func TestAPITokenBearerAuthAndRevocation(t *testing.T) {
	env := newTestEnv(t)

	setupRec := env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "AdminPass123!",
	}, nil, nil)
	cookies := setupRec.Result().Cookies()
	csrf := findCookie(cookies, auth.CSRFCookieName).Value

	// Create personal API token.
	tokRec := env.doJSON(t, http.MethodPost, "/api/profile/tokens", map[string]any{
		"name":   "CI Token",
		"scopes": []string{"read", "write"},
	}, cookies, map[string]string{auth.CSRFHeaderName: csrf})
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token = %d, body = %s", tokRec.Code, tokRec.Body.String())
	}

	var created auth.CreateAPITokenResult
	_ = json.NewDecoder(tokRec.Body).Decode(&created)
	if created.Plaintext == "" || created.Token.ID == "" {
		t.Fatalf("unexpected token response: %+v", created)
	}

	// Bearer token authenticates mutating request without CSRF token.
	rec := env.doJSON(t, http.MethodPut, "/api/profile", map[string]any{
		"display_name": "Updated via API Token",
		"bio":          "Automated",
	}, nil, map[string]string{"Authorization": "Bearer " + created.Plaintext})
	if rec.Code != http.StatusOK {
		t.Fatalf("Bearer PUT /api/profile = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Revoke token.
	revRec := env.doJSON(t, http.MethodDelete, "/api/profile/tokens/"+created.Token.ID, nil, cookies, map[string]string{auth.CSRFHeaderName: csrf})
	if revRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/profile/tokens = %d, body = %s", revRec.Code, revRec.Body.String())
	}

	// Revoked token is immediately rejected.
	rec = env.doJSON(t, http.MethodGet, "/api/auth/me", nil, nil, map[string]string{"Authorization": "Bearer " + created.Plaintext})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer GET /api/auth/me = %d, want 401", rec.Code)
	}
}

func TestTOTP2FALoginFlow(t *testing.T) {
	env := newTestEnv(t)

	setupRec := env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "AdminPass123!",
	}, nil, nil)
	cookies := setupRec.Result().Cookies()
	csrf := findCookie(cookies, auth.CSRFCookieName).Value

	// Begin TOTP setup.
	beginRec := env.doJSON(t, http.MethodPost, "/api/profile/totp/setup", nil, cookies, map[string]string{auth.CSRFHeaderName: csrf})
	if beginRec.Code != http.StatusOK {
		t.Fatalf("begin TOTP = %d, body = %s", beginRec.Code, beginRec.Body.String())
	}
	var setupData auth.TOTPSetupResult
	_ = json.NewDecoder(beginRec.Body).Decode(&setupData)

	code, err := auth.GenerateTOTPCode(setupData.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateTOTPCode() error = %v", err)
	}

	// Confirm TOTP.
	confirmRec := env.doJSON(t, http.MethodPost, "/api/profile/totp/confirm", map[string]string{"code": code}, cookies, map[string]string{auth.CSRFHeaderName: csrf})
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("confirm TOTP = %d, body = %s", confirmRec.Code, confirmRec.Body.String())
	}

	// Login without TOTP code -> 401 totp_required.
	loginRec := env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]string{
		"identifier": "admin",
		"password":   "AdminPass123!",
	}, nil, nil)
	if loginRec.Code != http.StatusUnauthorized {
		t.Fatalf("login without TOTP = %d, want 401", loginRec.Code)
	}
	var errResp apiErrorBody
	_ = json.NewDecoder(loginRec.Body).Decode(&errResp)
	if errResp.Error.Code != "totp_required" {
		t.Errorf("error.code = %q, want totp_required", errResp.Error.Code)
	}

	// Login with valid TOTP code -> 200.
	loginRec = env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]string{
		"identifier": "admin",
		"password":   "AdminPass123!",
		"totp_code":  code,
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login with TOTP = %d, body = %s", loginRec.Code, loginRec.Body.String())
	}
}

func TestLoginRateLimiting(t *testing.T) {
	env := newTestEnv(t)

	_ = env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "AdminPass123!",
	}, nil, nil)

	for i := 0; i < 3; i++ {
		rec := env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]string{
			"identifier": "admin",
			"password":   "WrongPassword!",
		}, nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failed attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}

	// 4th attempt is rate limited -> 429.
	rec := env.doJSON(t, http.MethodPost, "/api/auth/login", map[string]string{
		"identifier": "admin",
		"password":   "AdminPass123!",
	}, nil, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th login attempt status = %d, want 429", rec.Code)
	}
}
