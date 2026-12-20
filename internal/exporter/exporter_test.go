package exporter

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	defaultthemes "github.com/ahmadmirzamasood/zeroblocks/themes"
)

func TestExportStaticSite(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	outDir := filepath.Join(t.TempDir(), "dist")

	database, err := db.Open(ctx, config.Config{DataDir: dataDir})
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	store := db.NewStore(database)
	now := time.Now().UTC()

	// Seed an admin user, a published post, a published page, a category, a redirect, and a media file.
	adminUser := db.User{
		ID:           db.NewID(),
		Username:     "admin",
		Email:        "admin@example.com",
		PasswordHash: "hash",
		Role:         auth.RoleAdmin,
		DisplayName:  "Site Admin",
		SocialJSON:   "{}",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := store.CreateUser(ctx, adminUser); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	cat := db.Term{
		ID:        db.NewID(),
		Taxonomy:  content.TaxonomyCategory,
		Slug:      "engineering",
		Name:      "Engineering",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.CreateTerm(ctx, cat); err != nil {
		t.Fatalf("CreateTerm: %v", err)
	}

	post := db.Content{
		ID:          db.NewID(),
		Type:        content.TypePost,
		Slug:        "hello-static",
		Title:       "Hello Static Export",
		Excerpt:     "Static export summary.",
		Status:      content.StatusPublished,
		AuthorID:    adminUser.ID,
		EditorMode:  content.EditorDocument,
		LayoutJSON:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Static body paragraph."}]}]}`,
		SEOJSON:     `{}`,
		PublishedAt: &now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := store.CreateContent(ctx, post, []string{cat.ID}); err != nil {
		t.Fatalf("CreateContent post: %v", err)
	}

	page := db.Content{
		ID:          db.NewID(),
		Type:        content.TypePage,
		Slug:        "about",
		Title:       "About ZeroBlocks",
		Status:      content.StatusPublished,
		AuthorID:    adminUser.ID,
		EditorMode:  content.EditorDocument,
		LayoutJSON:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"About page content."}]}]}`,
		SEOJSON:     `{}`,
		PublishedAt: &now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := store.CreateContent(ctx, page, nil); err != nil {
		t.Fatalf("CreateContent page: %v", err)
	}

	if err := store.UpsertRedirect(ctx, db.Redirect{
		ID:         db.NewID(),
		SourcePath: "/old-about",
		TargetURL:  "/about",
		StatusCode: 301,
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatalf("UpsertRedirect: %v", err)
	}

	storage, err := media.NewLocalStorage(filepath.Join(dataDir, "media"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16"/></svg>`)
	if err := storage.Put(ctx, "2026/12/logo.svg", bytes.NewReader(svgData), int64(len(svgData)), "image/svg+xml"); err != nil {
		t.Fatalf("storage.Put: %v", err)
	}
	if err := store.CreateMedia(ctx, db.Media{
		ID:            db.NewID(),
		Filename:      "logo.svg",
		StorageKey:    "2026/12/logo.svg",
		StorageDriver: "local",
		MimeType:      "image/svg+xml",
		SizeBytes:     int64(len(svgData)),
		VariantsJSON:  "{}",
		UploaderID:    adminUser.ID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("CreateMedia: %v", err)
	}

	settingsSvc, err := settings.NewService(store)
	if err != nil {
		t.Fatalf("settings.NewService: %v", err)
	}
	themeSvc, err := themes.NewService(themes.ServiceOptions{
		Store:     store,
		Settings:  settingsSvc,
		DefaultFS: defaultthemes.FS,
		ThemesDir: filepath.Join(dataDir, "themes"),
	})
	if err != nil {
		t.Fatalf("themes.NewService: %v", err)
	}

	summary, err := Export(ctx, Options{
		OutDir:   outDir,
		BaseURL:  "https://static.example.com",
		Store:    store,
		Settings: settingsSvc,
		Themes:   themeSvc,
		Storage:  storage,
	})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}

	if summary.Posts != 1 || summary.Pages != 2 || summary.Archives < 2 || summary.MediaFiles != 1 || summary.Redirects != 1 || summary.ThemeAssets == 0 {
		t.Fatalf("unexpected export summary: %+v", summary)
	}

	expectedFiles := []string{
		"index.html",
		"404.html",
		"blog/index.html",
		"blog/hello-static/index.html",
		"about/index.html",
		"category/engineering/index.html",
		"themes/" + summary.ActiveTheme + "/assets/theme.css",
		"media/2026/12/logo.svg",
		"sitemap.xml",
		"robots.txt",
		"rss.xml",
		"_redirects",
	}
	for _, rel := range expectedFiles {
		full := filepath.Join(outDir, filepath.FromSlash(rel))
		if _, err := os.Stat(full); err != nil {
			t.Errorf("expected exported file %s to exist: %v", rel, err)
		}
	}

	postHTML, err := os.ReadFile(filepath.Join(outDir, "blog", "hello-static", "index.html"))
	if err != nil {
		t.Fatalf("reading exported post HTML: %v", err)
	}
	if !strings.Contains(string(postHTML), "Hello Static Export") || !strings.Contains(string(postHTML), "Static body paragraph.") {
		t.Errorf("exported post HTML missing expected content")
	}

	sitemapBytes, err := os.ReadFile(filepath.Join(outDir, "sitemap.xml"))
	if err != nil {
		t.Fatalf("reading sitemap.xml: %v", err)
	}
	if !strings.Contains(string(sitemapBytes), "https://static.example.com/blog/hello-static") {
		t.Errorf("sitemap.xml missing exported post URL: %s", string(sitemapBytes))
	}
}
