package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

// ValidGroups lists the supported settings tabs/groups.
var ValidGroups = map[string]bool{
	"general":      true,
	"reading":      true,
	"permalinks":   true,
	"security":     true,
	"integrations": true,
}

// PublicSiteInfo exposes safe public site metadata.
type PublicSiteInfo struct {
	SiteTitle   string `json:"site_title"`
	SiteTagline string `json:"site_tagline"`
	SiteURL     string `json:"site_url"`
}

// Service manages typed site settings with RBAC enforcement.
type Service struct {
	store db.Store
}

// NewService creates a settings Service backed by store.
func NewService(store db.Store) (*Service, error) {
	if store == nil {
		return nil, errors.New("settings service requires a non-nil db.Store")
	}
	return &Service{store: store}, nil
}

// GetPublicSiteInfo returns non-sensitive site metadata for the admin shell and public header.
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
	return info, nil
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

// GetAll returns all settings grouped by tab name, merged with defaults (Admin only).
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
		if _, ok := result[row.Group]; !ok {
			result[row.Group] = map[string]any{}
		}
		var val any
		if err := json.Unmarshal([]byte(row.ValueJSON), &val); err != nil {
			continue
		}
		result[row.Group][row.Key] = val
	}
	return result, nil
}

// UpdateGroup upserts all provided key-value pairs in group (Admin only).
func (s *Service) UpdateGroup(ctx context.Context, actor *auth.Principal, group string, values map[string]any, ip string) (map[string]any, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	if !ValidGroups[group] {
		return nil, fmt.Errorf("unknown settings group %q: %w", group, auth.ErrValidation)
	}

	now := time.Now().UTC()
	for k, v := range values {
		if k == "" || len(k) > 100 {
			return nil, fmt.Errorf("invalid setting key %q: %w", k, auth.ErrValidation)
		}
		raw, err := json.Marshal(v)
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
	}

	metaBytes, _ := json.Marshal(map[string]any{"group": group, "keys": len(values)})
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
			"posts_per_page":      10,
			"homepage_mode":       "latest_posts",
			"search_index_public": true,
		},
		"permalinks": {
			"post_pattern": "/blog/:slug",
			"page_pattern": "/:slug",
		},
		"security": {
			"session_ttl_days":     7,
			"require_2fa_admins":   false,
			"registration_enabled": false,
		},
		"integrations": {
			"cloudflare_enabled":   false,
			"cloudflare_zone_id":   "",
			"cloudflare_r2_bucket": "",
			"turnstile_site_key":   "",
		},
	}
}
