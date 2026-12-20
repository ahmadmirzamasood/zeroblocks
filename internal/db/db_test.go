package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
)

func TestOpenSQLiteWALAndMigrations(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}

	d, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() { _ = d.Close() }()

	if d.Dialect() != DialectSQLite {
		t.Fatalf("Dialect() = %q, want %q", d.Dialect(), DialectSQLite)
	}

	var journalMode string
	if err := d.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode error = %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Errorf("journal_mode = %q, want wal", journalMode)
	}

	var fk int
	if err := d.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys error = %v", err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}

	var busyTimeout int
	if err := d.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout error = %v", err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}

	// Re-running Migrate must be idempotent.
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}
}

func TestPostgresPlaceholderRebind(t *testing.T) {
	d := &DB{dialect: DialectPostgres}
	in := `SELECT * FROM users WHERE email = ? AND bio != '?' AND role = ?`
	want := `SELECT * FROM users WHERE email = $1 AND bio != '?' AND role = $2`
	if got := d.Rebind(in); got != want {
		t.Errorf("Rebind() =\n%s\nwant:\n%s", got, want)
	}
}

func TestNewIDFormatAndUniqueness(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := NewID()
		if len(id) != 26 {
			t.Fatalf("NewID() length = %d, want 26 (%q)", len(id), id)
		}
		if seen[id] {
			t.Fatalf("duplicate ULID generated: %s", id)
		}
		seen[id] = true
	}
}

func TestCreateInitialAdminLocksOnSecondCall(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() { _ = d.Close() }()

	store := NewStore(d)
	now := time.Now().UTC()
	admin := User{
		ID:           NewID(),
		Username:     "admin",
		Email:        "admin@example.com",
		PasswordHash: "hashed",
		Role:         "admin",
		DisplayName:  "Admin",
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := store.CreateInitialAdmin(ctx, admin, nil); err != nil {
		t.Fatalf("first CreateInitialAdmin() error = %v", err)
	}

	second := admin
	second.ID = NewID()
	second.Username = "admin2"
	second.Email = "admin2@example.com"
	err = store.CreateInitialAdmin(ctx, second, nil)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("second CreateInitialAdmin() error = %v, want ErrConflict", err)
	}
}
