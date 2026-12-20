package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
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
	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
)

func setupImporterTestEnv(t *testing.T, httpClient *http.Client) (*Service, db.Store, *auth.Principal) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	store := db.NewStore(database)
	now := time.Now().UTC()
	adminUser := db.User{
		ID:           db.NewID(),
		Username:     "admin",
		Email:        "admin@zeroblocks.test",
		PasswordHash: "hash",
		Role:         string(auth.RoleAdmin),
		DisplayName:  "Admin",
		SocialJSON:   "{}",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := store.CreateUser(context.Background(), adminUser); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	storage, err := media.NewLocalStorage(filepath.Join(dir, "media"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	mediaSvc, err := media.NewService(media.ServiceOptions{
		Store:   store,
		Storage: storage,
	})
	if err != nil {
		t.Fatalf("media.NewService: %v", err)
	}

	svc, err := NewService(ServiceOptions{
		Store:      store,
		Media:      mediaSvc,
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("importer.NewService: %v", err)
	}

	actor := &auth.Principal{
		User: auth.UserView{
			ID:          adminUser.ID,
			Username:    adminUser.Username,
			Email:       adminUser.Email,
			Role:        auth.RoleAdmin,
			DisplayName: adminUser.DisplayName,
		},
	}
	return svc, store, actor
}

func makeSamplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDryRunPreviewDoesNotWriteDB(t *testing.T) {
	svc, store, actor := setupImporterTestEnv(t, nil)

	f, err := os.Open(filepath.Join("testdata", "sample_export.xml"))
	if err != nil {
		t.Fatalf("opening fixture: %v", err)
	}
	defer func() { _ = f.Close() }()

	preview, err := svc.PreviewXML(context.Background(), actor, f)
	if err != nil {
		t.Fatalf("PreviewXML: %v", err)
	}

	if preview.SiteTitle != "Legacy Press Blog" {
		t.Errorf("SiteTitle = %q, want Legacy Press Blog", preview.SiteTitle)
	}
	if preview.Counts.Posts != 1 {
		t.Errorf("Posts = %d, want 1", preview.Counts.Posts)
	}
	if preview.Counts.Pages != 1 {
		t.Errorf("Pages = %d, want 1", preview.Counts.Pages)
	}
	if preview.Counts.Drafts != 1 {
		t.Errorf("Drafts = %d, want 1", preview.Counts.Drafts)
	}
	if preview.Counts.Categories != 2 {
		t.Errorf("Categories = %d, want 2", preview.Counts.Categories)
	}
	if preview.Counts.Tags != 2 {
		t.Errorf("Tags = %d, want 2", preview.Counts.Tags)
	}
	if preview.Counts.Authors != 2 {
		t.Errorf("Authors = %d, want 2", preview.Counts.Authors)
	}
	if preview.Counts.Comments != 2 {
		t.Errorf("Comments = %d, want 2", preview.Counts.Comments)
	}
	if preview.Counts.Menus != 1 || preview.Counts.MenuItems != 2 {
		t.Errorf("Menus=%d MenuItems=%d, want 1 and 2", preview.Counts.Menus, preview.Counts.MenuItems)
	}
	if preview.Counts.MediaURLs != 3 {
		t.Errorf("MediaURLs = %d, want 3 (1 public + 2 SSRF URLs)", preview.Counts.MediaURLs)
	}
	if len(preview.ShortcodesDetected) != 2 {
		t.Errorf("ShortcodesDetected = %d, want 2", len(preview.ShortcodesDetected))
	}

	// Verify DB remains untouched after dry-run.
	items, total, err := store.ListContents(context.Background(), db.ContentFilter{})
	if err != nil {
		t.Fatalf("ListContents: %v", err)
	}
	if total != 0 || len(items) != 0 {
		t.Errorf("expected 0 contents in DB after dry-run, got %d", total)
	}
}

func TestTransactionalImportSanitizationMediaSSRFAndRedirects(t *testing.T) {
	pngBytes := makeSamplePNG(t)
	safeClient := netutil.NewSafeHTTPClient(netutil.SafeClientOptions{Timeout: 2 * time.Second})

	// Intercept only the mock public CDN URL while routing everything else through the real SSRF-safe client.
	testClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "cdn.example.com" {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"image/png"}},
					Body:       io.NopCloser(bytes.NewReader(pngBytes)),
					Request:    req,
				}, nil
			}
			return safeClient.Do(req)
		}),
	}

	svc, store, actor := setupImporterTestEnv(t, testClient)

	f, err := os.Open(filepath.Join("testdata", "sample_export.xml"))
	if err != nil {
		t.Fatalf("opening fixture: %v", err)
	}
	defer func() { _ = f.Close() }()

	report, err := svc.ImportXML(context.Background(), actor, f, DefaultImportOptions(), "127.0.0.1")
	if err != nil {
		t.Fatalf("ImportXML: %v", err)
	}

	if report.Counts.Posts != 1 || report.Counts.Pages != 1 || report.Counts.Drafts != 1 {
		t.Fatalf("unexpected content counts: %+v", report.Counts)
	}
	if report.Counts.Categories != 2 || report.Counts.Tags != 2 {
		t.Fatalf("unexpected taxonomy counts: %+v", report.Counts)
	}
	if report.Counts.Authors != 2 {
		t.Fatalf("Authors = %d, want 2", report.Counts.Authors)
	}
	if report.Counts.Comments != 2 {
		t.Fatalf("Comments = %d, want 2", report.Counts.Comments)
	}
	if report.Counts.Menus != 1 {
		t.Fatalf("Menus = %d, want 1", report.Counts.Menus)
	}
	if report.Counts.MediaDownloaded != 1 {
		t.Fatalf("MediaDownloaded = %d, want 1", report.Counts.MediaDownloaded)
	}
	if report.Counts.MediaBlockedSSRF != 2 {
		t.Fatalf("MediaBlockedSSRF = %d, want 2 (127.0.0.1 and 169.254.169.254)", report.Counts.MediaBlockedSSRF)
	}
	if report.Counts.RedirectsCreated != 2 {
		t.Fatalf("RedirectsCreated = %d, want 2", report.Counts.RedirectsCreated)
	}
	if len(report.UnsupportedShortcodes) != 2 {
		t.Fatalf("UnsupportedShortcodes = %d, want 2", len(report.UnsupportedShortcodes))
	}

	// Verify hierarchical categories preserved (go-backend -> parent engineering).
	cats, err := store.ListTerms(context.Background(), content.TaxonomyCategory)
	if err != nil {
		t.Fatalf("ListTerms: %v", err)
	}
	catBySlug := map[string]db.Term{}
	for _, c := range cats {
		catBySlug[c.Slug] = c
	}
	if catBySlug["go-backend"].ParentID == "" || catBySlug["go-backend"].ParentID != catBySlug["engineering"].ID {
		t.Errorf("category hierarchy not preserved: go-backend parent_id=%q, engineering id=%q",
			catBySlug["go-backend"].ParentID, catBySlug["engineering"].ID)
	}

	// Verify post body sanitization, media URL rewrite, SEO metadata, and featured media ID.
	post, err := store.GetContentBySlug(context.Background(), content.TypePost, "building-zeroblocks")
	if err != nil {
		t.Fatalf("GetContentBySlug post: %v", err)
	}
	if strings.Contains(post.LayoutJSON, "<script>") || strings.Contains(post.LayoutJSON, "onerror") {
		t.Errorf("XSS payload leaked into LayoutJSON: %s", post.LayoutJSON)
	}
	if strings.Contains(post.LayoutJSON, "cdn.example.com") {
		t.Errorf("old media URL was not rewritten in LayoutJSON: %s", post.LayoutJSON)
	}
	if !strings.Contains(post.LayoutJSON, "/media/") {
		t.Errorf("expected rewritten /media/ URL in LayoutJSON: %s", post.LayoutJSON)
	}
	if post.FeaturedMediaID == "" {
		t.Errorf("expected FeaturedMediaID to be linked from _thumbnail_id")
	}
	var seo content.SEOConfig
	if err := json.Unmarshal([]byte(post.SEOJSON), &seo); err != nil {
		t.Fatalf("unmarshal SEOJSON: %v", err)
	}
	if seo.Title != "Building ZeroBlocks — Engineering Guide" {
		t.Errorf("SEO title = %q", seo.Title)
	}

	// Verify threaded comments & comment XSS sanitization.
	comments, err := store.ListCommentsByContent(context.Background(), post.ID)
	if err != nil {
		t.Fatalf("ListCommentsByContent: %v", err)
	}
	if len(comments) != 2 {
		t.Fatalf("comments count = %d, want 2", len(comments))
	}
	if strings.Contains(comments[0].Body, "<script>") {
		t.Errorf("XSS leaked into comment body: %q", comments[0].Body)
	}
	if comments[1].ParentID != comments[0].ID {
		t.Errorf("comment threading not preserved: reply parent_id=%q, root id=%q", comments[1].ParentID, comments[0].ID)
	}

	// Verify 301 redirect rules were created.
	redir, err := store.GetRedirectBySourcePath(context.Background(), "/2025/08/building-zeroblocks")
	if err != nil {
		t.Fatalf("GetRedirectBySourcePath post: %v", err)
	}
	if redir.TargetURL != "/blog/building-zeroblocks" || redir.StatusCode != 301 {
		t.Errorf("unexpected post redirect: %+v", redir)
	}

	pageRedir, err := store.GetRedirectBySourcePath(context.Background(), "/company/about-us")
	if err != nil {
		t.Fatalf("GetRedirectBySourcePath page: %v", err)
	}
	if pageRedir.TargetURL != "/about-us" || pageRedir.StatusCode != 301 {
		t.Errorf("unexpected page redirect: %+v", pageRedir)
	}

	// Verify nested menu reconstruction with rewritten object URL.
	menu, err := store.GetMenuByLocation(context.Background(), "primary")
	if err != nil {
		t.Fatalf("GetMenuByLocation: %v", err)
	}
	var menuItems []content.MenuItem
	if err := json.Unmarshal([]byte(menu.ItemsJSON), &menuItems); err != nil {
		t.Fatalf("unmarshal menu items: %v", err)
	}
	if len(menuItems) != 1 || len(menuItems[0].Children) != 1 || menuItems[0].Children[0].URL != "/about-us" {
		t.Errorf("unexpected reconstructed menu tree: %+v", menuItems)
	}
}

func TestMalformedXMLHandling(t *testing.T) {
	svc, _, actor := setupImporterTestEnv(t, nil)

	cases := []struct {
		name string
		xml  string
	}{
		{"empty", ""},
		{"not xml", "hello world not xml"},
		{"wrong root", "<html><body>not rss</body></html>"},
		{"truncated rss", `<?xml version="1.0"?><rss version="2.0"><channel><item><title>Broken`},
		{"unclosed tag", `<rss><channel><item><title>Bad</item></channel></rss>`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.PreviewXML(context.Background(), actor, strings.NewReader(tc.xml)); !errors.Is(err, ErrMalformedXML) {
				t.Errorf("PreviewXML(%s) err = %v, want ErrMalformedXML", tc.name, err)
			}
			if _, err := svc.ImportXML(context.Background(), actor, strings.NewReader(tc.xml), DefaultImportOptions(), "127.0.0.1"); !errors.Is(err, ErrMalformedXML) {
				t.Errorf("ImportXML(%s) err = %v, want ErrMalformedXML", tc.name, err)
			}
		})
	}
}
