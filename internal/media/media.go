package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

// DefaultMaxUploadBytes caps single file uploads at 20 MiB by default.
const DefaultMaxUploadBytes int64 = 20 << 20

// VariantView describes a stored responsive image variant.
type VariantView struct {
	StorageKey string `json:"storage_key"`
	URL        string `json:"url"`
	MimeType   string `json:"mime_type"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SizeBytes  int64  `json:"size_bytes"`
}

// View is the JSON representation of a media asset.
type View struct {
	ID            string                 `json:"id"`
	Filename      string                 `json:"filename"`
	StorageKey    string                 `json:"storage_key"`
	StorageDriver string                 `json:"storage_driver"`
	URL           string                 `json:"url"`
	MimeType      string                 `json:"mime_type"`
	SizeBytes     int64                  `json:"size_bytes"`
	Width         int                    `json:"width"`
	Height        int                    `json:"height"`
	AltText       string                 `json:"alt_text"`
	Variants      map[string]VariantView `json:"variants"`
	UploaderID    string                 `json:"uploader_id"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
}

// ServiceOptions configures the media Service.
type ServiceOptions struct {
	Store          db.Store
	Storage        StorageProvider
	MaxUploadBytes int64
}

// Service manages secure media uploads, processing, storage, and RBAC-checked metadata.
type Service struct {
	store          db.Store
	storage        StorageProvider
	maxUploadBytes int64
}

// NewService constructs a media Service.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("media service requires a non-nil db.Store")
	}
	if opts.Storage == nil {
		return nil, errors.New("media service requires a non-nil StorageProvider")
	}
	maxBytes := opts.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxUploadBytes
	}
	return &Service{
		store:          opts.Store,
		storage:        opts.Storage,
		maxUploadBytes: maxBytes,
	}, nil
}

// MaxUploadBytes returns the configured maximum upload size in bytes.
func (s *Service) MaxUploadBytes() int64 {
	return s.maxUploadBytes
}

// Upload validates magic bytes, enforces size caps, sanitizes SVGs, generates pure-Go WebP/JPEG
// responsive thumbnails, stores objects under random UUID keys, and persists metadata.
func (s *Service) Upload(ctx context.Context, actor *auth.Principal, originalFilename string, r io.Reader, altText, ip string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}

	limited := io.LimitReader(r, s.maxUploadBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return View{}, fmt.Errorf("reading upload body: %w", err)
	}
	if int64(len(data)) > s.maxUploadBytes {
		return View{}, ErrFileTooLarge
	}

	mimeType, err := DetectMIME(data)
	if err != nil {
		return View{}, err
	}

	if mimeType == "image/svg+xml" {
		sanitized, err := SanitizeSVG(data)
		if err != nil {
			return View{}, err
		}
		data = sanitized
	}

	var (
		width    int
		height   int
		variants []GeneratedVariant
	)
	if IsRasterImageMIME(mimeType) {
		w, h, gen, err := DecodeAndGenerateVariants(data)
		if err != nil {
			return View{}, err
		}
		width, height, variants = w, h, gen
	}

	now := time.Now().UTC()
	uuidKey, err := randomUUIDv4()
	if err != nil {
		return View{}, fmt.Errorf("generating storage key: %w", err)
	}
	prefix := now.Format("2006/01") + "/" + uuidKey
	ext := allowedExtByMIME[mimeType]
	storageKey := prefix + ext

	if err := s.storage.Put(ctx, storageKey, bytes.NewReader(data), int64(len(data)), mimeType); err != nil {
		return View{}, fmt.Errorf("storing uploaded media: %w", err)
	}

	variantMap := make(map[string]VariantView, len(variants))
	uploadedKeys := []string{storageKey}
	for _, v := range variants {
		vKey := prefix + "-" + v.KeyName + v.Ext
		if err := s.storage.Put(ctx, vKey, bytes.NewReader(v.Data), v.SizeBytes, v.MimeType); err != nil {
			// Best-effort cleanup on partial failure.
			for _, k := range uploadedKeys {
				_ = s.storage.Delete(ctx, k)
			}
			return View{}, fmt.Errorf("storing media variant %s: %w", v.KeyName, err)
		}
		uploadedKeys = append(uploadedKeys, vKey)
		variantMap[v.KeyName] = VariantView{
			StorageKey: vKey,
			URL:        s.storage.PublicURL(vKey),
			MimeType:   v.MimeType,
			Width:      v.Width,
			Height:     v.Height,
			SizeBytes:  v.SizeBytes,
		}
	}

	variantsJSON, err := json.Marshal(variantMap)
	if err != nil {
		variantsJSON = []byte("{}")
	}

	row := db.Media{
		ID:            db.NewID(),
		Filename:      SanitizeDisplayFilename(originalFilename),
		StorageKey:    storageKey,
		StorageDriver: s.storage.Driver(),
		MimeType:      mimeType,
		SizeBytes:     int64(len(data)),
		Width:         width,
		Height:        height,
		AltText:       strings.TrimSpace(altText),
		VariantsJSON:  string(variantsJSON),
		UploaderID:    actor.User.ID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := s.store.CreateMedia(ctx, row); err != nil {
		for _, k := range uploadedKeys {
			_ = s.storage.Delete(ctx, k)
		}
		return View{}, fmt.Errorf("saving media record: %w", err)
	}

	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "media.uploaded",
		ResourceType: "media",
		ResourceID:   row.ID,
		MetaJSON:     fmt.Sprintf(`{"mime_type":%q,"size_bytes":%d}`, row.MimeType, row.SizeBytes),
		IP:           ip,
		CreatedAt:    now,
	})

	return s.toView(row), nil
}

// List returns paginated media items matching filter.
func (s *Service) List(ctx context.Context, actor *auth.Principal, filter db.MediaFilter) ([]View, int, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.store.ListMedia(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.toView(r))
	}
	return out, total, nil
}

// GetByID fetches a single media item by ID.
func (s *Service) GetByID(ctx context.Context, actor *auth.Principal, id string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}
	row, err := s.store.GetMediaByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	return s.toView(row), nil
}

// UpdateMeta updates alt_text on a media asset (owner or Editor+ only).
func (s *Service) UpdateMeta(ctx context.Context, actor *auth.Principal, id, altText string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}
	row, err := s.store.GetMediaByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	if err := auth.RequireSelfOrMinRole(actor, row.UploaderID, auth.RoleEditor); err != nil {
		return View{}, err
	}
	now := time.Now().UTC()
	altText = strings.TrimSpace(altText)
	if err := s.store.UpdateMediaMeta(ctx, id, altText, now); err != nil {
		return View{}, err
	}
	row.AltText = altText
	row.UpdatedAt = now
	return s.toView(row), nil
}

// Delete removes a media asset and its generated variants from storage and DB (owner or Editor+ only).
func (s *Service) Delete(ctx context.Context, actor *auth.Principal, id, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return err
	}
	row, err := s.store.GetMediaByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := auth.RequireSelfOrMinRole(actor, row.UploaderID, auth.RoleEditor); err != nil {
		return err
	}

	// Delete original and variants from storage.
	_ = s.storage.Delete(ctx, row.StorageKey)
	var variants map[string]VariantView
	if err := json.Unmarshal([]byte(row.VariantsJSON), &variants); err == nil {
		for _, v := range variants {
			if v.StorageKey != "" {
				_ = s.storage.Delete(ctx, v.StorageKey)
			}
		}
	}

	if err := s.store.DeleteMedia(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}

	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "media.deleted",
		ResourceType: "media",
		ResourceID:   id,
		MetaJSON:     fmt.Sprintf(`{"storage_key":%q}`, row.StorageKey),
		IP:           ip,
		CreatedAt:    time.Now().UTC(),
	})
	return nil
}

// OpenPublic opens a stored media object by storage key for HTTP serving.
func (s *Service) OpenPublic(ctx context.Context, storageKey string) (io.ReadCloser, string, error) {
	cleaned, err := ValidateStorageKey(storageKey)
	if err != nil {
		return nil, "", auth.ErrNotFound
	}
	rc, ct, err := s.storage.Get(ctx, cleaned)
	if err != nil {
		return nil, "", err
	}
	return rc, ct, nil
}

func (s *Service) toView(r db.Media) View {
	variants := map[string]VariantView{}
	if r.VariantsJSON != "" {
		_ = json.Unmarshal([]byte(r.VariantsJSON), &variants)
	}
	for k, v := range variants {
		if v.StorageKey != "" {
			v.URL = s.storage.PublicURL(v.StorageKey)
			variants[k] = v
		}
	}
	return View{
		ID:            r.ID,
		Filename:      r.Filename,
		StorageKey:    r.StorageKey,
		StorageDriver: r.StorageDriver,
		URL:           s.storage.PublicURL(r.StorageKey),
		MimeType:      r.MimeType,
		SizeBytes:     r.SizeBytes,
		Width:         r.Width,
		Height:        r.Height,
		AltText:       r.AltText,
		Variants:      variants,
		UploaderID:    r.UploaderID,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

func randomUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
