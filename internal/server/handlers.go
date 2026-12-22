package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
	"github.com/ahmadmirzamasood/zeroblocks/internal/settings"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB

func (s *Server) clientIP(r *http.Request) string {
	trusted := s.trustedProxies
	if s.settings != nil {
		if cf := s.settings.GetCloudflareConfig(r.Context()); len(cf.TrustedProxyCIDRs) > 0 {
			extra := auth.ParseTrustedProxies(cf.TrustedProxyCIDRs)
			if len(extra) > 0 {
				combined := make([]*net.IPNet, 0, len(trusted)+len(extra))
				combined = append(combined, trusted...)
				combined = append(combined, extra...)
				trusted = combined
			}
		}
	}
	return auth.ClientIP(r, trusted)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be valid JSON")
		return false
	}
	return true
}

func (s *Server) handleDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrSetupLocked):
		writeError(w, http.StatusForbidden, "setup_locked", "initial setup has already been completed")
	case errors.Is(err, auth.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, please try again later")
	case errors.Is(err, auth.ErrTOTPRequired):
		writeError(w, http.StatusUnauthorized, "totp_required", "two-factor authentication code required")
	case errors.Is(err, auth.ErrInvalidTOTP):
		writeError(w, http.StatusUnauthorized, "invalid_totp", "invalid two-factor authentication code")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username/email or password")
	case errors.Is(err, auth.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	case errors.Is(err, auth.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
	case errors.Is(err, auth.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "resource not found")
	case errors.Is(err, auth.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "a record with those unique details already exists")
	case errors.Is(err, auth.ErrValidation):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
	case errors.Is(err, media.ErrFileTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large", err.Error())
	case errors.Is(err, media.ErrUnsupportedMediaType):
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", err.Error())
	case errors.Is(err, media.ErrUnsafeSVG):
		writeError(w, http.StatusBadRequest, "unsafe_svg", err.Error())
	case errors.Is(err, media.ErrImageTooLarge):
		writeError(w, http.StatusBadRequest, "image_too_large", err.Error())
	case errors.Is(err, settings.ErrCaptchaFailed):
		writeError(w, http.StatusBadRequest, "captcha_failed", err.Error())
	case errors.Is(err, plugins.ErrZipSlip), errors.Is(err, settings.ErrBackupZipSlip):
		writeError(w, http.StatusBadRequest, "unsafe_archive", err.Error())
	case errors.Is(err, plugins.ErrDecompressionBomb), errors.Is(err, settings.ErrBackupDecompressionBomb):
		writeError(w, http.StatusRequestEntityTooLarge, "archive_limit_exceeded", err.Error())
	case errors.Is(err, settings.ErrBackupChecksumMismatch):
		writeError(w, http.StatusBadRequest, "checksum_mismatch", err.Error())
	case errors.Is(err, settings.ErrEncryptionKeyRequired):
		writeError(w, http.StatusBadRequest, "encryption_key_required", settings.ErrEncryptionKeyRequired.Error())
	case errors.Is(err, settings.ErrPassphraseRequired):
		writeError(w, http.StatusBadRequest, "passphrase_required", err.Error())
	case errors.Is(err, settings.ErrInvalidPassphrase):
		writeError(w, http.StatusBadRequest, "invalid_passphrase", err.Error())
	default:
		s.logger.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
	}
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	needs, err := s.auth.NeedsSetup(r.Context())
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	resp := map[string]any{
		"needs_setup":        needs,
		"site_title":         "ZeroBlocks",
		"site_tagline":       "",
		"site_url":           "",
		"turnstile_enabled":  false,
		"turnstile_site_key": "",
	}
	if s.settings != nil {
		if info, infoErr := s.settings.GetPublicSiteInfo(r.Context()); infoErr == nil {
			resp["site_title"] = info.SiteTitle
			resp["site_tagline"] = info.SiteTagline
			resp["site_url"] = info.SiteURL
			resp["turnstile_enabled"] = info.TurnstileEnabled
			resp["turnstile_site_key"] = info.TurnstileSiteKey
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	var input auth.SetupInput
	if !decodeJSON(w, r, &input) {
		return
	}
	res, err := s.auth.CompleteSetup(r.Context(), input, s.clientIP(r), r.UserAgent())
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	auth.SetSessionCookies(w, r, res.SessionToken, res.CSRFToken, time.Until(res.ExpiresAt), s.auth.SecureCookies())
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":       res.User,
		"csrf_token": res.CSRFToken,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input auth.LoginInput
	if !decodeJSON(w, r, &input) {
		return
	}
	ip := s.clientIP(r)
	if s.settings != nil {
		if err := s.settings.VerifyCaptcha(r.Context(), input.TurnstileToken, ip); err != nil {
			s.handleDomainError(w, err)
			return
		}
	}
	res, err := s.auth.Login(r.Context(), input, ip, r.UserAgent())
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	setupRequired, err := s.auth.TOTPSetupRequired(r.Context(), res.User)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	auth.SetSessionCookies(w, r, res.SessionToken, res.CSRFToken, time.Until(res.ExpiresAt), s.auth.SecureCookies())
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       res.User,
		"csrf_token": res.CSRFToken,

		"totp_setup_required": setupRequired,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil && c.Value != "" {
		_ = s.auth.Logout(r.Context(), c.Value, s.clientIP(r))
	}
	auth.ClearSessionCookies(w, r, s.auth.SecureCookies())
	writeJSON(w, http.StatusOK, map[string]string{"status": "signed_out"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	setupRequired, err := s.auth.TOTPSetupRequired(r.Context(), p.User)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        p.User,
		"csrf_token":  p.CSRFToken,
		"auth_method": p.AuthMethod,

		"totp_setup_required": setupRequired,
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input auth.UpdateProfileInput
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := s.auth.UpdateProfile(r.Context(), p, input)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := s.auth.ChangePassword(r.Context(), p, input.CurrentPassword, input.NewPassword, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

func (s *Server) handleBeginTOTP(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	issuer := "ZeroBlocks"
	if s.settings != nil {
		if info, err := s.settings.GetPublicSiteInfo(r.Context()); err == nil && info.SiteTitle != "" {
			issuer = info.SiteTitle
		}
	}
	res, err := s.auth.BeginTOTPSetup(r.Context(), p, issuer)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleConfirmTOTP(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := s.auth.ConfirmTOTPSetup(r.Context(), p, input.Code, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "totp_enabled"})
}

func (s *Server) handleDisableTOTP(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if err := s.auth.DisableTOTP(r.Context(), p, input.Password, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "totp_disabled"})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	sessions, err := s.auth.ListSessions(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	sessionID := chi.URLParam(r, "id")
	if err := s.auth.RevokeSession(r.Context(), p, sessionID, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handleListAPITokens(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	tokens, err := s.auth.ListAPITokens(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	res, err := s.auth.CreateAPIToken(r.Context(), p, input.Name, input.Scopes, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	tokenID := chi.URLParam(r, "id")
	if err := s.auth.RevokeAPIToken(r.Context(), p, tokenID, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	users, err := s.auth.ListUsers(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	var input auth.CreateUserInput
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := s.auth.CreateUser(r.Context(), p, input, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) handleUpdateUserRole(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID := chi.URLParam(r, "id")
	var input struct {
		Role string `json:"role"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	user, err := s.auth.UpdateUserRole(r.Context(), p, targetID, input.Role, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	targetID := chi.URLParam(r, "id")
	if err := s.auth.DeleteUser(r.Context(), p, targetID, s.clientIP(r)); err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	all, err := s.settings.GetAll(r.Context(), p)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": all})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFromContext(r.Context())
	group := chi.URLParam(r, "group")
	var values map[string]any
	if !decodeJSON(w, r, &values) {
		return
	}
	updated, err := s.settings.UpdateGroup(r.Context(), p, group, values, s.clientIP(r))
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	s.InvalidateAllCaches(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"group":    group,
		"settings": updated,
	})
}
