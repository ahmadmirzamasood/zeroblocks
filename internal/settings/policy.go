package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
)

const (
	// DefaultPostsPerPage is the archive page size used until an administrator changes it.
	DefaultPostsPerPage = 10
	maxPostsPerPage     = 100
	maxSessionTTLDays   = 90

	// HomepageLatestPosts renders the active theme's home template at the site root.
	HomepageLatestPosts = "latest_posts"
	// HomepageStaticPage renders the chosen page at the site root.
	HomepageStaticPage = "static_page"

	keyPostsPerPage   = "posts_per_page"
	keyHomepageMode   = "homepage_mode"
	keyHomepagePageID = "homepage_page_id"
	keySessionTTLDays = "session_ttl_days"
	keyRequire2FA     = "require_2fa_admins"
)

// retiredKeys are settings older versions stored that no longer exist. They are dropped on read and write.
var retiredKeys = map[string]bool{"registration_enabled": true}

// lookup decodes the stored setting key into dst and reports whether it was set.
func (s *Service) lookup(ctx context.Context, key string, dst any) (bool, error) {
	row, err := s.store.GetSetting(ctx, key)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("loading setting %s: %w", key, err)
	}
	if err := json.Unmarshal([]byte(row.ValueJSON), dst); err != nil {
		return false, fmt.Errorf("decoding setting %s: %w", key, err)
	}
	return true, nil
}

// SessionLifetime implements auth.Policy.
func (s *Service) SessionLifetime(ctx context.Context) (time.Duration, bool) {
	var days int
	ok, err := s.lookup(ctx, keySessionTTLDays, &days)
	if err != nil || !ok || days < 1 || days > maxSessionTTLDays {
		return 0, false
	}
	return time.Duration(days) * 24 * time.Hour, true
}

// RequireAdminTOTP implements auth.Policy.
func (s *Service) RequireAdminTOTP(ctx context.Context) (bool, error) {
	var required bool
	_, err := s.lookup(ctx, keyRequire2FA, &required)
	return required, err
}

// PostsPerPage returns how many posts each blog, category, and tag archive page lists.
func (s *Service) PostsPerPage(ctx context.Context) int {
	var n int
	if ok, err := s.lookup(ctx, keyPostsPerPage, &n); err != nil || !ok || n < 1 || n > maxPostsPerPage {
		return DefaultPostsPerPage
	}
	return n
}

// HomepagePageID returns the page shown at the site root, or "" to use the theme's home template.
func (s *Service) HomepagePageID(ctx context.Context) string {
	var mode, id string
	if ok, err := s.lookup(ctx, keyHomepageMode, &mode); err != nil || !ok || mode != HomepageStaticPage {
		return ""
	}
	if _, err := s.lookup(ctx, keyHomepagePageID, &id); err != nil {
		return ""
	}
	return id
}

// validateValues rejects unusable values before anything is saved.
func (s *Service) validateValues(ctx context.Context, actor *auth.Principal, values map[string]any) error {
	invalid := func(key, problem string) error {
		return fmt.Errorf("%s %s: %w", key, problem, auth.ErrValidation)
	}
	intBetween := func(key string, v any, lo, hi int) error {
		n, ok := v.(float64)
		if i, isInt := v.(int); isInt {
			n, ok = float64(i), true
		}
		if !ok || n != math.Trunc(n) || n < float64(lo) || n > float64(hi) {
			return invalid(key, fmt.Sprintf("must be a whole number from %d to %d", lo, hi))
		}
		return nil
	}

	for k, v := range values {
		var err error
		switch k {
		case keySessionTTLDays:
			err = intBetween(k, v, 1, maxSessionTTLDays)
		case keyPostsPerPage:
			err = intBetween(k, v, 1, maxPostsPerPage)
		case keyRequire2FA:
			required, ok := v.(bool)
			switch {
			case !ok:
				err = invalid(k, "must be true or false")
			case required && !actor.User.TOTPEnabled:
				err = fmt.Errorf("set up two-factor authentication on your own account before requiring it: %w", auth.ErrValidation)
			}
		case keyHomepageMode:
			if v != HomepageLatestPosts && v != HomepageStaticPage {
				err = invalid(k, "is not a known option")
			}
		case keyHomepagePageID:
			if _, ok := v.(string); !ok {
				err = invalid(k, "must be a page ID")
			}
		case permalink.HistoryKey:
			err = invalid(k, "cannot be changed directly")
		default:
			if k == "" || len(k) > 100 {
				err = fmt.Errorf("invalid setting key %q: %w", k, auth.ErrValidation)
			}
		}
		if err != nil {
			return err
		}
	}
	if err := s.validateHomepage(ctx, values); err != nil {
		return err
	}
	return s.validatePermalinks(ctx, values)
}

// validateHomepage ensures static-page mode points at an existing page.
func (s *Service) validateHomepage(ctx context.Context, values map[string]any) error {
	_, modeChanged := values[keyHomepageMode]
	_, idChanged := values[keyHomepagePageID]
	if !modeChanged && !idChanged {
		return nil
	}
	var mode, id string
	if _, err := s.lookup(ctx, keyHomepageMode, &mode); err != nil {
		return err
	}
	if _, err := s.lookup(ctx, keyHomepagePageID, &id); err != nil {
		return err
	}
	if modeChanged {
		mode, _ = values[keyHomepageMode].(string)
	}
	if idChanged {
		id, _ = values[keyHomepagePageID].(string)
	}
	if mode != HomepageStaticPage {
		return nil
	}
	page, err := s.store.GetContentByID(ctx, id)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return fmt.Errorf("loading homepage page: %w", err)
	}
	if err != nil || page.Type != "page" {
		return fmt.Errorf("choose which page to show as the homepage: %w", auth.ErrValidation)
	}
	return nil
}

func (s *Service) validatePermalinks(ctx context.Context, values map[string]any) error {
	post, postChanged := values[permalink.PostKey]
	page, pageChanged := values[permalink.PageKey]
	if !postChanged && !pageChanged {
		return nil
	}
	next := permalink.Load(ctx, s.store)
	if postChanged {
		next.Post, _ = post.(string)
		if err := permalink.ValidatePost(next.Post); err != nil {
			return fmt.Errorf("post URL pattern %w: %w", err, auth.ErrValidation)
		}
	}
	if pageChanged {
		next.Page, _ = page.(string)
		if err := permalink.ValidatePage(next.Page); err != nil {
			return fmt.Errorf("page URL pattern %w: %w", err, auth.ErrValidation)
		}
	}
	if next.Post == next.Page {
		slug, err := s.store.FindSharedSlug(ctx)
		if err != nil {
			return err
		}
		if slug != "" {
			return fmt.Errorf("posts and pages cannot share a URL pattern while both have the slug %q: %w", slug, auth.ErrValidation)
		}
	}
	return nil
}

// recordPermalinkHistory remembers patterns that are being replaced, so their URLs keep redirecting.
func (s *Service) recordPermalinkHistory(ctx context.Context, values map[string]any, now time.Time) error {
	current := permalink.Load(ctx, s.store)
	history := current.Old
	changed := false
	if next, ok := values[permalink.PostKey].(string); ok && next != current.Post {
		history.Post = append(history.Post, current.Post)
		changed = true
	}
	if next, ok := values[permalink.PageKey].(string); ok && next != current.Page {
		history.Page = append(history.Page, current.Page)
		changed = true
	}
	if !changed {
		return nil
	}
	raw, err := json.Marshal(history)
	if err != nil {
		return fmt.Errorf("encoding permalink history: %w", err)
	}
	if err := s.store.UpsertSetting(ctx, db.Setting{
		Key: permalink.HistoryKey, ValueJSON: string(raw), Group: "permalinks", UpdatedAt: now,
	}); err != nil {
		return fmt.Errorf("saving permalink history: %w", err)
	}
	return nil
}
