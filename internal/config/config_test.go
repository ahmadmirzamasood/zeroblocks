package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "")
	t.Setenv("PORT", "")

	cfg := Load()
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":8080")
	}
}

func TestLoadFromPort(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "")
	t.Setenv("PORT", "9090")

	cfg := Load()
	if cfg.Addr != ":9090" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, ":9090")
	}
}

func TestLoadFromZeroBlocksAddrTakesPrecedence(t *testing.T) {
	t.Setenv("ZEROBLOCKS_ADDR", "127.0.0.1:7070")
	t.Setenv("PORT", "9090")

	cfg := Load()
	if cfg.Addr != "127.0.0.1:7070" {
		t.Errorf("Addr = %q, want %q", cfg.Addr, "127.0.0.1:7070")
	}
}
