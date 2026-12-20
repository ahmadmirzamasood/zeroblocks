package plugins

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

const (
	// HookOnPostPublish runs when a post or page transitions to published.
	HookOnPostPublish = "onPostPublish"
	// HookOnPostUpdate runs when a post or page is updated.
	HookOnPostUpdate = "onPostUpdate"
	// HookOnMediaUpload runs when a media asset is uploaded.
	HookOnMediaUpload = "onMediaUpload"
	// HookOnRenderHead runs during SSR to append sanitized head snippets.
	HookOnRenderHead = "onRenderHead"
	// HookOnRenderFooter runs during SSR to append sanitized footer snippets.
	HookOnRenderFooter = "onRenderFooter"

	// CapLog grants access to the zb_log host function.
	CapLog = "log"
	// CapSettingsRead grants read access to non-secret site settings via zb_get_setting.
	CapSettingsRead = "settings.read"
	// CapHTTPOutbound grants SSRF-safe outbound HTTP POST via zb_http_post.
	CapHTTPOutbound = "http.outbound"

	// MaxPluginZipUploadBytes caps compressed plugin .zip uploads (20 MiB).
	MaxPluginZipUploadBytes = 20 << 20
	// MaxPluginZipFiles caps the number of files inside a plugin archive.
	MaxPluginZipFiles = 100
	// MaxPluginUncompressedBytes caps total extracted bytes (40 MiB).
	MaxPluginUncompressedBytes = 40 << 20
	// MaxPluginSingleFileBytes caps any single extracted file (15 MiB).
	MaxPluginSingleFileBytes = 15 << 20
)

var (
	// ValidHooks defines the supported lifecycle hook names.
	ValidHooks = map[string]bool{
		HookOnPostPublish:  true,
		HookOnPostUpdate:   true,
		HookOnMediaUpload:  true,
		HookOnRenderHead:   true,
		HookOnRenderFooter: true,
	}

	// ValidCapabilities defines the supported capability permissions.
	ValidCapabilities = map[string]bool{
		CapLog:          true,
		CapSettingsRead: true,
		CapHTTPOutbound: true,
	}

	// ErrZipSlip is returned when a plugin archive attempts path traversal or includes symlinks.
	ErrZipSlip = errors.New("zip-slip or unsafe archive entry rejected")
	// ErrDecompressionBomb is returned when a plugin archive exceeds file count or byte limits.
	ErrDecompressionBomb = errors.New("plugin archive exceeds decompression safety limits")

	pluginIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
)

// Manifest describes a WASM plugin's plugin.json file.
type Manifest struct {
	ID               string   `json:"id"`
	Name             string   `json:"name,omitempty"`
	Description      string   `json:"description,omitempty"`
	Author           string   `json:"author,omitempty"`
	Version          string   `json:"version"`
	Entrypoint       string   `json:"entrypoint"`
	Permissions      []string `json:"permissions"`
	Hooks            []string `json:"hooks"`
	MemoryLimitPages uint32   `json:"memory_limit_pages,omitempty"`
	TimeoutMs        int      `json:"timeout_ms,omitempty"`
}

// Validate checks all required manifest fields, capability names, hook names, and entrypoint path safety.
func (m *Manifest) Validate() error {
	m.ID = strings.TrimSpace(m.ID)
	m.Version = strings.TrimSpace(m.Version)
	m.Entrypoint = strings.TrimSpace(strings.ReplaceAll(m.Entrypoint, "\\", "/"))
	if m.Name == "" {
		m.Name = m.ID
	}

	if !pluginIDPattern.MatchString(m.ID) {
		return fmt.Errorf("invalid plugin id %q: must match %s: %w", m.ID, pluginIDPattern.String(), auth.ErrValidation)
	}
	if m.Version == "" || len(m.Version) > 64 {
		return fmt.Errorf("plugin version is required (max 64 chars): %w", auth.ErrValidation)
	}
	if m.Entrypoint == "" || strings.HasPrefix(m.Entrypoint, "/") || strings.Contains(m.Entrypoint, "..") || !strings.HasSuffix(strings.ToLower(m.Entrypoint), ".wasm") {
		return fmt.Errorf("invalid plugin entrypoint %q: must be a relative .wasm path: %w", m.Entrypoint, auth.ErrValidation)
	}

	seenPerm := make(map[string]bool, len(m.Permissions))
	cleanPerms := make([]string, 0, len(m.Permissions))
	for _, p := range m.Permissions {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !ValidCapabilities[p] {
			return fmt.Errorf("unknown plugin permission %q: %w", p, auth.ErrValidation)
		}
		if !seenPerm[p] {
			seenPerm[p] = true
			cleanPerms = append(cleanPerms, p)
		}
	}
	m.Permissions = cleanPerms

	seenHook := make(map[string]bool, len(m.Hooks))
	cleanHooks := make([]string, 0, len(m.Hooks))
	for _, h := range m.Hooks {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if !ValidHooks[h] {
			return fmt.Errorf("unknown plugin hook %q: %w", h, auth.ErrValidation)
		}
		if !seenHook[h] {
			seenHook[h] = true
			cleanHooks = append(cleanHooks, h)
		}
	}
	m.Hooks = cleanHooks

	return nil
}

// ExtractAndValidatePluginZip safely extracts a plugin .zip archive into a temporary staging
// directory, validates plugin.json and the WASM entrypoint binary, and atomically installs it
// into destPluginsDir/<id>. On any failure, zero files are written to destPluginsDir.
func ExtractAndValidatePluginZip(r io.ReaderAt, size int64, destPluginsDir string) (Manifest, string, error) {
	if size <= 0 {
		return Manifest{}, "", fmt.Errorf("empty plugin archive: %w", auth.ErrValidation)
	}
	if size > MaxPluginZipUploadBytes {
		return Manifest{}, "", fmt.Errorf("plugin archive exceeds %d bytes: %w", MaxPluginZipUploadBytes, ErrDecompressionBomb)
	}
	if strings.TrimSpace(destPluginsDir) == "" {
		return Manifest{}, "", errors.New("plugins directory is not configured")
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("opening plugin zip: %w", auth.ErrValidation)
	}
	if len(zr.File) == 0 {
		return Manifest{}, "", fmt.Errorf("plugin archive contains no files: %w", auth.ErrValidation)
	}
	if len(zr.File) > MaxPluginZipFiles {
		return Manifest{}, "", fmt.Errorf("plugin archive has %d entries (max %d): %w", len(zr.File), MaxPluginZipFiles, ErrDecompressionBomb)
	}

	stripPrefix := detectSinglePluginRoot(zr.File)

	if err := os.MkdirAll(destPluginsDir, 0o750); err != nil {
		return Manifest{}, "", fmt.Errorf("creating plugins directory: %w", err)
	}
	stageDir, err := os.MkdirTemp(destPluginsDir, ".zb-plugin-stage-*")
	if err != nil {
		return Manifest{}, "", fmt.Errorf("creating plugin staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("resolving staging directory: %w", err)
	}

	var totalExtracted int64
	for _, f := range zr.File {
		relPath, err := sanitizeZipPath(f.Name, stripPrefix)
		if err != nil {
			return Manifest{}, "", err
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return Manifest{}, "", fmt.Errorf("symlink %q not allowed in plugin archive: %w", f.Name, ErrZipSlip)
		}
		if !f.FileInfo().IsDir() && !mode.IsRegular() && mode.Type() != 0 {
			return Manifest{}, "", fmt.Errorf("unsupported file mode for %q: %w", f.Name, ErrZipSlip)
		}
		if relPath == "" || relPath == "." {
			continue
		}

		targetPath := filepath.Join(absStage, filepath.FromSlash(relPath))
		if !isPathWithinRoot(absStage, targetPath) {
			return Manifest{}, "", fmt.Errorf("entry %q escapes destination root: %w", f.Name, ErrZipSlip)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o750); err != nil {
				return Manifest{}, "", fmt.Errorf("creating dir %q: %w", relPath, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
			return Manifest{}, "", fmt.Errorf("creating parent dir for %q: %w", relPath, err)
		}

		written, err := copyZipEntryLimited(f, targetPath, MaxPluginSingleFileBytes, MaxPluginUncompressedBytes-totalExtracted)
		if err != nil {
			return Manifest{}, "", err
		}
		totalExtracted += written
	}

	manifestPath := filepath.Join(absStage, "plugin.json")
	// #nosec G304 -- manifestPath is strictly inside temporary staging directory.
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("missing or unreadable plugin.json: %w", auth.ErrValidation)
	}

	var manifest Manifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return Manifest{}, "", fmt.Errorf("parsing plugin.json: %w", auth.ErrValidation)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, "", err
	}

	wasmPath := filepath.Join(absStage, filepath.FromSlash(manifest.Entrypoint))
	if !isPathWithinRoot(absStage, wasmPath) {
		return Manifest{}, "", fmt.Errorf("entrypoint %q escapes plugin root: %w", manifest.Entrypoint, ErrZipSlip)
	}
	// #nosec G304 -- wasmPath is verified inside staging root.
	wasmBytes, err := os.ReadFile(wasmPath)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("missing entrypoint %q: %w", manifest.Entrypoint, auth.ErrValidation)
	}
	// Verify WebAssembly magic header (\0asm).
	if len(wasmBytes) < 8 || string(wasmBytes[:4]) != "\x00asm" {
		return Manifest{}, "", fmt.Errorf("entrypoint %q is not a valid WebAssembly binary: %w", manifest.Entrypoint, auth.ErrValidation)
	}

	finalDir := filepath.Join(destPluginsDir, manifest.ID)
	absDestRoot, err := filepath.Abs(destPluginsDir)
	if err != nil {
		return Manifest{}, "", fmt.Errorf("resolving plugins dir: %w", err)
	}
	absFinal, err := filepath.Abs(finalDir)
	if err != nil || !isPathWithinRoot(absDestRoot, absFinal) {
		return Manifest{}, "", fmt.Errorf("invalid plugin destination id %q: %w", manifest.ID, ErrZipSlip)
	}

	if err := os.RemoveAll(finalDir); err != nil {
		return Manifest{}, "", fmt.Errorf("replacing existing plugin directory: %w", err)
	}
	if err := os.Rename(absStage, finalDir); err != nil {
		return Manifest{}, "", fmt.Errorf("installing plugin into %s: %w", finalDir, err)
	}

	return manifest, finalDir, nil
}

func detectSinglePluginRoot(files []*zip.File) string {
	for _, f := range files {
		if strings.ReplaceAll(f.Name, "\\", "/") == "plugin.json" {
			return ""
		}
	}
	var common string
	hasManifest := false
	for _, f := range files {
		normalized := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, "..") {
			return ""
		}
		parts := strings.SplitN(normalized, "/", 2)
		if len(parts) < 2 || parts[0] == "" {
			return ""
		}
		if common == "" {
			common = parts[0]
		} else if common != parts[0] {
			return ""
		}
		if parts[1] == "plugin.json" {
			hasManifest = true
		}
	}
	if hasManifest && common != "" {
		return common + "/"
	}
	return ""
}

func sanitizeZipPath(rawName, stripPrefix string) (string, error) {
	if strings.ContainsRune(rawName, '\x00') {
		return "", fmt.Errorf("zip entry contains NUL byte: %w", ErrZipSlip)
	}
	if strings.HasPrefix(rawName, "/") || strings.HasPrefix(rawName, "\\") {
		return "", fmt.Errorf("absolute path %q rejected: %w", rawName, ErrZipSlip)
	}
	if len(rawName) >= 2 && rawName[1] == ':' {
		return "", fmt.Errorf("drive-letter path %q rejected: %w", rawName, ErrZipSlip)
	}
	normalized := strings.ReplaceAll(rawName, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path traversal segment in %q rejected: %w", rawName, ErrZipSlip)
		}
	}
	if stripPrefix != "" {
		normalized = strings.TrimPrefix(normalized, stripPrefix)
	}
	cleaned := path.Clean(normalized)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("cleaned path %q escapes root: %w", rawName, ErrZipSlip)
	}
	return cleaned, nil
}

func isPathWithinRoot(rootAbs, targetAbs string) bool {
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func copyZipEntryLimited(f *zip.File, destPath string, maxSingle, remainingBudget int64) (int64, error) {
	limit := maxSingle
	if remainingBudget < limit {
		limit = remainingBudget
	}
	if limit < 0 {
		return 0, fmt.Errorf("plugin archive uncompressed cap exceeded: %w", ErrDecompressionBomb)
	}

	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("opening zip entry %q: %w", f.Name, err)
	}
	defer func() { _ = rc.Close() }()

	// #nosec G304 -- destPath is verified strictly inside temporary staging directory.
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("creating staged file %q: %w", f.Name, err)
	}
	written, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
	closeErr := out.Close()
	if copyErr != nil {
		return 0, fmt.Errorf("extracting %q: %w", f.Name, copyErr)
	}
	if closeErr != nil {
		return 0, fmt.Errorf("closing %q: %w", f.Name, closeErr)
	}
	if written > limit {
		return 0, fmt.Errorf("entry %q exceeds decompression byte limit: %w", f.Name, ErrDecompressionBomb)
	}
	return written, nil
}
