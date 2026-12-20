package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Dialect identifies the active SQL database engine.
type Dialect string

const (
	// DialectSQLite targets the embedded pure-Go SQLite engine.
	DialectSQLite Dialect = "sqlite"
	// DialectPostgres targets PostgreSQL via pgx/v5.
	DialectPostgres Dialect = "postgres"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("record not found")

// ErrConflict is returned when a uniqueness or state precondition is violated.
var ErrConflict = errors.New("record conflict")

// DB wraps a *sql.DB with dialect-aware query rebinding and embedded migrations.
type DB struct {
	mu         sync.RWMutex
	sqlDB      *sql.DB
	dialect    Dialect
	sqlitePath string
}

// Open initializes a SQLite (WAL mode) or PostgreSQL database connection and runs migrations.
func Open(ctx context.Context, cfg config.Config) (*DB, error) {
	var (
		sqlDB   *sql.DB
		dialect Dialect
		err     error
	)

	if cfg.IsPostgres() {
		dialect = DialectPostgres
		sqlDB, err = sql.Open("pgx", cfg.DatabaseURL)
		if err != nil {
			return nil, fmt.Errorf("opening postgres connection: %w", err)
		}
		sqlDB.SetMaxOpenConns(25)
		sqlDB.SetMaxIdleConns(5)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
	} else {
		dialect = DialectSQLite
		dbPath := cfg.SQLitePath()
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("creating data directory: %w", err)
		}
		dsn := sqliteDSN(dbPath)
		sqlDB, err = sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("opening sqlite connection: %w", err)
		}
		// Single writer pool avoids SQLITE_BUSY contention while preserving WAL pragmas.
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
		sqlDB.SetConnMaxLifetime(0)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("pinging %s database: %w", dialect, err)
	}

	d := &DB{
		sqlDB:      sqlDB,
		dialect:    dialect,
		sqlitePath: cfg.SQLitePath(),
	}

	if dialect == DialectSQLite {
		if err := d.configureSQLite(ctx); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}

	if err := d.Migrate(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("running migrations: %w", err)
	}

	return d, nil
}

func sqliteDSN(dbPath string) string {
	// Use forward slashes for SQLite URI compatibility across OSes.
	clean := filepath.ToSlash(dbPath)
	return fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", clean)
}

func (d *DB) configureSQLite(ctx context.Context) error {
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA synchronous = NORMAL",
	}
	for _, p := range pragmas {
		if _, err := d.sqlDB.ExecContext(ctx, p); err != nil {
			return fmt.Errorf("applying %s: %w", p, err)
		}
	}
	return nil
}

// Dialect returns the active database dialect.
func (d *DB) Dialect() Dialect {
	return d.dialect
}

// SQL returns the underlying *sql.DB handle.
func (d *DB) SQL() *sql.DB {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.sqlDB
}

// SQLitePath returns the configured SQLite database file path (empty for Postgres).
func (d *DB) SQLitePath() string {
	if d.dialect != DialectSQLite {
		return ""
	}
	return d.sqlitePath
}

// Close closes the underlying database connection pool.
func (d *DB) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sqlDB == nil {
		return nil
	}
	return d.sqlDB.Close()
}

// BackupSQLite creates a consistent point-in-time SQLite snapshot at destPath using VACUUM INTO.
func (d *DB) BackupSQLite(ctx context.Context, destPath string) error {
	if d.dialect != DialectSQLite {
		return errors.New("BackupSQLite is only supported for SQLite databases")
	}
	if strings.TrimSpace(destPath) == "" {
		return errors.New("destination path is required")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return fmt.Errorf("creating backup destination dir: %w", err)
	}
	// VACUUM INTO fails if the destination file already exists.
	_ = os.Remove(destPath)

	d.mu.RLock()
	defer d.mu.RUnlock()
	if _, err := d.sqlDB.ExecContext(ctx, `VACUUM INTO ?`, destPath); err != nil {
		return fmt.Errorf("running sqlite VACUUM INTO: %w", err)
	}
	return nil
}

// RestoreSQLite atomically replaces the live SQLite database file with srcPath,
// removing stale WAL/SHM sidecars, reopening the connection, and verifying migrations.
func (d *DB) RestoreSQLite(ctx context.Context, srcPath string) error {
	if d.dialect != DialectSQLite {
		return errors.New("RestoreSQLite is only supported for SQLite databases")
	}
	if strings.TrimSpace(srcPath) == "" {
		return errors.New("source path is required")
	}

	d.mu.Lock()
	if d.sqlDB != nil {
		if err := d.sqlDB.Close(); err != nil {
			d.mu.Unlock()
			return fmt.Errorf("closing active sqlite db before restore: %w", err)
		}
		d.sqlDB = nil
	}

	// Remove WAL/SHM sidecar files before swapping the main database file.
	_ = os.Remove(d.sqlitePath + "-wal")
	_ = os.Remove(d.sqlitePath + "-shm")

	// Copy srcPath to a sibling temp file, then replace sqlitePath.
	tmpDest := d.sqlitePath + ".restoring"
	// #nosec G304 -- srcPath is an internal validated staging path from backup restore.
	data, err := os.ReadFile(srcPath)
	if err != nil {
		d.mu.Unlock()
		return fmt.Errorf("reading staged sqlite backup: %w", err)
	}
	// #nosec G703 -- tmpDest is derived strictly from configured d.sqlitePath inside DataDir.
	if err := os.WriteFile(tmpDest, data, 0o600); err != nil {
		d.mu.Unlock()
		return fmt.Errorf("writing temporary sqlite restore file: %w", err)
	}
	_ = os.Remove(d.sqlitePath)
	if err := os.Rename(tmpDest, d.sqlitePath); err != nil {
		d.mu.Unlock()
		return fmt.Errorf("replacing sqlite database file: %w", err)
	}

	sqlDB, err := sql.Open("sqlite", sqliteDSN(d.sqlitePath))
	if err != nil {
		d.mu.Unlock()
		return fmt.Errorf("reopening sqlite database: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		d.mu.Unlock()
		return fmt.Errorf("pinging restored sqlite database: %w", err)
	}

	d.sqlDB = sqlDB
	if err := d.configureSQLite(ctx); err != nil {
		d.mu.Unlock()
		return fmt.Errorf("configuring restored sqlite pragmas: %w", err)
	}
	d.mu.Unlock()

	if err := d.Migrate(ctx); err != nil {
		return fmt.Errorf("migrating restored sqlite database: %w", err)
	}
	return nil
}

// Rebind translates positional '?' placeholders to '$1, $2, ...' for PostgreSQL.
func (d *DB) Rebind(query string) string {
	if d.dialect != DialectPostgres {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	idx := 1
	inSingleQuote := false
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if ch == '\'' {
			inSingleQuote = !inSingleQuote
			b.WriteByte(ch)
			continue
		}
		if ch == '?' && !inSingleQuote {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(idx))
			idx++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// ExecContext executes a parameterized query using dialect-rebound placeholders.
func (d *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.sqlDB.ExecContext(ctx, d.Rebind(query), args...)
}

// QueryContext runs a parameterized query returning rows.
func (d *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.sqlDB.QueryContext(ctx, d.Rebind(query), args...)
}

// QueryRowContext runs a parameterized query expected to return at most one row.
func (d *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.sqlDB.QueryRowContext(ctx, d.Rebind(query), args...)
}

// Migrate applies all unapplied embedded SQL migrations in lexical order.
func (d *DB) Migrate(ctx context.Context) error {
	const createTable = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`
	if _, err := d.sqlDB.ExecContext(ctx, createTable); err != nil {
		return fmt.Errorf("creating schema_migrations table: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("reading embedded migrations: %w", err)
	}

	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		applied, err := d.isMigrationApplied(ctx, name)
		if err != nil {
			return fmt.Errorf("checking migration %s: %w", name, err)
		}
		if applied {
			continue
		}

		content, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("reading migration %s: %w", name, err)
		}

		tx, err := d.sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning migration tx %s: %w", name, err)
		}

		if err := execMigrationSQL(ctx, tx, string(content)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("executing migration %s: %w", name, err)
		}

		insertSQL := d.Rebind(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`)
		if _, err := tx.ExecContext(ctx, insertSQL, name, NowUTC()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("recording migration %s: %w", name, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing migration %s: %w", name, err)
		}
	}

	return nil
}

func (d *DB) isMigrationApplied(ctx context.Context, version string) (bool, error) {
	var count int
	err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func execMigrationSQL(ctx context.Context, tx *sql.Tx, script string) error {
	for _, stmt := range splitSQLStatements(script) {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("statement %q: %w", truncateSQL(stmt), err)
		}
	}
	return nil
}

func splitSQLStatements(script string) []string {
	var statements []string
	var cur strings.Builder
	lines := strings.Split(script, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "--") || trimmed == "" {
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
		if strings.HasSuffix(trimmed, ";") {
			stmt := strings.TrimSpace(cur.String())
			stmt = strings.TrimSuffix(stmt, ";")
			if stmt != "" {
				statements = append(statements, stmt)
			}
			cur.Reset()
		}
	}
	if rem := strings.TrimSpace(cur.String()); rem != "" {
		statements = append(statements, rem)
	}
	return statements
}

func truncateSQL(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key value") ||
		strings.Contains(msg, "sqlstate 23505")
}
