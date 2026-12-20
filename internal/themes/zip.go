package themes

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

const (
	// MaxZipUploadBytes caps the compressed .zip upload size (25 MiB).
	MaxZipUploadBytes = 25 << 20
	// MaxZipFiles caps the number of entries permitted inside a theme archive.
	MaxZipFiles = 250
	// MaxZipUncompressedBytes caps total extracted bytes across all files (50 MiB).
	MaxZipUncompressedBytes = 50 << 20
	// MaxZipSingleFileBytes caps any single extracted file (10 MiB).
	MaxZipSingleFileBytes = 10 << 20
)

var (
	// ErrZipSlip is returned when an archive contains path traversal or symlink entries.
	ErrZipSlip = errors.New("zip-slip or unsafe archive entry rejected")
	// ErrDecompressionBomb is returned when an archive exceeds file count or byte limits.
	ErrDecompressionBomb = errors.New("archive exceeds decompression safety limits")
)

// ExtractAndValidateThemeZip safely extracts a .zip theme archive into a temporary staging
// directory, validates theme.json + blocks + templates, and atomically installs it into
// destThemesDir/<slug>. On any validation or security failure, zero files are written to destThemesDir.
func ExtractAndValidateThemeZip(r io.ReaderAt, size int64, destThemesDir string, coreBlocks map[string]*LoadedBlock) (*Theme, error) {
	if size <= 0 {
		return nil, fmt.Errorf("empty zip archive: %w", auth.ErrValidation)
	}
	if size > MaxZipUploadBytes {
		return nil, fmt.Errorf("zip archive exceeds %d bytes: %w", MaxZipUploadBytes, ErrDecompressionBomb)
	}
	if strings.TrimSpace(destThemesDir) == "" {
		return nil, fmt.Errorf("themes directory is not configured")
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("opening zip archive: %w", auth.ErrValidation)
	}
	if len(zr.File) == 0 {
		return nil, fmt.Errorf("zip archive contains no files: %w", auth.ErrValidation)
	}
	if len(zr.File) > MaxZipFiles {
		return nil, fmt.Errorf("zip archive has %d entries (max %d): %w", len(zr.File), MaxZipFiles, ErrDecompressionBomb)
	}

	// Detect optional single top-level wrapper folder (e.g. "mytheme/theme.json").
	stripPrefix := detectSingleRootPrefix(zr.File)

	// Stage extraction in a sibling temp directory so failures leave destThemesDir untouched.
	if err := os.MkdirAll(destThemesDir, 0o750); err != nil {
		return nil, fmt.Errorf("creating themes directory: %w", err)
	}
	stageDir, err := os.MkdirTemp(destThemesDir, ".zb-theme-stage-*")
	if err != nil {
		return nil, fmt.Errorf("creating staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return nil, fmt.Errorf("resolving staging dir: %w", err)
	}

	var totalExtracted int64
	for _, f := range zr.File {
		relPath, err := sanitizeZipEntryPath(f.Name, stripPrefix)
		if err != nil {
			return nil, err
		}
		// Reject symlinks and non-regular special files (FIFOs, devices, sockets).
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink %q not allowed in theme archive: %w", f.Name, ErrZipSlip)
		}
		if !f.FileInfo().IsDir() && !mode.IsRegular() && mode.Type() != 0 {
			return nil, fmt.Errorf("unsupported file mode for %q: %w", f.Name, ErrZipSlip)
		}

		if relPath == "" || relPath == "." {
			continue
		}

		targetPath := filepath.Join(absStage, filepath.FromSlash(relPath))
		if !isPathWithinRoot(absStage, targetPath) {
			return nil, fmt.Errorf("entry %q escapes destination root: %w", f.Name, ErrZipSlip)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o750); err != nil {
				return nil, fmt.Errorf("creating dir %q: %w", relPath, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
			return nil, fmt.Errorf("creating parent dir for %q: %w", relPath, err)
		}

		written, err := copyZipEntryLimited(f, targetPath, MaxZipSingleFileBytes, MaxZipUncompressedBytes-totalExtracted)
		if err != nil {
			return nil, err
		}
		totalExtracted += written
	}

	// Validate theme.json, blocks, and templates inside the staging directory before moving.
	stagedTheme, err := loadThemeFromFS(os.DirFS(absStage), "disk", absStage, coreBlocks)
	if err != nil {
		return nil, fmt.Errorf("validating extracted theme: %w", err)
	}

	finalDir := filepath.Join(destThemesDir, stagedTheme.Manifest.Slug)
	absDestRoot, err := filepath.Abs(destThemesDir)
	if err != nil {
		return nil, fmt.Errorf("resolving themes dir: %w", err)
	}
	absFinal, err := filepath.Abs(finalDir)
	if err != nil || !isPathWithinRoot(absDestRoot, absFinal) {
		return nil, fmt.Errorf("invalid theme destination slug %q: %w", stagedTheme.Manifest.Slug, ErrZipSlip)
	}

	// Replace existing custom theme atomically (remove old, rename stage).
	if err := os.RemoveAll(finalDir); err != nil {
		return nil, fmt.Errorf("replacing existing theme directory: %w", err)
	}
	if err := os.Rename(absStage, finalDir); err != nil {
		return nil, fmt.Errorf("installing theme into %s: %w", finalDir, err)
	}

	// Reload from final location so DiskPath and FS point to the installed directory.
	installed, err := loadThemeFromFS(os.DirFS(finalDir), "disk", finalDir, coreBlocks)
	if err != nil {
		return nil, fmt.Errorf("loading installed theme: %w", err)
	}
	return installed, nil
}

// ExportThemeZip writes a theme's files into w as a clean .zip archive.
func ExportThemeZip(t *Theme, w io.Writer) error {
	if t == nil || t.FS == nil {
		return errors.New("cannot export nil theme")
	}
	zw := zip.NewWriter(w)
	prefix := t.Manifest.Slug

	err := fs.WalkDir(t.FS, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == "." {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Skip dotfiles/hidden files.
		for _, seg := range strings.Split(p, "/") {
			if strings.HasPrefix(seg, ".") {
				return nil
			}
		}

		data, err := fs.ReadFile(t.FS, p)
		if err != nil {
			return fmt.Errorf("reading %s: %w", p, err)
		}
		fw, err := zw.Create(path.Join(prefix, p))
		if err != nil {
			return fmt.Errorf("creating zip entry %s: %w", p, err)
		}
		if _, err := fw.Write(data); err != nil {
			return fmt.Errorf("writing zip entry %s: %w", p, err)
		}
		return nil
	})
	if err != nil {
		_ = zw.Close()
		return fmt.Errorf("exporting theme %s: %w", t.Manifest.Slug, err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalizing theme zip: %w", err)
	}
	return nil
}

func detectSingleRootPrefix(files []*zip.File) string {
	// If theme.json is at root, do not strip any prefix.
	for _, f := range files {
		if strings.ReplaceAll(f.Name, "\\", "/") == "theme.json" {
			return ""
		}
	}
	// Check if all entries share a single top-level directory containing theme.json.
	var common string
	hasThemeJSON := false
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
		if parts[1] == "theme.json" {
			hasThemeJSON = true
		}
	}
	if hasThemeJSON && common != "" {
		return common + "/"
	}
	return ""
}

func sanitizeZipEntryPath(rawName, stripPrefix string) (string, error) {
	if strings.ContainsRune(rawName, '\x00') {
		return "", fmt.Errorf("zip entry contains NUL byte: %w", ErrZipSlip)
	}
	// Reject Windows drive letters or leading slashes before normalization.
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
		return 0, fmt.Errorf("archive uncompressed size cap exceeded: %w", ErrDecompressionBomb)
	}

	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("opening zip entry %q: %w", f.Name, err)
	}
	defer func() { _ = rc.Close() }()

	// #nosec G304 -- destPath is verified to stay strictly within the temporary staging root.
	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("creating staged file %q: %w", f.Name, err)
	}

	// Read up to limit+1 bytes so we can detect overflow reliably without trusting zip headers.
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

// ValidateLayoutJSON checks that a layout JSON payload is valid JSON.
func ValidateLayoutJSON(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	if !json.Valid(raw) {
		return fmt.Errorf("layout must be valid JSON: %w", auth.ErrValidation)
	}
	return nil
}
