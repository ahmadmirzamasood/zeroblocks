package config

import (
	"os"
	"strings"
)

// Build metadata injected via -ldflags at compile time.
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

// Config holds runtime configuration for ZeroBlocks.
type Config struct {
	Addr string
}

// Load resolves configuration from environment variables with safe defaults.
func Load() Config {
	addr := ":8080"
	if v := strings.TrimSpace(os.Getenv("ZEROBLOCKS_ADDR")); v != "" {
		addr = v
	} else if port := strings.TrimSpace(os.Getenv("PORT")); port != "" {
		if strings.HasPrefix(port, ":") {
			addr = port
		} else {
			addr = ":" + port
		}
	}

	return Config{
		Addr: addr,
	}
}
