package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	// SessionCookieName is the HttpOnly session cookie name.
	SessionCookieName = "zb_session"
	// CSRFCookieName is the readable CSRF cookie name paired with the session.
	CSRFCookieName = "zb_csrf"
	// CSRFHeaderName is the HTTP header required on mutating cookie-authenticated requests.
	CSRFHeaderName = "X-CSRF-Token"
)

type principalCtxKey struct{}

// WithPrincipal attaches an authenticated Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext retrieves the authenticated Principal from ctx, if present.
func PrincipalFromContext(ctx context.Context) (*Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	if !ok {
		return nil, false
	}
	return &p, true
}

// SetSessionCookies writes the HttpOnly session cookie and CSRF cookie on w.
func SetSessionCookies(w http.ResponseWriter, r *http.Request, sessionToken, csrfToken string, ttl time.Duration, forceSecure bool) {
	secure := forceSecure || isRequestHTTPS(r)
	maxAge := int(ttl.Seconds())
	expires := time.Now().UTC().Add(ttl)

	// #nosec G124 -- Secure is dynamically enabled on TLS/HTTPS or when ZEROBLOCKS_SECURE_COOKIES is set
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sessionToken,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	// #nosec G124 -- CSRF cookie must be readable by the admin SPA to populate X-CSRF-Token; Secure tracks TLS/config
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    csrfToken,
		Path:     "/",
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookies expires both session and CSRF cookies on w.
func ClearSessionCookies(w http.ResponseWriter, r *http.Request, forceSecure bool) {
	secure := forceSecure || isRequestHTTPS(r)
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		// #nosec G124 -- expiring cookie with MaxAge=-1; Secure tracks TLS/config
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			Expires:  time.Unix(0, 0).UTC(),
			MaxAge:   -1,
			HttpOnly: name == SessionCookieName,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

// AuthenticateMiddleware populates the request context with a Principal if a valid
// Authorization: Bearer token or session cookie is present.
func (s *Service) AuthenticateMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authHeader := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			raw := strings.TrimSpace(authHeader[len("bearer "):])
			if p, err := s.AuthenticateBearer(r.Context(), raw); err == nil {
				next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
				return
			}
		}

		if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
			if p, err := s.AuthenticateSession(r.Context(), c.Value); err == nil {
				next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// RequireAuthMiddleware rejects unauthenticated requests with HTTP 401.
func RequireAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := PrincipalFromContext(r.Context()); !ok {
			writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireScopeMiddleware limits bearer tokens to their granted scopes: "read" for safe methods and
// "write" for everything else. Cookie sessions are not scoped.
func RequireScopeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := PrincipalFromContext(r.Context()); ok && p.AuthMethod == AuthMethodBearer {
			needed := ScopeWrite
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				needed = ScopeRead
			}
			if !slices.Contains(p.Scopes, needed) {
				writeAuthError(w, http.StatusForbidden, "insufficient_scope", "this API token does not have the \""+needed+"\" scope")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequireTOTPEnrollmentMiddleware blocks administrators who still have to set up two-factor
// authentication under the site policy. Routes needed to enroll must be registered outside of it.
func (s *Service) RequireTOTPEnrollmentMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := PrincipalFromContext(r.Context()); ok {
			required, err := s.TOTPSetupRequired(r.Context(), p.User)
			if err != nil {
				writeAuthError(w, http.StatusInternalServerError, "internal_error", "an unexpected error occurred")
				return
			}
			if required {
				writeAuthError(w, http.StatusForbidden, "totp_setup_required", "administrators must set up two-factor authentication before continuing")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// RequireRoleMiddleware enforces a minimum RBAC role at the router level (complementing service-layer checks).
func RequireRoleMiddleware(minRole string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFromContext(r.Context())
			if !ok {
				writeAuthError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
				return
			}
			if !HasMinRole(p.User.Role, minRole) {
				writeAuthError(w, http.StatusForbidden, "forbidden", "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireCSRFMiddleware verifies the X-CSRF-Token header on state-changing cookie-authenticated requests.
// Bearer-authenticated API requests are exempt because they do not use ambient cookies.
func RequireCSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		p, ok := PrincipalFromContext(r.Context())
		if !ok || p.AuthMethod != AuthMethodCookie {
			next.ServeHTTP(w, r)
			return
		}

		provided := strings.TrimSpace(r.Header.Get(CSRFHeaderName))
		if provided == "" || p.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(p.CSRFToken)) != 1 {
			writeAuthError(w, http.StatusForbidden, "csrf_invalid", "missing or invalid CSRF token")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// ParseTrustedProxies parses CIDR or bare IP strings into *net.IPNet allowlist entries.
func ParseTrustedProxies(cidrs []string) []*net.IPNet {
	var out []*net.IPNet
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "/") {
			if ip := net.ParseIP(raw); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			}
			continue
		}
		if _, network, err := net.ParseCIDR(raw); err == nil {
			out = append(out, network)
		}
	}
	return out
}

// ClientIP resolves the client IP, honoring CF-Connecting-IP / X-Forwarded-For only
// when the direct peer IP belongs to trustedProxies.
func ClientIP(r *http.Request, trustedProxies []*net.IPNet) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	peerIP := net.ParseIP(host)
	if peerIP != nil && isTrustedProxy(peerIP, trustedProxies) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
			if parsed := net.ParseIP(cf); parsed != nil {
				return parsed.String()
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if parsed := net.ParseIP(first); parsed != nil {
				return parsed.String()
			}
		}
	}
	return host
}

func isTrustedProxy(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func isRequestHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}
