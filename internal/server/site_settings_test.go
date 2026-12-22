package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

type siteClient struct {
	t       *testing.T
	h       http.Handler
	csrf    string
	cookies []*http.Cookie
}

func newSiteClient(t *testing.T) *siteClient {
	t.Helper()
	h := setupPhase3Server(t).Handler()
	csrf, cookies := completeAdminSetup(t, h)
	return &siteClient{t: t, h: h, csrf: csrf, cookies: cookies}
}

func (c *siteClient) api(method, path string, body any) map[string]any {
	c.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.CSRFHeaderName, c.csrf)
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		c.t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func (c *siteClient) get(path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func (c *siteClient) publish(kind, slug, publishedAt string) map[string]any {
	c.t.Helper()
	return c.api(http.MethodPost, "/api/contents", map[string]any{
		"type": kind, "slug": slug, "title": "Title " + slug, "status": "published",
		"published_at": publishedAt, "layout": map[string]any{"type": "doc", "content": []any{}},
	})["item"].(map[string]any)
}

func (c *siteClient) wantStatus(path string, want int) *httptest.ResponseRecorder {
	c.t.Helper()
	rec := c.get(path)
	if rec.Code != want {
		c.t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
	}
	return rec
}

func (c *siteClient) wantRedirect(from, to string) {
	c.t.Helper()
	rec := c.get(from)
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != to {
		c.t.Errorf("GET %s = %d -> %q, want 301 -> %q", from, rec.Code, rec.Header().Get("Location"), to)
	}
}

func TestPermalinkPatternsApplied(t *testing.T) {
	c := newSiteClient(t)
	c.publish("post", "hello", "2025-03-04T10:00:00Z")
	c.publish("page", "about", "2025-03-04T10:00:00Z")
	c.wantStatus("/blog/hello", http.StatusOK)

	c.api(http.MethodPut, "/api/admin/settings/permalinks", map[string]any{
		"post_pattern": "/:year/:month/:slug", "page_pattern": "/p/:slug",
	})
	c.wantStatus("/2025/03/hello", http.StatusOK)
	c.wantStatus("/2024/03/hello", http.StatusNotFound)
	c.wantStatus("/p/about", http.StatusOK)
	c.wantRedirect("/blog/hello", "/2025/03/hello")
	c.wantRedirect("/about", "/p/about")

	for _, p := range []string{"/blog", "/rss.xml", "/sitemap.xml"} {
		body := c.wantStatus(p, http.StatusOK).Body.String()
		if !strings.Contains(body, "/2025/03/hello") || strings.Contains(body, "/blog/hello") {
			t.Errorf("%s does not use the new post URL", p)
		}
	}
	item := c.api(http.MethodGet, "/api/contents?type=post", nil)["items"].([]any)[0].(map[string]any)
	if item["path"] != "/2025/03/hello" {
		t.Errorf("API path = %v", item["path"])
	}

	// A second change must keep the first custom URL working too.
	c.api(http.MethodPut, "/api/admin/settings/permalinks", map[string]any{"post_pattern": "/:slug"})
	c.wantStatus("/hello", http.StatusOK)
	c.wantRedirect("/2025/03/hello", "/hello")
	c.wantRedirect("/blog/hello", "/hello")
	c.wantStatus("/blog/missing", http.StatusNotFound)
}

func TestPostsPerPagePaginatesArchives(t *testing.T) {
	c := newSiteClient(t)
	for i := 1; i <= 5; i++ {
		c.publish("post", fmt.Sprintf("post-%d", i), fmt.Sprintf("2025-01-0%dT00:00:00Z", i))
	}
	c.api(http.MethodPut, "/api/admin/settings/reading", map[string]any{"posts_per_page": 2})

	first := c.wantStatus("/blog", http.StatusOK).Body.String()
	if !strings.Contains(first, "/blog/post-5") || !strings.Contains(first, "/blog/post-4") || strings.Contains(first, "/blog/post-3") {
		t.Error("page 1 should list exactly posts 5 and 4")
	}
	if !strings.Contains(first, `href="/blog/page/2"`) {
		t.Error("page 1 should link to page 2")
	}
	last := c.wantStatus("/blog/page/3", http.StatusOK).Body.String()
	if !strings.Contains(last, "/blog/post-1") || strings.Contains(last, "/blog/page/4") {
		t.Error("page 3 should list post 1 and have no next link")
	}
	if !strings.Contains(last, `href="/blog/page/2"`) {
		t.Error("page 3 should link back to page 2")
	}
	c.wantStatus("/blog/page/4", http.StatusNotFound)
	c.wantStatus("/blog/page/0", http.StatusNotFound)
	c.wantRedirect("/blog/page/1", "/blog")
}

func TestStaticHomepage(t *testing.T) {
	c := newSiteClient(t)
	page := c.publish("page", "welcome", "2025-01-01T00:00:00Z")
	id := page["id"].(string)
	c.api(http.MethodPut, "/api/admin/settings/reading", map[string]any{
		"homepage_mode": "static_page", "homepage_page_id": id,
	})
	if body := c.wantStatus("/", http.StatusOK).Body.String(); !strings.Contains(body, "Title welcome") {
		t.Error("homepage should render the chosen page")
	}
	// An unpublished homepage must fall back to the theme homepage, not 404 the site root.
	c.api(http.MethodPut, "/api/contents/"+id, map[string]any{"status": "draft"})
	if body := c.wantStatus("/", http.StatusOK).Body.String(); strings.Contains(body, "Title welcome") {
		t.Error("draft page must not be shown as the homepage")
	}
}

// An imported redirect from the old WordPress address must not loop once the permalink pattern
// makes that same address the current one.
func TestImportedRedirectDoesNotLoopWithMatchingPermalink(t *testing.T) {
	srv, csrf, cookies := setupImporterServer(t)
	c := &siteClient{t: t, h: srv.Handler(), csrf: csrf, cookies: cookies}
	c.publish("post", "hello", "2025-03-04T10:00:00Z")
	if err := srv.TestStore().UpsertRedirect(t.Context(), db.Redirect{
		ID: db.NewID(), SourcePath: "/2025/03/hello", TargetURL: "/blog/hello", StatusCode: http.StatusMovedPermanently,
	}); err != nil {
		t.Fatal(err)
	}
	c.wantRedirect("/2025/03/hello", "/blog/hello")

	c.api(http.MethodPut, "/api/admin/settings/permalinks", map[string]any{"post_pattern": "/:year/:month/:slug"})
	c.wantStatus("/2025/03/hello", http.StatusOK)
	c.wantRedirect("/blog/hello", "/2025/03/hello")
}

func TestSharedPatternKeepsPostsAndPagesReachable(t *testing.T) {
	c := newSiteClient(t)
	c.publish("page", "about", "2025-01-01T00:00:00Z")
	c.api(http.MethodPut, "/api/admin/settings/permalinks", map[string]any{"post_pattern": "/:slug"})

	slugFor := func(title string) any {
		return c.api(http.MethodPost, "/api/contents", map[string]any{
			"type": "post", "title": title, "status": "published", "layout": map[string]any{"type": "doc"},
		})["item"].(map[string]any)["slug"]
	}
	if got := slugFor("About"); got != "about-2" {
		t.Errorf("slug colliding with a page = %v, want about-2", got)
	}
	if got := slugFor("Login"); got != "login-2" {
		t.Errorf("slug colliding with a built-in route = %v, want login-2", got)
	}
}
