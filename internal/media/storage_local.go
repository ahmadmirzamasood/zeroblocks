package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
)

// LocalStorage stores media objects on the local filesystem under BaseDir.
type LocalStorage struct {
	baseDir string
}

// NewLocalStorage initializes a LocalStorage rooted at baseDir.
func NewLocalStorage(baseDir string) (*LocalStorage, error) {
	if strings.TrimSpace(baseDir) == "" {
		return nil, errors.New("local storage requires a non-empty base directory")
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolving media base directory: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("creating media base directory: %w", err)
	}
	return &LocalStorage{baseDir: abs}, nil
}

// Driver returns "local".
func (l *LocalStorage) Driver() string {
	return "local"
}

// Put writes the object bytes atomically to disk under key.
func (l *LocalStorage) Put(ctx context.Context, key string, r io.Reader, _ int64, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := l.resolvePath(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return fmt.Errorf("creating media parent directory: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), ".zb-upload-*")
	if err != nil {
		return fmt.Errorf("creating temp media file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing media file: %w", err)
	}
	if err := tmp.Chmod(0o640); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("setting media permissions: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temp media file: %w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("committing media file: %w", err)
	}
	cleanup = false
	return nil
}

// Get opens the stored object for reading and returns its stream and inferred MIME type.
func (l *LocalStorage) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	target, err := l.resolvePath(key)
	if err != nil {
		return nil, "", err
	}
	// #nosec G304 -- target is validated to remain strictly within l.baseDir by resolvePath.
	f, err := os.Open(target)
	if err != nil {
		return nil, "", err
	}
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(target)))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return f, ct, nil
}

// Delete removes the stored object from disk if it exists.
func (l *LocalStorage) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	target, err := l.resolvePath(key)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deleting media file: %w", err)
	}
	return nil
}

// PublicURL returns the server-relative public URL for key.
func (l *LocalStorage) PublicURL(key string) string {
	return "/media/" + strings.TrimLeft(key, "/")
}

func (l *LocalStorage) resolvePath(key string) (string, error) {
	cleaned, err := ValidateStorageKey(key)
	if err != nil {
		return "", err
	}
	full := filepath.Join(l.baseDir, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(l.baseDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidStorageKey
	}
	return full, nil
}
