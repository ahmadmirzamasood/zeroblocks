// Package exporter generates a static HTML/CSS/asset build of a ZeroBlocks site
// suitable for hosting on Cloudflare Pages, Netlify, GitHub Pages, or any static file server.
package exporter

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
)

// Options configures a static site export run.
type Options struct {
	OutDir   string
	BaseURL  string
	Store    db.Store
	Settings *settings.Service
	Themes   *themes.Service
	Storage  media.StorageProvider
}

// Summary reports counts of exported artifacts.
type Summary struct {
	OutDir      string
	ActiveTheme string
	Pages       int
	Posts       int
	Archives    int
	ThemeAssets int
	MediaFiles  int
	Redirects   int
	TotalFiles  int
	TotalBytes  int64
	Duration    time.Duration
}

type sitemapURLSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	LastBuild   string    `xml:"lastBuildDate"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

// Export renders all published pages, posts, archives, feeds, theme assets, media files,
// and redirect rules into opts.OutDir.
func Export(ctx context.Context, opts Options) (Summary, error) {
	start := time.Now()
	if opts.Store == nil {
		return Summary{}, errors.New("exporter requires a non-nil db.Store")
	}
	if opts.Themes == nil {
		return Summary{}, errors.New("exporter requires a non-nil themes.Service")
	}

	outDir := strings.TrimSpace(opts.OutDir)
	if outDir == "" {
		outDir = "./dist"
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return Summary{}, fmt.Errorf("resolving output directory: %w", err)
	}
	if err := os.MkdirAll(absOut, 0o750); err != nil {
		return Summary{}, fmt.Errorf("creating output directory %s: %w", absOut, err)
	}

	activeTheme, err := opts.Themes.ActiveTheme(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("resolving active theme: %w", err)
	}

	summary := Summary{
		OutDir:      absOut,
		ActiveTheme: activeTheme.Manifest.Slug,
	}

	writeStatic := func(relSlash string, data []byte) error {
		target, err := safeJoin(absOut, relSlash)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return fmt.Errorf("creating directory for %s: %w", relSlash, err)
		}
		// #nosec G306 -- static exported web assets are intended to be readable by static web servers.
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", relSlash, err)
		}
		summary.TotalFiles++
		summary.TotalBytes += int64(len(data))
		return nil
	}

	// 1. Render homepage and blog archive.
	homeRes, err := opts.Themes.RenderPublicPath(ctx, "/")
	if err != nil {
		return Summary{}, fmt.Errorf("rendering homepage: %w", err)
	}
	if err := writeStatic("index.html", homeRes.HTML); err != nil {
		return Summary{}, err
	}
	summary.Pages++

	// exportArchive renders an archive and all of its follow-up pages.
	exportArchive := func(base string) error {
		for page := 1; ; page++ {
			urlPath := themes.ArchivePagePath(base, page)
			res, err := opts.Themes.RenderPublicPath(ctx, urlPath)
			if err != nil {
				return fmt.Errorf("rendering archive %s: %w", urlPath, err)
			}
			if page > 1 && res.Status == http.StatusNotFound {
				return nil
			}
			if err := writeStatic(path.Join(urlPath[1:], "index.html"), res.HTML); err != nil {
				return err
			}
			summary.Archives++
		}
	}
	if err := exportArchive("/blog"); err != nil {
		return Summary{}, err
	}

	// 2. Render 404 page.
	notFoundRes, err := opts.Themes.RenderPublicPath(ctx, "/__zeroblocks_static_404__")
	if err != nil {
		return Summary{}, fmt.Errorf("rendering 404 page: %w", err)
	}
	if err := writeStatic("404.html", notFoundRes.HTML); err != nil {
		return Summary{}, err
	}

	// 3. Render all published posts and pages.
	published, err := opts.Store.ListPublishedContents(ctx, "", 10000)
	if err != nil {
		return Summary{}, fmt.Errorf("listing published contents: %w", err)
	}
	links := permalink.Load(ctx, opts.Store)
	publishedPosts := make([]db.Content, 0)
	for _, item := range published {
		slug := strings.Trim(strings.TrimSpace(item.Slug), "/")
		if slug == "" || strings.Contains(slug, "..") {
			continue
		}
		if item.Type == content.TypePost {
			publishedPosts = append(publishedPosts, item)
			res, err := opts.Themes.RenderPublicPath(ctx, links.Path(item))
			if err != nil {
				return Summary{}, fmt.Errorf("rendering post %q: %w", slug, err)
			}
			if err := writeStatic(path.Join(links.Path(item)[1:], "index.html"), res.HTML); err != nil {
				return Summary{}, err
			}
			summary.Posts++
		} else {
			res, err := opts.Themes.RenderPublicPath(ctx, links.Path(item))
			if err != nil {
				return Summary{}, fmt.Errorf("rendering page %q: %w", slug, err)
			}
			if err := writeStatic(path.Join(links.Path(item)[1:], "index.html"), res.HTML); err != nil {
				return Summary{}, err
			}
			summary.Pages++
		}
	}

	// 4. Render category and tag archive pages.
	for _, taxonomy := range []string{content.TaxonomyCategory, content.TaxonomyTag} {
		terms, err := opts.Store.ListTerms(ctx, taxonomy)
		if err != nil {
			return Summary{}, fmt.Errorf("listing %s terms: %w", taxonomy, err)
		}
		for _, term := range terms {
			slug := strings.Trim(strings.TrimSpace(term.Slug), "/")
			if slug == "" || strings.Contains(slug, "..") {
				continue
			}
			if err := exportArchive("/" + taxonomy + "/" + slug); err != nil {
				return Summary{}, err
			}
		}
	}

	// 5. Export active theme assets (assets/** and screenshot.png).
	if activeTheme.FS != nil {
		themePrefix := path.Join("themes", activeTheme.Manifest.Slug)
		err := fs.WalkDir(activeTheme.FS, ".", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			clean := path.Clean(p)
			if !strings.HasPrefix(clean, "assets/") && clean != "screenshot.png" {
				return nil
			}
			data, readErr := fs.ReadFile(activeTheme.FS, clean)
			if readErr != nil {
				return fmt.Errorf("reading theme asset %s: %w", clean, readErr)
			}
			if err := writeStatic(path.Join(themePrefix, clean), data); err != nil {
				return err
			}
			summary.ThemeAssets++
			return nil
		})
		if err != nil {
			return Summary{}, fmt.Errorf("exporting theme assets: %w", err)
		}
	}

	// 6. Export media originals and variants from StorageProvider.
	if opts.Storage != nil {
		mediaCount, err := exportMedia(ctx, opts.Store, opts.Storage, writeStatic)
		if err != nil {
			return Summary{}, err
		}
		summary.MediaFiles = mediaCount
	}

	// 7. Generate sitemap.xml, robots.txt, and rss.xml.
	siteTitle, siteTagline, baseURL, allowIndex := resolveSiteMeta(ctx, opts.Settings, opts.BaseURL)
	if err := exportFeeds(writeStatic, siteTitle, siteTagline, baseURL, allowIndex, links, published, publishedPosts); err != nil {
		return Summary{}, err
	}

	// 8. Export _redirects file if redirects exist.
	redirects, err := opts.Store.ListRedirects(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("listing redirects: %w", err)
	}
	taken := make(map[string]bool, len(published))
	for _, item := range published {
		taken[links.Path(item)] = true
	}
	for _, item := range published {
		for _, old := range links.OldPaths(item) {
			if !taken[old] {
				taken[old] = true
				redirects = append(redirects, db.Redirect{SourcePath: old, TargetURL: links.Path(item), StatusCode: http.StatusMovedPermanently})
			}
		}
	}
	if len(redirects) > 0 {
		var buf strings.Builder
		for _, r := range redirects {
			src := strings.TrimSpace(r.SourcePath)
			dst := strings.TrimSpace(r.TargetURL)
			if src == "" || dst == "" {
				continue
			}
			code := r.StatusCode
			if code < 300 || code >= 400 {
				code = 301
			}
			fmt.Fprintf(&buf, "%s %s %d\n", src, dst, code)
			summary.Redirects++
		}
		if summary.Redirects > 0 {
			if err := writeStatic("_redirects", []byte(buf.String())); err != nil {
				return Summary{}, err
			}
		}
	}

	summary.Duration = time.Since(start)
	return summary, nil
}

func exportMedia(
	ctx context.Context,
	store db.Store,
	storage media.StorageProvider,
	writeStatic func(relSlash string, data []byte) error,
) (int, error) {
	const pageSize = 200
	offset := 0
	seen := make(map[string]bool)
	count := 0

	copyKey := func(rawKey string) error {
		key, err := media.ValidateStorageKey(rawKey)
		if err != nil || seen[key] {
			return nil
		}
		seen[key] = true

		rc, _, err := storage.Get(ctx, key)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("reading media key %q: %w", key, err)
		}
		data, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			return fmt.Errorf("streaming media key %q: %w", key, readErr)
		}
		if err := writeStatic(path.Join("media", key), data); err != nil {
			return err
		}
		count++
		return nil
	}

	for {
		items, total, err := store.ListMedia(ctx, db.MediaFilter{
			Limit:  pageSize,
			Offset: offset,
		})
		if err != nil {
			return 0, fmt.Errorf("listing media for export: %w", err)
		}
		for _, item := range items {
			if err := copyKey(item.StorageKey); err != nil {
				return 0, err
			}
			if item.VariantsJSON != "" {
				var variants map[string]media.VariantView
				if err := json.Unmarshal([]byte(item.VariantsJSON), &variants); err == nil {
					for _, v := range variants {
						if v.StorageKey != "" {
							if err := copyKey(v.StorageKey); err != nil {
								return 0, err
							}
						}
					}
				}
			}
		}
		offset += len(items)
		if len(items) == 0 || offset >= total {
			break
		}
	}

	return count, nil
}

func resolveSiteMeta(ctx context.Context, settingsSvc *settings.Service, overrideBaseURL string) (title, tagline, baseURL string, allowIndex bool) {
	title = "ZeroBlocks"
	tagline = "Single-binary Go CMS"
	allowIndex = true

	if settingsSvc != nil {
		if info, err := settingsSvc.GetPublicSiteInfo(ctx); err == nil {
			if info.SiteTitle != "" {
				title = info.SiteTitle
			}
			tagline = info.SiteTagline
			baseURL = strings.TrimRight(strings.TrimSpace(info.SiteURL), "/")
		}
		allowIndex = settingsSvc.IsSearchIndexPublic(ctx)
	}
	if trimmed := strings.TrimRight(strings.TrimSpace(overrideBaseURL), "/"); trimmed != "" {
		baseURL = trimmed
	}
	if baseURL == "" {
		baseURL = "https://example.com"
	}
	return title, tagline, baseURL, allowIndex
}

func exportFeeds(
	writeStatic func(relSlash string, data []byte) error,
	siteTitle, siteTagline, baseURL string,
	allowIndex bool,
	links permalink.Set,
	published []db.Content,
	publishedPosts []db.Content,
) error {
	// sitemap.xml
	urlSet := sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs: []sitemapURL{
			{Loc: baseURL + "/"},
		},
	}
	for _, item := range published {
		var seo content.SEOConfig
		if item.SEOJSON != "" {
			_ = json.Unmarshal([]byte(item.SEOJSON), &seo)
		}
		if seo.NoIndex {
			continue
		}
		loc := baseURL + links.Path(item)
		urlSet.URLs = append(urlSet.URLs, sitemapURL{
			Loc:     loc,
			LastMod: item.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	var sitemapBuf bytes.Buffer
	sitemapBuf.WriteString(xml.Header)
	enc := xml.NewEncoder(&sitemapBuf)
	enc.Indent("", "  ")
	if err := enc.Encode(urlSet); err != nil {
		return fmt.Errorf("encoding sitemap.xml: %w", err)
	}
	if err := writeStatic("sitemap.xml", sitemapBuf.Bytes()); err != nil {
		return err
	}

	// robots.txt
	var robots string
	if !allowIndex {
		robots = "User-agent: *\nDisallow: /\n"
	} else {
		robots = fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /api/\n\nSitemap: %s/sitemap.xml\n", baseURL)
	}
	if err := writeStatic("robots.txt", []byte(robots)); err != nil {
		return err
	}

	// rss.xml
	rss := rssDocument{
		Version: "2.0",
		Channel: rssChannel{
			Title:       siteTitle,
			Link:        baseURL + "/",
			Description: siteTagline,
			LastBuild:   time.Now().UTC().Format(time.RFC1123Z),
		},
	}
	limit := len(publishedPosts)
	if limit > 50 {
		limit = 50
	}
	for _, post := range publishedPosts[:limit] {
		link := baseURL + links.Path(post)
		pubTime := post.UpdatedAt
		if post.PublishedAt != nil {
			pubTime = *post.PublishedAt
		}
		rss.Channel.Items = append(rss.Channel.Items, rssItem{
			Title:       post.Title,
			Link:        link,
			GUID:        link,
			PubDate:     pubTime.UTC().Format(time.RFC1123Z),
			Description: post.Excerpt,
		})
	}
	var rssBuf bytes.Buffer
	rssBuf.WriteString(xml.Header)
	rssEnc := xml.NewEncoder(&rssBuf)
	rssEnc.Indent("", "  ")
	if err := rssEnc.Encode(rss); err != nil {
		return fmt.Errorf("encoding rss.xml: %w", err)
	}
	return writeStatic("rss.xml", rssBuf.Bytes())
}

func safeJoin(baseAbs, relSlash string) (string, error) {
	cleaned := path.Clean("/" + relSlash)
	cleaned = strings.TrimPrefix(cleaned, "/")
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
		return "", fmt.Errorf("unsafe export path %q", relSlash)
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(cleaned))
	relCheck, err := filepath.Rel(baseAbs, target)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("export path %q escapes output directory", relSlash)
	}
	return target, nil
}
