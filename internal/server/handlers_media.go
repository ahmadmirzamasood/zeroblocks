package server

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
)

func (s *Server) handleListMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	items, total, err := s.media.List(r.Context(), p, db.MediaFilter{
		MimePrefix: strings.TrimSpace(q.Get("mime")),
		Search:     strings.TrimSpace(q.Get("search")),
		Limit:      limit,
		Offset:     offset,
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

func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	maxBody := s.media.MaxUploadBytes() + (1 << 20)
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	// #nosec G120 -- r.Body is strictly bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", "uploaded file exceeds maximum size limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_multipart", "expected multipart/form-data upload with 'file' field")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "form field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	altText := r.FormValue("alt_text")
	item, err := s.media.Upload(r.Context(), p, header.Filename, file, altText, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	if s.plugins != nil {
		s.plugins.OnMediaUpload(r.Context(), plugins.MediaHookPayload{
			ID:        item.ID,
			Filename:  item.Filename,
			MimeType:  item.MimeType,
			SizeBytes: item.SizeBytes,
			URL:       item.URL,
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"item": item})
}

func (s *Server) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	item, err := s.media.GetByID(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleUpdateMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var in struct {
		AltText string `json:"alt_text"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := s.media.UpdateMeta(r.Context(), p, id, in.AltText)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.media.Delete(r.Context(), p, id, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleServeMedia(w http.ResponseWriter, r *http.Request) {
	if s.media == nil {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(chi.URLParam(r, "*"), "/")
	rc, contentType, err := s.media.OpenPublic(r.Context(), key)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, auth.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "failed to load media", http.StatusInternalServerError)
		return
	}
	defer func() { _ = rc.Close() }()

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.Contains(strings.ToLower(contentType), "svg") {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}
