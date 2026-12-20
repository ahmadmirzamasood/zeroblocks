package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

func setupTestMediaService(t *testing.T, maxBytes int64) (*Service, *LocalStorage) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	storage, err := NewLocalStorage(filepath.Join(dir, "media"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	svc, err := NewService(ServiceOptions{
		Store:          db.NewStore(database),
		Storage:        storage,
		MaxUploadBytes: maxBytes,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, storage
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func testActor(id, role string) *auth.Principal {
	return &auth.Principal{
		User: auth.UserView{
			ID:       id,
			Username: id,
			Role:     role,
		},
	}
}

func TestSpoofedUploadsRejected(t *testing.T) {
	svc, _ := setupTestMediaService(t, 1<<20)
	actor := testActor("author-1", auth.RoleAuthor)

	cases := []struct {
		name     string
		filename string
		payload  []byte
	}{
		{"php disguised as jpg", "script.jpg", []byte("<?php echo 'not-a-jpeg'; ?>")},
		{"html disguised as png", "page.png", []byte("<!DOCTYPE html><html><body><p>not a png</p></body></html>")},
		{"plain text disguised as gif", "notes.gif", []byte("hello world plain text")},
		{"elf binary disguised as webp", "bin.webp", []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Upload(context.Background(), actor, tc.filename, bytes.NewReader(tc.payload), "", "127.0.0.1")
			if !errors.Is(err, ErrUnsupportedMediaType) {
				t.Fatalf("expected ErrUnsupportedMediaType for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestUploadSizeCapEnforced(t *testing.T) {
	svc, _ := setupTestMediaService(t, 128) // 128 bytes cap
	actor := testActor("author-1", auth.RoleAuthor)
	pngBytes := makeTestPNG(t, 100, 100)

	_, err := svc.Upload(context.Background(), actor, "big.png", bytes.NewReader(pngBytes), "", "127.0.0.1")
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
}

func TestSVGSanitizationStripsScriptsAndHandlers(t *testing.T) {
	svc, storage := setupTestMediaService(t, 1<<20)
	actor := testActor("author-1", auth.RoleAuthor)

	maliciousSVG := `<?xml version="1.0"?>
<!DOCTYPE svg [<!ENTITY xxe "bad">]>
<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" onload="alert(1)">
  <script>alert('xss')</script>
  <foreignObject><body xmlns="http://www.w3.org/1999/xhtml"><script>evil()</script></body></foreignObject>
  <a href="javascript:alert(2)"><rect x="0" y="0" width="50" height="50" onclick="steal()" fill="blue"/></a>
</svg>`

	uploaded, err := svc.Upload(context.Background(), actor, "icon.svg", strings.NewReader(maliciousSVG), "Safe icon", "127.0.0.1")
	if err != nil {
		t.Fatalf("Upload SVG failed: %v", err)
	}
	if uploaded.MimeType != "image/svg+xml" {
		t.Fatalf("expected image/svg+xml, got %s", uploaded.MimeType)
	}

	rc, _, err := storage.Get(context.Background(), uploaded.StorageKey)
	if err != nil {
		t.Fatalf("storage.Get: %v", err)
	}
	defer func() { _ = rc.Close() }()
	stored, _ := io.ReadAll(rc)
	content := strings.ToLower(string(stored))

	for _, forbidden := range []string{"<script", "onload", "onclick", "foreignobject", "javascript:", "doctype"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("sanitized SVG still contains %q: %s", forbidden, content)
		}
	}
	if !strings.Contains(content, "<rect") {
		t.Fatalf("expected safe <rect> element to remain in sanitized SVG: %s", content)
	}
}

func TestRasterUploadGeneratesWebPAndJPEGVariantsAndUUIDKeys(t *testing.T) {
	svc, _ := setupTestMediaService(t, 5<<20)
	actor := testActor("author-1", auth.RoleAuthor)
	pngBytes := makeTestPNG(t, 900, 600)

	uploaded, err := svc.Upload(context.Background(), actor, "../../secret-photo.png", bytes.NewReader(pngBytes), "Hero", "127.0.0.1")
	if err != nil {
		t.Fatalf("Upload PNG failed: %v", err)
	}
	if uploaded.Width != 900 || uploaded.Height != 600 {
		t.Fatalf("expected 900x600, got %dx%d", uploaded.Width, uploaded.Height)
	}
	if strings.Contains(uploaded.StorageKey, "secret-photo") || strings.Contains(uploaded.StorageKey, "..") {
		t.Fatalf("storage key must be random UUID, got %q", uploaded.StorageKey)
	}
	if uploaded.Filename != "secret-photo.png" {
		t.Fatalf("expected sanitized basename 'secret-photo.png', got %q", uploaded.Filename)
	}

	for _, key := range []string{"sm_webp", "sm_jpeg", "md_webp", "md_jpeg"} {
		v, ok := uploaded.Variants[key]
		if !ok {
			t.Fatalf("expected variant %q to be generated, got %+v", key, uploaded.Variants)
		}
		if v.SizeBytes <= 0 || v.Width <= 0 || v.Height <= 0 {
			t.Fatalf("invalid variant %q metadata: %+v", key, v)
		}
	}
}

func TestMediaOwnershipRBAC(t *testing.T) {
	svc, _ := setupTestMediaService(t, 5<<20)
	authorA := testActor("author-a", auth.RoleAuthor)
	authorB := testActor("author-b", auth.RoleAuthor)
	editor := testActor("editor-1", auth.RoleEditor)

	uploaded, err := svc.Upload(context.Background(), authorA, "a.png", bytes.NewReader(makeTestPNG(t, 64, 64)), "", "127.0.0.1")
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}

	if _, err := svc.UpdateMeta(context.Background(), authorB, uploaded.ID, "hijacked"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for other author update, got %v", err)
	}
	if err := svc.Delete(context.Background(), authorB, uploaded.ID, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for other author delete, got %v", err)
	}

	// Editor can update and delete.
	if _, err := svc.UpdateMeta(context.Background(), editor, uploaded.ID, "edited by editor"); err != nil {
		t.Fatalf("expected editor update to succeed, got %v", err)
	}
	if err := svc.Delete(context.Background(), editor, uploaded.ID, "127.0.0.1"); err != nil {
		t.Fatalf("expected editor delete to succeed, got %v", err)
	}
}

func TestR2StoragePutGetDeleteSigV4(t *testing.T) {
	var (
		mu      sync.Mutex
		objects = map[string][]byte{}
	)
	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer mockS3.Close()

	r2, err := NewR2Storage(R2Config{
		Endpoint:        mockS3.URL,
		Bucket:          "zb-media",
		AccessKeyID:     "AKIAEXAMPLE",
		SecretAccessKey: "SECRETEXAMPLE",
		PublicBaseURL:   "https://cdn.example.com",
		HTTPClient:      mockS3.Client(),
	})
	if err != nil {
		t.Fatalf("NewR2Storage: %v", err)
	}

	ctx := context.Background()
	key := "2026/12/test-uuid.png"
	if err := r2.Put(ctx, key, strings.NewReader("png-bytes"), 9, "image/png"); err != nil {
		t.Fatalf("r2.Put: %v", err)
	}
	if got := r2.PublicURL(key); got != "https://cdn.example.com/2026/12/test-uuid.png" {
		t.Fatalf("unexpected PublicURL: %s", got)
	}

	rc, ct, err := r2.Get(ctx, key)
	if err != nil {
		t.Fatalf("r2.Get: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(gotBytes) != "png-bytes" || ct != "image/png" {
		t.Fatalf("unexpected Get result: %q (%s)", string(gotBytes), ct)
	}

	if err := r2.Delete(ctx, key); err != nil {
		t.Fatalf("r2.Delete: %v", err)
	}
}
