package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/importer"
)

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxXMLUploadBytes+1<<20)
	// #nosec G120 -- request body is strictly bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "XML upload exceeds maximum allowed size")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "multipart form field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	preview, err := s.importer.PreviewXML(r.Context(), actor, file)
	if err != nil {
		s.handleImporterError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleImportStart(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxXMLUploadBytes+1<<20)
	// #nosec G120 -- request body is strictly bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "XML upload exceeds maximum allowed size")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "multipart form field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	xmlBytes, err := io.ReadAll(io.LimitReader(file, importer.MaxXMLUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_failed", "failed to read uploaded XML file")
		return
	}
	if int64(len(xmlBytes)) > importer.MaxXMLUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "XML upload exceeds maximum allowed size")
		return
	}

	opts := importer.DefaultImportOptions()
	if v := r.FormValue("download_media"); v != "" {
		opts.DownloadMedia = parseBoolForm(v, true)
	}
	if v := r.FormValue("import_comments"); v != "" {
		opts.ImportComments = parseBoolForm(v, true)
	}
	if v := r.FormValue("import_menus"); v != "" {
		opts.ImportMenus = parseBoolForm(v, true)
	}
	if v := r.FormValue("create_redirects"); v != "" {
		opts.CreateRedirects = parseBoolForm(v, true)
	}

	filename := "export.xml"
	if hdr != nil && strings.TrimSpace(hdr.Filename) != "" {
		filename = hdr.Filename
	}

	job, err := s.importer.StartImportJob(r.Context(), actor, filename, xmlBytes, opts, s.clientIP(r))
	if err != nil {
		s.handleImporterError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleListImportJobs(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	jobs, err := s.importer.ListJobs(r.Context(), actor)
	if err != nil {
		s.handleImporterError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleGetImportJob(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	jobID := chi.URLParam(r, "id")
	job, err := s.importer.GetJob(r.Context(), actor, jobID)
	if err != nil {
		s.handleImporterError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) handleDownloadImportReport(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.PrincipalFromContext(r.Context())
	jobID := chi.URLParam(r, "id")
	job, err := s.importer.GetJob(r.Context(), actor, jobID)
	if err != nil {
		s.handleImporterError(w, err)
		return
	}
	if job.Report == nil {
		writeError(w, http.StatusConflict, "report_not_ready", "migration report is not ready yet")
		return
	}
	encoded, err := json.MarshalIndent(job.Report, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode_error", "failed to encode migration report")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="migration-report-`+jobID+`.json"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(encoded)
}

func (s *Server) handleImporterError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "administrator privileges required")
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "import job not found")
	case errors.Is(err, importer.ErrMalformedXML):
		writeError(w, http.StatusBadRequest, "malformed_xml", err.Error())
	case errors.Is(err, auth.ErrValidation):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
	default:
		s.logger.Error("importer error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func parseBoolForm(raw string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
