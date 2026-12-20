package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/importer"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/server"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	defaultthemes "github.com/ahmadmirzamasood/zeroblocks/themes"
)

func setupImporterServer(t *testing.T) (*server.Server, string, []*http.Cookie) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir, Addr: ":0", SessionTTL: 24 * time.Hour}
	database, err := db.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	store := db.NewStore(database)
	masterKey, err := auth.LoadOrCreateMasterKey("", dir)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	box, err := auth.NewSecretBox(masterKey)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	authSvc, err := auth.NewService(auth.ServiceOptions{Store: store, SecretBox: box})
	if err != nil {
		t.Fatalf("auth.NewService: %v", err)
	}
	settingsSvc, err := settings.NewService(store)
	if err != nil {
		t.Fatalf("settings.NewService: %v", err)
	}
	storage, err := media.NewLocalStorage(filepath.Join(dir, "media"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	mediaSvc, err := media.NewService(media.ServiceOptions{Store: store, Storage: storage})
	if err != nil {
		t.Fatalf("media.NewService: %v", err)
	}
	contentSvc, err := content.NewService(content.ServiceOptions{Store: store})
	if err != nil {
		t.Fatalf("content.NewService: %v", err)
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
	importerSvc, err := importer.NewService(importer.ServiceOptions{
		Store: store,
		Media: mediaSvc,
	})
	if err != nil {
		t.Fatalf("importer.NewService: %v", err)
	}

	srv, err := server.New(server.Options{
		Config:   cfg,
		Store:    store,
		Auth:     authSvc,
		Settings: settingsSvc,
		Content:  contentSvc,
		Media:    mediaSvc,
		Themes:   themeSvc,
		Importer: importerSvc,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// Complete setup to obtain admin session cookie & CSRF token.
	setupBody := `{"site_title":"Test","site_url":"http://localhost","username":"admin","email":"admin@example.com","password":"StrongPassword123!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup", bytes.NewBufferString(setupBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rec.Code, rec.Body.String())
	}
	var setupResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &setupResp); err != nil {
		t.Fatalf("decode setup: %v", err)
	}
	return srv, setupResp.CSRFToken, rec.Result().Cookies()
}

func makeMultipartXML(t *testing.T, fieldName, filename string, data []byte, extra map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatalf("write xml: %v", err)
	}
	for k, v := range extra {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("WriteField: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	return &buf, mw.FormDataContentType()
}

func TestImporterEndpointsAndLiveRedirect(t *testing.T) {
	srv, csrf, cookies := setupImporterServer(t)

	xmlBytes, err := os.ReadFile(filepath.Join("..", "importer", "testdata", "sample_export.xml"))
	if err != nil {
		t.Fatalf("reading fixture: %v", err)
	}

	// 1. Unauthenticated request must return 401.
	body, ct := makeMultipartXML(t, "file", "sample_export.xml", xmlBytes, nil)
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/admin/import/preview", body)
	unauthReq.Header.Set("Content-Type", ct)
	unauthRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated preview status = %d, want 401", unauthRec.Code)
	}

	// 2. Malformed XML must return 400.
	badBody, badCT := makeMultipartXML(t, "file", "bad.xml", []byte("<rss><channel><broken"), nil)
	badReq := httptest.NewRequest(http.MethodPost, "/api/admin/import/preview", badBody)
	badReq.Header.Set("Content-Type", badCT)
	badReq.Header.Set("X-CSRF-Token", csrf)
	for _, c := range cookies {
		badReq.AddCookie(c)
	}
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("malformed XML status = %d, want 400: %s", badRec.Code, badRec.Body.String())
	}

	// 3. Dry-run preview returns expected counts.
	prevBody, prevCT := makeMultipartXML(t, "file", "sample_export.xml", xmlBytes, nil)
	prevReq := httptest.NewRequest(http.MethodPost, "/api/admin/import/preview", prevBody)
	prevReq.Header.Set("Content-Type", prevCT)
	prevReq.Header.Set("X-CSRF-Token", csrf)
	for _, c := range cookies {
		prevReq.AddCookie(c)
	}
	prevRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(prevRec, prevReq)
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200: %s", prevRec.Code, prevRec.Body.String())
	}
	var preview importer.Preview
	if err := json.Unmarshal(prevRec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if preview.Counts.Posts != 1 || preview.Counts.Pages != 1 || preview.Counts.Drafts != 1 {
		t.Fatalf("unexpected preview counts: %+v", preview.Counts)
	}

	// 4. Start async import (download_media=false so no external network needed in integration test).
	startBody, startCT := makeMultipartXML(t, "file", "sample_export.xml", xmlBytes, map[string]string{
		"download_media":   "false",
		"import_comments":  "true",
		"import_menus":     "true",
		"create_redirects": "true",
	})
	startReq := httptest.NewRequest(http.MethodPost, "/api/admin/import/start", startBody)
	startReq.Header.Set("Content-Type", startCT)
	startReq.Header.Set("X-CSRF-Token", csrf)
	for _, c := range cookies {
		startReq.AddCookie(c)
	}
	startRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusAccepted {
		t.Fatalf("start status = %d, want 202: %s", startRec.Code, startRec.Body.String())
	}
	var job importer.JobStatus
	if err := json.Unmarshal(startRec.Body.Bytes(), &job); err != nil {
		t.Fatalf("decode start job: %v", err)
	}

	// 5. Poll job until completed.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		pollReq := httptest.NewRequest(http.MethodGet, "/api/admin/import/jobs/"+job.ID, nil)
		for _, c := range cookies {
			pollReq.AddCookie(c)
		}
		pollRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(pollRec, pollReq)
		if pollRec.Code != http.StatusOK {
			t.Fatalf("poll status = %d: %s", pollRec.Code, pollRec.Body.String())
		}
		if err := json.Unmarshal(pollRec.Body.Bytes(), &job); err != nil {
			t.Fatalf("decode poll job: %v", err)
		}
		if job.Status == "completed" || job.Status == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.Status != "completed" || job.Report == nil {
		t.Fatalf("job did not complete cleanly: status=%q err=%q", job.Status, job.Error)
	}

	// 6. Download migration report JSON.
	repReq := httptest.NewRequest(http.MethodGet, "/api/admin/import/jobs/"+job.ID+"/report", nil)
	for _, c := range cookies {
		repReq.AddCookie(c)
	}
	repRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(repRec, repReq)
	if repRec.Code != http.StatusOK {
		t.Fatalf("report download status = %d, want 200", repRec.Code)
	}
	if ct := repRec.Header().Get("Content-Disposition"); ct == "" {
		t.Errorf("expected Content-Disposition attachment header")
	}

	// 7. Verify live 301 redirect on public site!
	redirReq := httptest.NewRequest(http.MethodGet, "/2025/08/building-zeroblocks", nil)
	redirRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(redirRec, redirReq)
	if redirRec.Code != http.StatusMovedPermanently {
		t.Fatalf("public redirect status = %d, want 301", redirRec.Code)
	}
	if loc := redirRec.Header().Get("Location"); loc != "/blog/building-zeroblocks" {
		t.Fatalf("public redirect Location = %q, want /blog/building-zeroblocks", loc)
	}
}
