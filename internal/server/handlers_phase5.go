package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

// --- Setup R2 Restore (permanently locked once any user exists) ---

func (s *Server) handleSetupR2List(w http.ResponseWriter, r *http.Request) {
	if needs, err := s.auth.NeedsSetup(r.Context()); err != nil {
		s.handleDomainError(w, err)
		return
	} else if !needs {
		s.handleDomainError(w, auth.ErrSetupLocked)
		return
	}
	var creds settings.R2RestoreCredentials
	if !decodeJSON(w, r, &creds) {
		return
	}
	snapshots, err := s.backups.ListR2SnapshotsForSetup(r.Context(), creds)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snapshots})
}

func (s *Server) handleSetupR2Restore(w http.ResponseWriter, r *http.Request) {
	if needs, err := s.auth.NeedsSetup(r.Context()); err != nil {
		s.handleDomainError(w, err)
		return
	} else if !needs {
		s.handleDomainError(w, auth.ErrSetupLocked)
		return
	}
	var in settings.R2RestoreInput
	if !decodeJSON(w, r, &in) {
		return
	}
	manifest, err := s.backups.RestoreFromR2ForSetup(r.Context(), in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "restored",
		"manifest": manifest,
	})
}

// --- Plugins (Admin only) ---

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	items, err := s.plugins.ListPlugins(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugins": items})
}

func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, plugins.MaxPluginZipUploadBytes+(1<<20))
	// #nosec G120 -- request body is strictly bounded by http.MaxBytesReader above.
	if err := r.ParseMultipartForm(plugins.MaxPluginZipUploadBytes); err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "plugin archive exceeds maximum allowed size")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "multipart form field 'file' is required")
		return
	}
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(io.LimitReader(file, plugins.MaxPluginZipUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_failed", "failed to read plugin archive")
		return
	}
	if int64(len(data)) > plugins.MaxPluginZipUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "plugin archive exceeds maximum allowed size")
		return
	}

	view, err := s.plugins.InstallPluginZip(r.Context(), p, bytes.NewReader(data), int64(len(data)), s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"plugin": view})
}

func (s *Server) handleEnablePlugin(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	view, err := s.plugins.SetPluginEnabled(r.Context(), p, id, true, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

func (s *Server) handleDisablePlugin(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	view, err := s.plugins.SetPluginEnabled(r.Context(), p, id, false, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

func (s *Server) handleUpdatePluginPermissions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var in struct {
		GrantedPermissions []string `json:"granted_permissions"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	view, err := s.plugins.SetPluginPermissions(r.Context(), p, id, in.GrantedPermissions, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": view})
}

func (s *Server) handleDeletePlugin(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.plugins.DeletePlugin(r.Context(), p, id, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Webhooks (Admin only) ---

func (s *Server) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	items, err := s.plugins.ListWebhooks(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": items})
}

func (s *Server) handleCreateWebhook(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in plugins.WebhookInput
	if !decodeJSON(w, r, &in) {
		return
	}
	res, err := s.plugins.CreateWebhook(r.Context(), p, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleUpdateWebhook(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var in plugins.WebhookInput
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := s.plugins.UpdateWebhook(r.Context(), p, id, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhook": item})
}

func (s *Server) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.plugins.DeleteWebhook(r.Context(), p, id, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleTestWebhook(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	delivery, err := s.plugins.TestWebhook(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"delivery": delivery})
}

func (s *Server) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	webhookID := strings.TrimSpace(r.URL.Query().Get("webhook_id"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.plugins.ListWebhookDeliveries(r.Context(), p, webhookID, limit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": items})
}

// --- Backups (Admin only) ---

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.backups.ListBackups(r.Context(), p, limit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": items})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var in settings.CreateBackupInput
	if r.ContentLength > 0 {
		if !decodeJSON(w, r, &in) {
			return
		}
	}
	item, err := s.backups.CreateBackup(r.Context(), p, in, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"backup": item})
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	rc, info, err := s.backups.OpenLocalBackup(r.Context(), p, id)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	defer func() { _ = rc.Close() }()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+info.Filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if err := s.backups.DeleteBackup(r.Context(), p, id, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handlePruneR2Backups(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	deleted, err := s.backups.PruneR2Backups(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted_keys":  deleted,
		"deleted_count": len(deleted),
	})
}

// --- Cloudflare CDN Cache Purge (Admin only) ---

func (s *Server) handlePurgeCloudflareCache(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	if err := s.settings.PurgeCDNCacheManual(r.Context(), p, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"status": "purged"})
}

func (s *Server) triggerCDNPurgeAsync() {
	if s.settings == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := s.settings.PurgeCDNCache(ctx, nil); err != nil {
			s.logger.Warn("cloudflare CDN cache purge failed", "error", err)
		}
	}()
}

// --- Audit Logs (Admin only) ---

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	rows, total, err := s.store.ListAuditLogsFiltered(r.Context(), db.AuditLogFilter{
		Action:       strings.TrimSpace(q.Get("action")),
		ResourceType: strings.TrimSpace(q.Get("resource_type")),
		ActorID:      strings.TrimSpace(q.Get("actor_id")),
		Search:       strings.TrimSpace(q.Get("search")),
		Limit:        limit,
		Offset:       offset,
	})
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	type auditLogView struct {
		ID           string          `json:"id"`
		ActorID      string          `json:"actor_id"`
		Action       string          `json:"action"`
		ResourceType string          `json:"resource_type"`
		ResourceID   string          `json:"resource_id"`
		Meta         json.RawMessage `json:"meta"`
		IP           string          `json:"ip"`
		CreatedAt    time.Time       `json:"created_at"`
	}

	items := make([]auditLogView, 0, len(rows))
	for _, row := range rows {
		meta := json.RawMessage(row.MetaJSON)
		if !json.Valid(meta) {
			meta = json.RawMessage(`{}`)
		}
		items = append(items, auditLogView{
			ID:           row.ID,
			ActorID:      row.ActorID,
			Action:       row.Action,
			ResourceType: row.ResourceType,
			ResourceID:   row.ResourceID,
			Meta:         meta,
			IP:           row.IP,
			CreatedAt:    row.CreatedAt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}
