// Package permalink maps posts and pages to their public URL paths, and paths back to content,
// using the patterns configured under Settings → Permalinks.
package permalink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

const (
	// DefaultPost is the post URL pattern used until an administrator changes it.
	DefaultPost = "/blog/:slug"
	// DefaultPage is the page URL pattern used until an administrator changes it.
	DefaultPage = "/:slug"

	// PostKey is the setting that holds the post URL pattern.
	PostKey = "post_pattern"
	// PageKey is the setting that holds the page URL pattern.
	PageKey = "page_pattern"
	// HistoryKey is the settings key holding previously used patterns, so old links keep redirecting.
	HistoryKey = "permalink_history"

	typePost        = "post"
	typePage        = "page"
	statusPublished = "published"
)

// reservedRoots are first path segments served by something other than posts and pages.
var reservedRoots = map[string]bool{
	"admin": true, "api": true, "assets": true, "category": true, "login": true,
	"media": true, "setup": true, "tag": true, "themes": true,
}

var literalSegment = regexp.MustCompile(`^[a-z0-9]+(?:[_-][a-z0-9]+)*$`)

// History lists patterns that were in use before the current ones.
type History struct {
	Post []string `json:"post"`
	Page []string `json:"page"`
}

// Set holds the current URL patterns and the previous ones that still redirect.
type Set struct {
	Post string
	Page string
	Old  History
}

type settingStore interface {
	GetSetting(ctx context.Context, key string) (db.Setting, error)
}

type contentStore interface {
	GetContentBySlug(ctx context.Context, contentType, slug string) (db.Content, error)
}

// Load reads the configured patterns, falling back to the defaults for missing or invalid values.
func Load(ctx context.Context, store settingStore) Set {
	set := Set{Post: DefaultPost, Page: DefaultPage}
	if p := readString(ctx, store, PostKey); ValidatePost(p) == nil {
		set.Post = p
	}
	if p := readString(ctx, store, PageKey); ValidatePage(p) == nil {
		set.Page = p
	}
	if row, err := store.GetSetting(ctx, HistoryKey); err == nil {
		_ = json.Unmarshal([]byte(row.ValueJSON), &set.Old)
	}
	set.Old.Post = previous(append(set.Old.Post, DefaultPost), set.Post)
	set.Old.Page = previous(append(set.Old.Page, DefaultPage), set.Page)
	return set
}

func readString(ctx context.Context, store settingStore, key string) string {
	row, err := store.GetSetting(ctx, key)
	if err != nil {
		return ""
	}
	var v string
	_ = json.Unmarshal([]byte(row.ValueJSON), &v)
	return v
}

// previous removes duplicates and the current pattern from patterns.
func previous(patterns []string, current string) []string {
	var out []string
	for _, p := range patterns {
		if p != current && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// ValidatePost checks a post URL pattern.
func ValidatePost(pattern string) error {
	return validate(pattern, ":slug", ":year", ":month", ":day")
}

// ValidatePage checks a page URL pattern.
func ValidatePage(pattern string) error {
	return validate(pattern, ":slug")
}

func validate(pattern string, tokens ...string) error {
	if !strings.HasPrefix(pattern, "/") || len(pattern) > 200 {
		return errors.New("must start with /")
	}
	segments := strings.Split(pattern[1:], "/")
	for i, seg := range segments {
		last := i == len(segments)-1
		switch {
		case (seg == ":slug") != last:
			return errors.New("must contain :slug exactly once, at the end")
		case strings.HasPrefix(seg, ":"):
			if !slices.Contains(tokens, seg) {
				return fmt.Errorf("unsupported placeholder %q (allowed: %s)", seg, strings.Join(tokens, ", "))
			}
		case !literalSegment.MatchString(seg):
			return fmt.Errorf("segment %q may only contain lowercase letters, numbers, - and _", seg)
		case i == 0 && reservedRoots[seg]:
			return fmt.Errorf("/%s is reserved", seg)
		}
	}
	return nil
}

// Path returns the public URL path of c.
func (s Set) Path(c db.Content) string {
	if c.Type == typePost {
		return expand(s.Post, c)
	}
	return expand(s.Page, c)
}

// OldPaths returns the paths c had under previous patterns, excluding its current one.
func (s Set) OldPaths(c db.Content) []string {
	patterns := s.Old.Page
	if c.Type == typePost {
		patterns = s.Old.Post
	}
	var out []string
	for _, p := range patterns {
		if old := expand(p, c); old != s.Path(c) {
			out = append(out, old)
		}
	}
	return out
}

func expand(pattern string, c db.Content) string {
	date := c.CreatedAt
	if c.PublishedAt != nil {
		date = *c.PublishedAt
	}
	date = date.UTC()
	return strings.NewReplacer(
		":slug", strings.Trim(strings.TrimSpace(c.Slug), "/"),
		":year", date.Format("2006"),
		":month", date.Format("01"),
		":day", date.Format("02"),
	).Replace(pattern)
}

// Resolve finds the published content served at urlPath. When urlPath is an outdated address,
// redirectTo holds the current one. It returns db.ErrNotFound when nothing matches.
func (s Set) Resolve(ctx context.Context, store contentStore, urlPath string) (c db.Content, redirectTo string, err error) {
	slug := urlPath[strings.LastIndex(urlPath, "/")+1:]
	if slug == "" {
		return db.Content{}, "", db.ErrNotFound
	}
	var candidates []db.Content
	for _, contentType := range []string{typePage, typePost} {
		item, err := store.GetContentBySlug(ctx, contentType, slug)
		if errors.Is(err, db.ErrNotFound) || (err == nil && item.Status != statusPublished) {
			continue
		}
		if err != nil {
			return db.Content{}, "", fmt.Errorf("resolving %s: %w", urlPath, err)
		}
		if s.Path(item) == urlPath {
			return item, "", nil
		}
		candidates = append(candidates, item)
	}
	for _, item := range candidates {
		if slices.Contains(s.OldPaths(item), urlPath) {
			return item, s.Path(item), nil
		}
	}
	return db.Content{}, "", db.ErrNotFound
}

// SlugBlocked reports whether giving content of contentType this slug would make it unreachable:
// either the address belongs to a built-in route, or posts and pages share one pattern and the
// other type already uses the slug.
func (s Set) SlugBlocked(ctx context.Context, store contentStore, contentType, slug string) (bool, error) {
	pattern, other := s.Page, typePost
	if contentType == typePost {
		pattern, other = s.Post, typePage
	}
	if pattern == "/:slug" && (slug == "blog" || reservedRoots[slug]) {
		return true, nil
	}
	if s.Post != s.Page {
		return false, nil
	}
	_, err := store.GetContentBySlug(ctx, other, slug)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking slug %q: %w", slug, err)
	}
	return true, nil
}
