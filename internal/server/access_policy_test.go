package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

type adminSession struct {
	cookies []*http.Cookie
	csrf    map[string]string
}

func setupAdmin(t *testing.T, env *testEnv) adminSession {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/setup", map[string]string{
		"username": "admin", "email": "admin@example.com", "password": "AdminPass123!",
	}, nil, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup = %d, body = %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	return adminSession{cookies: cookies, csrf: map[string]string{
		auth.CSRFHeaderName: findCookie(cookies, auth.CSRFCookieName).Value,
	}}
}

func createToken(t *testing.T, env *testEnv, a adminSession, scopes []string) map[string]string {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/profile/tokens",
		map[string]any{"name": "tok", "scopes": scopes}, a.cookies, a.csrf)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create token %v = %d, body = %s", scopes, rec.Code, rec.Body.String())
	}
	var created auth.CreateAPITokenResult
	_ = json.NewDecoder(rec.Body).Decode(&created)
	return map[string]string{"Authorization": "Bearer " + created.Plaintext}
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var e apiErrorBody
	_ = json.Unmarshal(body, &e)
	return e.Error.Code
}

func enrollTOTP(t *testing.T, env *testEnv, a adminSession) {
	t.Helper()
	rec := env.doJSON(t, http.MethodPost, "/api/profile/totp/setup", nil, a.cookies, a.csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("begin TOTP = %d, body = %s", rec.Code, rec.Body.String())
	}
	var s auth.TOTPSetupResult
	_ = json.NewDecoder(rec.Body).Decode(&s)
	code, err := auth.GenerateTOTPCode(s.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	rec = env.doJSON(t, http.MethodPost, "/api/profile/totp/confirm", map[string]string{"code": code}, a.cookies, a.csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("confirm TOTP = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestAPITokenScopesAreEnforced(t *testing.T) {
	env := newTestEnv(t)
	a := setupAdmin(t, env)
	profile := map[string]any{"display_name": "Changed"}

	readTok := createToken(t, env, a, []string{"read"})
	if rec := env.doJSON(t, http.MethodGet, "/api/admin/users", nil, nil, readTok); rec.Code != http.StatusOK {
		t.Errorf("read token GET = %d, want 200", rec.Code)
	}
	rec := env.doJSON(t, http.MethodPut, "/api/profile", profile, nil, readTok)
	if rec.Code != http.StatusForbidden || errorCode(t, rec.Body.Bytes()) != "insufficient_scope" {
		t.Errorf("read token PUT = %d %s, want 403 insufficient_scope", rec.Code, rec.Body.String())
	}
	// A read token must not be able to mint itself a write token.
	rec = env.doJSON(t, http.MethodPost, "/api/profile/tokens",
		map[string]any{"name": "x", "scopes": []string{"write"}}, nil, readTok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("read token minting a token = %d, want 403", rec.Code)
	}

	writeTok := createToken(t, env, a, []string{"write"})
	if rec := env.doJSON(t, http.MethodPut, "/api/profile", profile, nil, writeTok); rec.Code != http.StatusOK {
		t.Errorf("write token PUT = %d, want 200", rec.Code)
	}
	if rec := env.doJSON(t, http.MethodGet, "/api/admin/users", nil, nil, writeTok); rec.Code != http.StatusForbidden {
		t.Errorf("write-only token GET = %d, want 403", rec.Code)
	}
}

func TestAPITokenRejectsUnknownScope(t *testing.T) {
	env := newTestEnv(t)
	a := setupAdmin(t, env)
	rec := env.doJSON(t, http.MethodPost, "/api/profile/tokens",
		map[string]any{"name": "x", "scopes": []string{"raed"}}, a.cookies, a.csrf)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown scope = %d, want 400", rec.Code)
	}
}

func TestSessionLifetimeSettingApplied(t *testing.T) {
	env := newTestEnv(t)
	a := setupAdmin(t, env)
	rec := env.doJSON(t, http.MethodPut, "/api/admin/settings/security", map[string]any{"session_ttl_days": 30}, a.cookies, a.csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("save settings = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = env.doJSON(t, http.MethodPost, "/api/auth/login",
		map[string]string{"identifier": "admin", "password": "AdminPass123!"}, nil, nil)
	c := findCookie(rec.Result().Cookies(), auth.SessionCookieName)
	if c == nil {
		t.Fatalf("no session cookie, status %d", rec.Code)
	}
	if want := 30 * 24 * 3600; c.MaxAge < want-60 || c.MaxAge > want {
		t.Errorf("cookie MaxAge = %d, want about %d", c.MaxAge, want)
	}
	rec = env.doJSON(t, http.MethodGet, "/api/profile/sessions", nil, []*http.Cookie{c}, nil)
	var out struct {
		Sessions []auth.SessionView `json:"sessions"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&out)
	for _, s := range out.Sessions {
		if s.Current && time.Until(s.ExpiresAt) < 29*24*time.Hour {
			t.Errorf("stored session expires in %s, want about 30 days", time.Until(s.ExpiresAt))
		}
	}
}

func TestRequire2FAForAdmins(t *testing.T) {
	env := newTestEnv(t)
	a := setupAdmin(t, env)
	enable := map[string]any{"require_2fa_admins": true}

	// Turning it on without 2FA on your own account would lock you out of the page you are on.
	rec := env.doJSON(t, http.MethodPut, "/api/admin/settings/security", enable, a.cookies, a.csrf)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("enabling without own 2FA = %d, want 400", rec.Code)
	}
	enrollTOTP(t, env, a)
	rec = env.doJSON(t, http.MethodPut, "/api/admin/settings/security", enable, a.cookies, a.csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("enabling with 2FA = %d, body = %s", rec.Code, rec.Body.String())
	}

	for _, role := range []string{"admin", "editor"} {
		rec = env.doJSON(t, http.MethodPost, "/api/admin/users", map[string]string{
			"username": "second-" + role, "email": role + "2@example.com", "password": "SecondPass123!", "role": role,
		}, a.cookies, a.csrf)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d, body = %s", role, rec.Code, rec.Body.String())
		}
	}
	login := func(name string) (adminSession, bool) {
		rec := env.doJSON(t, http.MethodPost, "/api/auth/login",
			map[string]string{"identifier": name, "password": "SecondPass123!"}, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("login %s = %d, body = %s", name, rec.Code, rec.Body.String())
		}
		var body struct {
			Required bool `json:"totp_setup_required"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		cookies := rec.Result().Cookies()
		return adminSession{cookies: cookies, csrf: map[string]string{
			auth.CSRFHeaderName: findCookie(cookies, auth.CSRFCookieName).Value,
		}}, body.Required
	}

	if s, required := login("second-editor"); required {
		t.Error("editor must not be required to enroll")
	} else if rec := env.doJSON(t, http.MethodGet, "/api/profile/sessions", nil, s.cookies, nil); rec.Code != http.StatusOK {
		t.Errorf("editor access = %d, want 200", rec.Code)
	}

	s, required := login("second-admin")
	if !required {
		t.Error("login should report totp_setup_required for an admin without 2FA")
	}
	rec = env.doJSON(t, http.MethodGet, "/api/admin/users", nil, s.cookies, nil)
	if rec.Code != http.StatusForbidden || errorCode(t, rec.Body.Bytes()) != "totp_setup_required" {
		t.Fatalf("unenrolled admin = %d %s, want 403 totp_setup_required", rec.Code, rec.Body.String())
	}
	if rec := env.doJSON(t, http.MethodGet, "/api/auth/me", nil, s.cookies, nil); rec.Code != http.StatusOK {
		t.Errorf("unenrolled admin /me = %d, want 200", rec.Code)
	}
	enrollTOTP(t, env, s)
	if rec := env.doJSON(t, http.MethodGet, "/api/admin/users", nil, s.cookies, nil); rec.Code != http.StatusOK {
		t.Errorf("enrolled admin = %d, want 200", rec.Code)
	}
}

func TestSettingsRejectInvalidValues(t *testing.T) {
	env := newTestEnv(t)
	a := setupAdmin(t, env)
	for _, tc := range []struct {
		group, key string
		value      any
	}{
		{"security", "session_ttl_days", 0},
		{"security", "session_ttl_days", 1000},
		{"security", "session_ttl_days", "7"},
		{"security", "require_2fa_admins", "yes"},
		{"reading", "posts_per_page", 0},
		{"reading", "posts_per_page", 101},
		{"reading", "homepage_mode", "nope"},
		{"reading", "homepage_mode", "static_page"}, // no page chosen
		{"permalinks", "post_pattern", "/blog/"},
		{"permalinks", "post_pattern", "/admin/:slug"},
		{"permalinks", "post_pattern", "/:slug/:year"},
		{"permalinks", "page_pattern", "/:year/:slug"},
		{"general", "post_pattern", "/api/:slug"}, // key is validated whatever group it is sent to
	} {
		rec := env.doJSON(t, http.MethodPut, "/api/admin/settings/"+tc.group, map[string]any{tc.key: tc.value}, a.cookies, a.csrf)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s=%v => %d, want 400", tc.key, tc.value, rec.Code)
		}
	}
}
