package themes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

const activeThemeSettingKey = "active_theme"

// ServiceOptions configures the themes Service.
type ServiceOptions struct {
	Store          db.Store
	Settings       *settings.Service
	DefaultFS      fs.FS
	ThemesDir      string
	WorkspaceDir   string
	CacheTTL       time.Duration
	OnRenderHead   RenderHookFunc
	OnRenderFooter RenderHookFunc
}

// ThemeView is the API representation of a discovered theme.
type ThemeView struct {
	Slug          string            `json:"slug"`
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	Author        string            `json:"author"`
	Description   string            `json:"description"`
	Source        string            `json:"source"`
	Active        bool              `json:"active"`
	ScreenshotURL string            `json:"screenshot_url,omitempty"`
	Tokens        map[string]string `json:"tokens"`
	DefaultTokens map[string]string `json:"default_tokens"`
	MenuSlots     []MenuSlot        `json:"menu_slots"`
	Presets       []StylePreset     `json:"presets"`
	Stylesheets   []string          `json:"stylesheets"`
	Blocks        []BlockManifest   `json:"blocks"`
}

// TemplateView is the API representation of a global template slot.
type TemplateView struct {
	ID         string          `json:"id,omitempty"`
	ThemeSlug  string          `json:"theme_slug"`
	Slot       string          `json:"slot"`
	Name       string          `json:"name"`
	Layout     json.RawMessage `json:"layout"`
	Rules      json.RawMessage `json:"rules"`
	IsActive   bool            `json:"is_active"`
	Customized bool            `json:"customized"`
	UpdatedAt  *time.Time      `json:"updated_at,omitempty"`
}

// UpsertTemplateInput holds parameters for saving a global template slot.
type UpsertTemplateInput struct {
	Name     string          `json:"name"`
	Layout   json.RawMessage `json:"layout"`
	Rules    json.RawMessage `json:"rules"`
	IsActive *bool           `json:"is_active"`
}

// RenderResult is returned by public SSR render methods with cache metadata.
type RenderResult struct {
	HTML     []byte
	Status   int
	CacheHit bool
}

// Service manages theme discovery, templates, design tokens, zip import/export, SSR rendering, and HTML caching.
type Service struct {
	store    db.Store
	settings *settings.Service
	registry *Registry
	renderer *Renderer
	cache    *HTMLCache
}

// NewService creates a themes Service.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("themes service requires a non-nil db.Store")
	}
	reg, err := NewRegistry(opts.DefaultFS, opts.ThemesDir, opts.WorkspaceDir)
	if err != nil {
		return nil, fmt.Errorf("initializing theme registry: %w", err)
	}
	renderer := NewRenderer(opts.Store, opts.Settings)
	renderer.SetRenderHooks(opts.OnRenderHead, opts.OnRenderFooter)
	return &Service{
		store:    opts.Store,
		settings: opts.Settings,
		registry: reg,
		renderer: renderer,
		cache:    NewHTMLCache(opts.CacheTTL),
	}, nil
}

// InvalidateCache clears the in-memory per-page HTML cache and stored content html_cache column.
func (s *Service) InvalidateCache(ctx context.Context) {
	if s.cache != nil {
		s.cache.Invalidate()
	}
	if s.store != nil {
		_ = s.store.ClearAllContentHTMLCache(ctx)
	}
}

// CacheSize returns the number of currently cached rendered HTML pages.
func (s *Service) CacheSize() int {
	if s.cache == nil {
		return 0
	}
	return s.cache.Size()
}

// GetActiveThemeSlug returns the configured active theme slug, falling back to DefaultThemeSlug.
func (s *Service) GetActiveThemeSlug(ctx context.Context) string {
	if s.store != nil {
		if row, err := s.store.GetSetting(ctx, activeThemeSettingKey); err == nil {
			var slug string
			if err := json.Unmarshal([]byte(row.ValueJSON), &slug); err == nil && slug != "" {
				if _, ok := s.registry.Get(slug); ok {
					return slug
				}
			}
		}
	}
	if _, ok := s.registry.Get(DefaultThemeSlug); ok {
		return DefaultThemeSlug
	}
	all := s.registry.List()
	if len(all) > 0 {
		return all[0].Manifest.Slug
	}
	return DefaultThemeSlug
}

// ActiveTheme resolves and returns the currently active Theme.
func (s *Service) ActiveTheme(ctx context.Context) (*Theme, error) {
	slug := s.GetActiveThemeSlug(ctx)
	t, ok := s.registry.Get(slug)
	if !ok {
		return nil, fmt.Errorf("active theme %q not found: %w", slug, db.ErrNotFound)
	}
	return t, nil
}

// ListThemes returns all discovered themes with effective tokens and block manifests.
func (s *Service) ListThemes(ctx context.Context) []ThemeView {
	activeSlug := s.GetActiveThemeSlug(ctx)
	all := s.registry.List()
	out := make([]ThemeView, 0, len(all))
	for _, t := range all {
		out = append(out, s.toThemeView(ctx, t, t.Manifest.Slug == activeSlug))
	}
	return out
}

// GetTheme returns a single theme view by slug.
func (s *Service) GetTheme(ctx context.Context, slug string) (ThemeView, error) {
	t, ok := s.registry.Get(slug)
	if !ok {
		return ThemeView{}, db.ErrNotFound
	}
	return s.toThemeView(ctx, t, slug == s.GetActiveThemeSlug(ctx)), nil
}

// ActivateTheme switches the active theme (Admin only) and invalidates all HTML caches.
func (s *Service) ActivateTheme(ctx context.Context, actor *auth.Principal, slug, ip string) (ThemeView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return ThemeView{}, err
	}
	if err := ValidateSlug(slug); err != nil {
		return ThemeView{}, err
	}
	t, ok := s.registry.Get(slug)
	if !ok {
		return ThemeView{}, db.ErrNotFound
	}

	raw, _ := json.Marshal(slug)
	now := time.Now().UTC()
	if err := s.store.UpsertSetting(ctx, db.Setting{
		Key:       activeThemeSettingKey,
		ValueJSON: string(raw),
		Group:     "themes",
		UpdatedAt: now,
	}); err != nil {
		return ThemeView{}, fmt.Errorf("saving active theme: %w", err)
	}

	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "theme.activated", "theme", slug, map[string]any{"slug": slug}, ip)

	return s.toThemeView(ctx, t, true), nil
}

// GetEffectiveTokens returns the theme's default tokens merged with saved overrides.
func (s *Service) GetEffectiveTokens(ctx context.Context, slug string) (map[string]string, error) {
	t, ok := s.registry.Get(slug)
	if !ok {
		return nil, db.ErrNotFound
	}
	merged := make(map[string]string, len(t.Manifest.Tokens))
	for k, v := range t.Manifest.Tokens {
		merged[k] = v
	}
	if s.store != nil {
		if row, err := s.store.GetSetting(ctx, tokenSettingKey(slug)); err == nil {
			var overrides map[string]string
			if err := json.Unmarshal([]byte(row.ValueJSON), &overrides); err == nil {
				for k, v := range overrides {
					if ValidateTokenKey(k) == nil && ValidateTokenValue(v) == nil {
						merged[k] = v
					}
				}
			}
		}
	}
	return merged, nil
}

// UpdateTokens validates and persists CSS custom property overrides for a theme (Editor+).
func (s *Service) UpdateTokens(ctx context.Context, actor *auth.Principal, slug string, tokens map[string]string, ip string) (map[string]string, error) {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return nil, err
	}
	if err := ValidateSlug(slug); err != nil {
		return nil, err
	}
	if _, ok := s.registry.Get(slug); !ok {
		return nil, db.ErrNotFound
	}
	if err := ValidateTokens(tokens); err != nil {
		return nil, err
	}

	raw, err := json.Marshal(tokens)
	if err != nil {
		return nil, fmt.Errorf("encoding tokens: %w", err)
	}
	now := time.Now().UTC()
	if err := s.store.UpsertSetting(ctx, db.Setting{
		Key:       tokenSettingKey(slug),
		ValueJSON: string(raw),
		Group:     "themes",
		UpdatedAt: now,
	}); err != nil {
		return nil, fmt.Errorf("saving theme tokens: %w", err)
	}

	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "theme.tokens_updated", "theme", slug, map[string]any{"count": len(tokens)}, ip)

	return s.GetEffectiveTokens(ctx, slug)
}

// ListTemplates returns all global template slots for a theme, merging DB overrides with theme defaults.
func (s *Service) ListTemplates(ctx context.Context, themeSlug string) ([]TemplateView, error) {
	if themeSlug == "" {
		themeSlug = s.GetActiveThemeSlug(ctx)
	}
	t, ok := s.registry.Get(themeSlug)
	if !ok {
		return nil, db.ErrNotFound
	}

	savedList, err := s.store.ListTemplates(ctx, themeSlug)
	if err != nil {
		return nil, err
	}
	savedBySlot := make(map[string]db.Template, len(savedList))
	for _, st := range savedList {
		savedBySlot[st.Slot] = st
	}

	out := make([]TemplateView, 0, len(ValidSlots))
	for _, slot := range ValidSlots {
		if st, exists := savedBySlot[slot]; exists {
			updated := st.UpdatedAt
			out = append(out, TemplateView{
				ID:         st.ID,
				ThemeSlug:  themeSlug,
				Slot:       slot,
				Name:       st.Name,
				Layout:     json.RawMessage(st.LayoutJSON),
				Rules:      json.RawMessage(st.RulesJSON),
				IsActive:   st.IsActive,
				Customized: true,
				UpdatedAt:  &updated,
			})
			continue
		}
		layout := t.DefaultTemplates[slot]
		if len(layout) == 0 {
			layout = defaultFallbackSlotLayout(slot)
		}
		out = append(out, TemplateView{
			ThemeSlug:  themeSlug,
			Slot:       slot,
			Name:       slotDisplayName(slot),
			Layout:     layout,
			Rules:      json.RawMessage(`{}`),
			IsActive:   true,
			Customized: false,
		})
	}
	return out, nil
}

// GetTemplate returns a single global template slot for a theme.
func (s *Service) GetTemplate(ctx context.Context, themeSlug, slot string) (TemplateView, error) {
	if !IsValidSlot(slot) {
		return TemplateView{}, fmt.Errorf("invalid template slot %q: %w", slot, auth.ErrValidation)
	}
	if themeSlug == "" {
		themeSlug = s.GetActiveThemeSlug(ctx)
	}
	t, ok := s.registry.Get(themeSlug)
	if !ok {
		return TemplateView{}, db.ErrNotFound
	}
	if st, err := s.store.GetTemplateBySlot(ctx, themeSlug, slot); err == nil {
		updated := st.UpdatedAt
		return TemplateView{
			ID:         st.ID,
			ThemeSlug:  themeSlug,
			Slot:       slot,
			Name:       st.Name,
			Layout:     json.RawMessage(st.LayoutJSON),
			Rules:      json.RawMessage(st.RulesJSON),
			IsActive:   st.IsActive,
			Customized: true,
			UpdatedAt:  &updated,
		}, nil
	}
	layout := t.DefaultTemplates[slot]
	if len(layout) == 0 {
		layout = defaultFallbackSlotLayout(slot)
	}
	return TemplateView{
		ThemeSlug:  themeSlug,
		Slot:       slot,
		Name:       slotDisplayName(slot),
		Layout:     layout,
		Rules:      json.RawMessage(`{}`),
		IsActive:   true,
		Customized: false,
	}, nil
}

// UpsertTemplate saves a custom layout for a global template slot (Editor+) and invalidates HTML cache.
func (s *Service) UpsertTemplate(ctx context.Context, actor *auth.Principal, themeSlug, slot string, in UpsertTemplateInput, ip string) (TemplateView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return TemplateView{}, err
	}
	if !IsValidSlot(slot) {
		return TemplateView{}, fmt.Errorf("invalid template slot %q: %w", slot, auth.ErrValidation)
	}
	if themeSlug == "" {
		themeSlug = s.GetActiveThemeSlug(ctx)
	}
	if _, ok := s.registry.Get(themeSlug); !ok {
		return TemplateView{}, db.ErrNotFound
	}
	if err := ValidateLayoutJSON(in.Layout); err != nil {
		return TemplateView{}, err
	}
	if err := ValidateLayoutJSON(in.Rules); err != nil {
		return TemplateView{}, err
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = slotDisplayName(slot)
	}
	layoutStr := string(in.Layout)
	if strings.TrimSpace(layoutStr) == "" {
		layoutStr = "{}"
	}
	rulesStr := string(in.Rules)
	if strings.TrimSpace(rulesStr) == "" {
		rulesStr = "{}"
	}
	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}

	now := time.Now().UTC()
	tpl := db.Template{
		ID:         db.NewID(),
		ThemeSlug:  themeSlug,
		Slot:       slot,
		Name:       name,
		LayoutJSON: layoutStr,
		RulesJSON:  rulesStr,
		IsActive:   isActive,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.store.UpsertTemplate(ctx, tpl); err != nil {
		return TemplateView{}, err
	}

	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "template.updated", "template", themeSlug+"/"+slot, map[string]any{"theme": themeSlug, "slot": slot}, ip)

	return s.GetTemplate(ctx, themeSlug, slot)
}

// ResetTemplate deletes a saved slot override so the theme's default template JSON is used again.
func (s *Service) ResetTemplate(ctx context.Context, actor *auth.Principal, themeSlug, slot, ip string) (TemplateView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return TemplateView{}, err
	}
	if !IsValidSlot(slot) {
		return TemplateView{}, fmt.Errorf("invalid template slot %q: %w", slot, auth.ErrValidation)
	}
	if themeSlug == "" {
		themeSlug = s.GetActiveThemeSlug(ctx)
	}
	if err := s.store.DeleteTemplateBySlot(ctx, themeSlug, slot); err != nil {
		return TemplateView{}, err
	}
	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "template.reset", "template", themeSlug+"/"+slot, nil, ip)
	return s.GetTemplate(ctx, themeSlug, slot)
}

// ImportThemeZip validates and installs a theme from a .zip archive (Admin only).
func (s *Service) ImportThemeZip(ctx context.Context, actor *auth.Principal, r io.ReaderAt, size int64, ip string) (ThemeView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return ThemeView{}, err
	}
	installed, err := ExtractAndValidateThemeZip(r, size, s.registry.ThemesDir(), s.registry.coreBlocks)
	if err != nil {
		return ThemeView{}, err
	}
	if err := s.registry.Reload(); err != nil {
		return ThemeView{}, fmt.Errorf("reloading themes after import: %w", err)
	}
	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "theme.imported", "theme", installed.Manifest.Slug, map[string]any{"version": installed.Manifest.Version}, ip)

	return s.GetTheme(ctx, installed.Manifest.Slug)
}

// ExportThemeZip writes a theme as a downloadable .zip archive (Admin only).
func (s *Service) ExportThemeZip(ctx context.Context, actor *auth.Principal, slug string, w io.Writer) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	if err := ValidateSlug(slug); err != nil {
		return err
	}
	t, ok := s.registry.Get(slug)
	if !ok {
		return db.ErrNotFound
	}
	return ExportThemeZip(t, w)
}

// DeleteTheme removes an imported disk theme (Admin only; cannot delete active or embedded-only theme).
func (s *Service) DeleteTheme(ctx context.Context, actor *auth.Principal, slug, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	if err := ValidateSlug(slug); err != nil {
		return err
	}
	if slug == s.GetActiveThemeSlug(ctx) {
		return fmt.Errorf("cannot delete the currently active theme: %w", auth.ErrValidation)
	}
	t, ok := s.registry.Get(slug)
	if !ok {
		return db.ErrNotFound
	}
	if t.Source != "disk" || t.DiskPath == "" {
		return fmt.Errorf("cannot delete built-in embedded theme %q: %w", slug, auth.ErrValidation)
	}

	absRoot, err := filepath.Abs(s.registry.ThemesDir())
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(t.DiskPath)
	if err != nil || !isPathWithinRoot(absRoot, absTarget) {
		return ErrZipSlip
	}
	if err := os.RemoveAll(absTarget); err != nil {
		return fmt.Errorf("removing theme directory: %w", err)
	}
	if err := s.registry.Reload(); err != nil {
		return err
	}
	s.InvalidateCache(ctx)
	s.audit(ctx, actor, "theme.deleted", "theme", slug, nil, ip)
	return nil
}

// ReadThemeAsset safely reads a static asset under assets/ or screenshot.png from a theme.
func (s *Service) ReadThemeAsset(slug, relPath string) ([]byte, string, error) {
	if err := ValidateSlug(slug); err != nil {
		return nil, "", err
	}
	t, ok := s.registry.Get(slug)
	if !ok {
		return nil, "", db.ErrNotFound
	}

	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(relPath, "\\", "/")), "/")
	if clean == "" || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
		return nil, "", ErrZipSlip
	}
	if clean != "screenshot.png" && !strings.HasPrefix(clean, "assets/") {
		return nil, "", db.ErrNotFound
	}

	data, err := fs.ReadFile(t.FS, clean)
	if err != nil {
		return nil, "", db.ErrNotFound
	}
	return data, clean, nil
}

// RenderPublicPath resolves a public URL path, checks the per-page HTML cache, and renders via SSR.
func (s *Service) RenderPublicPath(ctx context.Context, urlPath string) (RenderResult, error) {
	cleanPath := "/" + strings.Trim(strings.TrimSpace(urlPath), "/")
	if cleanPath == "/" {
		cleanPath = "/"
	}

	if cached, ok := s.cache.Get(cleanPath); ok {
		return RenderResult{
			HTML:     cached.HTML,
			Status:   cached.Status,
			CacheHit: true,
		}, nil
	}

	theme, err := s.ActiveTheme(ctx)
	if err != nil {
		return RenderResult{}, err
	}
	tokens, err := s.GetEffectiveTokens(ctx, theme.Manifest.Slug)
	if err != nil {
		return RenderResult{}, err
	}
	site := s.buildSiteContext(ctx, theme.Manifest.Slug, cleanPath)

	headerSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotHeader)
	footerSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotFooter)

	in := PageRenderInput{
		CurrentPath: cleanPath,
		Theme:       theme,
		Tokens:      tokens,
		Site:        site,
		HeaderJSON:  headerSlot.Layout,
		FooterJSON:  footerSlot.Layout,
	}
	status := 200
	var cacheContentID string

	switch {
	case cleanPath == "/":
		homeSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotHome)
		in.Title = site.SiteTitle
		in.Description = site.SiteTagline
		in.MainJSON = homeSlot.Layout

	case cleanPath == "/blog":
		archiveSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotArchive)
		posts, _ := s.store.ListPublishedContents(ctx, content.TypePost, 50)
		in.Title = "Blog — " + site.SiteTitle
		in.Description = site.SiteTagline
		in.Archive = RenderArchive{Title: "Blog", Description: site.SiteTagline}
		in.Posts = s.renderer.hydrateRenderPosts(ctx, posts)
		in.MainJSON = archiveSlot.Layout

	case strings.HasPrefix(cleanPath, "/blog/"):
		slug := strings.TrimPrefix(cleanPath, "/blog/")
		c, err := s.store.GetContentBySlug(ctx, content.TypePost, slug)
		if err != nil || c.Status != content.StatusPublished {
			status = 404
			s.populate404(ctx, theme.Manifest.Slug, site, &in)
		} else {
			singleSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotSinglePost)
			rp := s.renderer.toRenderPost(ctx, c)
			bodyHTML, bodyErr := s.renderer.RenderContentBody(ctx, theme, c, site)
			if bodyErr != nil {
				return RenderResult{}, bodyErr
			}
			rp.BodyHTML = bodyHTML
			in.Post = &rp
			in.MainJSON = singleSlot.Layout
			applySEO(&in, c, site)
			cacheContentID = c.ID
		}

	case strings.HasPrefix(cleanPath, "/category/"):
		slug := strings.TrimPrefix(cleanPath, "/category/")
		posts, term, err := s.store.ListPublishedContentsByTermSlug(ctx, content.TaxonomyCategory, slug, 50)
		if err != nil {
			status = 404
			s.populate404(ctx, theme.Manifest.Slug, site, &in)
		} else {
			archiveSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotArchive)
			in.Title = term.Name + " — " + site.SiteTitle
			in.Description = term.Description
			in.Archive = RenderArchive{Title: term.Name, Description: term.Description, Taxonomy: content.TaxonomyCategory, Slug: term.Slug}
			in.Posts = s.renderer.hydrateRenderPosts(ctx, posts)
			in.MainJSON = archiveSlot.Layout
		}

	case strings.HasPrefix(cleanPath, "/tag/"):
		slug := strings.TrimPrefix(cleanPath, "/tag/")
		posts, term, err := s.store.ListPublishedContentsByTermSlug(ctx, content.TaxonomyTag, slug, 50)
		if err != nil {
			status = 404
			s.populate404(ctx, theme.Manifest.Slug, site, &in)
		} else {
			archiveSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotArchive)
			in.Title = "#" + term.Name + " — " + site.SiteTitle
			in.Description = term.Description
			in.Archive = RenderArchive{Title: "#" + term.Name, Description: term.Description, Taxonomy: content.TaxonomyTag, Slug: term.Slug}
			in.Posts = s.renderer.hydrateRenderPosts(ctx, posts)
			in.MainJSON = archiveSlot.Layout
		}

	default:
		slug := strings.TrimPrefix(cleanPath, "/")
		c, err := s.store.GetContentBySlug(ctx, content.TypePage, slug)
		if err != nil || c.Status != content.StatusPublished {
			status = 404
			s.populate404(ctx, theme.Manifest.Slug, site, &in)
		} else {
			applySEO(&in, c, site)
			cacheContentID = c.ID
			if c.EditorMode == content.EditorVisual {
				in.MainJSON = json.RawMessage(c.LayoutJSON)
			} else {
				singleSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotSinglePost)
				rp := s.renderer.toRenderPost(ctx, c)
				bodyHTML, bodyErr := s.renderer.RenderContentBody(ctx, theme, c, site)
				if bodyErr != nil {
					return RenderResult{}, bodyErr
				}
				rp.BodyHTML = bodyHTML
				in.Post = &rp
				in.MainJSON = singleSlot.Layout
			}
		}
	}

	rendered, err := s.renderer.RenderPage(ctx, in)
	if err != nil {
		return RenderResult{}, err
	}

	s.cache.Set(cleanPath, status, rendered)
	if cacheContentID != "" && status == 200 {
		_ = s.store.UpdateContentHTMLCache(ctx, cacheContentID, string(rendered))
	}

	return RenderResult{
		HTML:     rendered,
		Status:   status,
		CacheHit: false,
	}, nil
}

// RenderContentPreview renders a draft or unsaved page/post using the active theme without caching.
func (s *Service) RenderContentPreview(ctx context.Context, c db.Content) ([]byte, error) {
	theme, err := s.ActiveTheme(ctx)
	if err != nil {
		return nil, err
	}
	tokens, err := s.GetEffectiveTokens(ctx, theme.Manifest.Slug)
	if err != nil {
		return nil, err
	}

	cleanPath := "/" + strings.Trim(strings.TrimSpace(c.Slug), "/")
	if c.Type == content.TypePost {
		cleanPath = "/blog/" + strings.Trim(strings.TrimSpace(c.Slug), "/")
	}
	site := s.buildSiteContext(ctx, theme.Manifest.Slug, cleanPath)

	headerSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotHeader)
	footerSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotFooter)

	in := PageRenderInput{
		CurrentPath: cleanPath,
		Theme:       theme,
		Tokens:      tokens,
		Site:        site,
		HeaderJSON:  headerSlot.Layout,
		FooterJSON:  footerSlot.Layout,
	}

	applySEO(&in, c, site)
	in.NoIndex = true

	if c.Type == content.TypePage && c.EditorMode == content.EditorVisual {
		in.MainJSON = json.RawMessage(c.LayoutJSON)
	} else {
		singleSlot, _ := s.GetTemplate(ctx, theme.Manifest.Slug, SlotSinglePost)
		rp := s.renderer.toRenderPost(ctx, c)
		bodyHTML, bodyErr := s.renderer.RenderContentBody(ctx, theme, c, site)
		if bodyErr != nil {
			return nil, bodyErr
		}
		rp.BodyHTML = bodyHTML
		in.Post = &rp
		in.MainJSON = singleSlot.Layout
	}

	return s.renderer.RenderPage(ctx, in)
}

func (s *Service) populate404(ctx context.Context, themeSlug string, site SiteContext, in *PageRenderInput) {
	notFoundSlot, _ := s.GetTemplate(ctx, themeSlug, SlotPage404)
	in.Title = "Page Not Found — " + site.SiteTitle
	in.NoIndex = true
	in.IsPage404 = true
	in.MainJSON = notFoundSlot.Layout
}

func applySEO(in *PageRenderInput, c db.Content, site SiteContext) {
	var seo content.SEOConfig
	if c.SEOJSON != "" {
		_ = json.Unmarshal([]byte(c.SEOJSON), &seo)
	}
	if strings.TrimSpace(seo.Title) != "" {
		in.Title = seo.Title
	} else {
		in.Title = c.Title + " — " + site.SiteTitle
	}
	if strings.TrimSpace(seo.Description) != "" {
		in.Description = seo.Description
	} else {
		in.Description = c.Excerpt
	}
	in.Canonical = seo.CanonicalURL
	in.NoIndex = seo.NoIndex
}

func (s *Service) buildSiteContext(ctx context.Context, themeSlug, currentPath string) SiteContext {
	sc := SiteContext{
		SiteTitle:   "ZeroBlocks",
		SiteTagline: "Single-binary Go CMS",
		ActiveTheme: themeSlug,
		CurrentPath: currentPath,
	}
	if s.settings != nil {
		if info, err := s.settings.GetPublicSiteInfo(ctx); err == nil {
			if info.SiteTitle != "" {
				sc.SiteTitle = info.SiteTitle
			}
			sc.SiteTagline = info.SiteTagline
			sc.SiteURL = info.SiteURL
		}
	}
	return sc
}

func (s *Service) toThemeView(ctx context.Context, t *Theme, active bool) ThemeView {
	effectiveTokens, err := s.GetEffectiveTokens(ctx, t.Manifest.Slug)
	if err != nil {
		effectiveTokens = t.Manifest.Tokens
	}
	blocks := make([]BlockManifest, 0, len(t.Blocks))
	for _, b := range t.Blocks {
		blocks = append(blocks, b.Manifest)
	}
	sort.Slice(blocks, func(i, j int) bool {
		if blocks[i].Category != blocks[j].Category {
			return blocks[i].Category < blocks[j].Category
		}
		return blocks[i].Name < blocks[j].Name
	})

	var screenshotURL string
	if t.Manifest.Screenshot != "" {
		screenshotURL = "/themes/" + t.Manifest.Slug + "/" + t.Manifest.Screenshot
	}

	return ThemeView{
		Slug:          t.Manifest.Slug,
		Name:          t.Manifest.Name,
		Version:       t.Manifest.Version,
		Author:        t.Manifest.Author,
		Description:   t.Manifest.Description,
		Source:        t.Source,
		Active:        active,
		ScreenshotURL: screenshotURL,
		Tokens:        effectiveTokens,
		DefaultTokens: t.Manifest.Tokens,
		MenuSlots:     t.Manifest.MenuSlots,
		Presets:       t.Manifest.Presets,
		Stylesheets:   t.Manifest.Stylesheets,
		Blocks:        blocks,
	}
}

func (s *Service) audit(ctx context.Context, actor *auth.Principal, action, resourceType, resourceID string, meta map[string]any, ip string) {
	if s.store == nil || actor == nil {
		return
	}
	metaJSON := "{}"
	if meta != nil {
		if b, err := json.Marshal(meta); err == nil {
			metaJSON = string(b)
		}
	}
	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		MetaJSON:     metaJSON,
		IP:           ip,
		CreatedAt:    time.Now().UTC(),
	})
}

func tokenSettingKey(slug string) string {
	return "theme_tokens_" + slug
}

func slotDisplayName(slot string) string {
	switch slot {
	case SlotHeader:
		return "Global Header"
	case SlotFooter:
		return "Global Footer"
	case SlotHome:
		return "Homepage"
	case SlotSinglePost:
		return "Single Post"
	case SlotArchive:
		return "Archive Listing"
	case SlotPage404:
		return "404 Not Found"
	default:
		return slot
	}
}

func defaultFallbackSlotLayout(slot string) json.RawMessage {
	switch slot {
	case SlotHeader:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"site_header","props":{"menu_location":"primary","show_tagline":false}}]}`)
	case SlotFooter:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"site_footer","props":{"menu_location":"footer","show_rss":true}}]}`)
	case SlotHome:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"hero","props":{"heading":"Welcome to ZeroBlocks","subheading":"Fast, accessible publishing powered by a single Go binary.","cta_label":"Browse Posts","cta_url":"/blog"}},{"type":"post_grid","props":{"heading":"Latest Posts","count":6,"columns":"3","show_excerpt":true}}]}`)
	case SlotSinglePost:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"single_post","props":{"show_author":true,"show_date":true,"show_featured_image":true}}]}`)
	case SlotArchive:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"archive","props":{"columns":"2","show_excerpt":true}}]}`)
	case SlotPage404:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[{"type":"hero","props":{"eyebrow":"404","heading":"Page not found","subheading":"The page you are looking for does not exist or has been moved.","cta_label":"Back to Home","cta_url":"/","align":"center"}}]}`)
	default:
		return json.RawMessage(`{"version":1,"editor":"visual","content":[]}`)
	}
}
