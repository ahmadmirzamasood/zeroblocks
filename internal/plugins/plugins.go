package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
)

// PluginView is the API representation of an installed WASM plugin.
type PluginView struct {
	ID                 string         `json:"id"`
	Slug               string         `json:"slug"`
	Name               string         `json:"name"`
	Description        string         `json:"description"`
	Author             string         `json:"author"`
	Version            string         `json:"version"`
	Entrypoint         string         `json:"entrypoint"`
	Enabled            bool           `json:"enabled"`
	Permissions        []string       `json:"permissions"`
	GrantedPermissions []string       `json:"granted_permissions"`
	Hooks              []string       `json:"hooks"`
	Config             map[string]any `json:"config"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// PostHookPayload is the typed JSON payload sent to onPostPublish and onPostUpdate hooks.
type PostHookPayload struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	AuthorID  string    `json:"author_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MediaHookPayload is the typed JSON payload sent to onMediaUpload hooks.
type MediaHookPayload struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	URL       string `json:"url"`
}

// RenderHookPayload is the typed JSON payload sent to onRenderHead and onRenderFooter hooks.
type RenderHookPayload struct {
	Path      string `json:"path"`
	Title     string `json:"title"`
	ThemeSlug string `json:"theme_slug"`
}

// ServiceOptions configures the plugin and webhook Service.
type ServiceOptions struct {
	Store            db.Store
	SecretBox        *auth.SecretBox
	PluginsDir       string
	Logger           *slog.Logger
	SettingLookup    SettingLookupFunc
	HTTPClient       *http.Client
	WebhookBaseDelay time.Duration
	OnChange         func()
}

// Service manages sandboxed WASM plugins, lifecycle hooks, and outgoing HMAC webhooks.
type Service struct {
	store            db.Store
	secretBox        *auth.SecretBox
	pluginsDir       string
	logger           *slog.Logger
	settingLookup    SettingLookupFunc
	httpClient       *http.Client
	webhookBaseDelay time.Duration
	onChange         func()
	renderSanitizer  *bluemonday.Policy
}

// NewService creates a new plugins & webhooks Service.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("plugins service requires a non-nil db.Store")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = netutil.NewSafeHTTPClient(netutil.SafeClientOptions{
			Timeout: 10 * time.Second,
		})
	}
	baseDelay := opts.WebhookBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultWebhookBaseDelay
	}

	// Sanitize HTML returned by onRenderHead / onRenderFooter hooks so plugins cannot inject untrusted scripts.
	policy := bluemonday.UGCPolicy()
	policy.AllowElements("meta", "link")
	policy.AllowAttrs("name", "content", "property", "charset").OnElements("meta")
	policy.AllowAttrs("rel", "href", "type", "title").OnElements("link")

	return &Service{
		store:            opts.Store,
		secretBox:        opts.SecretBox,
		pluginsDir:       opts.PluginsDir,
		logger:           logger,
		settingLookup:    opts.SettingLookup,
		httpClient:       httpClient,
		webhookBaseDelay: baseDelay,
		onChange:         opts.OnChange,
		renderSanitizer:  policy,
	}, nil
}

// InstallPluginZip validates and installs a plugin .zip archive (Admin only).
// Newly installed plugins start disabled with zero granted permissions until explicitly approved by an Admin.
func (s *Service) InstallPluginZip(ctx context.Context, actor *auth.Principal, r io.ReaderAt, size int64, ip string) (PluginView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return PluginView{}, err
	}
	manifest, _, err := ExtractAndValidatePluginZip(r, size, s.pluginsDir)
	if err != nil {
		return PluginView{}, err
	}

	permsJSON, _ := json.Marshal(manifest.Permissions)
	hooksJSON, _ := json.Marshal(manifest.Hooks)
	now := time.Now().UTC()

	// Preserve existing granted permissions (intersected with newly declared ones) on upgrade.
	grantedJSON := "[]"
	enabled := false
	if existing, err := s.store.GetPluginByID(ctx, manifest.ID); err == nil {
		var prevGranted []string
		_ = json.Unmarshal([]byte(existing.GrantedPermissionsJSON), &prevGranted)
		allowed := intersectCapabilities(manifest.Permissions, prevGranted)
		kept := make([]string, 0, len(allowed))
		for k := range allowed {
			kept = append(kept, k)
		}
		b, _ := json.Marshal(kept)
		grantedJSON = string(b)
		enabled = existing.Enabled
	}

	rec := db.Plugin{
		ID:                     manifest.ID,
		Slug:                   manifest.ID,
		Name:                   manifest.Name,
		Description:            manifest.Description,
		Author:                 manifest.Author,
		Version:                manifest.Version,
		Entrypoint:             manifest.Entrypoint,
		Enabled:                enabled,
		PermissionsJSON:        string(permsJSON),
		GrantedPermissionsJSON: grantedJSON,
		HooksJSON:              string(hooksJSON),
		ConfigJSON:             "{}",
		CreatedAt:              now,
		UpdatedAt:              now,
	}
	if err := s.store.UpsertPlugin(ctx, rec); err != nil {
		return PluginView{}, fmt.Errorf("saving installed plugin: %w", err)
	}

	s.audit(ctx, actor.User.ID, "plugin.installed", "plugin", manifest.ID, map[string]any{
		"version":     manifest.Version,
		"permissions": manifest.Permissions,
		"hooks":       manifest.Hooks,
	}, ip)

	saved, err := s.store.GetPluginByID(ctx, manifest.ID)
	if err != nil {
		return PluginView{}, err
	}
	return toPluginView(saved), nil
}

// ListPlugins returns all installed plugins (Admin only).
func (s *Service) ListPlugins(ctx context.Context, actor *auth.Principal) ([]PluginView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	rows, err := s.store.ListPlugins(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PluginView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPluginView(r))
	}
	return out, nil
}

// SetPluginEnabled enables or disables an installed plugin (Admin only).
func (s *Service) SetPluginEnabled(ctx context.Context, actor *auth.Principal, id string, enabled bool, ip string) (PluginView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return PluginView{}, err
	}
	if err := s.store.UpdatePluginEnabled(ctx, id, enabled, time.Now().UTC()); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return PluginView{}, auth.ErrNotFound
		}
		return PluginView{}, err
	}
	action := "plugin.disabled"
	if enabled {
		action = "plugin.enabled"
	}
	s.audit(ctx, actor.User.ID, action, "plugin", id, map[string]any{"enabled": enabled}, ip)
	if s.onChange != nil {
		s.onChange()
	}
	updated, err := s.store.GetPluginByID(ctx, id)
	if err != nil {
		return PluginView{}, err
	}
	return toPluginView(updated), nil
}

// SetPluginPermissions updates the admin-granted capabilities for a plugin (Admin only).
// Only capabilities declared by the plugin manifest can be granted.
func (s *Service) SetPluginPermissions(ctx context.Context, actor *auth.Principal, id string, granted []string, ip string) (PluginView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return PluginView{}, err
	}
	rec, err := s.store.GetPluginByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return PluginView{}, auth.ErrNotFound
		}
		return PluginView{}, err
	}

	var declared []string
	_ = json.Unmarshal([]byte(rec.PermissionsJSON), &declared)
	declSet := make(map[string]bool, len(declared))
	for _, p := range declared {
		declSet[p] = true
	}

	cleanGranted := make([]string, 0, len(granted))
	seen := make(map[string]bool)
	for _, g := range granted {
		g = strings.TrimSpace(g)
		if g == "" || seen[g] {
			continue
		}
		if !declSet[g] || !ValidCapabilities[g] {
			return PluginView{}, fmt.Errorf("capability %q is not declared by plugin %q: %w", g, id, auth.ErrValidation)
		}
		seen[g] = true
		cleanGranted = append(cleanGranted, g)
	}

	raw, _ := json.Marshal(cleanGranted)
	if err := s.store.UpdatePluginPermissions(ctx, id, string(raw), time.Now().UTC()); err != nil {
		return PluginView{}, err
	}
	s.audit(ctx, actor.User.ID, "plugin.permissions_updated", "plugin", id, map[string]any{
		"granted_permissions": cleanGranted,
	}, ip)
	if s.onChange != nil {
		s.onChange()
	}
	updated, err := s.store.GetPluginByID(ctx, id)
	if err != nil {
		return PluginView{}, err
	}
	return toPluginView(updated), nil
}

// DeletePlugin uninstalls a plugin from DB and disk (Admin only).
func (s *Service) DeletePlugin(ctx context.Context, actor *auth.Principal, id, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	if !pluginIDPattern.MatchString(id) {
		return fmt.Errorf("invalid plugin id: %w", auth.ErrValidation)
	}
	if err := s.store.DeletePlugin(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	if s.pluginsDir != "" {
		dir := filepath.Join(s.pluginsDir, id)
		_ = os.RemoveAll(dir)
	}
	s.audit(ctx, actor.User.ID, "plugin.deleted", "plugin", id, nil, ip)
	if s.onChange != nil {
		s.onChange()
	}
	return nil
}

// OnPostPublish triggers all enabled plugins subscribed to onPostPublish and dispatches post.published webhooks.
func (s *Service) OnPostPublish(ctx context.Context, payload PostHookPayload) {
	if s == nil {
		return
	}
	raw, _ := json.Marshal(payload)
	s.dispatchPluginHook(ctx, HookOnPostPublish, raw)
	s.DispatchWebhookEvent(ctx, "post.published", payload)
}

// OnPostUpdate triggers all enabled plugins subscribed to onPostUpdate and dispatches post.updated webhooks.
func (s *Service) OnPostUpdate(ctx context.Context, payload PostHookPayload) {
	if s == nil {
		return
	}
	raw, _ := json.Marshal(payload)
	s.dispatchPluginHook(ctx, HookOnPostUpdate, raw)
	s.DispatchWebhookEvent(ctx, "post.updated", payload)
}

// OnMediaUpload triggers all enabled plugins subscribed to onMediaUpload and dispatches media.uploaded webhooks.
func (s *Service) OnMediaUpload(ctx context.Context, payload MediaHookPayload) {
	if s == nil {
		return
	}
	raw, _ := json.Marshal(payload)
	s.dispatchPluginHook(ctx, HookOnMediaUpload, raw)
	s.DispatchWebhookEvent(ctx, "media.uploaded", payload)
}

// OnRenderHead executes enabled plugins subscribed to onRenderHead and returns sanitized HTML snippets.
func (s *Service) OnRenderHead(ctx context.Context, payload RenderHookPayload) string {
	if s == nil {
		return ""
	}
	raw, _ := json.Marshal(payload)
	return s.collectRenderSnippets(ctx, HookOnRenderHead, raw)
}

// OnRenderFooter executes enabled plugins subscribed to onRenderFooter and returns sanitized HTML snippets.
func (s *Service) OnRenderFooter(ctx context.Context, payload RenderHookPayload) string {
	if s == nil {
		return ""
	}
	raw, _ := json.Marshal(payload)
	return s.collectRenderSnippets(ctx, HookOnRenderFooter, raw)
}

func (s *Service) dispatchPluginHook(ctx context.Context, hookName string, payloadJSON []byte) {
	plugins, err := s.store.ListEnabledPlugins(ctx)
	if err != nil {
		s.logger.Error("listing enabled plugins for hook", "hook", hookName, "error", err)
		return
	}
	for _, p := range plugins {
		if !pluginDeclaresHook(p, hookName) {
			continue
		}
		if _, err := s.runPluginRecord(ctx, p, hookName, payloadJSON); err != nil {
			s.logger.Warn("plugin hook execution failed", "plugin_id", p.ID, "hook", hookName, "error", err)
		}
	}
}

func (s *Service) collectRenderSnippets(ctx context.Context, hookName string, payloadJSON []byte) string {
	plugins, err := s.store.ListEnabledPlugins(ctx)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range plugins {
		if !pluginDeclaresHook(p, hookName) {
			continue
		}
		res, err := s.runPluginRecord(ctx, p, hookName, payloadJSON)
		if err != nil {
			s.logger.Warn("render plugin hook failed", "plugin_id", p.ID, "hook", hookName, "error", err)
			continue
		}
		if trimmed := strings.TrimSpace(res.Output); trimmed != "" {
			sanitized := s.renderSanitizer.Sanitize(trimmed)
			if sanitized != "" {
				b.WriteString(sanitized)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func (s *Service) runPluginRecord(ctx context.Context, p db.Plugin, hookName string, payloadJSON []byte) (ExecutionResult, error) {
	if s.pluginsDir == "" {
		return ExecutionResult{}, errors.New("plugins directory not configured")
	}
	pluginRoot := filepath.Join(s.pluginsDir, p.ID)
	absRoot, err := filepath.Abs(pluginRoot)
	if err != nil {
		return ExecutionResult{}, err
	}
	wasmPath := filepath.Join(absRoot, filepath.FromSlash(p.Entrypoint))
	if !isPathWithinRoot(absRoot, wasmPath) {
		return ExecutionResult{}, ErrZipSlip
	}
	// #nosec G304 -- wasmPath is validated to stay inside pluginRoot.
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("reading plugin wasm %s: %w", p.ID, err)
	}

	var declared, granted []string
	_ = json.Unmarshal([]byte(p.PermissionsJSON), &declared)
	_ = json.Unmarshal([]byte(p.GrantedPermissionsJSON), &granted)

	return ExecuteWASMHook(ctx, SandboxOptions{
		PluginID:            p.ID,
		WASMBytes:           wasmBytes,
		HookName:            hookName,
		PayloadJSON:         payloadJSON,
		DeclaredPermissions: declared,
		GrantedPermissions:  granted,
		Logger:              s.logger,
		SettingLookup:       s.settingLookup,
		HTTPClient:          s.httpClient,
	})
}

func pluginDeclaresHook(p db.Plugin, hookName string) bool {
	var hooks []string
	_ = json.Unmarshal([]byte(p.HooksJSON), &hooks)
	for _, h := range hooks {
		if h == hookName {
			return true
		}
	}
	return false
}

func toPluginView(p db.Plugin) PluginView {
	var perms, granted, hooks []string
	var cfg map[string]any
	_ = json.Unmarshal([]byte(p.PermissionsJSON), &perms)
	_ = json.Unmarshal([]byte(p.GrantedPermissionsJSON), &granted)
	_ = json.Unmarshal([]byte(p.HooksJSON), &hooks)
	_ = json.Unmarshal([]byte(p.ConfigJSON), &cfg)
	if perms == nil {
		perms = []string{}
	}
	if granted == nil {
		granted = []string{}
	}
	if hooks == nil {
		hooks = []string{}
	}
	if cfg == nil {
		cfg = map[string]any{}
	}
	return PluginView{
		ID:                 p.ID,
		Slug:               p.Slug,
		Name:               p.Name,
		Description:        p.Description,
		Author:             p.Author,
		Version:            p.Version,
		Entrypoint:         p.Entrypoint,
		Enabled:            p.Enabled,
		Permissions:        perms,
		GrantedPermissions: granted,
		Hooks:              hooks,
		Config:             cfg,
		CreatedAt:          p.CreatedAt,
		UpdatedAt:          p.UpdatedAt,
	}
}

func (s *Service) audit(ctx context.Context, actorID, action, resourceType, resourceID string, meta map[string]any, ip string) {
	metaJSON := "{}"
	if len(meta) > 0 {
		if b, err := json.Marshal(meta); err == nil {
			metaJSON = string(b)
		}
	}
	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actorID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		MetaJSON:     metaJSON,
		IP:           ip,
		CreatedAt:    time.Now().UTC(),
	})
}
