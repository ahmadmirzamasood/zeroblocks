package settings_test

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

const (
	testPassword   = "AdminPass123!"
	testPassphrase = "backup-passphrase"
)

type site struct {
	db       *db.DB
	store    db.Store
	auth     *auth.Service
	settings *settings.Service
	backups  *settings.BackupManager
	dir      string
}

// newSite starts a site with its own encryption key. databaseURL is empty for SQLite.
func newSite(t *testing.T, masterKey, databaseURL string) *site {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(t.Context(), config.Config{DataDir: dir, DatabaseURL: databaseURL})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	key, err := auth.LoadOrCreateMasterKey(masterKey, dir)
	if err != nil {
		t.Fatal(err)
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatal(err)
	}
	store := db.NewStore(database)
	authSvc, err := auth.NewService(auth.ServiceOptions{Store: store, SecretBox: box})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := settings.NewServiceWithOptions(settings.ServiceOptions{Store: store, SecretBox: box})
	if err != nil {
		t.Fatal(err)
	}
	bm, err := settings.NewBackupManager(settings.BackupManagerOptions{Store: store, Database: database, Settings: svc, DataDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return &site{db: database, store: store, auth: authSvc, settings: svc, backups: bm, dir: dir}
}

// populate completes setup, enables 2FA, stores an API secret and a media file, and returns the TOTP secret.
func (s *site) populate(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	res, err := s.auth.CompleteSetup(ctx, auth.SetupInput{
		SiteTitle: "Kept — ünïcode", Username: "founder", Email: "founder@example.com", Password: testPassword,
	}, "127.0.0.1", "test")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	p := &auth.Principal{User: res.User, AuthMethod: auth.AuthMethodCookie}
	enroll, err := s.auth.BeginTOTPSetup(ctx, p, "Test")
	if err != nil {
		t.Fatalf("begin totp: %v", err)
	}
	if err := s.auth.ConfirmTOTPSetup(ctx, p, totpCode(t, enroll.Secret), "127.0.0.1"); err != nil {
		t.Fatalf("confirm totp: %v", err)
	}
	if _, err := s.settings.UpdateGroup(ctx, p, "integrations", map[string]any{"cloudflare_api_token": "cf-token"}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "media"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "media", "a.txt"), []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	return enroll.Secret
}

func totpCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := auth.GenerateTOTPCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func (s *site) backup(t *testing.T, passphrase string) []byte {
	t.Helper()
	view, err := s.backups.CreateBackup(t.Context(), nil, settings.CreateBackupInput{Passphrase: passphrase}, "")
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "backups", view.Filename))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (s *site) login(totp string) error {
	_, err := s.auth.Login(context.Background(), auth.LoginInput{Identifier: "founder", Password: testPassword, TOTPCode: totp}, "127.0.0.1", "test")
	return err
}

func (s *site) assertRestored(t *testing.T, totpSecret string) {
	t.Helper()
	if err := s.login(""); !errors.Is(err, auth.ErrTOTPRequired) {
		t.Errorf("login without a code = %v, want ErrTOTPRequired", err)
	}
	if err := s.login(totpCode(t, totpSecret)); err != nil {
		t.Errorf("2FA login after restore: %v", err)
	}
	if got := s.settings.GetCloudflareConfig(t.Context()).APIToken; got != "cf-token" {
		t.Errorf("restored API token = %q", got)
	}
	if info, err := s.settings.GetPublicSiteInfo(t.Context()); err != nil || info.SiteTitle != "Kept — ünïcode" {
		t.Errorf("restored site title = %q, %v", info.SiteTitle, err)
	}
	if b, err := os.ReadFile(filepath.Join(s.dir, "media", "a.txt")); err != nil || string(b) != "media" {
		t.Errorf("restored media = %q, %v", b, err)
	}
}

// postgresURL creates an empty database on the server in ZEROBLOCKS_TEST_POSTGRES_URL.
func postgresURL(t *testing.T) string {
	t.Helper()
	base := os.Getenv("ZEROBLOCKS_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("ZEROBLOCKS_TEST_POSTGRES_URL is not set")
	}
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	name := "zbtest_" + strings.ToLower(db.NewID())
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("creating test database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

func eachDatabase(t *testing.T, fn func(t *testing.T, newURL func(*testing.T) string)) {
	t.Run("sqlite", func(t *testing.T) { fn(t, func(*testing.T) string { return "" }) })
	t.Run("postgres", func(t *testing.T) { fn(t, postgresURL) })
}

func TestEncryptedBackupRestoresSecretsOnNewServer(t *testing.T) {
	eachDatabase(t, func(t *testing.T, newURL func(*testing.T) string) {
		src := newSite(t, "old-server-key", newURL(t))
		secret := src.populate(t)
		raw := src.backup(t, testPassphrase)

		dst := newSite(t, "new-server-key", newURL(t))
		if _, err := dst.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{Passphrase: testPassphrase}); err != nil {
			t.Fatalf("restore: %v", err)
		}
		dst.assertRestored(t, secret)
	})
}

func TestUnencryptedBackupNeedsKeyOnNewServer(t *testing.T) {
	eachDatabase(t, func(t *testing.T, newURL func(*testing.T) string) {
		src := newSite(t, "old-server-key", newURL(t))
		secret := src.populate(t)
		raw := src.backup(t, "")

		// The plain archive must not give away the key that protects its secrets.
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			if strings.Contains(f.Name, "key") {
				t.Errorf("unencrypted archive contains %s", f.Name)
			}
		}

		dst := newSite(t, "new-server-key", newURL(t))
		for _, wrong := range []string{"", "not-the-key"} {
			_, err = dst.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{EncryptionKey: wrong})
			if !errors.Is(err, settings.ErrEncryptionKeyRequired) {
				t.Fatalf("restore with key %q = %v, want ErrEncryptionKeyRequired", wrong, err)
			}
		}
		if n, _ := dst.store.CountUsers(t.Context()); n != 0 {
			t.Fatal("a refused restore must leave the database untouched")
		}
		if _, err := os.Stat(filepath.Join(dst.dir, "media", "a.txt")); err == nil {
			t.Error("a refused restore must leave files untouched")
		}
		if _, err := dst.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{EncryptionKey: "old-server-key"}); err != nil {
			t.Fatalf("restore with the old key: %v", err)
		}
		dst.assertRestored(t, secret)
	})
}

func TestRestoreCanDiscardUnreadableSecrets(t *testing.T) {
	eachDatabase(t, func(t *testing.T, newURL func(*testing.T) string) {
		src := newSite(t, "old-server-key", newURL(t))
		src.populate(t)
		raw := src.backup(t, "")

		dst := newSite(t, "new-server-key", newURL(t))
		if _, err := dst.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{DiscardSecrets: true}); err != nil {
			t.Fatalf("restore: %v", err)
		}
		if err := dst.login(""); err != nil {
			t.Errorf("password login after discarding 2FA: %v", err)
		}
		if got := dst.settings.GetCloudflareConfig(t.Context()).APIToken; got != "" {
			t.Errorf("API token = %q, want it discarded", got)
		}
	})
}

// The key file written by servers without ZEROBLOCKS_MASTER_KEY is accepted as the old key.
func TestRestoreAcceptsKeyFileContents(t *testing.T) {
	src := newSite(t, "", "")
	secret := src.populate(t)
	raw := src.backup(t, "")
	key, err := os.ReadFile(filepath.Join(src.dir, ".master_key"))
	if err != nil {
		t.Fatal(err)
	}
	dst := newSite(t, "", "")
	if _, err := dst.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{EncryptionKey: string(key) + "\n"}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	dst.assertRestored(t, secret)
}

func TestRestoreRejectsBackupFromOtherDatabaseType(t *testing.T) {
	pg := newSite(t, "k", postgresURL(t))
	pg.populate(t)
	raw := pg.backup(t, testPassphrase)

	lite := newSite(t, "k", "")
	_, err := lite.backups.RestoreFromArchiveBytes(t.Context(), raw, settings.RestoreOptions{Passphrase: testPassphrase})
	if !errors.Is(err, auth.ErrValidation) || !strings.Contains(err.Error(), "postgres") {
		t.Fatalf("restore = %v, want a validation error naming the database type", err)
	}
	if _, err := os.Stat(filepath.Join(lite.dir, "media", "a.txt")); err == nil {
		t.Error("a refused restore must leave files untouched")
	}
}

// Every table must round-trip, so that one added by a later migration cannot be silently left out.
func TestPostgresDumpCoversEveryTable(t *testing.T) {
	src := newSite(t, "k", postgresURL(t))
	src.populate(t)
	rows, err := src.db.SQL().QueryContext(t.Context(), `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_name <> 'schema_migrations'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var dump bytes.Buffer
	if err := src.db.DumpPostgres(t.Context(), &dump); err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(dump.String(), `"name":"`+name+`"`) {
			t.Errorf("dump is missing table %s", name)
		}
	}
	if _, err := src.db.SQL().ExecContext(t.Context(), `CREATE TABLE future_table (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := src.db.DumpPostgres(t.Context(), io.Discard); err == nil || !strings.Contains(err.Error(), "future_table") {
		t.Errorf("dump with an unknown table = %v, want an error naming it", err)
	}
}

func TestTurnstileCanBeDisabledByServerOption(t *testing.T) {
	s := newSite(t, "k", "")
	admin := &auth.Principal{User: auth.UserView{ID: "a", Role: auth.RoleAdmin}}
	if _, err := s.settings.UpdateGroup(t.Context(), admin, "integrations", map[string]any{
		"cloudflare_enabled": true, "turnstile_site_key": "site", "turnstile_secret_key": "secret",
	}, ""); err != nil {
		t.Fatal(err)
	}
	if !s.settings.TurnstileEnabled(t.Context()) {
		t.Fatal("turnstile should be enabled")
	}
	key, _ := auth.LoadOrCreateMasterKey("k", s.dir)
	box, _ := auth.NewSecretBox(key)
	off, err := settings.NewServiceWithOptions(settings.ServiceOptions{Store: s.store, SecretBox: box, DisableTurnstile: true})
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := off.GetPublicSiteInfo(t.Context()); info.TurnstileEnabled {
		t.Error("login page must not ask for turnstile when it is disabled")
	}
	if err := off.VerifyCaptcha(t.Context(), "", "127.0.0.1"); err != nil {
		t.Errorf("VerifyCaptcha = %v, want nil when disabled", err)
	}
}
