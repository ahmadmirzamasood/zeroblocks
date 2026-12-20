package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
)

func (s *Server) handleListContents(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	items, total, err := s.content.List(r.Context(), p, db.ContentFilter{
		Type:   strings.TrimSpace(q.Get("type")),
		Status: strings.TrimSpace(q.Get("status")),
		TermID: strings.TrimSpace(q.Get("term_id")),
		Search: strings.TrimSpace(q.Get("search")),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

func (s *Server) handleCreateContent(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in content.CreateInput
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := s.content.Create(r.Context(), p, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	if item.Status == content.StatusPublished {
		if s.plugins != nil {
			s.plugins.OnPostPublish(r.Context(), plugins.PostHookPayload{
				ID:        item.ID,
				Type:      item.Type,
				Slug:      item.Slug,
				Title:     item.Title,
				Status:    item.Status,
				AuthorID:  item.AuthorID,
				UpdatedAt: item.UpdatedAt,
			})
		}
		s.triggerCDNPurgeAsync()
	}
	writeJSON(w, http.StatusCreated, map[string]any{"item": item})
}

func (s *Server) handleGetContent(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	item, err := s.content.GetByID(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleUpdateContent(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var in content.UpdateInput
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := s.content.Update(r.Context(), p, id, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	if s.plugins != nil {
		payload := plugins.PostHookPayload{
			ID:        item.ID,
			Type:      item.Type,
			Slug:      item.Slug,
			Title:     item.Title,
			Status:    item.Status,
			AuthorID:  item.AuthorID,
			UpdatedAt: item.UpdatedAt,
		}
		s.plugins.OnPostUpdate(r.Context(), payload)
		if item.Status == content.StatusPublished {
			s.plugins.OnPostPublish(r.Context(), payload)
		}
	}
	if item.Status == content.StatusPublished {
		s.triggerCDNPurgeAsync()
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleDeleteContent(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.content.Delete(r.Context(), p, id, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleBulkContentAction(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in content.BulkActionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	affected, err := s.content.BulkAction(r.Context(), p, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"affected": affected,
	})
}

func (s *Server) handleListRevisions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	revs, err := s.content.ListRevisions(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": revs})
}

func (s *Server) handleCreateRevision(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	rev, err := s.content.SaveRevision(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"revision": rev})
}

func (s *Server) handleRestoreRevision(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	contentID := chi.URLParam(r, "id")
	revID := chi.URLParam(r, "revID")
	item, err := s.content.RestoreRevision(r.Context(), p, contentID, revID, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleListTerms(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	taxonomy := strings.TrimSpace(r.URL.Query().Get("taxonomy"))
	terms, err := s.content.ListTerms(r.Context(), p, taxonomy)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"terms": terms})
}

func (s *Server) handleCreateTerm(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in content.TermInput
	if !decodeJSON(w, r, &in) {
		return
	}
	term, err := s.content.CreateTerm(r.Context(), p, in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"term": term})
}

func (s *Server) handleUpdateTerm(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var in content.TermInput
	if !decodeJSON(w, r, &in) {
		return
	}
	term, err := s.content.UpdateTerm(r.Context(), p, id, in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"term": term})
}

func (s *Server) handleDeleteTerm(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.content.DeleteTerm(r.Context(), p, id); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleListMenus(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	menus, err := s.content.ListMenus(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"menus": menus})
}

func (s *Server) handleUpsertMenu(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in content.UpsertMenuInput
	if !decodeJSON(w, r, &in) {
		return
	}
	menu, err := s.content.UpsertMenu(r.Context(), p, in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"menu": menu})
}

func (s *Server) handlePreviewContent(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if s.themes == nil {
		writeError(w, http.StatusServiceUnavailable, "themes_unavailable", "theme renderer is not configured")
		return
	}

	var req struct {
		Type            string          `json:"type"`
		Title           string          `json:"title"`
		Slug            string          `json:"slug"`
		Excerpt         string          `json:"excerpt"`
		EditorMode      string          `json:"editor_mode"`
		Layout          json.RawMessage `json:"layout"`
		SEO             json.RawMessage `json:"seo"`
		FeaturedMediaID string          `json:"featured_media_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}

	contentType := strings.TrimSpace(req.Type)
	if contentType != content.TypePost && contentType != content.TypePage {
		contentType = content.TypePage
	}
	editorMode := strings.TrimSpace(req.EditorMode)
	if editorMode != content.EditorVisual {
		editorMode = content.EditorDocument
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Untitled Preview"
	}
	slug := strings.TrimSpace(req.Slug)
	if slug == "" {
		slug = "preview"
	}

	layoutJSON := "{}"
	if len(req.Layout) > 0 {
		layoutJSON = string(req.Layout)
	}
	seoJSON := "{}"
	if len(req.SEO) > 0 {
		seoJSON = string(req.SEO)
	}

	now := time.Now().UTC()
	previewItem := db.Content{
		Type:            contentType,
		Title:           title,
		Slug:            slug,
		Excerpt:         strings.TrimSpace(req.Excerpt),
		Status:          content.StatusDraft,
		EditorMode:      editorMode,
		LayoutJSON:      layoutJSON,
		SEOJSON:         seoJSON,
		AuthorID:        p.User.ID,
		FeaturedMediaID: strings.TrimSpace(req.FeaturedMediaID),
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	htmlBytes, err := s.themes.RenderContentPreview(r.Context(), previewItem)
	if err != nil {
		s.logger.Error("rendering content preview", "error", err)
		writeError(w, http.StatusInternalServerError, "preview_failed", "failed to render preview")
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- rendered through auto-escaped Go html/template and bluemonday-sanitized content renderer.
	_, _ = w.Write(htmlBytes)
}

func (s *Server) handleDeleteMenu(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.content.DeleteMenu(r.Context(), p, id); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
