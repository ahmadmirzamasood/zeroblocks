package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
	"github.com/ahmadmirzamasood/zeroblocks/internal/server"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

type stubCaptcha struct {
	expected string
}

func (c stubCaptcha) Verify(_ context.Context, token, _ string) error {
	if token != c.expected {
		return settings.ErrCaptchaFailed
	}
	return nil
}

func newPhase5TestServer(t *testing.T, trustedProxies []string, captcha settings.CaptchaProvider) (*server.Server, db.Store) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{
		DataDir:        dir,
		TrustedProxies: trustedProxies,
		SessionTTL:     config.DefaultSessionTTL,
	}
	database, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	key, err := auth.LoadOrCreateMasterKey("phase5-integration-key", dir)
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

	settingsSvc, err := settings.NewServiceWithOptions(settings.ServiceOptions{
		Store:     store,
		SecretBox: box,
		Captcha:   captcha,
	})
	if err != nil {
		t.Fatalf("settings service: %v", err)
	}

	pluginsSvc, err := plugins.NewService(plugins.ServiceOptions{
		Store:         store,
		SecretBox:     box,
		PluginsDir:    filepath.Join(dir, "plugins"),
		SettingLookup: settingsSvc.GetPublicSetting,
	})
	if err != nil {
		t.Fatalf("plugins service: %v", err)
	}

	backupMgr, err := settings.NewBackupManager(settings.BackupManagerOptions{
		Store:    store,
		Database: database,
		Settings: settingsSvc,
		DataDir:  dir,
	})
	if err != nil {
		t.Fatalf("backup manager: %v", err)
	}

	srv, err := server.New(server.Options{
		Config:   cfg,
		Store:    store,
		Auth:     authSvc,
		Settings: settingsSvc,
		Plugins:  pluginsSvc,
		Backups:  backupMgr,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, store
}

func completeAdminSetup(t *testing.T, h http.Handler) (string, []*http.Cookie) {
	t.Helper()
	body := `{"site_title":"Phase5","username":"admin","email":"admin@example.com","password":"Password123!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode setup resp: %v", err)
	}
	return resp.CSRFToken, rec.Result().Cookies()
}

func TestSetupR2RestoreLockoutAfterInitialization(t *testing.T) {
	srv, _ := newPhase5TestServer(t, nil, nil)
	h := srv.Handler()

	// Complete normal setup first so an admin user exists.
	completeAdminSetup(t, h)

	// Both /api/setup/r2/list and /api/setup/r2/restore MUST return 403 setup_locked.
	for _, endpoint := range []string{"/api/setup/r2/list", "/api/setup/r2/restore"} {
		req := httptest.NewRequest(http.MethodPost, endpoint, strings.NewReader(`{"account_id":"a","bucket":"b","access_key_id":"k","secret_access_key":"s","key":"backups/x.zip"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s expected 403 after setup, got %d: %s", endpoint, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "setup_locked") {
			t.Fatalf("%s expected setup_locked error code, got %s", endpoint, rec.Body.String())
		}
	}
}

func TestCFConnectingIPTrustedProxyOnly(t *testing.T) {
	// Trust only 10.0.0.0/8.
	srv, store := newPhase5TestServer(t, []string{"10.0.0.0/8"}, nil)
	h := srv.Handler()
	completeAdminSetup(t, h)

	// 1. Request from untrusted peer 198.51.100.5 spoofing CF-Connecting-IP must record 198.51.100.5.
	req1 := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"identifier":"admin","password":"Password123!"}`))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("CF-Connecting-IP", "203.0.113.99")
	req1.RemoteAddr = "198.51.100.5:43210"
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("login 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}

	// 2. Request from trusted proxy 10.1.2.3 with CF-Connecting-IP must record 203.0.113.88.
	req2 := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"identifier":"admin","password":"Password123!"}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("CF-Connecting-IP", "203.0.113.88")
	req2.RemoteAddr = "10.1.2.3:43211"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("login 2 failed: %d %s", rec2.Code, rec2.Body.String())
	}

	logs, err := store.ListAuditLogs(context.Background(), 10)
	if err != nil {
		t.Fatalf("list audit logs: %v", err)
	}
	var ips []string
	for _, l := range logs {
		if l.Action == "auth.login" {
			ips = append(ips, l.IP)
		}
	}
	joined := strings.Join(ips, ",")
	if !strings.Contains(joined, "198.51.100.5") || !strings.Contains(joined, "203.0.113.88") || strings.Contains(joined, "203.0.113.99") {
		t.Fatalf("unexpected recorded client IPs for CF-Connecting-IP test: %v", ips)
	}
}

func TestTurnstileEnforcedOnLogin(t *testing.T) {
	srv, _ := newPhase5TestServer(t, nil, stubCaptcha{expected: "valid-ts-token"})
	h := srv.Handler()
	completeAdminSetup(t, h)

	// Missing/invalid turnstile token -> 400 captcha_failed.
	reqBad := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"identifier":"admin","password":"Password123!","turnstile_token":"wrong"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest || !strings.Contains(recBad.Body.String(), "captcha_failed") {
		t.Fatalf("expected 400 captcha_failed, got %d: %s", recBad.Code, recBad.Body.String())
	}

	// Valid turnstile token -> 200 OK.
	reqOK := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"identifier":"admin","password":"Password123!","turnstile_token":"valid-ts-token"}`))
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid turnstile token, got %d: %s", recOK.Code, recOK.Body.String())
	}
}

func TestAdminPluginsWebhooksBackupsAndAuditLogsAPI(t *testing.T) {
	srv, _ := newPhase5TestServer(t, nil, nil)
	h := srv.Handler()
	csrf, cookies := completeAdminSetup(t, h)

	addAuth := func(req *http.Request) {
		for _, c := range cookies {
			req.AddCookie(c)
		}
		req.Header.Set(auth.CSRFHeaderName, csrf)
	}

	// 1. Install a minimal valid WASM plugin via multipart upload.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w1, _ := zw.Create("plugin.json")
	_, _ = w1.Write([]byte(`{"id":"hello-wasm","name":"Hello WASM","version":"1.0.0","entrypoint":"plugin.wasm","permissions":["log"],"hooks":["onPostPublish"]}`))
	w2, _ := zw.Create("plugin.wasm")
	_, _ = w2.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	part, _ := mw.CreateFormFile("file", "hello-wasm.zip")
	_, _ = part.Write(zipBuf.Bytes())
	_ = mw.Close()

	reqInstall := httptest.NewRequest(http.MethodPost, "/api/admin/plugins/install", &mp)
	reqInstall.Header.Set("Content-Type", mw.FormDataContentType())
	addAuth(reqInstall)
	recInstall := httptest.NewRecorder()
	h.ServeHTTP(recInstall, reqInstall)
	if recInstall.Code != http.StatusCreated {
		t.Fatalf("install plugin failed: %d %s", recInstall.Code, recInstall.Body.String())
	}

	// 2. Create a local backup and verify download works.
	reqBackup := httptest.NewRequest(http.MethodPost, "/api/admin/backups", strings.NewReader(`{"upload_to_r2":false}`))
	reqBackup.Header.Set("Content-Type", "application/json")
	addAuth(reqBackup)
	recBackup := httptest.NewRecorder()
	h.ServeHTTP(recBackup, reqBackup)
	if recBackup.Code != http.StatusCreated {
		t.Fatalf("create backup failed: %d %s", recBackup.Code, recBackup.Body.String())
	}
	var backupResp struct {
		Backup settings.BackupView `json:"backup"`
	}
	if err := json.Unmarshal(recBackup.Body.Bytes(), &backupResp); err != nil {
		t.Fatalf("decode backup resp: %v", err)
	}

	reqDL := httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+backupResp.Backup.ID+"/download", nil)
	addAuth(reqDL)
	recDL := httptest.NewRecorder()
	h.ServeHTTP(recDL, reqDL)
	if recDL.Code != http.StatusOK || recDL.Body.Len() == 0 {
		t.Fatalf("download backup failed: %d len=%d", recDL.Code, recDL.Body.Len())
	}

	// 3. Query Audit Logs and confirm plugin.installed + backup.created are present.
	reqAudit := httptest.NewRequest(http.MethodGet, "/api/admin/audit-logs?limit=20", nil)
	addAuth(reqAudit)
	recAudit := httptest.NewRecorder()
	h.ServeHTTP(recAudit, reqAudit)
	if recAudit.Code != http.StatusOK {
		t.Fatalf("audit logs failed: %d %s", recAudit.Code, recAudit.Body.String())
	}
	if !strings.Contains(recAudit.Body.String(), "plugin.installed") || !strings.Contains(recAudit.Body.String(), "backup.created") {
		t.Fatalf("expected plugin.installed and backup.created in audit logs: %s", recAudit.Body.String())
	}
}

var _ = errors.New

func TestTurnstileWidgetAllowedByCSPOnlyWhenEnabled(t *testing.T) {
	srv, _ := newPhase5TestServer(t, nil, nil)
	h := srv.Handler()
	csrf, cookies := completeAdminSetup(t, h)
	csp := func(path string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Header().Get("Content-Security-Policy")
	}
	const host = "https://challenges.cloudflare.com"
	if strings.Contains(csp("/login"), host) {
		t.Error("CSP must not allow Cloudflare while Turnstile is off")
	}

	body := strings.NewReader(`{"cloudflare_enabled":true,"turnstile_site_key":"site","turnstile_secret_key":"secret"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/integrations", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable turnstile = %d: %s", rec.Code, rec.Body.String())
	}

	got := csp("/login")
	if !strings.Contains(got, "script-src 'self' "+host) || !strings.Contains(got, "frame-src 'self' blob: "+host) {
		t.Errorf("login CSP blocks the Turnstile widget: %s", got)
	}
	if strings.Contains(csp("/api/health"), host) {
		t.Error("only the admin app should allow Cloudflare")
	}
}
