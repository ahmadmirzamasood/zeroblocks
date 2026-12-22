package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/exporter"
	"github.com/ahmadmirzamasood/zeroblocks/internal/importer"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
	"github.com/ahmadmirzamasood/zeroblocks/internal/server"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
	"github.com/ahmadmirzamasood/zeroblocks/internal/updater"
	defaultthemes "github.com/ahmadmirzamasood/zeroblocks/themes"
	adminweb "github.com/ahmadmirzamasood/zeroblocks/web/admin"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "export":
		return runExport(args[1:], stdout, stderr)
	case "version":
		_, _ = fmt.Fprintf(stdout, "zeroblocks %s (commit: %s, built: %s)\n", config.Version, config.Commit, config.BuildDate)
		return 0
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unknown command: %s\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runServe(args []string, stdout, stderr io.Writer) int {
	cfg, err := config.ParseFlags(args, stderr)
	if err != nil {
		return 2
	}

	logger := slog.New(slog.NewTextHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg)
	if err != nil {
		logger.Error("failed to initialize database", "error", err)
		return 1
	}
	defer func() {
		if closeErr := database.Close(); closeErr != nil {
			logger.Error("failed to close database", "error", closeErr)
		}
	}()

	masterKey, err := auth.LoadOrCreateMasterKey(cfg.MasterKey, cfg.DataDir)
	if err != nil {
		logger.Error("failed to load master key", "error", err)
		return 1
	}
	secretBox, err := auth.NewSecretBox(masterKey)
	if err != nil {
		logger.Error("failed to initialize secret encryption", "error", err)
		return 1
	}

	store := db.NewStore(database)
	authSvc, err := auth.NewService(auth.ServiceOptions{
		Store:         store,
		SecretBox:     secretBox,
		SessionTTL:    cfg.SessionTTL,
		SecureCookies: cfg.SecureCookies,
	})
	if err != nil {
		logger.Error("failed to initialize auth service", "error", err)
		return 1
	}

	settingsSvc, err := settings.NewServiceWithOptions(settings.ServiceOptions{
		Store:            store,
		SecretBox:        secretBox,
		DisableTurnstile: cfg.DisableTurnstile,
	})
	if err != nil {
		logger.Error("failed to initialize settings service", "error", err)
		return 1
	}

	var srv *server.Server
	pluginsSvc, err := plugins.NewService(plugins.ServiceOptions{
		Store:         store,
		SecretBox:     secretBox,
		PluginsDir:    filepath.Join(cfg.DataDir, "plugins"),
		Logger:        logger,
		SettingLookup: settingsSvc.GetPublicSetting,
		OnChange: func() {
			if srv != nil {
				srv.InvalidateAllCaches(context.Background())
			}
		},
	})
	if err != nil {
		logger.Error("failed to initialize plugins service", "error", err)
		return 1
	}

	backupMgr, err := settings.NewBackupManager(settings.BackupManagerOptions{
		Store:    store,
		Database: database,
		Settings: settingsSvc,
		DataDir:  cfg.DataDir,
		Logger:   logger,
		OnRestored: func() {
			if srv != nil {
				srv.InvalidateAllCaches(context.Background())
			}
		},
	})
	if err != nil {
		logger.Error("failed to initialize backup manager", "error", err)
		return 1
	}

	mediaStorage, err := media.NewLocalStorage(filepath.Join(cfg.DataDir, "media"))
	if err != nil {
		logger.Error("failed to initialize media storage", "error", err)
		return 1
	}
	mediaSvc, err := media.NewService(media.ServiceOptions{
		Store:   store,
		Storage: mediaStorage,
	})
	if err != nil {
		logger.Error("failed to initialize media service", "error", err)
		return 1
	}

	themeSvc, err := themes.NewService(themes.ServiceOptions{
		Store:        store,
		Settings:     settingsSvc,
		DefaultFS:    defaultthemes.FS,
		ThemesDir:    filepath.Join(cfg.DataDir, "themes"),
		WorkspaceDir: "./themes",
		OnRenderHead: func(ctx context.Context, pagePath, title, themeSlug string) string {
			return pluginsSvc.OnRenderHead(ctx, plugins.RenderHookPayload{
				Path:      pagePath,
				Title:     title,
				ThemeSlug: themeSlug,
			})
		},
		OnRenderFooter: func(ctx context.Context, pagePath, title, themeSlug string) string {
			return pluginsSvc.OnRenderFooter(ctx, plugins.RenderHookPayload{
				Path:      pagePath,
				Title:     title,
				ThemeSlug: themeSlug,
			})
		},
	})
	if err != nil {
		logger.Error("failed to initialize themes service", "error", err)
		return 1
	}

	contentSvc, err := content.NewService(content.ServiceOptions{
		Store: store,
		OnChange: func() {
			if srv != nil {
				srv.InvalidateAllCaches(context.Background())
			}
		},
	})
	if err != nil {
		logger.Error("failed to initialize content service", "error", err)
		return 1
	}

	importerSvc, err := importer.NewService(importer.ServiceOptions{
		Store: store,
		Media: mediaSvc,
		OnChange: func() {
			if srv != nil {
				srv.InvalidateAllCaches(context.Background())
			}
		},
	})
	if err != nil {
		logger.Error("failed to initialize importer service", "error", err)
		return 1
	}

	updateChecker := updater.NewChecker(updater.Options{
		CurrentVersion: config.Version,
	})

	srv, err = server.New(server.Options{
		Config:   cfg,
		AdminFS:  adminweb.DistFS,
		Logger:   logger,
		Store:    store,
		Auth:     authSvc,
		Settings: settingsSvc,
		Content:  contentSvc,
		Media:    mediaSvc,
		Themes:   themeSvc,
		Importer: importerSvc,
		Plugins:  pluginsSvc,
		Backups:  backupMgr,
		Updater:  updateChecker,
	})
	if err != nil {
		logger.Error("failed to initialize server", "error", err)
		return 1
	}

	// Start background publish scheduler (30s tick) and R2 backup scheduler.
	contentSvc.StartScheduler(ctx, content.DefaultSchedulerInterval, logger)
	backupMgr.StartScheduler(ctx, time.Hour)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting zeroblocks server", "addr", cfg.Addr, "db", database.Dialect(), "version", config.Version)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server exited with error", "error", err)
			return 1
		}
	case <-ctx.Done():
		logger.Info("shutting down server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			return 1
		}
	}

	return 0
}

func runExport(args []string, stdout, stderr io.Writer) int {
	cfg := config.Load()

	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "./dist", "Output directory for static HTML/CSS/asset export")
	dataDir := fs.String("data-dir", cfg.DataDir, "Directory for SQLite database and local data")
	databaseURL := fs.String("database-url", cfg.DatabaseURL, "PostgreSQL connection URL (defaults to embedded SQLite when empty)")
	baseURL := fs.String("base-url", "", "Override canonical site base URL for sitemap.xml, robots.txt, and rss.xml")

	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg.DataDir = strings.TrimSpace(*dataDir)
	cfg.DatabaseURL = strings.TrimSpace(*databaseURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to open database: %v\n", err)
		return 1
	}
	defer func() { _ = database.Close() }()

	store := db.NewStore(database)
	settingsSvc, err := settings.NewService(store)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to initialize settings service: %v\n", err)
		return 1
	}

	mediaStorage, err := media.NewLocalStorage(filepath.Join(cfg.DataDir, "media"))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to initialize media storage: %v\n", err)
		return 1
	}

	themeSvc, err := themes.NewService(themes.ServiceOptions{
		Store:        store,
		Settings:     settingsSvc,
		DefaultFS:    defaultthemes.FS,
		ThemesDir:    filepath.Join(cfg.DataDir, "themes"),
		WorkspaceDir: "./themes",
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: failed to initialize themes service: %v\n", err)
		return 1
	}

	summary, err := exporter.Export(ctx, exporter.Options{
		OutDir:   *outDir,
		BaseURL:  *baseURL,
		Store:    store,
		Settings: settingsSvc,
		Themes:   themeSvc,
		Storage:  mediaStorage,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: static export failed: %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintf(
		stdout,
		"Exported static site to %s (theme: %s, pages: %d, posts: %d, archives: %d, theme assets: %d, media: %d, files: %d, bytes: %d, duration: %s)\n",
		summary.OutDir,
		summary.ActiveTheme,
		summary.Pages,
		summary.Posts,
		summary.Archives,
		summary.ThemeAssets,
		summary.MediaFiles,
		summary.TotalFiles,
		summary.TotalBytes,
		summary.Duration.Round(time.Millisecond),
	)
	return 0
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "ZeroBlocks — Single-binary Go web CMS")
	_, _ = fmt.Fprintln(w, "")
	_, _ = fmt.Fprintln(w, "Usage:")
	_, _ = fmt.Fprintln(w, "  zeroblocks <command> [flags]")
	_, _ = fmt.Fprintln(w, "")
	_, _ = fmt.Fprintln(w, "Commands:")
	_, _ = fmt.Fprintln(w, "  serve     Start the HTTP server (--port, --data-dir, --database-url)")
	_, _ = fmt.Fprintln(w, "  export    Export static HTML/CSS/assets (--out, --data-dir, --database-url, --base-url)")
	_, _ = fmt.Fprintln(w, "  version   Print build version information")
}
