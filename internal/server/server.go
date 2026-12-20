package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
)

// Options configures the HTTP server.
type Options struct {
	Config  config.Config
	AdminFS fs.FS
	Logger  *slog.Logger
}

// Server wraps the HTTP router and dependencies.
type Server struct {
	cfg     config.Config
	router  chi.Router
	adminFS fs.FS
	logger  *slog.Logger
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

type apiErrorBody struct {
	Error apiErrorDetail `json:"error"`
}

type apiErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// New constructs a configured ZeroBlocks HTTP server.
func New(opts Options) (*Server, error) {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	var distFS fs.FS
	if opts.AdminFS != nil {
		sub, err := fs.Sub(opts.AdminFS, "dist")
		if err != nil {
			return nil, fmt.Errorf("mounting embedded admin dist: %w", err)
		}
		distFS = sub
	}

	s := &Server{
		cfg:     opts.Config,
		router:  chi.NewRouter(),
		adminFS: distFS,
		logger:  logger,
	}

	s.registerMiddleware()
	s.registerRoutes()

	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.router
}

func (s *Server) registerMiddleware() {
	s.router.Use(middleware.RequestID)
	s.router.Use(middleware.Recoverer)
	s.router.Use(securityHeaders)
}

func (s *Server) registerRoutes() {
	s.router.Route("/api", func(r chi.Router) {
		r.Get("/health", s.handleHealth)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "endpoint not found")
		})
	})

	s.router.Handle("/*", s.adminHandler())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Version: config.Version,
	})
}

func (s *Server) adminHandler() http.Handler {
	hasIndex := false
	if s.adminFS != nil {
		if f, err := s.adminFS.Open("index.html"); err == nil {
			_ = f.Close()
			hasIndex = true
		}
	}

	if !hasIndex {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(devFallbackHTML))
		})
	}

	fileServer := http.FileServer(http.FS(s.adminFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		if f, err := s.adminFS.Open(cleanPath); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// SPA fallback to index.html for client-side routes.
		indexBytes, err := fs.ReadFile(s.adminFS, "index.html")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to load admin interface")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, apiErrorBody{
		Error: apiErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

const devFallbackHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>ZeroBlocks — Dev Mode</title>
  <style>
    body { font-family: system-ui, -apple-system, sans-serif; margin: 3rem auto; max-width: 40rem; padding: 0 1.25rem; color: #0f172a; line-height: 1.6; }
    code { background: #f1f5f9; padding: 0.15rem 0.4rem; border-radius: 0.25rem; font-size: 0.9em; }
    .card { border: 1px solid #e2e8f0; border-radius: 0.75rem; padding: 1.5rem; background: #ffffff; }
  </style>
</head>
<body>
  <div class="card">
    <h1>ZeroBlocks</h1>
    <p>The embedded Admin SPA has not been built yet.</p>
    <p>Run <code>make dev</code> and open <code>http://localhost:5173</code> for frontend development, or run <code>make build</code> to embed <code>web/admin/dist</code> into the Go binary.</p>
    <p>API health check: <a href="/api/health">/api/health</a></p>
  </div>
</body>
</html>
`
