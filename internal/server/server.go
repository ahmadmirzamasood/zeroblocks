package server

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/importer"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	"github.com/ahmadmirzamasood/zeroblocks/internal/updater"
)

// Options configures the HTTP server.
type Options struct {
	Config   config.Config
	AdminFS  fs.FS
	Logger   *slog.Logger
	Store    db.Store
	Auth     *auth.Service
	Settings *settings.Service
	Content  *content.Service
	Media    *media.Service
	Themes   *themes.Service
	Importer *importer.Service
	Plugins  *plugins.Service
	Backups  *settings.BackupManager
	Updater  *updater.Checker
}

// Server wraps the HTTP router and domain service dependencies.
type Server struct {
	cfg            config.Config
	router         chi.Router
	adminFS        fs.FS
	logger         *slog.Logger
	store          db.Store
	auth           *auth.Service
	settings       *settings.Service
	content        *content.Service
	media          *media.Service
	themes         *themes.Service
	importer       *importer.Service
	plugins        *plugins.Service
	backups        *settings.BackupManager
	updater        *updater.Checker
	feeds          *feedCache
	trustedProxies []*net.IPNet
	corsOrigins    map[string]bool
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

	corsMap := make(map[string]bool, len(opts.Config.CORSOrigins))
	for _, origin := range opts.Config.CORSOrigins {
		corsMap[strings.TrimRight(origin, "/")] = true
	}

	s := &Server{
		cfg:            opts.Config,
		router:         chi.NewRouter(),
		adminFS:        distFS,
		logger:         logger,
		store:          opts.Store,
		auth:           opts.Auth,
		settings:       opts.Settings,
		content:        opts.Content,
		media:          opts.Media,
		themes:         opts.Themes,
		importer:       opts.Importer,
		plugins:        opts.Plugins,
		backups:        opts.Backups,
		updater:        opts.Updater,
		feeds:          newFeedCache(),
		trustedProxies: auth.ParseTrustedProxies(opts.Config.TrustedProxies),
		corsOrigins:    corsMap,
	}

	if s.auth != nil && s.settings != nil {
		s.auth.SetPolicy(s.settings)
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
	s.router.Use(s.securityHeaders)
	s.router.Use(s.corsMiddleware)
}

func (s *Server) registerRoutes() {
	s.router.Route("/api", func(r chi.Router) {
		if s.auth != nil {
			r.Use(s.auth.AuthenticateMiddleware)
		}

		r.Get("/health", s.handleHealth)

		if s.auth != nil {
			r.Get("/setup/status", s.handleSetupStatus)
			r.Post("/setup", s.handleSetupComplete)
			if s.backups != nil {
				r.Post("/setup/r2/list", s.handleSetupR2List)
				r.Post("/setup/r2/restore", s.handleSetupR2Restore)
			}
			r.Post("/auth/login", s.handleLogin)

			r.Group(func(pr chi.Router) {
				pr.Use(auth.RequireCSRFMiddleware)
				pr.Post("/auth/logout", s.handleLogout)
			})

			r.Group(func(pr chi.Router) {
				pr.Use(auth.RequireAuthMiddleware)
				pr.Use(auth.RequireScopeMiddleware)
				pr.Use(auth.RequireCSRFMiddleware)

				// Reachable before two-factor enrollment, so a required enrollment can be completed.
				pr.Get("/auth/me", s.handleMe)
				pr.Post("/profile/totp/setup", s.handleBeginTOTP)
				pr.Post("/profile/totp/confirm", s.handleConfirmTOTP)
			})

			r.Group(func(pr chi.Router) {
				pr.Use(auth.RequireAuthMiddleware)
				pr.Use(auth.RequireScopeMiddleware)
				pr.Use(auth.RequireCSRFMiddleware)
				pr.Use(s.auth.RequireTOTPEnrollmentMiddleware)

				pr.Route("/profile", func(ur chi.Router) {
					ur.Put("/", s.handleUpdateProfile)
					ur.Post("/password", s.handleChangePassword)
					ur.Post("/totp/disable", s.handleDisableTOTP)
					ur.Get("/sessions", s.handleListSessions)
					ur.Delete("/sessions/{id}", s.handleRevokeSession)
					ur.Get("/tokens", s.handleListAPITokens)
					ur.Post("/tokens", s.handleCreateAPIToken)
					ur.Delete("/tokens/{id}", s.handleRevokeAPIToken)
				})

				pr.Route("/admin", func(ar chi.Router) {
					ar.Use(auth.RequireRoleMiddleware(auth.RoleAdmin))

					ar.Get("/users", s.handleListUsers)
					ar.Post("/users", s.handleCreateUser)
					ar.Patch("/users/{id}/role", s.handleUpdateUserRole)
					ar.Delete("/users/{id}", s.handleDeleteUser)

					if s.settings != nil {
						ar.Get("/settings", s.handleGetSettings)
						ar.Put("/settings/{group}", s.handleUpdateSettings)
						ar.Post("/cloudflare/purge", s.handlePurgeCloudflareCache)
					}

					if s.store != nil {
						ar.Get("/audit-logs", s.handleListAuditLogs)
					}

					if s.updater != nil {
						ar.Get("/updates", s.handleCheckUpdates)
					}

					if s.plugins != nil {
						ar.Route("/plugins", func(plr chi.Router) {
							plr.Get("/", s.handleListPlugins)
							plr.Post("/install", s.handleInstallPlugin)
							plr.Post("/{id}/enable", s.handleEnablePlugin)
							plr.Post("/{id}/disable", s.handleDisablePlugin)
							plr.Put("/{id}/permissions", s.handleUpdatePluginPermissions)
							plr.Delete("/{id}", s.handleDeletePlugin)
						})

						ar.Route("/webhooks", func(wr chi.Router) {
							wr.Get("/", s.handleListWebhooks)
							wr.Post("/", s.handleCreateWebhook)
							wr.Get("/deliveries", s.handleListWebhookDeliveries)
							wr.Put("/{id}", s.handleUpdateWebhook)
							wr.Delete("/{id}", s.handleDeleteWebhook)
							wr.Post("/{id}/test", s.handleTestWebhook)
						})
					}

					if s.backups != nil {
						ar.Route("/backups", func(br chi.Router) {
							br.Get("/", s.handleListBackups)
							br.Post("/", s.handleCreateBackup)
							br.Post("/prune-r2", s.handlePruneR2Backups)
							br.Get("/{id}/download", s.handleDownloadBackup)
							br.Delete("/{id}", s.handleDeleteBackup)
						})
					}

					if s.importer != nil {
						ar.Route("/import", func(ir chi.Router) {
							ir.Post("/preview", s.handleImportPreview)
							ir.Post("/start", s.handleImportStart)
							ir.Get("/jobs", s.handleListImportJobs)
							ir.Get("/jobs/{id}", s.handleGetImportJob)
							ir.Get("/jobs/{id}/report", s.handleDownloadImportReport)
						})
					}
				})

				if s.content != nil {
					pr.Route("/contents", func(cr chi.Router) {
						cr.Get("/", s.handleListContents)
						cr.Post("/", s.handleCreateContent)
						cr.Post("/bulk", s.handleBulkContentAction)
						cr.Post("/preview", s.handlePreviewContent)
						cr.Get("/{id}", s.handleGetContent)
						cr.Put("/{id}", s.handleUpdateContent)
						cr.Delete("/{id}", s.handleDeleteContent)
						cr.Get("/{id}/revisions", s.handleListRevisions)
						cr.Post("/{id}/revisions", s.handleCreateRevision)
						cr.Post("/{id}/revisions/{revID}/restore", s.handleRestoreRevision)
					})

					pr.Route("/terms", func(tr chi.Router) {
						tr.Get("/", s.handleListTerms)
						tr.Post("/", s.handleCreateTerm)
						tr.Put("/{id}", s.handleUpdateTerm)
						tr.Delete("/{id}", s.handleDeleteTerm)
					})

					pr.Route("/menus", func(mr chi.Router) {
						mr.Get("/", s.handleListMenus)
						mr.Put("/", s.handleUpsertMenu)
						mr.Delete("/{id}", s.handleDeleteMenu)
					})
				}

				if s.media != nil {
					pr.Route("/media", func(mr chi.Router) {
						mr.Get("/", s.handleListMedia)
						mr.Post("/", s.handleUploadMedia)
						mr.Get("/{id}", s.handleGetMedia)
						mr.Patch("/{id}", s.handleUpdateMedia)
						mr.Delete("/{id}", s.handleDeleteMedia)
					})
				}

				if s.themes != nil {
					pr.Route("/themes", func(tr chi.Router) {
						tr.Get("/", s.handleListThemes)
						tr.Post("/import", s.handleImportThemeZip)
						tr.Get("/{slug}", s.handleGetTheme)
						tr.Post("/{slug}/activate", s.handleActivateTheme)
						tr.Get("/{slug}/tokens", s.handleGetThemeTokens)
						tr.Put("/{slug}/tokens", s.handleUpdateThemeTokens)
						tr.Get("/{slug}/export", s.handleExportThemeZip)
						tr.Delete("/{slug}", s.handleDeleteTheme)
					})

					pr.Route("/templates", func(tr chi.Router) {
						tr.Get("/", s.handleListTemplates)
						tr.Get("/{slot}", s.handleGetTemplate)
						tr.Put("/{slot}", s.handleUpsertTemplate)
						tr.Delete("/{slot}", s.handleResetTemplate)
					})
				}
			})
		}

		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "endpoint not found")
		})
	})

	s.router.Get("/sitemap.xml", s.handleSitemapXML)
	s.router.Get("/robots.txt", s.handleRobotsTXT)
	s.router.Get("/rss.xml", s.handleRSSXML)
	s.router.Get("/media/*", s.handleServeMedia)

	if s.themes != nil {
		s.router.Get("/themes/{slug}/*", s.handleServeThemeAsset)
		adminH := s.allowTurnstile(s.adminHandler())
		s.router.Handle("/admin", adminH)
		s.router.Handle("/admin/*", adminH)
		s.router.Handle("/setup", adminH)
		s.router.Handle("/login", adminH)
		s.router.Handle("/assets/*", adminH)
		s.router.Get("/*", s.handlePublicSSR)
	} else {
		s.router.Handle("/*", s.allowTurnstile(s.adminHandler()))
	}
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

const (
	contentSecurityPolicy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; frame-src 'self' blob:"
	turnstileOrigin       = "https://challenges.cloudflare.com"
)

// allowTurnstile lets the admin app load the Cloudflare Turnstile widget while the login challenge is on.
func (s *Server) allowTurnstile(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.settings != nil && !strings.HasPrefix(r.URL.Path, "/assets/") && s.settings.TurnstileEnabled(r.Context()) {
			w.Header().Set("Content-Security-Policy", contentSecurityPolicy+" "+turnstileOrigin+"; script-src 'self' "+turnstileOrigin)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		if r.TLS != nil || s.cfg.SecureCookies {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
		if origin != "" && s.corsOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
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
