package config

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "")
	t.Setenv("ZEROBLOCKS_PORT", "")
	t.Setenv("PORT", "")
	t.Setenv("ZEROBLOCKS_DATA_DIR", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ZEROBLOCKS_DATABASE_URL", "")

	cfg := Load()
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":8080")
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want %d", cfg.Port, 8080)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, "./data")
	}
	if cfg.IsPostgres() {
		t.Error("expected IsPostgres() == false by default")
	}
}

func TestLoadFromPort(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "")
	t.Setenv("ZEROBLOCKS_PORT", "")
	t.Setenv("PORT", "9090")

	cfg := Load()
	if cfg.Addr != ":9090" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":9090")
	}
	if cfg.Port != 9090 {
		t.Errorf("Port = %d, want %d", cfg.Port, 9090)
	}
}

func TestLoadFromZeroBlocksAddrTakesPrecedence(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "127.0.0.1:7070")
	t.Setenv("PORT", "9090")

	cfg := Load()
	if cfg.Addr != "127.0.0.1:7070" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, "127.0.0.1:7070")
	}
	if cfg.Port != 7070 {
		t.Errorf("Port = %d, want %d", cfg.Port, 7070)
	}
}

func TestParseFlagsOverridesEnv(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "")
	t.Setenv("PORT", "8080")
	t.Setenv("ZEROBLOCKS_DATA_DIR", "/env/data")
	t.Setenv("DATABASE_URL", "")

	var stderr bytes.Buffer
	cfg, err := ParseFlags([]string{
		"--port", "3456",
		"--data-dir", "/tmp/zb-data",
		"--database-url", "postgres://user:pass@localhost:5432/zeroblocks?sslmode=disable",
	}, &stderr)
	if err != nil {
		t.Fatalf("ParseFlags() error = %v", err)
	}
	if cfg.Port != 3456 || cfg.Addr != ":3456" {
		t.Errorf("got Port=%d Addr=%q, want 3456 / :3456", cfg.Port, cfg.Addr)
	}
	if cfg.DataDir != "/tmp/zb-data" {
		t.Errorf("DataDir = %q, want /tmp/zb-data", cfg.DataDir)
	}
	if !cfg.IsPostgres() {
		t.Error("expected IsPostgres() == true for postgres:// URL")
	}
	wantPath := filepath.Join("/tmp/zb-data", "zeroblocks.db")
	if got := cfg.SQLitePath(); got != wantPath {
		t.Errorf("SQLitePath() = %q, want %q", got, wantPath)
	}
}

func TestParseFlagsRejectsInvalidPort(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := ParseFlags([]string{"--port", "70000"}, &stderr); err == nil {
		t.Fatal("expected error for out-of-range --port, got nil")
	}
}
