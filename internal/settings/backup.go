package settings

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
)

const (
	backupEncMagic         = "ZBENC1"
	sqliteSnapshotPath     = "db/zeroblocks.db"
	postgresDumpPath       = "db/postgres.json"
	encryptionKeyPath      = "config/master.key"
	backupSaltLen          = 16
	defaultDailyRetention  = 7
	defaultWeeklyRetention = 4
	// MaxBackupRestoreBytes caps total uncompressed bytes allowed during backup restore (512 MiB).
	MaxBackupRestoreBytes = 512 << 20
	// MaxBackupRestoreFiles caps total file entries allowed in a backup archive.
	MaxBackupRestoreFiles = 10000
	// MaxBackupSingleFileBytes caps any single restored file entry (256 MiB).
	MaxBackupSingleFileBytes = 256 << 20
)

var (
	// ErrBackupZipSlip indicates a backup archive contains path traversal or symlink entries.
	ErrBackupZipSlip = errors.New("backup archive zip-slip or unsafe entry rejected")
	// ErrBackupChecksumMismatch indicates a restored file failed SHA-256 verification.
	ErrBackupChecksumMismatch = errors.New("backup SHA-256 checksum verification failed")
	// ErrBackupDecompressionBomb indicates a backup archive exceeded extraction limits.
	ErrBackupDecompressionBomb = errors.New("backup archive exceeds decompression safety limits")
	// ErrPassphraseRequired indicates an encrypted backup archive requires a decryption passphrase.
	ErrPassphraseRequired = errors.New("passphrase is required to decrypt this backup archive")
	// ErrInvalidPassphrase indicates AES-256-GCM decryption failed due to a wrong passphrase or corrupt archive.
	ErrInvalidPassphrase = errors.New("invalid backup decryption passphrase or corrupted archive")
)

// BackupManifest is stored inside every backup archive as manifest.json.
type BackupManifest struct {
	Version    int       `json:"version"`
	AppVersion string    `json:"app_version"`
	CreatedAt  time.Time `json:"created_at"`
	DBDialect  string    `json:"db_dialect"`
	// IncludesEncryptionKey is set on passphrase-encrypted archives, whose secrets restore on any server.
	IncludesEncryptionKey bool              `json:"includes_encryption_key,omitempty"`
	Files                 []BackupFileEntry `json:"files"`
}

// BackupFileEntry records the path, byte size, and SHA-256 checksum of an archived file.
type BackupFileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// BackupView is the API representation of a backup history entry.
type BackupView struct {
	ID            string    `json:"id"`
	Filename      string    `json:"filename"`
	StorageDriver string    `json:"storage_driver"`
	StorageKey    string    `json:"storage_key"`
	SizeBytes     int64     `json:"size_bytes"`
	SHA256        string    `json:"sha256"`
	Encrypted     bool      `json:"encrypted"`
	Status        string    `json:"status"`
	ErrorMessage  string    `json:"error_message,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// CreateBackupInput configures a manual or scheduled backup run.
type CreateBackupInput struct {
	UploadToR2 bool   `json:"upload_to_r2"`
	Passphrase string `json:"passphrase,omitempty"`
}

// R2RestoreCredentials carries private Cloudflare R2 credentials for the first-run /setup restore wizard.
type R2RestoreCredentials struct {
	AccountID       string `json:"account_id"`
	Endpoint        string `json:"endpoint,omitempty"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Prefix          string `json:"prefix,omitempty"`
}

// R2RestoreInput specifies the snapshot key and optional passphrase to restore during /setup.
type R2RestoreInput struct {
	R2RestoreCredentials
	RestoreOptions
	Key string `json:"key"`
}

// RestoreOptions carries what is needed to read a backup archive.
type RestoreOptions struct {
	// Passphrase decrypts the archive itself.
	Passphrase string `json:"passphrase,omitempty"`
	// EncryptionKey is the original server's key, needed for secrets in archives made without a passphrase.
	EncryptionKey string `json:"encryption_key,omitempty"`
	// DiscardSecrets drops secrets that cannot be decrypted, including two-factor enrollments.
	DiscardSecrets bool `json:"discard_secrets,omitempty"`
}

// BackupManagerOptions configures the BackupManager.
type BackupManagerOptions struct {
	Store      db.Store
	Database   *db.DB
	Settings   *Service
	DataDir    string
	Logger     *slog.Logger
	R2Factory  func(cfg media.R2Config) (*media.R2Storage, error)
	OnRestored func()
}

// BackupManager creates, encrypts, uploads, prunes, and restores ZeroBlocks backups.
type BackupManager struct {
	store      db.Store
	database   *db.DB
	settings   *Service
	dataDir    string
	backupsDir string
	logger     *slog.Logger
	r2Factory  func(cfg media.R2Config) (*media.R2Storage, error)
	onRestored func()
	nowFunc    func() time.Time
}

// NewBackupManager constructs a BackupManager.
func NewBackupManager(opts BackupManagerOptions) (*BackupManager, error) {
	if opts.Store == nil {
		return nil, errors.New("backup manager requires a non-nil db.Store")
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	factory := opts.R2Factory
	if factory == nil {
		factory = media.NewR2Storage
	}
	return &BackupManager{
		store:      opts.Store,
		database:   opts.Database,
		settings:   opts.Settings,
		dataDir:    opts.DataDir,
		backupsDir: filepath.Join(opts.DataDir, "backups"),
		logger:     logger,
		r2Factory:  factory,
		onRestored: opts.OnRestored,
		nowFunc:    func() time.Time { return time.Now().UTC() },
	}, nil
}

// CreateBackup builds a consistent .zip backup archive (database snapshot + /media + themes + plugins + settings),
// optionally encrypts it with AES-256-GCM, stores it locally or uploads to private Cloudflare R2 with retention pruning.
func (m *BackupManager) CreateBackup(ctx context.Context, actor *auth.Principal, in CreateBackupInput, ip string) (BackupView, error) {
	if actor != nil {
		if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
			return BackupView{}, err
		}
	}

	now := m.nowFunc().UTC()
	passphrase := strings.TrimSpace(in.Passphrase)
	if passphrase == "" && m.settings != nil {
		cf := m.settings.GetCloudflareConfig(ctx)
		if cf.BackupEncrypt && cf.BackupPassphrase != "" {
			passphrase = cf.BackupPassphrase
		}
	}

	// The encryption key only goes into archives that are themselves encrypted.
	zipBytes, err := m.buildBackupZip(ctx, now, passphrase != "")
	if err != nil {
		return BackupView{}, err
	}

	finalBytes := zipBytes
	encrypted := false
	ext := ".zip"
	if passphrase != "" {
		encBytes, encErr := EncryptArchive(zipBytes, passphrase)
		if encErr != nil {
			return BackupView{}, fmt.Errorf("encrypting backup archive: %w", encErr)
		}
		finalBytes = encBytes
		encrypted = true
		ext = ".zip.enc"
	}

	sum := sha256.Sum256(finalBytes)
	shaHex := hex.EncodeToString(sum[:])
	filename := fmt.Sprintf("zeroblocks-backup-%s%s", now.Format("20060102-150405Z"), ext)

	driver := "local"
	storageKey := filename

	if in.UploadToR2 {
		r2, prefix, r2Err := m.configuredR2Client(ctx)
		if r2Err != nil {
			return BackupView{}, fmt.Errorf("configuring R2 backup upload: %w: %w", r2Err, auth.ErrValidation)
		}
		storageKey = strings.TrimRight(prefix, "/") + "/" + filename
		if strings.HasPrefix(storageKey, "/") {
			storageKey = strings.TrimLeft(storageKey, "/")
		}
		if err := r2.Put(ctx, storageKey, bytes.NewReader(finalBytes), int64(len(finalBytes)), "application/octet-stream"); err != nil {
			return BackupView{}, fmt.Errorf("uploading backup to Cloudflare R2: %w", err)
		}
		driver = "r2"
		// Enforce 7 daily / 4 weekly retention pruning on private R2 bucket.
		if _, pruneErr := m.pruneR2WithClient(ctx, r2, prefix); pruneErr != nil {
			m.logger.Warn("R2 backup retention pruning failed", "error", pruneErr)
		}
	} else {
		if err := os.MkdirAll(m.backupsDir, 0o750); err != nil {
			return BackupView{}, fmt.Errorf("creating backups directory: %w", err)
		}
		destPath := filepath.Join(m.backupsDir, filename)
		if err := os.WriteFile(destPath, finalBytes, 0o600); err != nil {
			return BackupView{}, fmt.Errorf("writing local backup archive: %w", err)
		}
	}

	rec := db.BackupRecord{
		ID:            db.NewID(),
		Filename:      filename,
		StorageDriver: driver,
		StorageKey:    storageKey,
		SizeBytes:     int64(len(finalBytes)),
		SHA256:        shaHex,
		Encrypted:     encrypted,
		Status:        "completed",
		CreatedAt:     now,
	}
	if err := m.store.CreateBackupRecord(ctx, rec); err != nil {
		return BackupView{}, err
	}

	actorID := "system"
	if actor != nil {
		actorID = actor.User.ID
	}
	metaJSON, _ := json.Marshal(map[string]any{
		"filename":  filename,
		"driver":    driver,
		"encrypted": encrypted,
		"size":      len(finalBytes),
	})
	_ = m.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actorID,
		Action:       "backup.created",
		ResourceType: "backup",
		ResourceID:   rec.ID,
		MetaJSON:     string(metaJSON),
		IP:           ip,
		CreatedAt:    now,
	})

	return toBackupView(rec), nil
}

// ListBackups returns backup history records (Admin only).
func (m *BackupManager) ListBackups(ctx context.Context, actor *auth.Principal, limit int) ([]BackupView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	rows, err := m.store.ListBackupRecords(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]BackupView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toBackupView(r))
	}
	return out, nil
}

// OpenLocalBackup opens a local backup archive file for admin download.
func (m *BackupManager) OpenLocalBackup(ctx context.Context, actor *auth.Principal, id string) (io.ReadCloser, BackupView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, BackupView{}, err
	}
	rec, err := m.store.GetBackupRecord(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, BackupView{}, auth.ErrNotFound
		}
		return nil, BackupView{}, err
	}
	if rec.StorageDriver == "r2" {
		r2, _, r2Err := m.configuredR2Client(ctx)
		if r2Err != nil {
			return nil, BackupView{}, r2Err
		}
		rc, _, getErr := r2.Get(ctx, rec.StorageKey)
		if getErr != nil {
			return nil, BackupView{}, getErr
		}
		return rc, toBackupView(rec), nil
	}

	absBase, err := filepath.Abs(m.backupsDir)
	if err != nil {
		return nil, BackupView{}, err
	}
	target := filepath.Join(absBase, filepath.Base(rec.StorageKey))
	if !isBackupPathWithinRoot(absBase, target) {
		return nil, BackupView{}, ErrBackupZipSlip
	}
	// #nosec G304 -- target is validated to stay inside m.backupsDir.
	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, BackupView{}, auth.ErrNotFound
		}
		return nil, BackupView{}, err
	}
	return f, toBackupView(rec), nil
}

// DeleteBackup deletes a backup record and its underlying local or R2 object (Admin only).
func (m *BackupManager) DeleteBackup(ctx context.Context, actor *auth.Principal, id, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	rec, err := m.store.GetBackupRecord(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	if rec.StorageDriver == "r2" {
		if r2, _, r2Err := m.configuredR2Client(ctx); r2Err == nil {
			_ = r2.Delete(ctx, rec.StorageKey)
		}
	} else {
		_ = os.Remove(filepath.Join(m.backupsDir, filepath.Base(rec.StorageKey)))
	}
	if err := m.store.DeleteBackupRecord(ctx, id); err != nil {
		return err
	}
	_ = m.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "backup.deleted",
		ResourceType: "backup",
		ResourceID:   id,
		MetaJSON:     "{}",
		IP:           ip,
		CreatedAt:    m.nowFunc().UTC(),
	})
	return nil
}

// PruneR2Backups applies the 7 daily / 4 weekly retention policy on the configured private R2 bucket (Admin only).
func (m *BackupManager) PruneR2Backups(ctx context.Context, actor *auth.Principal) ([]string, error) {
	if actor != nil {
		if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
			return nil, err
		}
	}
	r2, prefix, err := m.configuredR2Client(ctx)
	if err != nil {
		return nil, fmt.Errorf("configuring R2 client: %w: %w", err, auth.ErrValidation)
	}
	return m.pruneR2WithClient(ctx, r2, prefix)
}

func (m *BackupManager) pruneR2WithClient(ctx context.Context, r2 *media.R2Storage, prefix string) ([]string, error) {
	objects, err := r2.List(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("listing R2 backups: %w", err)
	}
	toDelete := SelectKeysToPrune(objects, defaultDailyRetention, defaultWeeklyRetention)
	deleted := make([]string, 0, len(toDelete))
	for _, key := range toDelete {
		if delErr := r2.Delete(ctx, key); delErr != nil {
			m.logger.Warn("failed to delete pruned R2 backup", "key", key, "error", delErr)
			continue
		}
		deleted = append(deleted, key)
	}
	return deleted, nil
}

// SelectKeysToPrune returns object keys that should be deleted to retain at most
// dailyKeep distinct UTC daily snapshots and weeklyKeep distinct ISO weekly snapshots.
func SelectKeysToPrune(objects []media.R2Object, dailyKeep, weeklyKeep int) []string {
	if len(objects) == 0 {
		return nil
	}
	sorted := make([]media.R2Object, len(objects))
	copy(sorted, objects)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].LastModified.Equal(sorted[j].LastModified) {
			return sorted[i].Key > sorted[j].Key
		}
		return sorted[i].LastModified.After(sorted[j].LastModified)
	})

	keep := make(map[string]bool)
	dailyBuckets := make(map[string]bool)
	weeklyBuckets := make(map[string]bool)

	for _, obj := range sorted {
		ts := obj.LastModified.UTC()
		dayKey := ts.Format("2006-01-02")
		year, week := ts.ISOWeek()
		weekKey := fmt.Sprintf("%04d-W%02d", year, week)

		if len(dailyBuckets) < dailyKeep && !dailyBuckets[dayKey] {
			dailyBuckets[dayKey] = true
			keep[obj.Key] = true
			continue
		}
		if len(weeklyBuckets) < weeklyKeep && !weeklyBuckets[weekKey] {
			weeklyBuckets[weekKey] = true
			keep[obj.Key] = true
			continue
		}
	}

	var prune []string
	for _, obj := range sorted {
		if !keep[obj.Key] {
			prune = append(prune, obj.Key)
		}
	}
	return prune
}

// ListR2SnapshotsForSetup lists backup snapshots in a private R2 bucket during first-run /setup.
// Strictly locked once any user exists in the database.
func (m *BackupManager) ListR2SnapshotsForSetup(ctx context.Context, creds R2RestoreCredentials) ([]media.R2Object, error) {
	if err := m.requireSetupUnlocked(ctx); err != nil {
		return nil, err
	}
	r2, err := m.r2Factory(media.R2Config{
		AccountID:       creds.AccountID,
		Endpoint:        creds.Endpoint,
		Bucket:          creds.Bucket,
		AccessKeyID:     creds.AccessKeyID,
		SecretAccessKey: creds.SecretAccessKey,
	})
	if err != nil {
		return nil, fmt.Errorf("invalid R2 credentials: %w: %w", err, auth.ErrValidation)
	}
	prefix := strings.TrimSpace(creds.Prefix)
	if prefix == "" {
		prefix = "backups/"
	}
	objects, err := r2.List(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("listing R2 snapshots: %w", err)
	}
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].LastModified.After(objects[j].LastModified)
	})
	return objects, nil
}

// RestoreFromR2ForSetup downloads a private R2 snapshot, decrypts optional AES-256-GCM encryption,
// verifies SHA-256 checksums and zip-slip safety, and restores DB + /media + themes + plugins atomically.
// Strictly locked once any user exists in the database.
func (m *BackupManager) RestoreFromR2ForSetup(ctx context.Context, in R2RestoreInput) (BackupManifest, error) {
	if err := m.requireSetupUnlocked(ctx); err != nil {
		return BackupManifest{}, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return BackupManifest{}, fmt.Errorf("snapshot key is required: %w", auth.ErrValidation)
	}
	r2, err := m.r2Factory(media.R2Config{
		AccountID:       in.AccountID,
		Endpoint:        in.Endpoint,
		Bucket:          in.Bucket,
		AccessKeyID:     in.AccessKeyID,
		SecretAccessKey: in.SecretAccessKey,
	})
	if err != nil {
		return BackupManifest{}, fmt.Errorf("invalid R2 credentials: %w: %w", err, auth.ErrValidation)
	}

	rc, _, err := r2.Get(ctx, key)
	if err != nil {
		return BackupManifest{}, fmt.Errorf("downloading R2 snapshot %q: %w", key, err)
	}
	defer func() { _ = rc.Close() }()

	rawBytes, err := io.ReadAll(io.LimitReader(rc, MaxBackupRestoreBytes+1))
	if err != nil {
		return BackupManifest{}, fmt.Errorf("reading R2 snapshot: %w", err)
	}
	if int64(len(rawBytes)) > MaxBackupRestoreBytes {
		return BackupManifest{}, ErrBackupDecompressionBomb
	}

	return m.RestoreFromArchiveBytes(ctx, rawBytes, in.RestoreOptions)
}

// RestoreFromArchiveBytes decrypts (if encrypted), validates SHA-256 checksums and zip-slip bounds,
// and atomically restores DB + /media + /themes + /plugins into m.dataDir.
func (m *BackupManager) RestoreFromArchiveBytes(ctx context.Context, rawBytes []byte, opts RestoreOptions) (BackupManifest, error) {
	if err := m.requireSetupUnlocked(ctx); err != nil {
		return BackupManifest{}, err
	}

	zipBytes := rawBytes
	if IsEncryptedArchive(rawBytes) {
		decrypted, err := DecryptArchive(rawBytes, opts.Passphrase)
		if err != nil {
			return BackupManifest{}, err
		}
		zipBytes = decrypted
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return BackupManifest{}, fmt.Errorf("opening backup zip: %w", auth.ErrValidation)
	}
	if len(zr.File) == 0 {
		return BackupManifest{}, fmt.Errorf("backup archive is empty: %w", auth.ErrValidation)
	}
	if len(zr.File) > MaxBackupRestoreFiles {
		return BackupManifest{}, fmt.Errorf("backup archive has %d entries (max %d): %w", len(zr.File), MaxBackupRestoreFiles, ErrBackupDecompressionBomb)
	}

	if err := os.MkdirAll(m.dataDir, 0o750); err != nil {
		return BackupManifest{}, fmt.Errorf("creating data dir: %w", err)
	}
	stageDir, err := os.MkdirTemp(m.dataDir, ".zb-restore-stage-*")
	if err != nil {
		return BackupManifest{}, fmt.Errorf("creating restore staging dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	absStage, err := filepath.Abs(stageDir)
	if err != nil {
		return BackupManifest{}, err
	}

	var totalExtracted int64
	for _, f := range zr.File {
		relPath, pathErr := sanitizeBackupZipPath(f.Name)
		if pathErr != nil {
			return BackupManifest{}, pathErr
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return BackupManifest{}, fmt.Errorf("symlink %q rejected in backup archive: %w", f.Name, ErrBackupZipSlip)
		}
		if !f.FileInfo().IsDir() && !mode.IsRegular() && mode.Type() != 0 {
			return BackupManifest{}, fmt.Errorf("unsupported file mode for %q: %w", f.Name, ErrBackupZipSlip)
		}
		if relPath == "" || relPath == "." {
			continue
		}

		targetPath := filepath.Join(absStage, filepath.FromSlash(relPath))
		if !isBackupPathWithinRoot(absStage, targetPath) {
			return BackupManifest{}, fmt.Errorf("entry %q escapes staging root: %w", f.Name, ErrBackupZipSlip)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o750); err != nil {
				return BackupManifest{}, err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o750); err != nil {
			return BackupManifest{}, err
		}

		written, copyErr := copyBackupZipEntryLimited(f, targetPath, MaxBackupSingleFileBytes, MaxBackupRestoreBytes-totalExtracted)
		if copyErr != nil {
			return BackupManifest{}, copyErr
		}
		totalExtracted += written
	}

	// Read and validate manifest.json + verify SHA-256 of every listed file.
	manifestPath := filepath.Join(absStage, "manifest.json")
	// #nosec G304 -- manifestPath is strictly inside temporary staging dir.
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return BackupManifest{}, fmt.Errorf("missing manifest.json in backup archive: %w", auth.ErrValidation)
	}
	var manifest BackupManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return BackupManifest{}, fmt.Errorf("invalid manifest.json: %w", auth.ErrValidation)
	}
	if manifest.Version != 1 || len(manifest.Files) == 0 {
		return BackupManifest{}, fmt.Errorf("unsupported or empty backup manifest: %w", auth.ErrValidation)
	}

	for _, entry := range manifest.Files {
		relPath, pathErr := sanitizeBackupZipPath(entry.Path)
		if pathErr != nil {
			return BackupManifest{}, pathErr
		}
		fullPath := filepath.Join(absStage, filepath.FromSlash(relPath))
		if !isBackupPathWithinRoot(absStage, fullPath) {
			return BackupManifest{}, ErrBackupZipSlip
		}
		actualHash, hashErr := fileSHA256(fullPath)
		if hashErr != nil {
			return BackupManifest{}, fmt.Errorf("missing archived file %q: %w", entry.Path, ErrBackupChecksumMismatch)
		}
		if !strings.EqualFold(actualHash, entry.SHA256) {
			return BackupManifest{}, fmt.Errorf("checksum mismatch for %q: expected %s, got %s: %w", entry.Path, entry.SHA256, actualHash, ErrBackupChecksumMismatch)
		}
	}

	rewriteSecrets, err := m.secretRewriter(absStage, opts)
	if err != nil {
		return BackupManifest{}, err
	}
	if err := m.installRestore(ctx, absStage, manifest, rewriteSecrets); err != nil {
		return BackupManifest{}, err
	}
	if opts.DiscardSecrets {
		m.logger.Warn("backup restored; secrets that could not be decrypted, including two-factor enrollments, were discarded")
	}

	if m.onRestored != nil {
		m.onRestored()
	}

	return manifest, nil
}

// secretRewriter prepares re-encryption of restored secrets with this server's key. It returns nil
// when the server has no encryption configured.
func (m *BackupManager) secretRewriter(stageDir string, opts RestoreOptions) (func(context.Context, *sql.Tx) error, error) {
	if m.settings == nil || m.settings.secretBox == nil {
		return nil, nil
	}
	boxes, err := auth.ParseMasterKey(opts.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("reading encryption key: %w", err)
	}
	// #nosec G304 -- a constant path inside the temporary staging directory.
	archived, err := os.ReadFile(filepath.Join(stageDir, filepath.FromSlash(encryptionKeyPath)))
	if err == nil {
		fromArchive, err := auth.ParseMasterKey(string(archived))
		if err != nil {
			return nil, fmt.Errorf("reading archived encryption key: %w", err)
		}
		boxes = append(boxes, fromArchive...)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("reading archived encryption key: %w", err)
	}
	rewriter := secretRewriter{
		from:    append(boxes, m.settings.secretBox),
		to:      m.settings.secretBox,
		rebind:  func(q string) string { return q },
		discard: opts.DiscardSecrets,
	}
	if m.database != nil {
		rewriter.rebind = m.database.Rebind
	}
	return rewriter.run, nil
}

// installRestore puts verified files from stageDir in place. Everything that can be refused is
// checked before live files or the database are touched.
func (m *BackupManager) installRestore(ctx context.Context, stageDir string, manifest BackupManifest, rewriteSecrets func(context.Context, *sql.Tx) error) error {
	prepare := func(tx *sql.Tx) error {
		if rewriteSecrets == nil {
			return nil
		}
		return rewriteSecrets(ctx, tx)
	}
	if m.database == nil {
		return m.restoreDirectories(stageDir)
	}
	dialect := m.database.Dialect()
	if manifest.DBDialect != string(dialect) {
		return fmt.Errorf("this backup was made from a %s database and cannot be restored into %s: %w", manifest.DBDialect, dialect, auth.ErrValidation)
	}

	databaseFile := sqliteSnapshotPath
	if dialect == db.DialectPostgres {
		databaseFile = postgresDumpPath
	}
	staged := filepath.Join(stageDir, filepath.FromSlash(databaseFile))
	if _, err := os.Stat(staged); err != nil {
		return fmt.Errorf("backup archive is missing its database (%s): %w", databaseFile, auth.ErrValidation)
	}

	if dialect == db.DialectPostgres {
		// #nosec G304 -- a constant path inside the temporary staging directory.
		dump, err := os.Open(staged)
		if err != nil {
			return fmt.Errorf("opening database dump: %w", err)
		}
		defer func() { _ = dump.Close() }()
		err = m.database.RestorePostgres(ctx, dump, func(tx *sql.Tx) error {
			if err := prepare(tx); err != nil {
				return err
			}
			return m.restoreDirectories(stageDir)
		})
		if errors.Is(err, db.ErrInvalidDump) {
			return fmt.Errorf("%w: %w", err, auth.ErrValidation)
		}
		if err != nil {
			return fmt.Errorf("restoring postgres database: %w", err)
		}
		return nil
	}

	if err := db.EditSQLiteFile(ctx, staged, prepare); err != nil {
		return fmt.Errorf("preparing sqlite database: %w", err)
	}
	if err := m.restoreDirectories(stageDir); err != nil {
		return err
	}
	if err := m.database.RestoreSQLite(ctx, staged); err != nil {
		return fmt.Errorf("restoring sqlite database: %w", err)
	}
	return nil
}

func (m *BackupManager) restoreDirectories(stageDir string) error {
	for _, sub := range []string{"media", "themes", "plugins"} {
		staged := filepath.Join(stageDir, sub)
		if info, err := os.Stat(staged); err == nil && info.IsDir() {
			if err := replaceDirectory(staged, filepath.Join(m.dataDir, sub)); err != nil {
				return fmt.Errorf("restoring %s directory: %w", sub, err)
			}
		}
	}
	return nil
}

// StartScheduler starts a background goroutine that runs scheduled R2 backups when configured.
func (m *BackupManager) StartScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var lastRunDay string
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if m.settings == nil {
					continue
				}
				cf := m.settings.GetCloudflareConfig(ctx)
				if !cf.Enabled || cf.R2Bucket == "" || cf.BackupSchedule == "" || cf.BackupSchedule == "off" {
					continue
				}
				day := now.UTC().Format("2006-01-02")
				if cf.BackupSchedule == "daily" && day == lastRunDay {
					continue
				}
				if cf.BackupSchedule == "weekly" && (now.UTC().Weekday() != time.Sunday || day == lastRunDay) {
					continue
				}
				if _, err := m.CreateBackup(ctx, nil, CreateBackupInput{UploadToR2: true}, "scheduler"); err != nil {
					m.logger.Error("scheduled R2 backup failed", "error", err)
				} else {
					lastRunDay = day
					m.logger.Info("scheduled R2 backup completed", "day", day)
				}
			}
		}
	}()
}

// IsEncryptedArchive reports whether data begins with the ZeroBlocks AES-256-GCM backup envelope header.
func IsEncryptedArchive(data []byte) bool {
	return len(data) >= len(backupEncMagic) && string(data[:len(backupEncMagic)]) == backupEncMagic
}

// EncryptArchive encrypts a backup .zip payload with AES-256-GCM using an Argon2id-derived key.
func EncryptArchive(plain []byte, passphrase string) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, ErrPassphraseRequired
	}
	salt := make([]byte, backupSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generating salt: %w", err)
	}
	key := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generating nonce: %w", err)
	}
	ciphertext := aead.Seal(nil, nonce, plain, []byte(backupEncMagic))

	var out bytes.Buffer
	out.Grow(len(backupEncMagic) + len(salt) + len(nonce) + len(ciphertext))
	out.WriteString(backupEncMagic)
	out.Write(salt)
	out.Write(nonce)
	out.Write(ciphertext)
	return out.Bytes(), nil
}

// DecryptArchive decrypts an AES-256-GCM backup archive created by EncryptArchive.
func DecryptArchive(data []byte, passphrase string) ([]byte, error) {
	if !IsEncryptedArchive(data) {
		return data, nil
	}
	if strings.TrimSpace(passphrase) == "" {
		return nil, ErrPassphraseRequired
	}
	headerLen := len(backupEncMagic) + backupSaltLen + 12
	if len(data) < headerLen {
		return nil, ErrInvalidPassphrase
	}
	salt := data[len(backupEncMagic) : len(backupEncMagic)+backupSaltLen]
	nonce := data[len(backupEncMagic)+backupSaltLen : headerLen]
	ciphertext := data[headerLen:]

	key := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce, ciphertext, []byte(backupEncMagic))
	if err != nil {
		return nil, ErrInvalidPassphrase
	}
	return plain, nil
}

func (m *BackupManager) requireSetupUnlocked(ctx context.Context) error {
	count, err := m.store.CountUsers(ctx)
	if err != nil {
		return fmt.Errorf("checking setup state: %w", err)
	}
	if count > 0 {
		return auth.ErrSetupLocked
	}
	return nil
}

func (m *BackupManager) configuredR2Client(ctx context.Context) (*media.R2Storage, string, error) {
	if m.settings == nil {
		return nil, "", errors.New("settings service not configured")
	}
	cf := m.settings.GetCloudflareConfig(ctx)
	if !cf.Enabled {
		return nil, "", errors.New("cloudflare integration is disabled")
	}
	r2, err := m.r2Factory(media.R2Config{
		AccountID:       cf.AccountID,
		Endpoint:        cf.R2Endpoint,
		Bucket:          cf.R2Bucket,
		AccessKeyID:     cf.R2AccessKeyID,
		SecretAccessKey: cf.R2SecretAccessKey,
	})
	if err != nil {
		return nil, "", err
	}
	prefix := cf.R2BackupPrefix
	if prefix == "" {
		prefix = "backups/"
	}
	return r2, prefix, nil
}

func (m *BackupManager) buildBackupZip(ctx context.Context, now time.Time, includeKey bool) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	var entries []BackupFileEntry
	addFile := func(archivePath string, data []byte) error {
		fw, err := zw.Create(archivePath)
		if err != nil {
			return fmt.Errorf("creating zip entry %s: %w", archivePath, err)
		}
		if _, err := fw.Write(data); err != nil {
			return fmt.Errorf("writing zip entry %s: %w", archivePath, err)
		}
		sum := sha256.Sum256(data)
		entries = append(entries, BackupFileEntry{
			Path:   archivePath,
			Size:   int64(len(data)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		return nil
	}

	dialect := "sqlite"
	if m.database != nil {
		dialect = string(m.database.Dialect())
		if m.database.Dialect() == db.DialectSQLite {
			tmpDir, err := os.MkdirTemp("", "zb-sqlite-snap-*")
			if err != nil {
				_ = zw.Close()
				return nil, fmt.Errorf("creating temp dir for sqlite snapshot: %w", err)
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			snapPath := filepath.Join(tmpDir, "zeroblocks.db")
			if err := m.database.BackupSQLite(ctx, snapPath); err != nil {
				_ = zw.Close()
				return nil, err
			}
			// #nosec G304 -- snapPath is created inside os.MkdirTemp above.
			dbBytes, err := os.ReadFile(snapPath)
			if err != nil {
				_ = zw.Close()
				return nil, fmt.Errorf("reading sqlite snapshot: %w", err)
			}
			if err := addFile(sqliteSnapshotPath, dbBytes); err != nil {
				_ = zw.Close()
				return nil, err
			}
		}
	}

	if m.database != nil && m.database.Dialect() == db.DialectPostgres {
		var dump bytes.Buffer
		if err := m.database.DumpPostgres(ctx, &dump); err != nil {
			return nil, fmt.Errorf("backing up database: %w", err)
		}
		if err := addFile(postgresDumpPath, dump.Bytes()); err != nil {
			return nil, err
		}
	}

	keyIncluded := false
	if includeKey && m.settings != nil && m.settings.secretBox != nil {
		if err := addFile(encryptionKeyPath, []byte(hex.EncodeToString(m.settings.secretBox.Key()))); err != nil {
			return nil, err
		}
		keyIncluded = true
	}

	// Pack media, themes, and plugins directories if present.
	for _, sub := range []string{"media", "themes", "plugins"} {
		dirPath := filepath.Join(m.dataDir, sub)
		if info, err := os.Stat(dirPath); err != nil || !info.IsDir() {
			continue
		}
		walkErr := filepath.WalkDir(dirPath, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(dirPath, p)
			if err != nil {
				return err
			}
			archivePath := path.Join(sub, filepath.ToSlash(rel))
			// #nosec G304,G122 -- path walked strictly within configured m.dataDir subdirectories with symlinks skipped.
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return addFile(archivePath, data)
		})
		if walkErr != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("archiving %s: %w", sub, walkErr)
		}
	}

	// Export settings metadata snapshot.
	if rows, err := m.store.ListSettings(ctx); err == nil {
		cfgJSON, _ := json.MarshalIndent(rows, "", "  ")
		if err := addFile("config/settings.json", cfgJSON); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}

	manifest := BackupManifest{
		Version:    1,
		AppVersion: config.Version,
		CreatedAt:  now,
		DBDialect:  dialect,

		IncludesEncryptionKey: keyIncluded,
		Files:                 entries,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	mw, err := zw.Create("manifest.json")
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err := mw.Write(manifestBytes); err != nil {
		_ = zw.Close()
		return nil, err
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finalizing backup zip: %w", err)
	}
	return buf.Bytes(), nil
}

func sanitizeBackupZipPath(rawName string) (string, error) {
	if strings.ContainsRune(rawName, '\x00') {
		return "", fmt.Errorf("zip entry contains NUL byte: %w", ErrBackupZipSlip)
	}
	if strings.HasPrefix(rawName, "/") || strings.HasPrefix(rawName, "\\") {
		return "", fmt.Errorf("absolute path %q rejected: %w", rawName, ErrBackupZipSlip)
	}
	if len(rawName) >= 2 && rawName[1] == ':' {
		return "", fmt.Errorf("drive-letter path %q rejected: %w", rawName, ErrBackupZipSlip)
	}
	normalized := strings.ReplaceAll(rawName, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path traversal segment in %q rejected: %w", rawName, ErrBackupZipSlip)
		}
	}
	cleaned := path.Clean(normalized)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("cleaned path %q escapes root: %w", rawName, ErrBackupZipSlip)
	}
	return cleaned, nil
}

func isBackupPathWithinRoot(rootAbs, targetAbs string) bool {
	rel, err := filepath.Rel(rootAbs, targetAbs)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func copyBackupZipEntryLimited(f *zip.File, destPath string, maxSingle, remainingBudget int64) (int64, error) {
	limit := maxSingle
	if remainingBudget < limit {
		limit = remainingBudget
	}
	if limit < 0 {
		return 0, ErrBackupDecompressionBomb
	}
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("opening backup zip entry %q: %w", f.Name, err)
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
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if written > limit {
		return 0, ErrBackupDecompressionBomb
	}
	return written, nil
}

func fileSHA256(filePath string) (string, error) {
	// #nosec G304 -- filePath is verified strictly inside temporary staging directory.
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func replaceDirectory(srcDir, destDir string) error {
	if err := os.RemoveAll(destDir); err != nil {
		return err
	}
	return os.Rename(srcDir, destDir)
}

func toBackupView(b db.BackupRecord) BackupView {
	return BackupView{
		ID:            b.ID,
		Filename:      b.Filename,
		StorageDriver: b.StorageDriver,
		StorageKey:    b.StorageKey,
		SizeBytes:     b.SizeBytes,
		SHA256:        b.SHA256,
		Encrypted:     b.Encrypted,
		Status:        b.Status,
		ErrorMessage:  b.ErrorMessage,
		CreatedAt:     b.CreatedAt,
	}
}
