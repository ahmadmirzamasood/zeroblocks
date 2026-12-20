package themes_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	defaultthemes "github.com/ahmadmirzamasood/zeroblocks/themes"
)

func newTestThemeService(t *testing.T) (*themes.Service, db.Store, string) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	store := db.NewStore(database)
	settingsSvc, err := settings.NewService(store)
	if err != nil {
		t.Fatalf("settings.NewService: %v", err)
	}
	themesDir := filepath.Join(dir, "themes")
	svc, err := themes.NewService(themes.ServiceOptions{
		Store:     store,
		Settings:  settingsSvc,
		DefaultFS: defaultthemes.FS,
		ThemesDir: themesDir,
	})
	if err != nil {
		t.Fatalf("themes.NewService: %v", err)
	}
	return svc, store, themesDir
}

func adminPrincipal() *auth.Principal {
	return &auth.Principal{
		User: auth.UserView{
			ID:       db.NewID(),
			Username: "admin",
			Role:     auth.RoleAdmin,
		},
	}
}

func buildZipBytes(t *testing.T, entries []struct {
	name    string
	content []byte
	mode    os.FileMode
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: zip.Deflate,
		}
		if e.mode != 0 {
			hdr.SetMode(e.mode)
		}
		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("zip.CreateHeader(%s): %v", e.name, err)
		}
		if _, err := fw.Write(e.content); err != nil {
			t.Fatalf("zip.Write(%s): %v", e.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	return buf.Bytes()
}

func TestDefaultThemesDiscoveryAndCustomBlocks(t *testing.T) {
	svc, _, _ := newTestThemeService(t)
	ctx := context.Background()

	list := svc.ListThemes(ctx)
	if len(list) != 3 {
		t.Fatalf("expected 3 default themes, got %d", len(list))
	}

	expected := map[string]string{
		"journal": "editorial_hero",
		"foundry": "feature_grid",
		"frame":   "gallery_showcase",
	}
	for slug, customBlock := range expected {
		tv, err := svc.GetTheme(ctx, slug)
		if err != nil {
			t.Fatalf("GetTheme(%s): %v", slug, err)
		}
		if tv.ScreenshotURL == "" {
			t.Errorf("theme %s missing screenshot URL", slug)
		}
		if _, _, err := svc.ReadThemeAsset(slug, "screenshot.png"); err != nil {
			t.Errorf("ReadThemeAsset(%s, screenshot.png): %v", slug, err)
		}
		if _, _, err := svc.ReadThemeAsset(slug, "assets/theme.css"); err != nil {
			t.Errorf("ReadThemeAsset(%s, assets/theme.css): %v", slug, err)
		}

		foundBlock := false
		for _, b := range tv.Blocks {
			if b.Name == customBlock {
				foundBlock = true
				break
			}
		}
		if !foundBlock {
			t.Errorf("theme %s missing custom block %q", slug, customBlock)
		}
	}
}

func TestManifestValidation(t *testing.T) {
	cases := []struct {
		name     string
		manifest themes.ThemeManifest
		wantErr  bool
	}{
		{
			name: "valid manifest",
			manifest: themes.ThemeManifest{
				Slug:        "custom-editorial",
				Name:        "Custom Editorial",
				Version:     "1.0.0",
				Tokens:      map[string]string{"--color-primary": "#112233"},
				Stylesheets: []string{"assets/theme.css"},
			},
			wantErr: false,
		},
		{
			name: "invalid traversal slug",
			manifest: themes.ThemeManifest{
				Slug:    "../evil",
				Name:    "Evil",
				Version: "1.0.0",
			},
			wantErr: true,
		},
		{
			name: "missing name",
			manifest: themes.ThemeManifest{
				Slug:    "noname",
				Version: "1.0.0",
			},
			wantErr: true,
		},
		{
			name: "css injection in token value",
			manifest: themes.ThemeManifest{
				Slug:    "css-inject",
				Name:    "Inject",
				Version: "1.0.0",
				Tokens:  map[string]string{"--color-primary": "#fff;}</style><script>alert(1)</script>"},
			},
			wantErr: true,
		},
		{
			name: "invalid token key without double dash",
			manifest: themes.ThemeManifest{
				Slug:    "bad-key",
				Name:    "Bad Key",
				Version: "1.0.0",
				Tokens:  map[string]string{"color-primary": "#000"},
			},
			wantErr: true,
		},
		{
			name: "stylesheet path traversal",
			manifest: themes.ThemeManifest{
				Slug:        "bad-sheet",
				Name:        "Bad Sheet",
				Version:     "1.0.0",
				Stylesheets: []string{"assets/../../etc/passwd"},
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := themes.ValidateManifest(tc.manifest)
			if tc.wantErr && err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected validation error for %s: %v", tc.name, err)
			}
		})
	}
}

func TestSSRRendererXSSAutoEscaping(t *testing.T) {
	svc, store, _ := newTestThemeService(t)
	ctx := context.Background()
	admin := adminPrincipal()

	// 1. Visual block with XSS payload in props.
	xssPayload := `<script>alert("xss")</script>`
	_, err := svc.UpsertTemplate(ctx, admin, "journal", themes.SlotHome, themes.UpsertTemplateInput{
		Name: "Home XSS Test",
		Layout: json.RawMessage(`{
			"version": 1,
			"editor": "visual",
			"content": [
				{
					"type": "hero",
					"props": {
						"heading": "<script>alert(\"xss\")</script>",
						"subheading": "<img src=x onerror=alert(1)>",
						"cta_label": "Click",
						"cta_url": "javascript:alert(1)"
					}
				}
			]
		}`),
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("UpsertTemplate: %v", err)
	}

	res, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath(/): %v", err)
	}
	html := string(res.HTML)
	if strings.Contains(html, xssPayload) {
		t.Fatalf("unescaped <script> tag found in rendered HTML:\n%s", html)
	}
	if strings.Contains(html, "javascript:alert") {
		t.Fatalf("unsafe javascript: URL was not sanitized:\n%s", html)
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Fatalf("expected auto-escaped script entity in HTML")
	}

	// 2. Tiptap document post with XSS text and javascript: link.
	now := time.Now().UTC()
	err = store.CreateContent(ctx, db.Content{
		ID:          db.NewID(),
		Type:        content.TypePost,
		Slug:        "xss-post",
		Title:       `<b>Title</b><script>evil()</script>`,
		Excerpt:     "Excerpt",
		Status:      content.StatusPublished,
		AuthorID:    admin.User.ID,
		EditorMode:  content.EditorDocument,
		LayoutJSON:  `{"version":1,"editor":"document","doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<script>docXSS()</script>","marks":[{"type":"link","attrs":{"href":"javascript:evil()"}}]}]}]}}`,
		PublishedAt: &now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil)
	if err != nil {
		t.Fatalf("CreateContent: %v", err)
	}

	postRes, err := svc.RenderPublicPath(ctx, "/blog/xss-post")
	if err != nil {
		t.Fatalf("RenderPublicPath(/blog/xss-post): %v", err)
	}
	postHTML := string(postRes.HTML)
	if strings.Contains(postHTML, "<script>evil()") || strings.Contains(postHTML, "<script>docXSS()") {
		t.Fatalf("unescaped script in rendered post:\n%s", postHTML)
	}
	if strings.Contains(postHTML, "javascript:evil()") {
		t.Fatalf("unsafe javascript: href in rendered Tiptap doc:\n%s", postHTML)
	}
}

func TestZipSlipAndDecompressionBombRejection(t *testing.T) {
	svc, _, themesDir := newTestThemeService(t)
	ctx := context.Background()
	admin := adminPrincipal()

	validManifest := []byte(`{"slug":"sneaky","name":"Sneaky","version":"1.0.0","tokens":{}}`)

	t.Run("rejects parent traversal path", func(t *testing.T) {
		z := buildZipBytes(t, []struct {
			name    string
			content []byte
			mode    os.FileMode
		}{
			{name: "theme.json", content: validManifest},
			{name: "../../escaped.txt", content: []byte("pwned")},
		})
		_, err := svc.ImportThemeZip(ctx, admin, bytes.NewReader(z), int64(len(z)), "127.0.0.1")
		if !errors.Is(err, themes.ErrZipSlip) {
			t.Fatalf("expected ErrZipSlip, got %v", err)
		}
		// Verify zero files written to themesDir.
		entries, _ := os.ReadDir(themesDir)
		if len(entries) != 0 {
			t.Fatalf("expected zero files in themesDir after zip-slip rejection, found %d", len(entries))
		}
	})

	t.Run("rejects absolute path", func(t *testing.T) {
		z := buildZipBytes(t, []struct {
			name    string
			content []byte
			mode    os.FileMode
		}{
			{name: "theme.json", content: validManifest},
			{name: "/etc/passwd", content: []byte("root:x:0:0")},
		})
		_, err := svc.ImportThemeZip(ctx, admin, bytes.NewReader(z), int64(len(z)), "127.0.0.1")
		if !errors.Is(err, themes.ErrZipSlip) {
			t.Fatalf("expected ErrZipSlip for absolute path, got %v", err)
		}
	})

	t.Run("rejects symlink entry", func(t *testing.T) {
		z := buildZipBytes(t, []struct {
			name    string
			content []byte
			mode    os.FileMode
		}{
			{name: "theme.json", content: validManifest},
			{name: "assets/link.css", content: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777},
		})
		_, err := svc.ImportThemeZip(ctx, admin, bytes.NewReader(z), int64(len(z)), "127.0.0.1")
		if !errors.Is(err, themes.ErrZipSlip) {
			t.Fatalf("expected ErrZipSlip for symlink, got %v", err)
		}
	})

	t.Run("rejects file count bomb", func(t *testing.T) {
		entries := make([]struct {
			name    string
			content []byte
			mode    os.FileMode
		}, 0, themes.MaxZipFiles+5)
		entries = append(entries, struct {
			name    string
			content []byte
			mode    os.FileMode
		}{name: "theme.json", content: validManifest})
		for i := 0; i < themes.MaxZipFiles+2; i++ {
			entries = append(entries, struct {
				name    string
				content []byte
				mode    os.FileMode
			}{name: "assets/f" + string(rune('a'+i%26)) + "_" + db.NewID() + ".txt", content: []byte("x")})
		}
		z := buildZipBytes(t, entries)
		_, err := svc.ImportThemeZip(ctx, admin, bytes.NewReader(z), int64(len(z)), "127.0.0.1")
		if !errors.Is(err, themes.ErrDecompressionBomb) {
			t.Fatalf("expected ErrDecompressionBomb, got %v", err)
		}
	})
}

func TestThemeZipExportImportRoundTripAndCacheInvalidation(t *testing.T) {
	svc, _, _ := newTestThemeService(t)
	ctx := context.Background()
	admin := adminPrincipal()

	// 1. Export journal theme to zip, re-import under a custom slug.
	var exported bytes.Buffer
	if err := svc.ExportThemeZip(ctx, admin, "journal", &exported); err != nil {
		t.Fatalf("ExportThemeZip: %v", err)
	}
	if exported.Len() == 0 {
		t.Fatalf("exported zip is empty")
	}

	// Build a valid custom theme zip with a custom block.
	customZip := buildZipBytes(t, []struct {
		name    string
		content []byte
		mode    os.FileMode
	}{
		{
			name:    "acme-theme/theme.json",
			content: []byte(`{"slug":"acme-theme","name":"Acme Theme","version":"1.2.0","author":"Acme","stylesheets":["assets/theme.css"],"tokens":{"--color-primary":"#123456"}}`),
		},
		{
			name:    "acme-theme/assets/theme.css",
			content: []byte(`body { color: var(--color-primary); }`),
		},
		{
			name:    "acme-theme/blocks/promo/block.json",
			content: []byte(`{"name":"promo","label":"Promo Box","category":"layout","fields":[{"name":"title","label":"Title","type":"text","default":"Hello"}]}`),
		},
		{
			name:    "acme-theme/blocks/promo/render.html",
			content: []byte(`<section class="acme-promo"><h2>{{propStr .Props "title" "Promo"}}</h2></section>`),
		},
	})

	imported, err := svc.ImportThemeZip(ctx, admin, bytes.NewReader(customZip), int64(len(customZip)), "127.0.0.1")
	if err != nil {
		t.Fatalf("ImportThemeZip(valid): %v", err)
	}
	if imported.Slug != "acme-theme" || imported.Source != "disk" {
		t.Fatalf("unexpected imported theme: %+v", imported)
	}

	// 2. Verify HTML caching (MISS -> HIT) and invalidation on theme activation & token update.
	res1, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath #1: %v", err)
	}
	if res1.CacheHit {
		t.Fatalf("first render should be CacheHit=false")
	}
	res2, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath #2: %v", err)
	}
	if !res2.CacheHit {
		t.Fatalf("second render should be CacheHit=true")
	}

	// Activating another theme invalidates cache.
	if _, err := svc.ActivateTheme(ctx, admin, "foundry", "127.0.0.1"); err != nil {
		t.Fatalf("ActivateTheme(foundry): %v", err)
	}
	res3, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath #3: %v", err)
	}
	if res3.CacheHit {
		t.Fatalf("render after ActivateTheme should be CacheHit=false")
	}
	if !strings.Contains(string(res3.HTML), "zb-theme-foundry") {
		t.Fatalf("expected rendered page to use foundry theme")
	}

	// Updating design tokens invalidates cache and injects updated CSS variable.
	if _, err := svc.UpdateTokens(ctx, admin, "foundry", map[string]string{"--color-primary": "#ff00aa"}, "127.0.0.1"); err != nil {
		t.Fatalf("UpdateTokens: %v", err)
	}
	res4, err := svc.RenderPublicPath(ctx, "/")
	if err != nil {
		t.Fatalf("RenderPublicPath #4: %v", err)
	}
	if res4.CacheHit {
		t.Fatalf("render after UpdateTokens should be CacheHit=false")
	}
	if !strings.Contains(string(res4.HTML), "--color-primary: #ff00aa;") {
		t.Fatalf("expected updated CSS token in rendered HTML")
	}
}
