package themes

import (
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// LoadedBlock holds a parsed block.json manifest and its compiled html/template.
type LoadedBlock struct {
	Manifest BlockManifest
	Template *htmltemplate.Template
	Source   string // "core" or "theme"
}

// Theme represents a fully loaded zero-build theme with its blocks and default slot templates.
type Theme struct {
	Manifest         ThemeManifest
	Source           string // "embedded" or "disk"
	DiskPath         string
	FS               fs.FS
	Blocks           map[string]*LoadedBlock
	DefaultTemplates map[string]json.RawMessage
}

// Registry discovers and caches themes from embedded defaults and disk directories.
type Registry struct {
	mu           sync.RWMutex
	defaultFS    fs.FS
	themesDir    string
	workspaceDir string
	themes       map[string]*Theme
	coreBlocks   map[string]*LoadedBlock
}

// NewRegistry constructs a theme Registry and performs initial discovery.
func NewRegistry(defaultFS fs.FS, themesDir, workspaceDir string) (*Registry, error) {
	core, err := buildCoreBlocks()
	if err != nil {
		return nil, fmt.Errorf("building core blocks: %w", err)
	}
	r := &Registry{
		defaultFS:    defaultFS,
		themesDir:    themesDir,
		workspaceDir: workspaceDir,
		themes:       make(map[string]*Theme),
		coreBlocks:   core,
	}
	if err := r.Reload(); err != nil {
		return nil, err
	}
	return r, nil
}

// Reload rescans embedded and disk theme sources.
func (r *Registry) Reload() error {
	loaded := make(map[string]*Theme)

	// 1. Load embedded default themes first.
	if r.defaultFS != nil {
		entries, err := fs.ReadDir(r.defaultFS, ".")
		if err != nil {
			return fmt.Errorf("reading embedded themes root: %w", err)
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			sub, err := fs.Sub(r.defaultFS, entry.Name())
			if err != nil {
				continue
			}
			t, err := loadThemeFromFS(sub, "embedded", "", r.coreBlocks)
			if err != nil {
				return fmt.Errorf("loading embedded theme %q: %w", entry.Name(), err)
			}
			loaded[t.Manifest.Slug] = t
		}
	}

	// 2. Load workspace themes/ directory if present (overrides embedded for local dev).
	if r.workspaceDir != "" {
		if err := r.loadDirInto(r.workspaceDir, "embedded", loaded); err != nil {
			return err
		}
	}

	// 3. Load user/imported themes from data-dir/themes (overrides embedded).
	if r.themesDir != "" {
		if err := r.loadDirInto(r.themesDir, "disk", loaded); err != nil {
			return err
		}
	}

	r.mu.Lock()
	r.themes = loaded
	r.mu.Unlock()
	return nil
}

func (r *Registry) loadDirInto(dir, source string, dest map[string]*Theme) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading themes directory %s: %w", dir, err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		themePath := filepath.Join(dir, entry.Name())
		// Skip directories without theme.json.
		if _, err := os.Stat(filepath.Join(themePath, "theme.json")); err != nil {
			continue
		}
		t, err := loadThemeFromFS(os.DirFS(themePath), source, themePath, r.coreBlocks)
		if err != nil {
			return fmt.Errorf("loading theme from %s: %w", themePath, err)
		}
		dest[t.Manifest.Slug] = t
	}
	return nil
}

// Get returns a theme by slug.
func (r *Registry) Get(slug string) (*Theme, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.themes[slug]
	return t, ok
}

// List returns all discovered themes sorted by slug.
func (r *Registry) List() []*Theme {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Theme, 0, len(r.themes))
	for _, t := range r.themes {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Manifest.Slug < out[j].Manifest.Slug
	})
	return out
}

// ThemesDir returns the writable directory where imported themes are stored.
func (r *Registry) ThemesDir() string {
	return r.themesDir
}

// loadThemeFromFS parses theme.json, templates/*.json, and blocks/<name>/block.json + render.html.
func loadThemeFromFS(themeFS fs.FS, source, diskPath string, coreBlocks map[string]*LoadedBlock) (*Theme, error) {
	rawManifest, err := fs.ReadFile(themeFS, "theme.json")
	if err != nil {
		return nil, fmt.Errorf("reading theme.json: %w", err)
	}
	var manifest ThemeManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return nil, fmt.Errorf("parsing theme.json: %w", err)
	}
	if err := ValidateManifest(manifest); err != nil {
		return nil, err
	}
	if manifest.Tokens == nil {
		manifest.Tokens = map[string]string{}
	}
	if manifest.Screenshot == "" {
		if _, err := fs.Stat(themeFS, "screenshot.png"); err == nil {
			manifest.Screenshot = "screenshot.png"
		}
	}

	// Copy core blocks as baseline, then overlay theme-defined custom blocks.
	blocks := make(map[string]*LoadedBlock, len(coreBlocks))
	for k, v := range coreBlocks {
		blocks[k] = v
	}

	if blockDirs, err := fs.ReadDir(themeFS, "blocks"); err == nil {
		for _, bd := range blockDirs {
			if !bd.IsDir() || strings.HasPrefix(bd.Name(), ".") {
				continue
			}
			bName := bd.Name()
			manifestBytes, err := fs.ReadFile(themeFS, path.Join("blocks", bName, "block.json"))
			if err != nil {
				return nil, fmt.Errorf("reading block %q manifest: %w", bName, err)
			}
			var bm BlockManifest
			if err := json.Unmarshal(manifestBytes, &bm); err != nil {
				return nil, fmt.Errorf("parsing block %q manifest: %w", bName, err)
			}
			if bm.Name == "" {
				bm.Name = bName
			}
			if err := ValidateBlockManifest(bm); err != nil {
				return nil, err
			}
			renderBytes, err := fs.ReadFile(themeFS, path.Join("blocks", bName, "render.html"))
			if err != nil {
				return nil, fmt.Errorf("reading block %q render.html: %w", bName, err)
			}
			tmpl, err := htmltemplate.New(bm.Name).Funcs(templateFuncMap()).Parse(string(renderBytes))
			if err != nil {
				return nil, fmt.Errorf("compiling block %q template: %w", bName, err)
			}
			blocks[bm.Name] = &LoadedBlock{
				Manifest: bm,
				Template: tmpl,
				Source:   "theme",
			}
		}
	}

	// Load default templates/*.json if present.
	defaultTemplates := make(map[string]json.RawMessage)
	if tplEntries, err := fs.ReadDir(themeFS, "templates"); err == nil {
		for _, te := range tplEntries {
			if te.IsDir() || !strings.HasSuffix(te.Name(), ".json") {
				continue
			}
			slot := strings.TrimSuffix(te.Name(), ".json")
			if !IsValidSlot(slot) {
				continue
			}
			raw, err := fs.ReadFile(themeFS, path.Join("templates", te.Name()))
			if err != nil {
				return nil, fmt.Errorf("reading template %s: %w", te.Name(), err)
			}
			if !json.Valid(raw) {
				return nil, fmt.Errorf("invalid JSON in template %s", te.Name())
			}
			defaultTemplates[slot] = json.RawMessage(raw)
		}
	}

	return &Theme{
		Manifest:         manifest,
		Source:           source,
		DiskPath:         diskPath,
		FS:               themeFS,
		Blocks:           blocks,
		DefaultTemplates: defaultTemplates,
	}, nil
}

// templateFuncMap provides safe helper functions for Go html/template blocks.
func templateFuncMap() htmltemplate.FuncMap {
	return htmltemplate.FuncMap{
		"safeURL": func(raw string) htmltemplate.URL {
			// #nosec G203 -- sanitizeURL strictly allowlists relative paths, #, http(s), and mailto URLs.
			return htmltemplate.URL(sanitizeURL(raw))
		},
		"propStr": func(props map[string]any, key, fallback string) string {
			if props == nil {
				return fallback
			}
			v, ok := props[key]
			if !ok || v == nil {
				return fallback
			}
			s := strings.TrimSpace(fmt.Sprintf("%v", v))
			if s == "" {
				return fallback
			}
			return s
		},
		"propInt": func(props map[string]any, key string, fallback int) int {
			if props == nil {
				return fallback
			}
			v, ok := props[key]
			if !ok || v == nil {
				return fallback
			}
			switch n := v.(type) {
			case int:
				return n
			case float64:
				return int(n)
			case json.Number:
				if i, err := n.Int64(); err == nil {
					return int(i)
				}
			}
			return fallback
		},
		"propBool": func(props map[string]any, key string, fallback bool) bool {
			if props == nil {
				return fallback
			}
			v, ok := props[key]
			if !ok || v == nil {
				return fallback
			}
			if b, ok := v.(bool); ok {
				return b
			}
			return fallback
		},
		"upper": strings.ToUpper,
		"lower": strings.ToLower,
		"join":  strings.Join,
	}
}

// sanitizeURL ensures href/src values only allow safe relative paths or http(s)/mailto links.
func sanitizeURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "#"
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "#") {
		return trimmed
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		return trimmed
	}
	return "#"
}

// buildCoreBlocks registers built-in semantic and dynamic CMS blocks available to every theme.
func buildCoreBlocks() (map[string]*LoadedBlock, error) {
	defs := []struct {
		manifest BlockManifest
		tmpl     string
	}{
		{
			manifest: BlockManifest{
				Name:        "site_header",
				Label:       "Site Header",
				Category:    "dynamic",
				Description: "Brand title/tagline with dynamic navigation menu",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "menu_location", Label: "Menu Location", Type: "select", Default: "primary", Options: []string{"primary", "footer"}},
					{Name: "show_tagline", Label: "Show Tagline", Type: "toggle", Default: false},
					{Name: "cta_label", Label: "CTA Button Label", Type: "text", Default: ""},
					{Name: "cta_url", Label: "CTA Button URL", Type: "url", Default: ""},
				},
			},
			tmpl: `<header class="zb-header" role="banner">
  <div class="zb-container zb-header-inner">
    <div class="zb-brand">
      <a class="zb-brand-link" href="/">{{.Site.SiteTitle}}</a>
      {{if and (propBool .Props "show_tagline" false) .Site.SiteTagline}}<span class="zb-brand-tagline">{{.Site.SiteTagline}}</span>{{end}}
    </div>
    <nav class="zb-nav" aria-label="Primary navigation">
      <ul class="zb-nav-list">
        {{range .Menu}}
        <li class="zb-nav-item"><a class="zb-nav-link" href="{{safeURL .URL}}">{{.Label}}</a></li>
        {{else}}
        <li class="zb-nav-item"><a class="zb-nav-link" href="/">Home</a></li>
        <li class="zb-nav-item"><a class="zb-nav-link" href="/blog">Blog</a></li>
        {{end}}
      </ul>
    </nav>
    {{if propStr .Props "cta_label" ""}}<a class="zb-btn zb-btn-primary zb-header-cta" href="{{safeURL (propStr .Props "cta_url" "/")}}">{{propStr .Props "cta_label" ""}}</a>{{end}}
  </div>
</header>`,
		},
		{
			manifest: BlockManifest{
				Name:        "site_footer",
				Label:       "Site Footer",
				Category:    "dynamic",
				Description: "Semantic footer with site copyright and footer navigation",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "menu_location", Label: "Menu Location", Type: "select", Default: "footer", Options: []string{"footer", "primary"}},
					{Name: "copyright", Label: "Copyright Text", Type: "text", Default: ""},
					{Name: "show_rss", Label: "Show RSS Link", Type: "toggle", Default: true},
				},
			},
			tmpl: `<footer class="zb-footer" role="contentinfo">
  <div class="zb-container zb-footer-inner">
    <div class="zb-footer-meta">
      <strong class="zb-footer-title">{{.Site.SiteTitle}}</strong>
      <p class="zb-footer-copy">{{if propStr .Props "copyright" ""}}{{propStr .Props "copyright" ""}}{{else}}{{.Site.SiteTagline}}{{end}}</p>
    </div>
    <nav class="zb-footer-nav" aria-label="Footer navigation">
      <ul class="zb-footer-links">
        {{range .Menu}}
        <li><a href="{{safeURL .URL}}">{{.Label}}</a></li>
        {{end}}
        {{if propBool .Props "show_rss" true}}<li><a href="/rss.xml">RSS</a></li>{{end}}
        <li><a href="/sitemap.xml">Sitemap</a></li>
      </ul>
    </nav>
  </div>
</footer>`,
		},
		{
			manifest: BlockManifest{
				Name:        "site_meta",
				Label:       "Site Meta Banner",
				Category:    "dynamic",
				Description: "Displays dynamic site title and tagline from settings",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "align", Label: "Alignment", Type: "select", Default: "left", Options: []string{"left", "center"}},
				},
			},
			tmpl: `<section class="zb-site-meta zb-align-{{propStr .Props "align" "left"}}">
  <div class="zb-container">
    <h1 class="zb-site-meta-title">{{.Site.SiteTitle}}</h1>
    {{if .Site.SiteTagline}}<p class="zb-site-meta-tagline">{{.Site.SiteTagline}}</p>{{end}}
  </div>
</section>`,
		},
		{
			manifest: BlockManifest{
				Name:        "menu",
				Label:       "Navigation Menu",
				Category:    "dynamic",
				Description: "Renders a saved ZeroBlocks navigation menu",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "location", Label: "Menu Location", Type: "select", Default: "primary", Options: []string{"primary", "footer"}},
					{Name: "orientation", Label: "Orientation", Type: "select", Default: "horizontal", Options: []string{"horizontal", "vertical"}},
				},
			},
			tmpl: `<nav class="zb-menu zb-menu-{{propStr .Props "orientation" "horizontal"}}" aria-label="{{propStr .Props "location" "primary"}} navigation">
  <ul class="zb-menu-list">
    {{range .Menu}}
    <li class="zb-menu-item"><a href="{{safeURL .URL}}">{{.Label}}</a></li>
    {{end}}
  </ul>
</nav>`,
		},
		{
			manifest: BlockManifest{
				Name:        "hero",
				Label:       "Hero Banner",
				Category:    "layout",
				Description: "Full-width hero section with eyebrow, headline, subtitle, and CTA button",
				Fields: []BlockField{
					{Name: "eyebrow", Label: "Eyebrow", Type: "text", Default: ""},
					{Name: "heading", Label: "Heading", Type: "text", Default: "Welcome to ZeroBlocks", Required: true},
					{Name: "subheading", Label: "Subheading", Type: "textarea", Default: "Fast, accessible publishing powered by a single Go binary."},
					{Name: "cta_label", Label: "Primary Button Label", Type: "text", Default: "Read the Blog"},
					{Name: "cta_url", Label: "Primary Button URL", Type: "url", Default: "/blog"},
					{Name: "align", Label: "Alignment", Type: "select", Default: "left", Options: []string{"left", "center"}},
				},
			},
			tmpl: `<section class="zb-hero zb-align-{{propStr .Props "align" "left"}}">
  <div class="zb-container zb-hero-inner">
    {{if propStr .Props "eyebrow" ""}}<p class="zb-eyebrow">{{propStr .Props "eyebrow" ""}}</p>{{end}}
    <h1 class="zb-hero-title">{{propStr .Props "heading" "Welcome"}}</h1>
    {{if propStr .Props "subheading" ""}}<p class="zb-hero-subtitle">{{propStr .Props "subheading" ""}}</p>{{end}}
    {{if propStr .Props "cta_label" ""}}<div class="zb-hero-actions"><a class="zb-btn zb-btn-primary" href="{{safeURL (propStr .Props "cta_url" "/blog")}}">{{propStr .Props "cta_label" ""}}</a></div>{{end}}
  </div>
</section>`,
		},
		{
			manifest: BlockManifest{
				Name:        "heading",
				Label:       "Heading",
				Category:    "content",
				Description: "Section heading (H1–H6)",
				Fields: []BlockField{
					{Name: "text", Label: "Heading Text", Type: "text", Default: "Section Heading", Required: true},
					{Name: "level", Label: "Level", Type: "select", Default: "h2", Options: []string{"h1", "h2", "h3", "h4", "h5", "h6"}},
					{Name: "align", Label: "Alignment", Type: "select", Default: "left", Options: []string{"left", "center", "right"}},
				},
			},
			tmpl: `<div class="zb-container zb-block-heading zb-align-{{propStr .Props "align" "left"}}">
  {{$lvl := propStr .Props "tag" (propStr .Props "level" "h2")}}
  {{if eq $lvl "h1"}}<h1>{{propStr .Props "text" ""}}</h1>
  {{else if eq $lvl "h3"}}<h3>{{propStr .Props "text" ""}}</h3>
  {{else if eq $lvl "h4"}}<h4>{{propStr .Props "text" ""}}</h4>
  {{else if eq $lvl "h5"}}<h5>{{propStr .Props "text" ""}}</h5>
  {{else if eq $lvl "h6"}}<h6>{{propStr .Props "text" ""}}</h6>
  {{else}}<h2>{{propStr .Props "text" ""}}</h2>{{end}}
</div>`,
		},
		{
			manifest: BlockManifest{
				Name:        "paragraph",
				Label:       "Paragraph",
				Category:    "content",
				Description: "Rich text paragraph block",
				Fields: []BlockField{
					{Name: "text", Label: "Text", Type: "textarea", Default: "Write your story here."},
					{Name: "lead", Label: "Lead Style", Type: "toggle", Default: false},
				},
			},
			tmpl: `<div class="zb-container zb-block-paragraph">
  <p{{if propBool .Props "lead" false}} class="zb-lead"{{end}}>{{propStr .Props "text" ""}}</p>
</div>`,
		},
		{
			manifest: BlockManifest{
				Name:        "image",
				Label:       "Image",
				Category:    "content",
				Description: "Responsive image figure with alt text and optional caption",
				Fields: []BlockField{
					{Name: "src", Label: "Image URL", Type: "image", Default: ""},
					{Name: "alt", Label: "Alt Text", Type: "text", Default: ""},
					{Name: "caption", Label: "Caption", Type: "text", Default: ""},
				},
			},
			tmpl: `<figure class="zb-container zb-block-image">
  {{if propStr .Props "src" ""}}<img src="{{safeURL (propStr .Props "src" "")}}" alt="{{propStr .Props "alt" ""}}" loading="lazy" />{{end}}
  {{if propStr .Props "caption" ""}}<figcaption>{{propStr .Props "caption" ""}}</figcaption>{{end}}
</figure>`,
		},
		{
			manifest: BlockManifest{
				Name:        "button",
				Label:       "Button",
				Category:    "content",
				Description: "Call-to-action button link",
				Fields: []BlockField{
					{Name: "label", Label: "Label", Type: "text", Default: "Learn More", Required: true},
					{Name: "url", Label: "URL", Type: "url", Default: "/"},
					{Name: "variant", Label: "Variant", Type: "select", Default: "primary", Options: []string{"primary", "secondary", "outline"}},
					{Name: "size", Label: "Size", Type: "select", Default: "md", Options: []string{"sm", "md", "lg"}},
					{Name: "align", Label: "Alignment", Type: "select", Default: "left", Options: []string{"left", "center", "right"}},
				},
			},
			tmpl: `<div class="zb-container zb-block-button zb-align-{{propStr .Props "align" "left"}}">
  {{$size := propStr .Props "size" "md"}}{{$variant := propStr .Props "variant" "primary"}}<a class="zb-btn zb-btn-{{$variant}}"{{if or (ne $size "md") (eq $variant "outline")}} style="{{if eq $size "sm"}}padding:0.45rem 0.9rem;font-size:0.8125rem;{{else if eq $size "lg"}}padding:0.8rem 1.6rem;font-size:1.0625rem;{{end}}{{if eq $variant "outline"}}background:transparent;border:1px solid var(--color-primary,#0f172a);color:var(--color-text,#0f172a);{{end}}"{{end}} href="{{safeURL (propStr .Props "url" "/")}}">{{propStr .Props "label" "Learn More"}}</a>
</div>`,
		},
		{
			manifest: BlockManifest{
				Name:        "cta",
				Label:       "Call to Action",
				Category:    "layout",
				Description: "Highlighted call-to-action card",
				Fields: []BlockField{
					{Name: "title", Label: "Title", Type: "text", Default: "Ready to get started?"},
					{Name: "description", Label: "Description", Type: "textarea", Default: "Publish fast, accessible sites with ZeroBlocks."},
					{Name: "button_label", Label: "Button Label", Type: "text", Default: "Explore"},
					{Name: "button_url", Label: "Button URL", Type: "url", Default: "/blog"},
				},
			},
			tmpl: `<section class="zb-container zb-block-cta">
  <div class="zb-cta-card">
    <div class="zb-cta-body">
      <h2>{{propStr .Props "title" "Ready to get started?"}}</h2>
      {{if propStr .Props "description" ""}}<p>{{propStr .Props "description" ""}}</p>{{end}}
    </div>
    {{if propStr .Props "button_label" ""}}<a class="zb-btn zb-btn-primary" href="{{safeURL (propStr .Props "button_url" "/")}}">{{propStr .Props "button_label" ""}}</a>{{end}}
  </div>
</section>`,
		},
		{
			manifest: BlockManifest{
				Name:        "spacer",
				Label:       "Spacer",
				Category:    "layout",
				Description: "Vertical spacing block",
				Fields: []BlockField{
					{Name: "size", Label: "Size", Type: "select", Default: "md", Options: []string{"sm", "md", "lg"}},
				},
			},
			tmpl: `{{$height := propInt .Props "height" 0}}{{if gt $height 0}}<div class="zb-spacer" style="height:{{$height}}px" aria-hidden="true"></div>{{else}}<div class="zb-spacer zb-spacer-{{propStr .Props "size" "md"}}" aria-hidden="true"></div>{{end}}`,
		},
		{
			manifest: BlockManifest{
				Name:        "post_grid",
				Label:       "Post Grid",
				Category:    "dynamic",
				Description: "Dynamic grid of latest published posts",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "heading", Label: "Section Heading", Type: "text", Default: "Latest Posts"},
					{Name: "count", Label: "Number of Posts", Type: "number", Default: 6},
					{Name: "columns", Label: "Columns", Type: "select", Default: "3", Options: []string{"1", "2", "3"}},
					{Name: "show_excerpt", Label: "Show Excerpt", Type: "toggle", Default: true},
				},
			},
			tmpl: `<section class="zb-container zb-post-grid-section">
  {{if propStr .Props "heading" ""}}<h2 class="zb-section-heading">{{propStr .Props "heading" ""}}</h2>{{end}}
  {{if .Posts}}
  <div class="zb-post-grid zb-cols-{{propStr .Props "columns" "3"}}">
    {{range .Posts}}
    <article class="zb-post-card">
      {{if .FeaturedURL}}<a class="zb-post-thumb" href="{{safeURL .URL}}"><img src="{{safeURL .FeaturedURL}}" alt="{{.Title}}" loading="lazy" /></a>{{end}}
      <div class="zb-post-card-body">
        {{if .PublishedDate}}<time class="zb-post-date" datetime="{{.PublishedISO}}">{{.PublishedDate}}</time>{{end}}
        <h3 class="zb-post-card-title"><a href="{{safeURL .URL}}">{{.Title}}</a></h3>
        {{if and (propBool $.Props "show_excerpt" true) .Excerpt}}<p class="zb-post-card-excerpt">{{.Excerpt}}</p>{{end}}
      </div>
    </article>
    {{end}}
  </div>
  {{else}}
  <p class="zb-empty-state">No published posts yet.</p>
  {{end}}
</section>`,
		},
		{
			manifest: BlockManifest{
				Name:        "single_post",
				Label:       "Single Post Content",
				Category:    "dynamic",
				Description: "Renders the active post or page header, metadata, and body",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "show_author", Label: "Show Author", Type: "toggle", Default: true},
					{Name: "show_date", Label: "Show Publish Date", Type: "toggle", Default: true},
					{Name: "show_featured_image", Label: "Show Featured Image", Type: "toggle", Default: true},
				},
			},
			tmpl: `<article class="zb-container zb-single-post">
  {{if .Post}}
  <header class="zb-single-header">
    <h1 class="zb-single-title">{{.Post.Title}}</h1>
    <div class="zb-single-meta">
      {{if and (propBool .Props "show_author" true) .Post.AuthorName}}<span class="zb-single-author">By {{.Post.AuthorName}}</span>{{end}}
      {{if and (propBool .Props "show_date" true) .Post.PublishedDate}}<time datetime="{{.Post.PublishedISO}}">{{.Post.PublishedDate}}</time>{{end}}
    </div>
    {{if .Post.Terms}}
    <div class="zb-single-terms">
      {{range .Post.Terms}}<a class="zb-term-pill" href="{{safeURL .URL}}">{{.Name}}</a>{{end}}
    </div>
    {{end}}
  </header>
  {{if and (propBool .Props "show_featured_image" true) .Post.FeaturedURL}}
  <figure class="zb-single-featured"><img src="{{safeURL .Post.FeaturedURL}}" alt="{{.Post.Title}}" /></figure>
  {{end}}
  <div class="zb-prose">{{.Post.BodyHTML}}</div>
  {{else}}
  <p class="zb-empty-state">Content preview placeholder.</p>
  {{end}}
</article>`,
		},
		{
			manifest: BlockManifest{
				Name:        "archive",
				Label:       "Archive Listing",
				Category:    "dynamic",
				Description: "Renders blog, category, or tag archive header and post list",
				Dynamic:     true,
				Fields: []BlockField{
					{Name: "columns", Label: "Columns", Type: "select", Default: "2", Options: []string{"1", "2", "3"}},
					{Name: "show_excerpt", Label: "Show Excerpt", Type: "toggle", Default: true},
				},
			},
			tmpl: `<section class="zb-container zb-archive">
  <header class="zb-archive-header">
    <h1 class="zb-archive-title">{{if .Archive.Title}}{{.Archive.Title}}{{else}}Blog Archive{{end}}</h1>
    {{if .Archive.Description}}<p class="zb-archive-desc">{{.Archive.Description}}</p>{{end}}
  </header>
  {{if .Posts}}
  <div class="zb-post-grid zb-cols-{{propStr .Props "columns" "2"}}">
    {{range .Posts}}
    <article class="zb-post-card">
      {{if .FeaturedURL}}<a class="zb-post-thumb" href="{{safeURL .URL}}"><img src="{{safeURL .FeaturedURL}}" alt="{{.Title}}" loading="lazy" /></a>{{end}}
      <div class="zb-post-card-body">
        {{if .PublishedDate}}<time class="zb-post-date" datetime="{{.PublishedISO}}">{{.PublishedDate}}</time>{{end}}
        <h2 class="zb-post-card-title"><a href="{{safeURL .URL}}">{{.Title}}</a></h2>
        {{if and (propBool $.Props "show_excerpt" true) .Excerpt}}<p class="zb-post-card-excerpt">{{.Excerpt}}</p>{{end}}
      </div>
    </article>
    {{end}}
  </div>
  {{else}}
  <p class="zb-empty-state">No posts found in this archive.</p>
  {{end}}
  {{if or .Archive.NewerURL .Archive.OlderURL}}
  <nav class="zb-pagination" aria-label="Archive pages">
    {{if .Archive.NewerURL}}<a class="zb-btn" rel="prev" href="{{safeURL .Archive.NewerURL}}">Newer posts</a>{{end}}
    {{if .Archive.OlderURL}}<a class="zb-btn" rel="next" href="{{safeURL .Archive.OlderURL}}">Older posts</a>{{end}}
  </nav>
  {{end}}
</section>`,
		},
	}

	out := make(map[string]*LoadedBlock, len(defs))
	for _, d := range defs {
		if err := ValidateBlockManifest(d.manifest); err != nil {
			return nil, fmt.Errorf("validating core block %q: %w", d.manifest.Name, err)
		}
		tmpl, err := htmltemplate.New(d.manifest.Name).Funcs(templateFuncMap()).Parse(d.tmpl)
		if err != nil {
			return nil, fmt.Errorf("compiling core block %q: %w", d.manifest.Name, err)
		}
		out[d.manifest.Name] = &LoadedBlock{
			Manifest: d.manifest,
			Template: tmpl,
			Source:   "core",
		}
	}
	return out, nil
}
