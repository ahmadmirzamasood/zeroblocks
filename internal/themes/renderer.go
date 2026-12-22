package themes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"sort"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

// SiteContext holds site-level metadata exposed to every block template.
type SiteContext struct {
	SiteTitle   string
	SiteTagline string
	SiteURL     string
	ActiveTheme string
	CurrentPath string
}

// RenderMenuItem represents a navigation menu link exposed to block templates.
type RenderMenuItem struct {
	Label    string
	URL      string
	Children []RenderMenuItem
}

// RenderTerm represents a category or tag badge attached to a post.
type RenderTerm struct {
	Name     string
	Slug     string
	Taxonomy string
	URL      string
}

// RenderPost represents a post or page passed to single_post, post_grid, and archive templates.
type RenderPost struct {
	ID            string
	Type          string
	Slug          string
	Title         string
	Excerpt       string
	URL           string
	AuthorName    string
	FeaturedURL   string
	PublishedDate string
	PublishedISO  string
	Terms         []RenderTerm
	BodyHTML      htmltemplate.HTML
}

// RenderArchive holds archive heading metadata for blog/category/tag listings.
type RenderArchive struct {
	Title       string
	Description string
	Taxonomy    string
	Slug        string
	// NewerURL and OlderURL link to the neighbouring archive pages; empty when there is none.
	NewerURL string
	OlderURL string
}

// BlockRenderData is the template data passed to every block's render.html.
type BlockRenderData struct {
	Props   map[string]any
	Site    SiteContext
	Menu    []RenderMenuItem
	Posts   []RenderPost
	Post    *RenderPost
	Archive RenderArchive
}

// PageRenderInput specifies the document metadata and slot layouts to render.
type PageRenderInput struct {
	Title       string
	Description string
	Canonical   string
	NoIndex     bool
	CurrentPath string
	Theme       *Theme
	Tokens      map[string]string
	Site        SiteContext
	HeaderJSON  json.RawMessage
	MainJSON    json.RawMessage
	FooterJSON  json.RawMessage
	Post        *RenderPost
	Posts       []RenderPost
	Archive     RenderArchive
	IsPage404   bool
}

type documentShellData struct {
	Title            string
	Description      string
	Canonical        string
	NoIndex          bool
	ThemeSlug        string
	Stylesheets      []string
	TokensCSS        htmltemplate.CSS
	PluginHeadHTML   htmltemplate.HTML
	HeaderHTML       htmltemplate.HTML
	MainHTML         htmltemplate.HTML
	FooterHTML       htmltemplate.HTML
	PluginFooterHTML htmltemplate.HTML
}

var documentShellTmpl = htmltemplate.Must(htmltemplate.New("document_shell").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>{{.Title}}</title>
  {{if .Description}}<meta name="description" content="{{.Description}}" />{{end}}
  {{if .Canonical}}<link rel="canonical" href="{{.Canonical}}" />{{end}}
  {{if .NoIndex}}<meta name="robots" content="noindex, nofollow" />{{end}}
  <link rel="alternate" type="application/rss+xml" title="{{.Title}} RSS" href="/rss.xml" />
  {{if .TokensCSS}}<style id="zb-design-tokens">{{.TokensCSS}}</style>{{end}}
  {{range .Stylesheets}}<link rel="stylesheet" href="/themes/{{$.ThemeSlug}}/{{.}}" />
  {{end}}{{if .PluginHeadHTML}}
  {{.PluginHeadHTML}}{{end}}
</head>
<body class="zb-body zb-theme-{{.ThemeSlug}}">
  <a class="zb-skip-link" href="#main-content">Skip to content</a>
  {{.HeaderHTML}}
  <main id="main-content" class="zb-main" role="main">
    {{.MainHTML}}
  </main>
  {{.FooterHTML}}{{if .PluginFooterHTML}}
  {{.PluginFooterHTML}}{{end}}
</body>
</html>
`))

// canonicalLayout parses both Puck visual layouts and Tiptap document layouts.
type canonicalLayout struct {
	Version int             `json:"version"`
	Editor  string          `json:"editor"`
	Doc     *tiptapNode     `json:"doc"`
	Type    string          `json:"type"`    // raw ProseMirror {"type":"doc","content":[...]}
	Content json.RawMessage `json:"content"` // either []puckBlock (visual) or []tiptapNode (doc)
	Blocks  []puckBlock     `json:"blocks"`
	Root    map[string]any  `json:"root"`
	Zones   map[string]any  `json:"zones"`
}

type puckBlock struct {
	Type     string         `json:"type"`
	Props    map[string]any `json:"props"`
	Children []puckBlock    `json:"children,omitempty"`
}

type tiptapNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []tiptapMark   `json:"marks"`
	Content []tiptapNode   `json:"content"`
}

type tiptapMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

// RenderHookFunc returns sanitized HTML emitted by plugins for a render hook (head or footer).
type RenderHookFunc func(ctx context.Context, path, title, themeSlug string) string

// Renderer renders canonical JSON layout trees into auto-escaped semantic HTML.
type Renderer struct {
	store          db.Store
	settings       *settings.Service
	onRenderHead   RenderHookFunc
	onRenderFooter RenderHookFunc
}

// NewRenderer constructs a Renderer backed by store and settings.
func NewRenderer(store db.Store, settingsSvc *settings.Service) *Renderer {
	return &Renderer{
		store:    store,
		settings: settingsSvc,
	}
}

// SetRenderHooks attaches optional plugin render hooks for head and footer injection.
func (r *Renderer) SetRenderHooks(headFn, footerFn RenderHookFunc) {
	r.onRenderHead = headFn
	r.onRenderFooter = footerFn
}

// RenderPage renders a complete semantic HTML5 page for the given theme, tokens, and slots.
func (r *Renderer) RenderPage(ctx context.Context, in PageRenderInput) ([]byte, error) {
	if in.Theme == nil {
		return nil, fmt.Errorf("renderer requires a non-nil theme")
	}

	headerHTML, err := r.RenderLayoutFragment(ctx, in.Theme, in.HeaderJSON, in.Site, in.Post, in.Posts, in.Archive)
	if err != nil {
		return nil, fmt.Errorf("rendering header slot: %w", err)
	}
	mainHTML, err := r.RenderLayoutFragment(ctx, in.Theme, in.MainJSON, in.Site, in.Post, in.Posts, in.Archive)
	if err != nil {
		return nil, fmt.Errorf("rendering main layout: %w", err)
	}
	footerHTML, err := r.RenderLayoutFragment(ctx, in.Theme, in.FooterJSON, in.Site, in.Post, in.Posts, in.Archive)
	if err != nil {
		return nil, fmt.Errorf("rendering footer slot: %w", err)
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = in.Site.SiteTitle
	}

	var pluginHead, pluginFooter htmltemplate.HTML
	if r.onRenderHead != nil {
		// #nosec G203 -- plugin render snippets are sanitized with bluemonday in internal/plugins.
		pluginHead = htmltemplate.HTML(r.onRenderHead(ctx, in.CurrentPath, title, in.Theme.Manifest.Slug))
	}
	if r.onRenderFooter != nil {
		// #nosec G203 -- plugin render snippets are sanitized with bluemonday in internal/plugins.
		pluginFooter = htmltemplate.HTML(r.onRenderFooter(ctx, in.CurrentPath, title, in.Theme.Manifest.Slug))
	}

	shellData := documentShellData{
		Title:            title,
		Description:      strings.TrimSpace(in.Description),
		Canonical:        strings.TrimSpace(in.Canonical),
		NoIndex:          in.NoIndex,
		ThemeSlug:        in.Theme.Manifest.Slug,
		Stylesheets:      in.Theme.Manifest.Stylesheets,
		TokensCSS:        buildTokensCSS(in.Tokens),
		PluginHeadHTML:   pluginHead,
		HeaderHTML:       headerHTML,
		MainHTML:         mainHTML,
		FooterHTML:       footerHTML,
		PluginFooterHTML: pluginFooter,
	}

	var buf bytes.Buffer
	if err := documentShellTmpl.Execute(&buf, shellData); err != nil {
		return nil, fmt.Errorf("executing document shell: %w", err)
	}
	return buf.Bytes(), nil
}

// RenderLayoutFragment renders a canonical JSON layout (visual Puck blocks or Tiptap doc) to HTML.
func (r *Renderer) RenderLayoutFragment(
	ctx context.Context,
	theme *Theme,
	raw json.RawMessage,
	site SiteContext,
	post *RenderPost,
	posts []RenderPost,
	archive RenderArchive,
) (htmltemplate.HTML, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}

	var layout canonicalLayout
	if err := json.Unmarshal(trimmed, &layout); err != nil {
		return "", fmt.Errorf("decoding canonical layout json: %w", err)
	}

	// Case 1: Tiptap / ProseMirror document mode.
	if layout.Doc != nil {
		return renderTiptapDoc(*layout.Doc), nil
	}
	if layout.Type == "doc" {
		var doc tiptapNode
		if err := json.Unmarshal(trimmed, &doc); err == nil {
			return renderTiptapDoc(doc), nil
		}
	}

	// Case 2: Visual / Puck layout tree (content array or blocks array).
	var blocks []puckBlock
	if len(layout.Blocks) > 0 {
		blocks = layout.Blocks
	} else if len(layout.Content) > 0 {
		_ = json.Unmarshal(layout.Content, &blocks)
	}

	sheet := newBuilderSheet(trimmed)
	rendered, err := r.renderVisualBlocks(ctx, theme, blocks, sheet, site, post, posts, archive)
	if err != nil {
		return "", err
	}

	// #nosec G203 -- HTML comes from auto-escaped html/template blocks; builder CSS values and identifiers pass strict allowlists.
	return htmltemplate.HTML(sheet.styleTag() + rendered), nil
}

// renderVisualBlocks renders blocks and nested containers, collecting per-element CSS in sheet.
func (r *Renderer) renderVisualBlocks(
	ctx context.Context,
	theme *Theme,
	blocks []puckBlock,
	sheet *builderSheet,
	site SiteContext,
	post *RenderPost,
	posts []RenderPost,
	archive RenderArchive,
) (string, error) {
	var out strings.Builder
	for _, blk := range blocks {
		bType := strings.TrimSpace(blk.Type)
		if bType == "" {
			continue
		}

		// Handle Flexbox/Grid nested Container blocks.
		if bType == "container" {
			childrenHTML, err := r.renderVisualBlocks(ctx, theme, blk.Children, sheet, site, post, posts, archive)
			if err != nil {
				return "", err
			}
			out.WriteString(sheet.container(blk.Props, childrenHTML))
			out.WriteByte('\n')
			continue
		}

		loaded, ok := theme.Blocks[bType]
		if !ok {
			loaded, ok = theme.Blocks[strings.ToLower(bType)]
		}
		if ok {
			data := BlockRenderData{
				Props:   blk.Props,
				Site:    site,
				Post:    post,
				Posts:   posts,
				Archive: archive,
			}
			r.populateDynamicBindings(ctx, bType, blk.Props, &data)

			var blockBuf bytes.Buffer
			if err := loaded.Template.Execute(&blockBuf, data); err != nil {
				return "", fmt.Errorf("executing block %q: %w", bType, err)
			}
			out.WriteString(sheet.wrapStyled(blk.Props, blockBuf.String()))
			out.WriteByte('\n')
			continue
		}

		// Built-in visual builder widgets that no theme overrides.
		widgetHTML, err := renderBuilderWidget(bType, blk.Props, sheet)
		if err != nil {
			return "", err
		}
		if widgetHTML != "" {
			out.WriteString(sheet.wrapStyled(blk.Props, widgetHTML))
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}

// RenderContentBody renders a content item's layout_json into HTML (supporting both document and visual modes).
func (r *Renderer) RenderContentBody(ctx context.Context, theme *Theme, c db.Content, site SiteContext) (htmltemplate.HTML, error) {
	return r.RenderLayoutFragment(ctx, theme, json.RawMessage(c.LayoutJSON), site, nil, nil, RenderArchive{})
}

func (r *Renderer) populateDynamicBindings(ctx context.Context, blockType string, props map[string]any, data *BlockRenderData) {
	if r.store == nil {
		return
	}

	switch blockType {
	case "site_header", "site_footer", "menu":
		loc := stringProp(props, "menu_location", "")
		if loc == "" {
			loc = stringProp(props, "location", "primary")
		}
		if blockType == "site_footer" && loc == "" {
			loc = "footer"
		}
		if m, err := r.store.GetMenuByLocation(ctx, loc); err == nil {
			data.Menu = decodeMenuItems(m.ItemsJSON)
		}
	case "post_grid":
		if len(data.Posts) == 0 {
			limit := intProp(props, "count", 6)
			if limit <= 0 {
				limit = 6
			}
			if limit > 50 {
				limit = 50
			}
			if items, err := r.store.ListPublishedContents(ctx, content.TypePost, limit); err == nil {
				data.Posts = r.hydrateRenderPosts(ctx, items)
			}
		}
	case "archive":
		if len(data.Posts) == 0 {
			limit := settings.DefaultPostsPerPage
			if r.settings != nil {
				limit = r.settings.PostsPerPage(ctx)
			}
			if items, err := r.store.ListPublishedPosts(ctx, limit, 0); err == nil {
				data.Posts = r.hydrateRenderPosts(ctx, items)
			}
		}
	}
}

func (r *Renderer) hydrateRenderPosts(ctx context.Context, items []db.Content) []RenderPost {
	links := permalink.Load(ctx, r.store)
	out := make([]RenderPost, 0, len(items))
	for _, item := range items {
		rp := r.toRenderPost(ctx, links, item)
		out = append(out, rp)
	}
	return out
}

func (r *Renderer) toRenderPost(ctx context.Context, links permalink.Set, item db.Content) RenderPost {
	rp := RenderPost{
		ID:      item.ID,
		Type:    item.Type,
		Slug:    item.Slug,
		Title:   item.Title,
		Excerpt: item.Excerpt,
		URL:     links.Path(item),
	}
	pubTime := item.UpdatedAt
	if item.PublishedAt != nil {
		pubTime = *item.PublishedAt
	}
	if !pubTime.IsZero() {
		rp.PublishedDate = pubTime.UTC().Format("Jan 2, 2006")
		rp.PublishedISO = pubTime.UTC().Format(time.RFC3339)
	}

	if r.store != nil {
		if item.AuthorID != "" {
			if u, err := r.store.GetUserByID(ctx, item.AuthorID); err == nil {
				if u.DisplayName != "" {
					rp.AuthorName = u.DisplayName
				} else {
					rp.AuthorName = u.Username
				}
			}
		}
		if item.FeaturedMediaID != "" {
			if m, err := r.store.GetMediaByID(ctx, item.FeaturedMediaID); err == nil {
				rp.FeaturedURL = "/media/" + m.StorageKey
			}
		}
		if termIDs, err := r.store.ListContentTermIDs(ctx, item.ID); err == nil && len(termIDs) > 0 {
			for _, tid := range termIDs {
				if t, err := r.store.GetTermByID(ctx, tid); err == nil {
					prefix := "/category/"
					if t.Taxonomy == content.TaxonomyTag {
						prefix = "/tag/"
					}
					rp.Terms = append(rp.Terms, RenderTerm{
						Name:     t.Name,
						Slug:     t.Slug,
						Taxonomy: t.Taxonomy,
						URL:      prefix + t.Slug,
					})
				}
			}
		}
	}
	return rp
}

// buildTokensCSS generates a deterministic, injection-safe :root CSS custom properties block.
func buildTokensCSS(tokens map[string]string) htmltemplate.CSS {
	if len(tokens) == 0 {
		return ""
	}
	keys := make([]string, 0, len(tokens))
	for k := range tokens {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	b.WriteString(":root {\n")
	wrote := false
	for _, k := range keys {
		v := strings.TrimSpace(tokens[k])
		if ValidateTokenKey(k) != nil || ValidateTokenValue(v) != nil || v == "" {
			continue
		}
		b.WriteString("  ")
		b.WriteString(k)
		b.WriteString(": ")
		b.WriteString(v)
		b.WriteString(";\n")
		wrote = true
	}
	b.WriteString("}")
	if !wrote {
		return ""
	}
	// #nosec G203 -- every token key and value has passed strict ValidateTokenKey/ValidateTokenValue allowlists.
	return htmltemplate.CSS(b.String())
}

// renderTiptapDoc converts a Tiptap/ProseMirror JSON tree to auto-escaped semantic HTML.
func renderTiptapDoc(doc tiptapNode) htmltemplate.HTML {
	var b strings.Builder
	for _, child := range doc.Content {
		renderTiptapNode(&b, child)
	}
	// #nosec G203 -- all text nodes and attribute values are escaped via htmltemplate.HTMLEscapeString and sanitizeURL.
	return htmltemplate.HTML(b.String())
}

func renderTiptapNode(b *strings.Builder, n tiptapNode) {
	switch n.Type {
	case "paragraph":
		b.WriteString("<p>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</p>")
	case "heading":
		level := 2
		if rawLvl, ok := n.Attrs["level"]; ok {
			if f, ok := rawLvl.(float64); ok && f >= 1 && f <= 6 {
				level = int(f)
			}
		}
		fmt.Fprintf(b, "<h%d>", level)
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		fmt.Fprintf(b, "</h%d>", level)
	case "bulletList":
		b.WriteString("<ul>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</ul>")
	case "orderedList":
		b.WriteString("<ol>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</ol>")
	case "listItem":
		b.WriteString("<li>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</li>")
	case "blockquote":
		b.WriteString("<blockquote>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</blockquote>")
	case "codeBlock":
		b.WriteString("<pre><code>")
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
		b.WriteString("</code></pre>")
	case "horizontalRule":
		b.WriteString("<hr />")
	case "hardBreak":
		b.WriteString("<br />")
	case "image":
		src := sanitizeURL(stringProp(n.Attrs, "src", ""))
		alt := htmltemplate.HTMLEscapeString(stringProp(n.Attrs, "alt", ""))
		if src != "#" {
			fmt.Fprintf(b, `<figure class="zb-doc-image"><img src="%s" alt="%s" loading="lazy" /></figure>`,
				htmltemplate.HTMLEscapeString(src), alt)
		}
	case "text":
		escaped := htmltemplate.HTMLEscapeString(n.Text)
		for _, m := range n.Marks {
			switch m.Type {
			case "bold":
				escaped = "<strong>" + escaped + "</strong>"
			case "italic":
				escaped = "<em>" + escaped + "</em>"
			case "strike":
				escaped = "<s>" + escaped + "</s>"
			case "code":
				escaped = "<code>" + escaped + "</code>"
			case "link":
				href := sanitizeURL(stringProp(m.Attrs, "href", "#"))
				escaped = fmt.Sprintf(`<a href="%s" rel="noopener noreferrer">%s</a>`,
					htmltemplate.HTMLEscapeString(href), escaped)
			}
		}
		b.WriteString(escaped)
	default:
		for _, c := range n.Content {
			renderTiptapNode(b, c)
		}
	}
}

func decodeMenuItems(raw string) []RenderMenuItem {
	var parsed []content.MenuItem
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil
	}
	return convertMenuItems(parsed)
}

func convertMenuItems(items []content.MenuItem) []RenderMenuItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]RenderMenuItem, 0, len(items))
	for _, it := range items {
		out = append(out, RenderMenuItem{
			Label:    it.Label,
			URL:      sanitizeURL(it.URL),
			Children: convertMenuItems(it.Children),
		})
	}
	return out
}

func stringProp(m map[string]any, key, fallback string) string {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	s := strings.TrimSpace(fmt.Sprintf("%v", v))
	if s == "" {
		return fallback
	}
	return s
}

func intProp(m map[string]any, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	v, ok := m[key]
	if !ok || v == nil {
		return fallback
	}
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	}
	return fallback
}
