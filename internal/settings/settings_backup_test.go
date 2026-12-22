package settings_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

func newTestSettingsEnv(t *testing.T) (*db.DB, db.Store, *settings.Service, *settings.BackupManager, *auth.Principal, string) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	key, err := auth.LoadOrCreateMasterKey("phase5-test-master-key", dir)
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}

	store := db.NewStore(database)
	svc, err := settings.NewServiceWithOptions(settings.ServiceOptions{
		Store:     store,
		SecretBox: box,
	})
	if err != nil {
		t.Fatalf("new settings service: %v", err)
	}

	bm, err := settings.NewBackupManager(settings.BackupManagerOptions{
		Store:    store,
		Database: database,
		Settings: svc,
		DataDir:  dir,
	})
	if err != nil {
		t.Fatalf("new backup manager: %v", err)
	}

	admin := &auth.Principal{
		User: auth.UserView{
			ID:       db.NewID(),
			Username: "admin",
			Role:     auth.RoleAdmin,
		},
	}
	return database, store, svc, bm, admin, dir
}

func TestSecretsEncryptedAtRestAndRedacted(t *testing.T) {
	_, store, svc, _, admin, _ := newTestSettingsEnv(t)
	ctx := context.Background()

	_, err := svc.UpdateGroup(ctx, admin, "integrations", map[string]any{
		"cloudflare_enabled":              true,
		"cloudflare_account_id":           "acct-123",
		"cloudflare_zone_id":              "zone-456",
		"cloudflare_api_token":            "cf-super-secret-token",
		"cloudflare_r2_bucket":            "zb-private",
		"cloudflare_r2_access_key_id":     "r2-access-key",
		"cloudflare_r2_secret_access_key": "r2-secret-key",
		"turnstile_site_key":              "0x4AAA",
		"turnstile_secret_key":            "0x4BBB-secret",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("update integrations: %v", err)
	}

	// Raw DB row must NOT contain plaintext secret.
	rawRow, err := store.GetSetting(ctx, "cloudflare_api_token")
	if err != nil {
		t.Fatalf("get raw setting: %v", err)
	}
	if strings.Contains(rawRow.ValueJSON, "cf-super-secret-token") {
		t.Fatalf("secret stored in plaintext in DB: %s", rawRow.ValueJSON)
	}
	if !strings.Contains(rawRow.ValueJSON, "enc:v1:") {
		t.Fatalf("expected enc:v1: ciphertext prefix, got: %s", rawRow.ValueJSON)
	}

	// GetAll must redact secrets and expose *_set: true.
	all, err := svc.GetAll(ctx, admin)
	if err != nil {
		t.Fatalf("get all settings: %v", err)
	}
	integ := all["integrations"]
	if integ["cloudflare_api_token"] != "" {
		t.Fatalf("expected redacted cloudflare_api_token, got %v", integ["cloudflare_api_token"])
	}
	if integ["cloudflare_api_token_set"] != true {
		t.Fatalf("expected cloudflare_api_token_set=true, got %v", integ["cloudflare_api_token_set"])
	}

	// Submitting empty string for a secret must preserve existing encrypted secret.
	_, err = svc.UpdateGroup(ctx, admin, "integrations", map[string]any{
		"cloudflare_api_token": "",
		"cloudflare_zone_id":   "zone-789",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("update integrations preserving secret: %v", err)
	}

	cf := svc.GetCloudflareConfig(ctx)
	if cf.APIToken != "cf-super-secret-token" || cf.ZoneID != "zone-789" || cf.TurnstileSecret != "0x4BBB-secret" {
		t.Fatalf("unexpected decrypted cloudflare config: %+v", cf)
	}
}

func TestCloudflareCachePurgerAndTurnstile(t *testing.T) {
	var purgedBody string
	cfServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		purgedBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer cfServer.Close()

	purger := &settings.CloudflareCachePurger{
		ZoneID:     "zone-1",
		APIToken:   "test-token",
		APIBaseURL: cfServer.URL,
		HTTPClient: cfServer.Client(),
	}
	if err := purger.PurgeAll(context.Background()); err != nil {
		t.Fatalf("PurgeAll failed: %v", err)
	}
	if !strings.Contains(purgedBody, `"purge_everything":true`) {
		t.Fatalf("unexpected purge payload: %s", purgedBody)
	}

	tsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("response") == "good-token" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer tsServer.Close()

	turnstile := &settings.CloudflareTurnstile{
		SecretKey:  "ts-secret",
		VerifyURL:  tsServer.URL,
		HTTPClient: tsServer.Client(),
	}
	if err := turnstile.Verify(context.Background(), "good-token", "203.0.113.1"); err != nil {
		t.Fatalf("expected turnstile verify success, got: %v", err)
	}
	if err := turnstile.Verify(context.Background(), "bad-token", "203.0.113.1"); !errors.Is(err, settings.ErrCaptchaFailed) {
		t.Fatalf("expected ErrCaptchaFailed for bad token, got: %v", err)
	}
}

func TestArchivePassphraseEncryptionRoundTrip(t *testing.T) {
	plain := []byte("PK\x03\x04dummy-zip-payload")
	enc, err := settings.EncryptArchive(plain, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !settings.IsEncryptedArchive(enc) {
		t.Fatal("expected IsEncryptedArchive=true")
	}

	dec, err := settings.DecryptArchive(enc, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(dec, plain) {
		t.Fatal("decrypted bytes do not match original")
	}

	if _, err := settings.DecryptArchive(enc, "wrong-passphrase"); !errors.Is(err, settings.ErrInvalidPassphrase) {
		t.Fatalf("expected ErrInvalidPassphrase, got: %v", err)
	}
	if _, err := settings.DecryptArchive(enc, ""); !errors.Is(err, settings.ErrPassphraseRequired) {
		t.Fatalf("expected ErrPassphraseRequired, got: %v", err)
	}
}

func TestRetentionPruning7Daily4Weekly(t *testing.T) {
	base := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var objs []media.R2Object
	// 45 days of daily backups (1 per day).
	for i := 0; i < 45; i++ {
		ts := base.AddDate(0, 0, -i)
		objs = append(objs, media.R2Object{
			Key:          fmt.Sprintf("backups/zeroblocks-%s.zip", ts.Format("20060102")),
			Size:         1024,
			LastModified: ts,
		})
	}

	toDelete := settings.SelectKeysToPrune(objs, 7, 4)
	keptCount := len(objs) - len(toDelete)
	if keptCount != 11 {
		t.Fatalf("expected 11 snapshots kept (7 daily + 4 weekly), kept %d (deleted %d)", keptCount, len(toDelete))
	}
}

func TestBackupToR2AndSetupRestoreFlow(t *testing.T) {
	// Mock in-memory S3/R2 server supporting PUT, GET, DELETE, and ListObjectsV2.
	var mu sync.Mutex
	objects := map[string][]byte{}
	r2Server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		trimmed := strings.TrimPrefix(r.URL.Path, "/test-bucket")
		key := strings.TrimPrefix(trimmed, "/")

		if r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2" {
			prefix := r.URL.Query().Get("prefix")
			type item struct {
				Key          string `xml:"Key"`
				Size         int64  `xml:"Size"`
				LastModified string `xml:"LastModified"`
			}
			type listResp struct {
				XMLName  xml.Name `xml:"ListBucketResult"`
				Contents []item   `xml:"Contents"`
			}
			resp := listResp{}
			for k, v := range objects {
				if strings.HasPrefix(k, prefix) {
					resp.Contents = append(resp.Contents, item{
						Key:          k,
						Size:         int64(len(v)),
						LastModified: time.Now().UTC().Format(time.RFC3339),
					})
				}
			}
			w.Header().Set("Content-Type", "application/xml")
			_ = xml.NewEncoder(w).Encode(resp)
			return
		}

		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			objects[key] = data
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer r2Server.Close()

	// 1. Source instance: create user, media file, configure R2, and create encrypted R2 backup.
	_, srcStore, srcSettings, srcBM, admin, srcDir := newTestSettingsEnv(t)
	ctx := context.Background()

	if err := srcStore.CreateUser(ctx, db.User{
		ID:           db.NewID(),
		Username:     "founder",
		Email:        "founder@example.com",
		PasswordHash: "hash",
		Role:         auth.RoleAdmin,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}); err != nil {
		t.Fatalf("create source user: %v", err)
	}

	mediaPath := filepath.Join(srcDir, "media", "hello.txt")
	if err := os.MkdirAll(filepath.Dir(mediaPath), 0o750); err != nil {
		t.Fatalf("mkdir media: %v", err)
	}
	if err := os.WriteFile(mediaPath, []byte("restored-media-content"), 0o600); err != nil {
		t.Fatalf("write media: %v", err)
	}

	_, err := srcSettings.UpdateGroup(ctx, admin, "integrations", map[string]any{
		"cloudflare_enabled":              true,
		"cloudflare_r2_endpoint":          r2Server.URL,
		"cloudflare_r2_bucket":            "test-bucket",
		"cloudflare_r2_access_key_id":     "ak",
		"cloudflare_r2_secret_access_key": "sk",
		"cloudflare_r2_backup_prefix":     "backups/",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("configure R2 settings: %v", err)
	}

	rec, err := srcBM.CreateBackup(ctx, admin, settings.CreateBackupInput{
		UploadToR2: true,
		Passphrase: "my-backup-passphrase",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create R2 backup: %v", err)
	}
	if !rec.Encrypted || rec.StorageDriver != "r2" {
		t.Fatalf("unexpected backup record: %+v", rec)
	}

	// 2. Fresh target instance (0 users): list snapshots from R2 and restore!
	_, dstStore, _, dstBM, _, dstDir := newTestSettingsEnv(t)
	creds := settings.R2RestoreCredentials{
		Endpoint:        r2Server.URL,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Prefix:          "backups/",
	}

	snaps, err := dstBM.ListR2SnapshotsForSetup(ctx, creds)
	if err != nil {
		t.Fatalf("list R2 snapshots for setup: %v", err)
	}
	if len(snaps) != 1 || snaps[0].Key != rec.StorageKey {
		t.Fatalf("unexpected R2 snapshots: %+v", snaps)
	}

	manifest, err := dstBM.RestoreFromR2ForSetup(ctx, settings.R2RestoreInput{
		R2RestoreCredentials: creds,
		Key:                  snaps[0].Key,
		RestoreOptions:       settings.RestoreOptions{Passphrase: "my-backup-passphrase"},
	})
	if err != nil {
		t.Fatalf("restore from R2 failed: %v", err)
	}
	if manifest.Version != 1 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	// Verify DB user and media file were restored.
	restoredUser, err := dstStore.GetUserByEmailOrUsername(ctx, "founder")
	if err != nil || restoredUser.Email != "founder@example.com" {
		t.Fatalf("restored user missing: %v %+v", err, restoredUser)
	}
	restoredMedia, err := os.ReadFile(filepath.Join(dstDir, "media", "hello.txt"))
	if err != nil || string(restoredMedia) != "restored-media-content" {
		t.Fatalf("restored media mismatch: %v %q", err, string(restoredMedia))
	}

	// 3. Setup must now be permanently locked (user exists -> ErrSetupLocked)!
	if _, err := dstBM.ListR2SnapshotsForSetup(ctx, creds); !errors.Is(err, auth.ErrSetupLocked) {
		t.Fatalf("expected ErrSetupLocked after restore for ListR2SnapshotsForSetup, got: %v", err)
	}
	if _, err := dstBM.RestoreFromR2ForSetup(ctx, settings.R2RestoreInput{
		R2RestoreCredentials: creds,
		Key:                  snaps[0].Key,
	}); !errors.Is(err, auth.ErrSetupLocked) {
		t.Fatalf("expected ErrSetupLocked after restore for RestoreFromR2ForSetup, got: %v", err)
	}
}

func TestBackupRestoreSecurityGuardsZipSlipAndChecksum(t *testing.T) {
	_, _, _, bm, _, dir := newTestSettingsEnv(t)
	ctx := context.Background()

	// 1. Zip-slip traversal archive must fail with zero escaped files.
	var slipBuf bytes.Buffer
	zw := zip.NewWriter(&slipBuf)
	w, _ := zw.Create("../../escaped.txt")
	_, _ = w.Write([]byte("pwned"))
	_ = zw.Close()

	if _, err := bm.RestoreFromArchiveBytes(ctx, slipBuf.Bytes(), settings.RestoreOptions{}); !errors.Is(err, settings.ErrBackupZipSlip) {
		t.Fatalf("expected ErrBackupZipSlip, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(dir), "escaped.txt")); !os.IsNotExist(statErr) {
		t.Fatal("zip-slip wrote escaped file")
	}

	// 2. Checksum mismatch archive must fail cleanly.
	var badSumBuf bytes.Buffer
	zw2 := zip.NewWriter(&badSumBuf)
	fw, _ := zw2.Create("media/a.txt")
	_, _ = fw.Write([]byte("tampered"))
	mw, _ := zw2.Create("manifest.json")
	_, _ = mw.Write([]byte(`{"version":1,"db_dialect":"sqlite","files":[{"path":"media/a.txt","size":8,"sha256":"0000000000000000000000000000000000000000000000000000000000000000"}]}`))
	_ = zw2.Close()

	if _, err := bm.RestoreFromArchiveBytes(ctx, badSumBuf.Bytes(), settings.RestoreOptions{}); !errors.Is(err, settings.ErrBackupChecksumMismatch) {
		t.Fatalf("expected ErrBackupChecksumMismatch, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "media", "a.txt")); !os.IsNotExist(statErr) {
		t.Fatal("tampered backup wrote media file despite checksum failure")
	}
}
