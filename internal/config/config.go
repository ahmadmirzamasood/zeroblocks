package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Build metadata injected via -ldflags at compile time.
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// DefaultSessionTTL is the default lifetime for authenticated sessions.
const DefaultSessionTTL = 7 * 24 * time.Hour

// Config holds runtime configuration for ZeroBlocks.
type Config struct {
	Addr           string
	Port           int
	DataDir        string
	DatabaseURL    string
	MasterKey      string
	SecureCookies  bool
	TrustedProxies []string
	CORSOrigins    []string
	SessionTTL     time.Duration
	// DisableTurnstile skips the login challenge, so a site locked out by wrong Turnstile keys can be recovered.
	DisableTurnstile bool
}

// Load resolves configuration from environment variables with safe defaults.
func Load() Config {
	port := 8080
	addr := ":8080"

	if v := strings.TrimSpace(os.Getenv("ZEROBLOCKS_ADDR")); v != "" {
		addr = v
		if p, ok := extractPort(v); ok {
			port = p
		}
	} else if rawPort := firstNonEmpty(os.Getenv("ZEROBLOCKS_PORT"), os.Getenv("PORT")); rawPort != "" {
		if strings.HasPrefix(rawPort, ":") {
			addr = rawPort
			if p, ok := extractPort(rawPort); ok {
				port = p
			}
		} else if p, err := strconv.Atoi(rawPort); err == nil && p > 0 && p <= 65535 {
			port = p
			addr = fmt.Sprintf(":%d", p)
		} else {
			addr = ":" + rawPort
		}
	}

	dataDir := firstNonEmpty(os.Getenv("ZEROBLOCKS_DATA_DIR"), "./data")
	databaseURL := firstNonEmpty(os.Getenv("DATABASE_URL"), os.Getenv("ZEROBLOCKS_DATABASE_URL"))
	masterKey := strings.TrimSpace(os.Getenv("ZEROBLOCKS_MASTER_KEY"))
	secureCookies := parseBool(os.Getenv("ZEROBLOCKS_SECURE_COOKIES"))
	trustedProxies := splitCSV(os.Getenv("ZEROBLOCKS_TRUSTED_PROXIES"))
	corsOrigins := splitCSV(os.Getenv("ZEROBLOCKS_CORS_ORIGINS"))

	return Config{
		Addr:           addr,
		Port:           port,
		DataDir:        dataDir,
		DatabaseURL:    databaseURL,
		MasterKey:      masterKey,
		SecureCookies:  secureCookies,
		TrustedProxies: trustedProxies,
		CORSOrigins:    corsOrigins,
		SessionTTL:     DefaultSessionTTL,

		DisableTurnstile: parseBool(os.Getenv("ZEROBLOCKS_DISABLE_TURNSTILE")),
	}
}

// ParseFlags loads environment defaults and applies CLI flags (--port, --addr, --data-dir, --database-url).
func ParseFlags(args []string, stderr io.Writer) (Config, error) {
	cfg := Load()

	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	if stderr != nil {
		fs.SetOutput(stderr)
	}

	portFlag := fs.Int("port", cfg.Port, "HTTP listen port (e.g. 8080)")
	addrFlag := fs.String("addr", cfg.Addr, "HTTP listen address (e.g. :8080 or 127.0.0.1:8080)")
	dataDirFlag := fs.String("data-dir", cfg.DataDir, "Directory for SQLite database and local data")
	databaseURLFlag := fs.String("database-url", cfg.DatabaseURL, "PostgreSQL connection URL (defaults to embedded SQLite when empty)")

	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parsing flags: %w", err)
	}

	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	if visited["port"] {
		if *portFlag < 0 || *portFlag > 65535 {
			return Config{}, fmt.Errorf("invalid --port value %d: must be between 0 and 65535", *portFlag)
		}
		cfg.Port = *portFlag
		if !visited["addr"] {
			cfg.Addr = fmt.Sprintf(":%d", *portFlag)
		}
	}
	if visited["addr"] {
		cfg.Addr = strings.TrimSpace(*addrFlag)
		if p, ok := extractPort(cfg.Addr); ok {
			cfg.Port = p
		}
	}
	if visited["data-dir"] {
		cfg.DataDir = strings.TrimSpace(*dataDirFlag)
	}
	if visited["database-url"] {
		cfg.DatabaseURL = strings.TrimSpace(*databaseURLFlag)
	}

	return cfg, nil
}

// SQLitePath returns the default SQLite database file path inside DataDir.
func (c Config) SQLitePath() string {
	dir := c.DataDir
	if dir == "" {
		dir = "./data"
	}
	return filepath.Join(dir, "zeroblocks.db")
}

// IsPostgres reports whether DatabaseURL targets a PostgreSQL database.
func (c Config) IsPostgres() bool {
	u := strings.ToLower(strings.TrimSpace(c.DatabaseURL))
	return strings.HasPrefix(u, "postgres://") || strings.HasPrefix(u, "postgresql://")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func extractPort(addr string) (int, bool) {
	idx := strings.LastIndex(addr, ":")
	if idx < 0 || idx == len(addr)-1 {
		return 0, false
	}
	p, err := strconv.Atoi(addr[idx+1:])
	if err != nil || p < 0 || p > 65535 {
		return 0, false
	}
	return p, true
}
