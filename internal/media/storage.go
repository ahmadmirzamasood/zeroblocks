package media

import (
	"context"
	"errors"
	"io"
	"path"
	"strings"
)

// ErrInvalidStorageKey is returned when a storage key contains unsafe path characters.
var ErrInvalidStorageKey = errors.New("invalid storage key")

// StorageProvider abstracts media object storage (Local FS by default, Cloudflare R2 optional).
type StorageProvider interface {
	Driver() string
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
	Delete(ctx context.Context, key string) error
	PublicURL(key string) string
}

// ValidateStorageKey ensures a storage key is a clean, relative forward-slash path with no traversal segments.
func ValidateStorageKey(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, "\\\x00") {
		return "", ErrInvalidStorageKey
	}
	if strings.HasPrefix(key, "/") {
		return "", ErrInvalidStorageKey
	}
	cleaned := path.Clean(key)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", ErrInvalidStorageKey
	}
	return cleaned, nil
}
