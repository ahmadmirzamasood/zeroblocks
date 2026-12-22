package server

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
)

const feedCacheTTL = 5 * time.Minute

type cachedPayload struct {
	body        []byte
	contentType string
	expiresAt   time.Time
}

type feedCache struct {
	mu      sync.RWMutex
	entries map[string]cachedPayload
}

func newFeedCache() *feedCache {
	return &feedCache{
		entries: make(map[string]cachedPayload),
	}
}

func (c *feedCache) get(key string) (cachedPayload, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	p, ok := c.entries[key]
	if !ok || time.Now().UTC().After(p.expiresAt) {
		return cachedPayload{}, false
	}
	return p, true
}

func (c *feedCache) set(key string, body []byte, contentType string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = cachedPayload{
		body:        body,
		contentType: contentType,
		expiresAt:   time.Now().UTC().Add(feedCacheTTL),
	}
}

func (c *feedCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]cachedPayload)
}

// InvalidateFeedCache clears cached /sitemap.xml, /robots.txt, and /rss.xml payloads.
func (s *Server) InvalidateFeedCache() {
	if s.feeds != nil {
		s.feeds.invalidate()
	}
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

func (s *Server) resolveSiteMeta(r *http.Request) (title, tagline, baseURL string) {
	title = "ZeroBlocks"
	tagline = "Single-binary Go CMS"
	if s.settings != nil {
		if info, err := s.settings.GetPublicSiteInfo(r.Context()); err == nil {
			if info.SiteTitle != "" {
				title = info.SiteTitle
			}
			tagline = info.SiteTagline
			baseURL = strings.TrimRight(strings.TrimSpace(info.SiteURL), "/")
		}
	}
	if baseURL == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		host := r.Host
		if host == "" {
			host = "localhost:8080"
		}
		baseURL = scheme + "://" + host
	}
	return title, tagline, baseURL
}

func (s *Server) handleSitemapXML(w http.ResponseWriter, r *http.Request) {
	_, _, baseURL := s.resolveSiteMeta(r)
	cacheKey := "sitemap:" + baseURL
	if cached, ok := s.feeds.get(cacheKey); ok {
		w.Header().Set("Content-Type", cached.contentType)
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Cache", "HIT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cached.body)
		return
	}

	var items []db.Content
	if s.content != nil {
		var err error
		items, err = s.content.ListPublished(r.Context(), "", 5000)
		if err != nil {
			s.logger.Error("generating sitemap", "error", err)
			http.Error(w, "failed to build sitemap", http.StatusInternalServerError)
			return
		}
	}

	urlSet := sitemapURLSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs: []sitemapURL{
			{Loc: baseURL + "/"},
		},
	}

	var links permalink.Set
	if s.content != nil {
		links = s.content.Permalinks(r.Context())
	}
	for _, item := range items {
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

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(urlSet); err != nil {
		http.Error(w, "failed to encode sitemap", http.StatusInternalServerError)
		return
	}

	body := buf.Bytes()
	const ct = "application/xml; charset=utf-8"
	s.feeds.set(cacheKey, body, ct)

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) handleRobotsTXT(w http.ResponseWriter, r *http.Request) {
	_, _, baseURL := s.resolveSiteMeta(r)
	cacheKey := "robots:" + baseURL
	if cached, ok := s.feeds.get(cacheKey); ok {
		w.Header().Set("Content-Type", cached.contentType)
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Cache", "HIT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cached.body)
		return
	}

	allowIndex := true
	if s.settings != nil {
		allowIndex = s.settings.IsSearchIndexPublic(r.Context())
	}

	var body string
	if !allowIndex {
		body = "User-agent: *\nDisallow: /\n"
	} else {
		body = fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin/\nDisallow: /api/\n\nSitemap: %s/sitemap.xml\n", baseURL)
	}

	const ct = "text/plain; charset=utf-8"
	s.feeds.set(cacheKey, []byte(body), ct)

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- robots.txt is served as text/plain with X-Content-Type-Options: nosniff.
	_, _ = w.Write([]byte(body))
}

func (s *Server) handleRSSXML(w http.ResponseWriter, r *http.Request) {
	siteTitle, siteTagline, baseURL := s.resolveSiteMeta(r)
	cacheKey := "rss:" + baseURL
	if cached, ok := s.feeds.get(cacheKey); ok {
		w.Header().Set("Content-Type", cached.contentType)
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("X-Cache", "HIT")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cached.body)
		return
	}

	var posts []db.Content
	if s.content != nil {
		var err error
		posts, err = s.content.ListPublished(r.Context(), content.TypePost, 50)
		if err != nil {
			s.logger.Error("generating rss feed", "error", err)
			http.Error(w, "failed to build rss feed", http.StatusInternalServerError)
			return
		}
	}

	rss := rssDocument{
		Version: "2.0",
		Channel: rssChannel{
			Title:       siteTitle,
			Link:        baseURL + "/",
			Description: siteTagline,
			LastBuild:   time.Now().UTC().Format(time.RFC1123Z),
		},
	}

	var links permalink.Set
	if s.content != nil {
		links = s.content.Permalinks(r.Context())
	}
	for _, post := range posts {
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

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(rss); err != nil {
		http.Error(w, "failed to encode rss feed", http.StatusInternalServerError)
		return
	}

	body := buf.Bytes()
	const ct = "application/rss+xml; charset=utf-8"
	s.feeds.set(cacheKey, body, ct)

	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
