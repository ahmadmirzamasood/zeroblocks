package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
)

const encryptedValuePrefix = "enc:v1:"

// ValidGroups lists the supported settings tabs/groups.
var ValidGroups = map[string]bool{
	"general":      true,
	"reading":      true,
	"permalinks":   true,
	"security":     true,
	"integrations": true,
	"backups":      true,
}

// SecretSettingKeys enumerates setting keys whose values must be encrypted at rest with AES-256-GCM
// and never returned in plaintext via GetAll.
var SecretSettingKeys = map[string]bool{
	"cloudflare_api_token":            true,
	"cloudflare_r2_access_key_id":     true,
	"cloudflare_r2_secret_access_key": true,
	"turnstile_secret_key":            true,
	"backup_passphrase":               true,
	"smtp_password":                   true,
}

// PublicSiteInfo exposes safe public site metadata.
type PublicSiteInfo struct {
	SiteTitle        string `json:"site_title"`
	SiteTagline      string `json:"site_tagline"`
	SiteURL          string `json:"site_url"`
	TurnstileEnabled bool   `json:"turnstile_enabled"`
	TurnstileSiteKey string `json:"turnstile_site_key,omitempty"`
}

// CloudflareSettings holds decrypted Cloudflare integration settings for backend adapters.
type CloudflareSettings struct {
	Enabled           bool
	AccountID         string
	ZoneID            string
	APIToken          string
	R2Bucket          string
	R2Endpoint        string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2BackupPrefix    string
	TurnstileSiteKey  string
	TurnstileSecret   string
	TrustedProxyCIDRs []string
	BackupSchedule    string
	BackupEncrypt     bool
	BackupPassphrase  string
}

// ServiceOptions configures a settings Service with optional encryption and HTTP client overrides.
type ServiceOptions struct {
	Store      db.Store
	SecretBox  *auth.SecretBox
	HTTPClient *http.Client
	Purger     CachePurger
	Captcha    CaptchaProvider
	// DisableTurnstile turns the login challenge off regardless of saved settings, to recover from bad keys.
	DisableTurnstile bool
}

// Service manages typed site settings, encrypted secrets, and optional Cloudflare adapters.
type Service struct {
	store      db.Store
	secretBox  *auth.SecretBox
	httpClient *http.Client
	purger     CachePurger
	captcha    CaptchaProvider

	turnstileDisabled bool
}

// NewService creates a settings Service backed by store (backward-compatible helper).
func NewService(store db.Store) (*Service, error) {
	return NewServiceWithOptions(ServiceOptions{Store: store})
}

// NewServiceWithOptions creates a settings Service with AES-256-GCM secret encryption and adapter overrides.
func NewServiceWithOptions(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("settings service requires a non-nil db.Store")
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Service{
		store:      opts.Store,
		secretBox:  opts.SecretBox,
		httpClient: httpClient,
		purger:     opts.Purger,
		captcha:    opts.Captcha,

		turnstileDisabled: opts.DisableTurnstile,
	}, nil
}

// GetPublicSiteInfo returns non-sensitive site metadata for the admin shell, login page, and public header.
func (s *Service) GetPublicSiteInfo(ctx context.Context) (PublicSiteInfo, error) {
	info := PublicSiteInfo{
		SiteTitle:   "ZeroBlocks",
		SiteTagline: "Single-binary Go CMS",
		SiteURL:     "",
	}
	rows, err := s.store.ListSettingsByGroup(ctx, "general")
	if err != nil {
		return info, fmt.Errorf("loading public site info: %w", err)
	}
	for _, row := range rows {
		var str string
		if err := json.Unmarshal([]byte(row.ValueJSON), &str); err != nil {
			continue
		}
		switch row.Key {
		case "site_title":
			if str != "" {
				info.SiteTitle = str
			}
		case "site_tagline":
			info.SiteTagline = str
		case "site_url":
			info.SiteURL = str
		}
	}

	cf := s.GetCloudflareConfig(ctx)
	if s.turnstileActive(cf) {
		info.TurnstileEnabled = true
		info.TurnstileSiteKey = cf.TurnstileSiteKey
	}

	return info, nil
}

func (s *Service) turnstileActive(cf CloudflareSettings) bool {
	return !s.turnstileDisabled && cf.Enabled && cf.TurnstileSiteKey != "" && cf.TurnstileSecret != ""
}

// TurnstileEnabled reports whether signing in requires a Cloudflare Turnstile challenge.
func (s *Service) TurnstileEnabled(ctx context.Context) bool {
	return s.turnstileActive(s.GetCloudflareConfig(ctx))
}

// IsSearchIndexPublic reports whether search engines are allowed to index the site (defaults to true).
func (s *Service) IsSearchIndexPublic(ctx context.Context) bool {
	row, err := s.store.GetSetting(ctx, "search_index_public")
	if err != nil {
		return true
	}
	var allowed bool
	if err := json.Unmarshal([]byte(row.ValueJSON), &allowed); err != nil {
		return true
	}
	return allowed
}

// GetPublicSetting returns a non-secret setting string by key for sandboxed plugins.
func (s *Service) GetPublicSetting(ctx context.Context, key string) (string, bool) {
	if SecretSettingKeys[key] {
		return "", false
	}
	row, err := s.store.GetSetting(ctx, key)
	if err != nil {
		return "", false
	}
	var str string
	if err := json.Unmarshal([]byte(row.ValueJSON), &str); err == nil {
		return str, true
	}
	return row.ValueJSON, true
}

// GetAll returns all settings grouped by tab name, merged with defaults (Admin only).
// Secret keys are redacted to "" with companion "<key>_set": bool flags so secrets are never exposed.
func (s *Service) GetAll(ctx context.Context, actor *auth.Principal) (map[string]map[string]any, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}

	result := defaultSettings()
	rows, err := s.store.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing settings: %w", err)
	}

	for _, row := range rows {
		if retiredKeys[row.Key] || row.Key == permalink.HistoryKey {
			continue
		}
		if _, ok := result[row.Group]; !ok {
			result[row.Group] = map[string]any{}
		}
		var val any
		if err := json.Unmarshal([]byte(row.ValueJSON), &val); err != nil {
			continue
		}
		if SecretSettingKeys[row.Key] {
			strVal, _ := val.(string)
			result[row.Group][row.Key] = ""
			result[row.Group][row.Key+"_set"] = strings.TrimSpace(strVal) != ""
			continue
		}
		result[row.Group][row.Key] = val
	}
	return result, nil
}

// UpdateGroup upserts all provided key-value pairs in group (Admin only).
// Secret keys are encrypted at rest with AES-256-GCM; empty string values preserve existing secrets.
func (s *Service) UpdateGroup(ctx context.Context, actor *auth.Principal, group string, values map[string]any, ip string) (map[string]any, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	if !ValidGroups[group] {
		return nil, fmt.Errorf("unknown settings group %q: %w", group, auth.ErrValidation)
	}

	if err := s.validateValues(ctx, actor, values); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if err := s.recordPermalinkHistory(ctx, values, now); err != nil {
		return nil, err
	}
	savedKeys := 0
	for k, v := range values {
		if retiredKeys[k] {
			continue
		}
		// Ignore synthetic redaction flags sent back by the UI.
		if strings.HasSuffix(k, "_set") && SecretSettingKeys[strings.TrimSuffix(k, "_set")] {
			continue
		}

		storeVal := v
		if SecretSettingKeys[k] {
			strVal, ok := v.(string)
			if !ok {
				continue
			}
			trimmed := strings.TrimSpace(strVal)
			if trimmed == "" {
				// Empty secret submission preserves the existing encrypted secret.
				continue
			}
			enc, err := s.encryptSecret(trimmed)
			if err != nil {
				return nil, fmt.Errorf("encrypting secret %s: %w", k, err)
			}
			storeVal = encryptedValuePrefix + enc
		}

		raw, err := json.Marshal(storeVal)
		if err != nil {
			return nil, fmt.Errorf("encoding setting %s: %w", k, auth.ErrValidation)
		}
		if err := s.store.UpsertSetting(ctx, db.Setting{
			Key:       k,
			ValueJSON: string(raw),
			Group:     group,
			UpdatedAt: now,
		}); err != nil {
			return nil, fmt.Errorf("saving setting %s: %w", k, err)
		}
		savedKeys++
	}

	metaBytes, _ := json.Marshal(map[string]any{"group": group, "keys": savedKeys})
	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "settings.updated",
		ResourceType: "settings",
		ResourceID:   group,
		MetaJSON:     string(metaBytes),
		IP:           ip,
		CreatedAt:    now,
	})

	all, err := s.GetAll(ctx, actor)
	if err != nil {
		return nil, err
	}
	return all[group], nil
}

// GetCloudflareConfig loads and decrypts Cloudflare integration and backup settings.
func (s *Service) GetCloudflareConfig(ctx context.Context) CloudflareSettings {
	cfg := CloudflareSettings{
		R2BackupPrefix: "backups/",
	}
	rows, err := s.store.ListSettings(ctx)
	if err != nil {
		return cfg
	}
	for _, row := range rows {
		if row.Group != "integrations" && row.Group != "backups" {
			continue
		}
		switch row.Key {
		case "cloudflare_enabled":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.Enabled)
		case "cloudflare_account_id":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.AccountID)
		case "cloudflare_zone_id":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.ZoneID)
		case "cloudflare_api_token":
			cfg.APIToken = s.decodeSecretJSON(row.ValueJSON)
		case "cloudflare_r2_bucket":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.R2Bucket)
		case "cloudflare_r2_endpoint":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.R2Endpoint)
		case "cloudflare_r2_access_key_id":
			cfg.R2AccessKeyID = s.decodeSecretJSON(row.ValueJSON)
		case "cloudflare_r2_secret_access_key":
			cfg.R2SecretAccessKey = s.decodeSecretJSON(row.ValueJSON)
		case "cloudflare_r2_backup_prefix":
			if p := decodeStringJSON(row.ValueJSON); p != "" {
				cfg.R2BackupPrefix = p
			}
		case "turnstile_site_key":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.TurnstileSiteKey)
		case "turnstile_secret_key":
			cfg.TurnstileSecret = s.decodeSecretJSON(row.ValueJSON)
		case "trusted_proxy_cidrs":
			raw := decodeStringJSON(row.ValueJSON)
			for _, part := range strings.Split(raw, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					cfg.TrustedProxyCIDRs = append(cfg.TrustedProxyCIDRs, trimmed)
				}
			}
		case "backup_schedule":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.BackupSchedule)
		case "backup_encrypt":
			_ = json.Unmarshal([]byte(row.ValueJSON), &cfg.BackupEncrypt)
		case "backup_passphrase":
			cfg.BackupPassphrase = s.decodeSecretJSON(row.ValueJSON)
		}
	}
	return cfg
}

func (s *Service) encryptSecret(plain string) (string, error) {
	if s.secretBox == nil {
		return "", errors.New("secret encryption box not configured")
	}
	return s.secretBox.Encrypt(plain)
}

func (s *Service) decodeSecretJSON(valueJSON string) string {
	raw := decodeStringJSON(valueJSON)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, encryptedValuePrefix) {
		if s.secretBox == nil {
			return ""
		}
		plain, err := s.secretBox.Decrypt(strings.TrimPrefix(raw, encryptedValuePrefix))
		if err != nil {
			return ""
		}
		return plain
	}
	return raw
}

func decodeStringJSON(valueJSON string) string {
	var s string
	if err := json.Unmarshal([]byte(valueJSON), &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func defaultSettings() map[string]map[string]any {
	return map[string]map[string]any{
		"general": {
			"site_title":   "ZeroBlocks",
			"site_tagline": "Fast, single-binary Go CMS",
			"site_url":     "",
			"timezone":     "UTC",
			"language":     "en",
		},
		"reading": {
			"posts_per_page":      DefaultPostsPerPage,
			"homepage_mode":       HomepageLatestPosts,
			"homepage_page_id":    "",
			"search_index_public": true,
		},
		"permalinks": {
			permalink.PostKey: permalink.DefaultPost,
			permalink.PageKey: permalink.DefaultPage,
		},
		"security": {
			"session_ttl_days":   7,
			"require_2fa_admins": false,
		},
		"integrations": {
			"cloudflare_enabled":                  false,
			"cloudflare_account_id":               "",
			"cloudflare_zone_id":                  "",
			"cloudflare_api_token":                "",
			"cloudflare_api_token_set":            false,
			"cloudflare_r2_bucket":                "",
			"cloudflare_r2_endpoint":              "",
			"cloudflare_r2_access_key_id":         "",
			"cloudflare_r2_access_key_id_set":     false,
			"cloudflare_r2_secret_access_key":     "",
			"cloudflare_r2_secret_access_key_set": false,
			"cloudflare_r2_backup_prefix":         "backups/",
			"turnstile_site_key":                  "",
			"turnstile_secret_key":                "",
			"turnstile_secret_key_set":            false,
			"trusted_proxy_cidrs":                 "",
		},
		"backups": {
			"backup_schedule":       "off",
			"backup_encrypt":        false,
			"backup_passphrase":     "",
			"backup_passphrase_set": false,
		},
	}
}
