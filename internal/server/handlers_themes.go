package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/themes"
)

// InvalidateAllCaches clears both feed caches and rendered public HTML page caches.
func (s *Server) InvalidateAllCaches(ctx context.Context) {
	s.InvalidateFeedCache()
	if s.themes != nil {
		s.themes.InvalidateCache(ctx)
	}
	s.triggerCDNPurgeAsync()
}

func (s *Server) handleListThemes(w http.ResponseWriter, r *http.Request) {
	list := s.themes.ListThemes(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"themes":       list,
		"active_theme": s.themes.GetActiveThemeSlug(r.Context()),
	})
}

func (s *Server) handleGetTheme(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	view, err := s.themes.GetTheme(r.Context(), slug)
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleActivateTheme(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	slug := chi.URLParam(r, "slug")
	view, err := s.themes.ActivateTheme(r.Context(), actor, slug, s.clientIP(r))
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	s.triggerCDNPurgeAsync()
	if s.plugins != nil {
		s.plugins.DispatchWebhookEvent(r.Context(), "theme.updated", map[string]any{"action": "activated", "theme": slug})
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleGetThemeTokens(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	tokens, err := s.themes.GetEffectiveTokens(r.Context(), slug)
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"theme_slug": slug,
		"tokens":     tokens,
	})
}

func (s *Server) handleUpdateThemeTokens(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	slug := chi.URLParam(r, "slug")
	var req struct {
		Tokens map[string]string `json:"tokens"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid JSON payload")
		return
	}
	updated, err := s.themes.UpdateTokens(r.Context(), actor, slug, req.Tokens, s.clientIP(r))
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	s.triggerCDNPurgeAsync()
	writeJSON(w, http.StatusOK, map[string]any{
		"theme_slug": slug,
		"tokens":     updated,
	})
}

func (s *Server) handleImportThemeZip(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, themes.MaxZipUploadBytes+1<<20)
	// #nosec G120 -- request body is strictly bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(themes.MaxZipUploadBytes); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "theme zip archive exceeds maximum allowed size")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "multipart form field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, themes.MaxZipUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_failed", "failed to read uploaded archive")
		return
	}
	if int64(len(data)) > themes.MaxZipUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "theme zip archive exceeds maximum allowed size")
		return
	}

	view, err := s.themes.ImportThemeZip(r.Context(), actor, bytes.NewReader(data), int64(len(data)), s.clientIP(r))
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) handleExportThemeZip(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	slug := chi.URLParam(r, "slug")
	var buf bytes.Buffer
	if err := s.themes.ExportThemeZip(r.Context(), actor, slug, &buf); err != nil {
		s.handleThemeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+slug+`.zip"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) handleDeleteTheme(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	slug := chi.URLParam(r, "slug")
	if err := s.themes.DeleteTheme(r.Context(), actor, slug, s.clientIP(r)); err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "slug": slug})
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	themeSlug := strings.TrimSpace(r.URL.Query().Get("theme"))
	items, err := s.themes.ListTemplates(r.Context(), themeSlug)
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"theme_slug": themeSlug,
		"templates":  items,
	})
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	themeSlug := strings.TrimSpace(r.URL.Query().Get("theme"))
	slot := chi.URLParam(r, "slot")
	item, err := s.themes.GetTemplate(r.Context(), themeSlug, slot)
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUpsertTemplate(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	themeSlug := strings.TrimSpace(r.URL.Query().Get("theme"))
	slot := chi.URLParam(r, "slot")
	var in themes.UpsertTemplateInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid JSON payload")
		return
	}
	item, err := s.themes.UpsertTemplate(r.Context(), actor, themeSlug, slot, in, s.clientIP(r))
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	s.triggerCDNPurgeAsync()
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleResetTemplate(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	themeSlug := strings.TrimSpace(r.URL.Query().Get("theme"))
	slot := chi.URLParam(r, "slot")
	item, err := s.themes.ResetTemplate(r.Context(), actor, themeSlug, slot, s.clientIP(r))
	if err != nil {
		s.handleThemeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleServeThemeAsset(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	rel := chi.URLParam(r, "*")
	data, cleanPath, err := s.themes.ReadThemeAsset(slug, rel)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ct := mime.TypeByExtension(path.Ext(cleanPath))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- served from validated theme assets/ or screenshot.png with explicit Content-Type and nosniff.
	_, _ = w.Write(data)
}

func (s *Server) handlePublicSSR(w http.ResponseWriter, r *http.Request) {
	if s.store != nil {
		cleanPath := path.Clean("/" + r.URL.Path)
		if cleanPath != "/" {
			cleanPath = strings.TrimRight(cleanPath, "/")
		}
		if redir, err := s.store.GetRedirectBySourcePath(r.Context(), cleanPath); err == nil && redir.TargetURL != "" && !s.themes.ServesContent(r.Context(), cleanPath) {
			_ = s.store.IncrementRedirectHit(r.Context(), redir.ID, time.Now().UTC())
			code := redir.StatusCode
			if code < 300 || code >= 400 {
				code = http.StatusMovedPermanently
			}
			http.Redirect(w, r, redir.TargetURL, code)
			return
		}
	}

	res, err := s.themes.RenderPublicPath(r.Context(), r.URL.Path)
	if err != nil {
		s.logger.Error("rendering public page", "path", r.URL.Path, "error", err)
		http.Error(w, "failed to render page", http.StatusInternalServerError)
		return
	}
	if res.RedirectTo != "" {
		// Not cacheable: browsers keep 301s indefinitely, which would loop if the pattern is changed back.
		w.Header().Set("Cache-Control", "no-cache")
		http.Redirect(w, r, res.RedirectTo, res.Status)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if res.CacheHit {
		w.Header().Set("X-Cache", "HIT")
	} else {
		w.Header().Set("X-Cache", "MISS")
	}
	w.WriteHeader(res.Status)
	_, _ = w.Write(res.HTML)
}

func (s *Server) handleThemeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "theme or template not found")
	case errors.Is(err, themes.ErrZipSlip):
		writeError(w, http.StatusBadRequest, "unsafe_archive", err.Error())
	case errors.Is(err, themes.ErrDecompressionBomb):
		writeError(w, http.StatusRequestEntityTooLarge, "archive_limit_exceeded", err.Error())
	case errors.Is(err, auth.ErrValidation):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
	default:
		s.logger.Error("theme error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
