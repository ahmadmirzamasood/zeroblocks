package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/server"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	defaultthemes "github.com/ahmadmirzamasood/zeroblocks/themes"
)

func setupPhase3Server(t *testing.T) *server.Server {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir}
	database, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	masterKey, err := auth.LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	box, err := auth.NewSecretBox(masterKey)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}

	store := db.NewStore(database)
	authSvc, err := auth.NewService(auth.ServiceOptions{Store: store, SecretBox: box})
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	settingsSvc, err := settings.NewService(store)
	if err != nil {
		t.Fatalf("settings.NewService: %v", err)
	}
	localStore, err := media.NewLocalStorage(filepath.Join(dir, "media"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	mediaSvc, err := media.NewService(media.ServiceOptions{Store: store, Storage: localStore})
	if err != nil {
		t.Fatalf("media.NewService: %v", err)
	}
	themeSvc, err := themes.NewService(themes.ServiceOptions{
		Store:     store,
		Settings:  settingsSvc,
		DefaultFS: defaultthemes.FS,
		ThemesDir: filepath.Join(dir, "themes"),
	})
	if err != nil {
		t.Fatalf("themes.NewService: %v", err)
	}

	var srv *server.Server
	contentSvc, err := content.NewService(content.ServiceOptions{
		Store: store,
		OnChange: func() {
			if srv != nil {
				srv.InvalidateAllCaches(context.Background())
			}
		},
	})
	if err != nil {
		t.Fatalf("content.NewService: %v", err)
	}

	srv, err = server.New(server.Options{
		Config:   cfg,
		Auth:     authSvc,
		Settings: settingsSvc,
		Content:  contentSvc,
		Media:    mediaSvc,
		Themes:   themeSvc,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv
}

func TestPhase3PublicSSRCacheInvalidationAndThemeAPI(t *testing.T) {
	srv := setupPhase3Server(t)

	// Setup admin user.
	setupBody := `{"site_title":"Phase 3 Site","site_url":"https://example.com","username":"admin","email":"admin@example.com","display_name":"Admin","password":"StrongPassword123!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(setupBody))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	var csrf string
	for _, c := range cookies {
		if c.Name == auth.CSRFCookieName {
			csrf = c.Value
		}
	}

	// 1. Public SSR homepage: first MISS, second HIT.
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec1.Code)
	}
	if rec1.Header().Get("X-Cache") != "MISS" {
		t.Errorf("first GET / X-Cache = %q, want MISS", rec1.Header().Get("X-Cache"))
	}
	if !strings.Contains(rec1.Body.String(), "Phase 3 Site") {
		t.Errorf("expected site title in SSR HTML")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Header().Get("X-Cache") != "HIT" {
		t.Errorf("second GET / X-Cache = %q, want HIT", rec2.Header().Get("X-Cache"))
	}

	// 2. Publish a post -> invalidates public HTML cache and appears in post_grid on /.
	postBody := `{"type":"post","title":"Hello SSR World","excerpt":"Fresh post","status":"published","editor_mode":"document","layout":{"version":1,"editor":"document","doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Body text"}]}]}}}`
	pReq := httptest.NewRequest(http.MethodPost, "/api/contents", strings.NewReader(postBody))
	pReq.Header.Set("Content-Type", "application/json")
	pReq.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		pReq.AddCookie(c)
	}
	pRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/contents = %d %s", pRec.Code, pRec.Body.String())
	}

	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec3 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec3, req3)
	if rec3.Header().Get("X-Cache") != "MISS" {
		t.Errorf("GET / after publish X-Cache = %q, want MISS", rec3.Header().Get("X-Cache"))
	}
	if !strings.Contains(rec3.Body.String(), "Hello SSR World") {
		t.Errorf("expected newly published post in homepage post_grid")
	}

	// 3. Single post route renders semantic HTML.
	spReq := httptest.NewRequest(http.MethodGet, "/blog/hello-ssr-world", nil)
	spRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(spRec, spReq)
	if spRec.Code != http.StatusOK {
		t.Fatalf("GET /blog/hello-ssr-world = %d, want 200", spRec.Code)
	}
	if !strings.Contains(spRec.Body.String(), "Body text") {
		t.Errorf("expected post body in /blog/hello-ssr-world")
	}

	// 4. Unknown route returns 404 rendered via page_404 template.
	nfReq := httptest.NewRequest(http.MethodGet, "/does-not-exist", nil)
	nfRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(nfRec, nfReq)
	if nfRec.Code != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist = %d, want 404", nfRec.Code)
	}

	// 5. Malicious zip-slip theme upload via HTTP API is rejected with 400.
	var evilZip bytes.Buffer
	zw := zip.NewWriter(&evilZip)
	fw, _ := zw.Create("../../evil.txt")
	_, _ = fw.Write([]byte("bad"))
	_ = zw.Close()

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	part, _ := mw.CreateFormFile("file", "evil.zip")
	_, _ = part.Write(evilZip.Bytes())
	_ = mw.Close()

	zReq := httptest.NewRequest(http.MethodPost, "/api/themes/import", &mp)
	zReq.Header.Set("Content-Type", mw.FormDataContentType())
	zReq.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		zReq.AddCookie(c)
	}
	zRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(zRec, zReq)
	if zRec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/themes/import (zip-slip) = %d %s, want 400", zRec.Code, zRec.Body.String())
	}
	var errResp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(zRec.Body).Decode(&errResp)
	if errResp.Error.Code != "unsafe_archive" {
		t.Errorf("error code = %q, want unsafe_archive", errResp.Error.Code)
	}

	// 6. Theme static asset serving.
	cssReq := httptest.NewRequest(http.MethodGet, "/themes/journal/assets/theme.css", nil)
	cssRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cssRec, cssReq)
	if cssRec.Code != http.StatusOK {
		t.Fatalf("GET /themes/journal/assets/theme.css = %d, want 200", cssRec.Code)
	}
	if !strings.Contains(cssRec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("Content-Type = %q, want text/css", cssRec.Header().Get("Content-Type"))
	}
}
