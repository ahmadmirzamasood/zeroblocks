package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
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
)

func setupPhase2Server(t *testing.T) (*server.Server, *auth.Service) {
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

	var srv *server.Server
	contentSvc, err := content.NewService(content.ServiceOptions{
		Store: store,
		OnChange: func() {
			if srv != nil {
				srv.InvalidateFeedCache()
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
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return srv, authSvc
}

func makeSmallPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestPhase2MediaUploadAndPublicServingAndSpoofRejection(t *testing.T) {
	srv, _ := setupPhase2Server(t)

	// Setup admin account to get session cookies + CSRF.
	setupBody := `{"site_title":"ZB Test","site_url":"https://example.com","username":"admin","email":"admin@example.com","display_name":"Admin","password":"StrongPassword123!"}`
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

	// 1. Spoofed PHP file disguised as .jpg must return 415.
	var badBody bytes.Buffer
	bw := multipart.NewWriter(&badBody)
	part, _ := bw.CreateFormFile("file", "evil.jpg")
	_, _ = part.Write([]byte("<?php echo 'pwn'; ?>"))
	_ = bw.Close()

	badReq := httptest.NewRequest(http.MethodPost, "/api/media", &badBody)
	badReq.Header.Set("Content-Type", bw.FormDataContentType())
	badReq.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		badReq.AddCookie(c)
	}
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for spoofed upload, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// 2. Valid PNG upload succeeds and is publicly served at /media/<key>.
	var goodBody bytes.Buffer
	gw := multipart.NewWriter(&goodBody)
	gpart, _ := gw.CreateFormFile("file", "logo.png")
	_, _ = gpart.Write(makeSmallPNG(t))
	_ = gw.Close()

	goodReq := httptest.NewRequest(http.MethodPost, "/api/media", &goodBody)
	goodReq.Header.Set("Content-Type", gw.FormDataContentType())
	goodReq.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		goodReq.AddCookie(c)
	}
	goodRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(goodRec, goodReq)
	if goodRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid PNG, got %d: %s", goodRec.Code, goodRec.Body.String())
	}

	var uploaded struct {
		Item media.View `json:"item"`
	}
	if err := json.Unmarshal(goodRec.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode media response: %v", err)
	}

	getMediaReq := httptest.NewRequest(http.MethodGet, uploaded.Item.URL, nil)
	getMediaRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getMediaRec, getMediaReq)
	if getMediaRec.Code != http.StatusOK {
		t.Fatalf("expected 200 serving %s, got %d", uploaded.Item.URL, getMediaRec.Code)
	}
}

func TestPhase2SitemapRobotsRSSAndCacheInvalidation(t *testing.T) {
	srv, _ := setupPhase2Server(t)

	setupBody := `{"site_title":"ZeroBlocks Blog","site_url":"https://blog.example.com","username":"admin","email":"admin@example.com","display_name":"Admin","password":"StrongPassword123!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/setup", strings.NewReader(setupBody))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	var csrf string
	for _, c := range cookies {
		if c.Name == auth.CSRFCookieName {
			csrf = c.Value
		}
	}

	// Publish first post.
	postBody := `{"type":"post","title":"First Post","slug":"first-post","excerpt":"Hello RSS","status":"published"}`
	postReq := httptest.NewRequest(http.MethodPost, "/api/contents", strings.NewReader(postBody))
	postReq.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		postReq.AddCookie(c)
	}
	postRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusCreated {
		t.Fatalf("create post failed: %d %s", postRec.Code, postRec.Body.String())
	}

	// Check /sitemap.xml MISS then HIT.
	sm1 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sm1, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if sm1.Code != http.StatusOK || sm1.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("expected sitemap 200 MISS, got %d %s", sm1.Code, sm1.Header().Get("X-Cache"))
	}
	if !strings.Contains(sm1.Body.String(), "https://blog.example.com/blog/first-post") {
		t.Fatalf("sitemap missing published post: %s", sm1.Body.String())
	}

	sm2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sm2, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if sm2.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("expected sitemap cache HIT, got %q", sm2.Header().Get("X-Cache"))
	}

	// Check /rss.xml includes post.
	rssRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rssRec, httptest.NewRequest(http.MethodGet, "/rss.xml", nil))
	if rssRec.Code != http.StatusOK || !strings.Contains(rssRec.Body.String(), "<title>First Post</title>") {
		t.Fatalf("unexpected rss response: %d %s", rssRec.Code, rssRec.Body.String())
	}

	// Check /robots.txt includes sitemap URL.
	robRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(robRec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if robRec.Code != http.StatusOK || !strings.Contains(robRec.Body.String(), "Sitemap: https://blog.example.com/sitemap.xml") {
		t.Fatalf("unexpected robots.txt: %d %s", robRec.Code, robRec.Body.String())
	}

	// Publish second post -> feed cache must invalidate automatically!
	post2Body := `{"type":"post","title":"Second Post","slug":"second-post","status":"published"}`
	post2Req := httptest.NewRequest(http.MethodPost, "/api/contents", strings.NewReader(post2Body))
	post2Req.Header.Set(auth.CSRFHeaderName, csrf)
	for _, c := range cookies {
		post2Req.AddCookie(c)
	}
	post2Rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(post2Rec, post2Req)
	if post2Rec.Code != http.StatusCreated {
		t.Fatalf("create second post failed: %d", post2Rec.Code)
	}

	sm3 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sm3, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if sm3.Header().Get("X-Cache") != "MISS" || !strings.Contains(sm3.Body.String(), "second-post") {
		t.Fatalf("expected invalidated sitemap with second-post, got X-Cache=%q body=%s", sm3.Header().Get("X-Cache"), sm3.Body.String())
	}
}
