package themes

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

const (
	// SlotHeader is the global site header template slot.
	SlotHeader = "header"
	// SlotFooter is the global site footer template slot.
	SlotFooter = "footer"
	// SlotHome is the default homepage template slot.
	SlotHome = "home"
	// SlotSinglePost is the single blog post template slot.
	SlotSinglePost = "single_post"
	// SlotArchive is the blog/category/tag archive template slot.
	SlotArchive = "archive"
	// SlotPage404 is the 404 Not Found template slot.
	SlotPage404 = "page_404"

	// DefaultThemeSlug is the fallback active theme when none is configured.
	DefaultThemeSlug = "journal"
)

// ValidSlots lists all supported global template slots.
var ValidSlots = []string{
	SlotHeader,
	SlotFooter,
	SlotHome,
	SlotSinglePost,
	SlotArchive,
	SlotPage404,
}

var (
	slugRegexp      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	blockNameRegexp = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	tokenKeyRegexp  = regexp.MustCompile(`^--[a-zA-Z0-9_-]{1,64}$`)
	validFieldTypes = map[string]bool{
		"text":     true,
		"textarea": true,
		"number":   true,
		"select":   true,
		"radio":    true,
		"toggle":   true,
		"color":    true,
		"image":    true,
		"url":      true,
	}
)

// MenuSlot declares a navigation menu location supported by a theme.
type MenuSlot struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// StylePreset defines a named collection of CSS custom property token overrides.
type StylePreset struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Tokens      map[string]string `json:"tokens"`
}

// ThemeManifest represents the parsed theme.json file for a zero-build theme.
type ThemeManifest struct {
	Slug        string            `json:"slug"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Author      string            `json:"author"`
	Description string            `json:"description"`
	Screenshot  string            `json:"screenshot,omitempty"`
	Tokens      map[string]string `json:"tokens"`
	MenuSlots   []MenuSlot        `json:"menu_slots"`
	Presets     []StylePreset     `json:"presets,omitempty"`
	Stylesheets []string          `json:"stylesheets,omitempty"`
}

// BlockField defines a single configurable property in block.json.
type BlockField struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Default     any      `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

// BlockManifest represents the parsed blocks/<name>/block.json metadata file.
type BlockManifest struct {
	Name        string       `json:"name"`
	Label       string       `json:"label"`
	Category    string       `json:"category"`
	Description string       `json:"description,omitempty"`
	Icon        string       `json:"icon,omitempty"`
	Dynamic     bool         `json:"dynamic,omitempty"`
	Fields      []BlockField `json:"fields"`
}

// IsValidSlot reports whether slot is one of the supported global template slots.
func IsValidSlot(slot string) bool {
	for _, s := range ValidSlots {
		if s == slot {
			return true
		}
	}
	return false
}

// ValidateSlug checks that a theme slug is safe for URLs and filesystem directories.
func ValidateSlug(slug string) error {
	if !slugRegexp.MatchString(slug) {
		return fmt.Errorf("invalid theme slug %q (must match ^[a-z0-9][a-z0-9-]{0,62}$): %w", slug, auth.ErrValidation)
	}
	return nil
}

// ValidateTokenKey checks that a CSS custom property key is safe.
func ValidateTokenKey(key string) error {
	if !tokenKeyRegexp.MatchString(key) {
		return fmt.Errorf("invalid CSS token key %q: %w", key, auth.ErrValidation)
	}
	return nil
}

// ValidateTokenValue checks that a CSS custom property value cannot break out of a style block.
func ValidateTokenValue(val string) error {
	if len(val) > 256 {
		return fmt.Errorf("CSS token value too long: %w", auth.ErrValidation)
	}
	lower := strings.ToLower(val)
	forbidden := []string{"</style", "<script", "javascript:", "expression(", "@import", "{", "}", ";", "\x00"}
	for _, bad := range forbidden {
		if strings.Contains(lower, bad) {
			return fmt.Errorf("CSS token value contains disallowed sequence %q: %w", bad, auth.ErrValidation)
		}
	}
	return nil
}

// ValidateTokens validates a map of CSS custom property key-value pairs.
func ValidateTokens(tokens map[string]string) error {
	for k, v := range tokens {
		if err := ValidateTokenKey(k); err != nil {
			return err
		}
		if err := ValidateTokenValue(v); err != nil {
			return err
		}
	}
	return nil
}

// ValidateManifest validates theme.json metadata, tokens, presets, and stylesheet paths.
func ValidateManifest(m ThemeManifest) error {
	if err := ValidateSlug(m.Slug); err != nil {
		return err
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("theme name is required: %w", auth.ErrValidation)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("theme version is required: %w", auth.ErrValidation)
	}
	if err := ValidateTokens(m.Tokens); err != nil {
		return err
	}
	for _, preset := range m.Presets {
		if strings.TrimSpace(preset.ID) == "" || strings.TrimSpace(preset.Name) == "" {
			return fmt.Errorf("theme preset requires id and name: %w", auth.ErrValidation)
		}
		if err := ValidateTokens(preset.Tokens); err != nil {
			return fmt.Errorf("preset %q: %w", preset.ID, err)
		}
	}
	for _, sheet := range m.Stylesheets {
		if err := validateRelativeAssetPath(sheet); err != nil {
			return fmt.Errorf("invalid stylesheet %q: %w", sheet, err)
		}
	}
	if m.Screenshot != "" {
		clean := path.Clean(strings.ReplaceAll(m.Screenshot, "\\", "/"))
		if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
			return fmt.Errorf("invalid screenshot path %q: %w", m.Screenshot, auth.ErrValidation)
		}
	}
	return nil
}

// ValidateBlockManifest validates a custom block's block.json definition.
func ValidateBlockManifest(b BlockManifest) error {
	if !blockNameRegexp.MatchString(b.Name) {
		return fmt.Errorf("invalid block name %q: %w", b.Name, auth.ErrValidation)
	}
	if strings.TrimSpace(b.Label) == "" {
		return fmt.Errorf("block %q requires a label: %w", b.Name, auth.ErrValidation)
	}
	seen := make(map[string]bool, len(b.Fields))
	for _, f := range b.Fields {
		if strings.TrimSpace(f.Name) == "" {
			return fmt.Errorf("block %q has field with empty name: %w", b.Name, auth.ErrValidation)
		}
		if seen[f.Name] {
			return fmt.Errorf("block %q has duplicate field %q: %w", b.Name, f.Name, auth.ErrValidation)
		}
		seen[f.Name] = true
		if !validFieldTypes[f.Type] {
			return fmt.Errorf("block %q field %q has unsupported type %q: %w", b.Name, f.Name, f.Type, auth.ErrValidation)
		}
	}
	return nil
}

func validateRelativeAssetPath(p string) error {
	if strings.TrimSpace(p) == "" {
		return fmt.Errorf("empty asset path: %w", auth.ErrValidation)
	}
	if strings.Contains(p, "\\") || strings.HasPrefix(p, "/") {
		return fmt.Errorf("asset path must be relative: %w", auth.ErrValidation)
	}
	clean := path.Clean(p)
	if strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
		return fmt.Errorf("asset path traversal rejected: %w", auth.ErrValidation)
	}
	if !strings.HasPrefix(clean, "assets/") {
		return fmt.Errorf("stylesheet must reside under assets/: %w", auth.ErrValidation)
	}
	return nil
}
