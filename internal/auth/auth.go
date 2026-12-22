package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

// Domain errors returned by the auth service.
var (
	ErrUnauthorized       = errors.New("authentication required")
	ErrForbidden          = errors.New("insufficient permissions")
	ErrSetupLocked        = errors.New("initial setup is already complete")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrTOTPRequired       = errors.New("two-factor authentication code required")
	ErrInvalidTOTP        = errors.New("invalid two-factor authentication code")
	ErrRateLimited        = errors.New("too many attempts, please try again later")
	ErrValidation         = errors.New("validation failed")
	ErrConflict           = errors.New("resource already exists")
	ErrNotFound           = errors.New("resource not found")
)

const (
	// AuthMethodCookie indicates session-cookie authentication.
	AuthMethodCookie = "cookie"
	// AuthMethodBearer indicates personal API token authentication.
	AuthMethodBearer = "bearer"

	// ScopeRead allows an API token to make read-only requests.
	ScopeRead = "read"
	// ScopeWrite allows an API token to make changes.
	ScopeWrite = "write"

	apiTokenPrefix = "zb_"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{1,31}$`)

// UserView is the safe public/API representation of a user (never exposes password_hash or totp_secret_enc).
type UserView struct {
	ID          string            `json:"id"`
	Username    string            `json:"username"`
	Email       string            `json:"email"`
	Role        string            `json:"role"`
	DisplayName string            `json:"display_name"`
	Bio         string            `json:"bio"`
	TOTPEnabled bool              `json:"totp_enabled"`
	Social      map[string]string `json:"social"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// Principal represents an authenticated caller attached to a request context.
type Principal struct {
	User       UserView
	SessionID  string
	CSRFToken  string
	AuthMethod string
	// Scopes lists what a bearer token may do; it is unused for cookie sessions, which have full access.
	Scopes []string
}

// SessionView is the safe representation of an active session.
type SessionView struct {
	ID         string    `json:"id"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"user_agent"`
	Current    bool      `json:"current"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// APITokenView is the safe representation of a personal API token (never exposes hash or plaintext).
type APITokenView struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scopes      []string   `json:"scopes"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// CreateAPITokenResult returns the newly created token metadata plus the one-time plaintext secret.
type CreateAPITokenResult struct {
	Token     APITokenView `json:"token"`
	Plaintext string       `json:"plaintext"`
}

// SetupInput holds parameters for first-run setup.
type SetupInput struct {
	SiteTitle   string `json:"site_title"`
	SiteURL     string `json:"site_url"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
}

// LoginInput holds credentials for password (+ optional TOTP and Turnstile) login.
type LoginInput struct {
	Identifier     string `json:"identifier"`
	Password       string `json:"password"`
	TOTPCode       string `json:"totp_code"`
	TurnstileToken string `json:"turnstile_token,omitempty"`
}

// LoginResult is returned on successful setup or login.
type LoginResult struct {
	User         UserView
	SessionToken string
	CSRFToken    string
	ExpiresAt    time.Time
}

// UpdateProfileInput holds editable profile fields for the authenticated user.
type UpdateProfileInput struct {
	DisplayName string            `json:"display_name"`
	Bio         string            `json:"bio"`
	Social      map[string]string `json:"social"`
}

// CreateUserInput holds fields for admin-created users.
type CreateUserInput struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Password    string `json:"password"`
	Role        string `json:"role"`
}

// TOTPSetupResult is returned when initiating 2FA enrollment.
type TOTPSetupResult struct {
	Secret          string `json:"secret"`
	ProvisioningURI string `json:"provisioning_uri"`
}

// Policy supplies site-configurable access rules. It is implemented by the settings service, which
// depends on this package and therefore cannot be imported here.
type Policy interface {
	// SessionLifetime returns the configured session lifetime, or false to use the server default.
	SessionLifetime(ctx context.Context) (time.Duration, bool)
	// RequireAdminTOTP reports whether administrators must have two-factor authentication enabled.
	RequireAdminTOTP(ctx context.Context) (bool, error)
}

// ServiceOptions configures the auth Service.
type ServiceOptions struct {
	Store         db.Store
	SecretBox     *SecretBox
	RateLimiter   *RateLimiter
	SessionTTL    time.Duration
	SecureCookies bool
}

// Service implements authentication, RBAC, session management, 2FA, and API tokens.
type Service struct {
	store         db.Store
	box           *SecretBox
	limiter       *RateLimiter
	sessionTTL    time.Duration
	secureCookies bool
	policy        Policy
}

// NewService constructs an auth Service with safe defaults.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("auth service requires a non-nil db.Store")
	}
	box := opts.SecretBox
	if box == nil {
		key, err := LoadOrCreateMasterKey("", "")
		if err != nil {
			return nil, fmt.Errorf("creating default secret box key: %w", err)
		}
		box, err = NewSecretBox(key)
		if err != nil {
			return nil, fmt.Errorf("initializing default secret box: %w", err)
		}
	}
	limiter := opts.RateLimiter
	if limiter == nil {
		limiter = NewRateLimiter(5, 15*time.Minute, 30*time.Second, 15*time.Minute)
	}
	ttl := opts.SessionTTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	return &Service{
		store:         opts.Store,
		box:           box,
		limiter:       limiter,
		sessionTTL:    ttl,
		secureCookies: opts.SecureCookies,
	}, nil
}

// SetPolicy attaches the site access policy. It must be called before the service handles requests.
func (s *Service) SetPolicy(p Policy) {
	s.policy = p
}

func (s *Service) sessionLifetime(ctx context.Context) time.Duration {
	if s.policy != nil {
		if ttl, ok := s.policy.SessionLifetime(ctx); ok && ttl > 0 {
			return ttl
		}
	}
	return s.sessionTTL
}

// TOTPSetupRequired reports whether user must enroll in two-factor authentication before using the site.
func (s *Service) TOTPSetupRequired(ctx context.Context, user UserView) (bool, error) {
	if s.policy == nil || user.Role != RoleAdmin || user.TOTPEnabled {
		return false, nil
	}
	required, err := s.policy.RequireAdminTOTP(ctx)
	if err != nil {
		return false, fmt.Errorf("checking two-factor policy: %w", err)
	}
	return required, nil
}

// SecureCookies reports whether cookies must always carry the Secure attribute.
func (s *Service) SecureCookies() bool {
	return s.secureCookies
}

// NeedsSetup reports whether ZeroBlocks has zero users and requires first-run setup.
func (s *Service) NeedsSetup(ctx context.Context) (bool, error) {
	count, err := s.store.CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("checking setup status: %w", err)
	}
	return count == 0, nil
}

// CompleteSetup creates the initial Admin user and default site settings, then permanently locks setup.
func (s *Service) CompleteSetup(ctx context.Context, input SetupInput, ip, userAgent string) (LoginResult, error) {
	ipKey := "setup:ip:" + ip
	if allowed, _ := s.limiter.Allow(ipKey); !allowed {
		return LoginResult{}, ErrRateLimited
	}

	needs, err := s.NeedsSetup(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	if !needs {
		return LoginResult{}, ErrSetupLocked
	}

	username, email, displayName, err := validateUserIdentity(input.Username, input.Email, input.DisplayName)
	if err != nil {
		s.limiter.RecordFailure(ipKey)
		return LoginResult{}, err
	}

	hash, err := HashPassword(input.Password)
	if err != nil {
		s.limiter.RecordFailure(ipKey)
		return LoginResult{}, err
	}

	siteTitle := strings.TrimSpace(input.SiteTitle)
	if siteTitle == "" {
		siteTitle = "ZeroBlocks"
	}
	siteURL := strings.TrimRight(strings.TrimSpace(input.SiteURL), "/")

	now := time.Now().UTC()
	user := db.User{
		ID:           db.NewID(),
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		Role:         RoleAdmin,
		DisplayName:  displayName,
		SocialJSON:   "{}",
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	titleJSON, _ := json.Marshal(siteTitle)
	urlJSON, _ := json.Marshal(siteURL)
	initialSettings := []db.Setting{
		{Key: "site_title", ValueJSON: string(titleJSON), Group: "general", UpdatedAt: now},
		{Key: "site_url", ValueJSON: string(urlJSON), Group: "general", UpdatedAt: now},
	}

	if err := s.store.CreateInitialAdmin(ctx, user, initialSettings); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return LoginResult{}, ErrSetupLocked
		}
		return LoginResult{}, fmt.Errorf("completing setup: %w", err)
	}

	s.limiter.Reset(ipKey)
	s.recordAudit(ctx, user.ID, "setup.complete", "user", user.ID, map[string]any{"site_title": siteTitle}, ip)

	return s.createSessionForUser(ctx, user, ip, userAgent)
}

// Login authenticates a user by username or email + password (+ TOTP if enabled) and creates a DB session.
func (s *Service) Login(ctx context.Context, input LoginInput, ip, userAgent string) (LoginResult, error) {
	identifier := strings.TrimSpace(input.Identifier)
	if identifier == "" || input.Password == "" {
		return LoginResult{}, ErrInvalidCredentials
	}

	ipKey := "login:ip:" + ip
	acctKey := "login:acct:" + strings.ToLower(identifier)
	if allowed, _ := s.limiter.Allow(ipKey); !allowed {
		return LoginResult{}, ErrRateLimited
	}
	if allowed, _ := s.limiter.Allow(acctKey); !allowed {
		return LoginResult{}, ErrRateLimited
	}

	user, err := s.store.GetUserByEmailOrUsername(ctx, identifier)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			s.limiter.RecordFailure(ipKey)
			s.limiter.RecordFailure(acctKey)
			return LoginResult{}, ErrInvalidCredentials
		}
		return LoginResult{}, fmt.Errorf("looking up user for login: %w", err)
	}

	ok, err := VerifyPassword(input.Password, user.PasswordHash)
	if err != nil || !ok {
		s.limiter.RecordFailure(ipKey)
		s.limiter.RecordFailure(acctKey)
		s.recordAudit(ctx, user.ID, "auth.login_failed", "user", user.ID, map[string]any{"reason": "bad_password"}, ip)
		return LoginResult{}, ErrInvalidCredentials
	}

	if user.TOTPEnabled {
		if strings.TrimSpace(input.TOTPCode) == "" {
			return LoginResult{}, ErrTOTPRequired
		}
		secret, decErr := s.box.Decrypt(user.TOTPSecretEnc)
		if decErr != nil || !VerifyTOTPCode(secret, input.TOTPCode, time.Now().UTC()) {
			s.limiter.RecordFailure(ipKey)
			s.limiter.RecordFailure(acctKey)
			s.recordAudit(ctx, user.ID, "auth.login_failed", "user", user.ID, map[string]any{"reason": "bad_totp"}, ip)
			return LoginResult{}, ErrInvalidTOTP
		}
	}

	s.limiter.Reset(ipKey)
	s.limiter.Reset(acctKey)

	res, err := s.createSessionForUser(ctx, user, ip, userAgent)
	if err != nil {
		return LoginResult{}, err
	}
	s.recordAudit(ctx, user.ID, "auth.login", "user", user.ID, nil, ip)
	return res, nil
}

// Logout revokes the session associated with rawToken.
func (s *Service) Logout(ctx context.Context, rawToken, ip string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	tokenHash := HashToken(rawToken)
	if sess, err := s.store.GetSessionByTokenHash(ctx, tokenHash); err == nil {
		s.recordAudit(ctx, sess.UserID, "auth.logout", "session", sess.ID, nil, ip)
	}
	if err := s.store.DeleteSessionByTokenHash(ctx, tokenHash); err != nil {
		return fmt.Errorf("revoking session on logout: %w", err)
	}
	return nil
}

// AuthenticateSession validates a raw session cookie token and returns the active Principal.
func (s *Service) AuthenticateSession(ctx context.Context, rawToken string) (Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Principal{}, ErrUnauthorized
	}
	tokenHash := HashToken(rawToken)
	sess, err := s.store.GetSessionByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, fmt.Errorf("loading session: %w", err)
	}

	now := time.Now().UTC()
	if !sess.ExpiresAt.After(now) {
		_ = s.store.DeleteSessionByTokenHash(ctx, tokenHash)
		return Principal{}, ErrUnauthorized
	}

	user, err := s.store.GetUserByID(ctx, sess.UserID)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}

	if now.Sub(sess.LastSeenAt) > time.Minute {
		_ = s.store.TouchSession(ctx, sess.ID, now)
	}

	return Principal{
		User:       toUserView(user),
		SessionID:  sess.ID,
		CSRFToken:  sess.CSRFToken,
		AuthMethod: AuthMethodCookie,
	}, nil
}

// AuthenticateBearer validates a personal API token from an Authorization: Bearer header.
func (s *Service) AuthenticateBearer(ctx context.Context, rawToken string) (Principal, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return Principal{}, ErrUnauthorized
	}
	tokenHash := HashToken(rawToken)
	tok, err := s.store.GetAPITokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, fmt.Errorf("loading api token: %w", err)
	}

	now := time.Now().UTC()
	if tok.ExpiresAt != nil && !tok.ExpiresAt.After(now) {
		return Principal{}, ErrUnauthorized
	}

	user, err := s.store.GetUserByID(ctx, tok.UserID)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}

	_ = s.store.TouchAPIToken(ctx, tok.ID, now)

	var scopes []string
	if err := json.Unmarshal([]byte(tok.ScopesJSON), &scopes); err != nil {
		return Principal{}, fmt.Errorf("decoding api token scopes: %w", err)
	}

	return Principal{
		User:       toUserView(user),
		AuthMethod: AuthMethodBearer,
		Scopes:     scopes,
	}, nil
}

// UpdateProfile updates the authenticated user's own display name, bio, and social links.
func (s *Service) UpdateProfile(ctx context.Context, actor *Principal, input UpdateProfileInput) (UserView, error) {
	if actor == nil {
		return UserView{}, ErrUnauthorized
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if displayName == "" {
		displayName = actor.User.Username
	}
	bio := strings.TrimSpace(input.Bio)
	if len(bio) > 2000 {
		return UserView{}, fmt.Errorf("bio exceeds 2000 characters: %w", ErrValidation)
	}

	socialMap := input.Social
	if socialMap == nil {
		socialMap = map[string]string{}
	}
	socialBytes, err := json.Marshal(socialMap)
	if err != nil {
		return UserView{}, fmt.Errorf("encoding social links: %w", ErrValidation)
	}

	now := time.Now().UTC()
	if err := s.store.UpdateUserProfile(ctx, actor.User.ID, displayName, bio, string(socialBytes), now); err != nil {
		return UserView{}, fmt.Errorf("updating profile: %w", err)
	}
	updated, err := s.store.GetUserByID(ctx, actor.User.ID)
	if err != nil {
		return UserView{}, fmt.Errorf("reloading updated user: %w", err)
	}
	return toUserView(updated), nil
}

// ChangePassword verifies currentPassword and updates the authenticated user's password.
func (s *Service) ChangePassword(ctx context.Context, actor *Principal, currentPassword, newPassword, ip string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	user, err := s.store.GetUserByID(ctx, actor.User.ID)
	if err != nil {
		return fmt.Errorf("loading user: %w", err)
	}
	ok, err := VerifyPassword(currentPassword, user.PasswordHash)
	if err != nil || !ok {
		return ErrInvalidCredentials
	}
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := s.store.UpdateUserPassword(ctx, user.ID, newHash, time.Now().UTC()); err != nil {
		return fmt.Errorf("saving new password: %w", err)
	}
	s.recordAudit(ctx, user.ID, "auth.password_changed", "user", user.ID, nil, ip)
	return nil
}

// BeginTOTPSetup generates and encrypts a pending TOTP secret for the authenticated user.
func (s *Service) BeginTOTPSetup(ctx context.Context, actor *Principal, issuer string) (TOTPSetupResult, error) {
	if actor == nil {
		return TOTPSetupResult{}, ErrUnauthorized
	}
	secret, err := GenerateTOTPSecret()
	if err != nil {
		return TOTPSetupResult{}, err
	}
	enc, err := s.box.Encrypt(secret)
	if err != nil {
		return TOTPSetupResult{}, fmt.Errorf("encrypting TOTP secret: %w", err)
	}
	if err := s.store.UpdateUserTOTP(ctx, actor.User.ID, enc, false, time.Now().UTC()); err != nil {
		return TOTPSetupResult{}, fmt.Errorf("storing pending TOTP secret: %w", err)
	}
	return TOTPSetupResult{
		Secret:          secret,
		ProvisioningURI: BuildTOTPURI(issuer, actor.User.Email, secret),
	}, nil
}

// ConfirmTOTPSetup verifies a TOTP code against the pending secret and enables 2FA.
func (s *Service) ConfirmTOTPSetup(ctx context.Context, actor *Principal, code, ip string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	user, err := s.store.GetUserByID(ctx, actor.User.ID)
	if err != nil {
		return fmt.Errorf("loading user: %w", err)
	}
	if user.TOTPSecretEnc == "" {
		return fmt.Errorf("no pending TOTP setup found: %w", ErrValidation)
	}
	secret, err := s.box.Decrypt(user.TOTPSecretEnc)
	if err != nil {
		return fmt.Errorf("decrypting TOTP secret: %w", err)
	}
	if !VerifyTOTPCode(secret, code, time.Now().UTC()) {
		return ErrInvalidTOTP
	}
	if err := s.store.UpdateUserTOTP(ctx, user.ID, user.TOTPSecretEnc, true, time.Now().UTC()); err != nil {
		return fmt.Errorf("enabling TOTP: %w", err)
	}
	s.recordAudit(ctx, user.ID, "auth.totp_enabled", "user", user.ID, nil, ip)
	return nil
}

// DisableTOTP verifies the user's password and disables TOTP 2FA.
func (s *Service) DisableTOTP(ctx context.Context, actor *Principal, password, ip string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	user, err := s.store.GetUserByID(ctx, actor.User.ID)
	if err != nil {
		return fmt.Errorf("loading user: %w", err)
	}
	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return ErrInvalidCredentials
	}
	withoutTOTP := toUserView(user)
	withoutTOTP.TOTPEnabled = false
	if required, err := s.TOTPSetupRequired(ctx, withoutTOTP); err != nil {
		return err
	} else if required {
		return fmt.Errorf("two-factor authentication is required for administrators: %w", ErrValidation)
	}
	if err := s.store.UpdateUserTOTP(ctx, user.ID, "", false, time.Now().UTC()); err != nil {
		return fmt.Errorf("disabling TOTP: %w", err)
	}
	s.recordAudit(ctx, user.ID, "auth.totp_disabled", "user", user.ID, nil, ip)
	return nil
}

// ListSessions returns active sessions belonging to the authenticated user.
func (s *Service) ListSessions(ctx context.Context, actor *Principal) ([]SessionView, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	sessions, err := s.store.ListSessionsByUser(ctx, actor.User.ID)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	now := time.Now().UTC()
	out := make([]SessionView, 0, len(sessions))
	for _, sess := range sessions {
		if !sess.ExpiresAt.After(now) {
			continue
		}
		out = append(out, SessionView{
			ID:         sess.ID,
			IP:         sess.IP,
			UserAgent:  sess.UserAgent,
			Current:    sess.ID == actor.SessionID,
			CreatedAt:  sess.CreatedAt,
			LastSeenAt: sess.LastSeenAt,
			ExpiresAt:  sess.ExpiresAt,
		})
	}
	return out, nil
}

// RevokeSession deletes a session owned by the authenticated user.
func (s *Service) RevokeSession(ctx context.Context, actor *Principal, sessionID, ip string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	if err := s.store.DeleteSessionByID(ctx, sessionID, actor.User.ID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("revoking session: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "auth.session_revoked", "session", sessionID, nil, ip)
	return nil
}

// ListAPITokens returns all personal API tokens for the authenticated user.
func (s *Service) ListAPITokens(ctx context.Context, actor *Principal) ([]APITokenView, error) {
	if actor == nil {
		return nil, ErrUnauthorized
	}
	tokens, err := s.store.ListAPITokensByUser(ctx, actor.User.ID)
	if err != nil {
		return nil, fmt.Errorf("listing api tokens: %w", err)
	}
	out := make([]APITokenView, 0, len(tokens))
	for _, tok := range tokens {
		out = append(out, toAPITokenView(tok))
	}
	return out, nil
}

// CreateAPIToken generates a new hashed personal API token and returns its plaintext once.
func (s *Service) CreateAPIToken(ctx context.Context, actor *Principal, name string, scopes []string, ip string) (CreateAPITokenResult, error) {
	if actor == nil {
		return CreateAPITokenResult{}, ErrUnauthorized
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return CreateAPITokenResult{}, fmt.Errorf("token name must be between 1 and 80 characters: %w", ErrValidation)
	}
	if len(scopes) == 0 {
		scopes = []string{ScopeRead, ScopeWrite}
	}
	for _, scope := range scopes {
		if scope != ScopeRead && scope != ScopeWrite {
			return CreateAPITokenResult{}, fmt.Errorf("unknown token scope %q (allowed: %s, %s): %w", scope, ScopeRead, ScopeWrite, ErrValidation)
		}
	}
	scopesBytes, err := json.Marshal(scopes)
	if err != nil {
		return CreateAPITokenResult{}, fmt.Errorf("encoding scopes: %w", ErrValidation)
	}

	secretPart, err := GenerateRandomToken(32)
	if err != nil {
		return CreateAPITokenResult{}, err
	}
	plaintext := apiTokenPrefix + secretPart
	prefix := plaintext
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}

	now := time.Now().UTC()
	rec := db.APIToken{
		ID:          db.NewID(),
		UserID:      actor.User.ID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   HashToken(plaintext),
		ScopesJSON:  string(scopesBytes),
		CreatedAt:   now,
	}
	if err := s.store.CreateAPIToken(ctx, rec); err != nil {
		return CreateAPITokenResult{}, fmt.Errorf("storing api token: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "auth.api_token_created", "api_token", rec.ID, map[string]any{"name": name}, ip)

	return CreateAPITokenResult{
		Token:     toAPITokenView(rec),
		Plaintext: plaintext,
	}, nil
}

// RevokeAPIToken deletes a personal API token owned by the authenticated user.
func (s *Service) RevokeAPIToken(ctx context.Context, actor *Principal, tokenID, ip string) error {
	if actor == nil {
		return ErrUnauthorized
	}
	if err := s.store.DeleteAPIToken(ctx, tokenID, actor.User.ID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("revoking api token: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "auth.api_token_revoked", "api_token", tokenID, nil, ip)
	return nil
}

// ListUsers returns all users (Admin only).
func (s *Service) ListUsers(ctx context.Context, actor *Principal) ([]UserView, error) {
	if err := RequireMinRole(actor, RoleAdmin); err != nil {
		return nil, err
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	out := make([]UserView, 0, len(users))
	for _, u := range users {
		out = append(out, toUserView(u))
	}
	return out, nil
}

// CreateUser creates a new user account with the specified role (Admin only).
func (s *Service) CreateUser(ctx context.Context, actor *Principal, input CreateUserInput, ip string) (UserView, error) {
	if err := RequireMinRole(actor, RoleAdmin); err != nil {
		return UserView{}, err
	}
	username, email, displayName, err := validateUserIdentity(input.Username, input.Email, input.DisplayName)
	if err != nil {
		return UserView{}, err
	}
	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = RoleSubscriber
	}
	if !IsValidRole(role) {
		return UserView{}, fmt.Errorf("invalid role %q: %w", role, ErrValidation)
	}
	hash, err := HashPassword(input.Password)
	if err != nil {
		return UserView{}, err
	}

	now := time.Now().UTC()
	u := db.User{
		ID:           db.NewID(),
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		Role:         role,
		DisplayName:  displayName,
		SocialJSON:   "{}",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.CreateUser(ctx, u); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return UserView{}, ErrConflict
		}
		return UserView{}, fmt.Errorf("creating user: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "user.created", "user", u.ID, map[string]any{"role": role}, ip)
	return toUserView(u), nil
}

// UpdateUserRole updates a target user's RBAC role while protecting the last admin (Admin only).
func (s *Service) UpdateUserRole(ctx context.Context, actor *Principal, targetID, role, ip string) (UserView, error) {
	if err := RequireMinRole(actor, RoleAdmin); err != nil {
		return UserView{}, err
	}
	if !IsValidRole(role) {
		return UserView{}, fmt.Errorf("invalid role %q: %w", role, ErrValidation)
	}
	target, err := s.store.GetUserByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return UserView{}, ErrNotFound
		}
		return UserView{}, fmt.Errorf("loading target user: %w", err)
	}
	if target.Role == RoleAdmin && role != RoleAdmin {
		admins, err := s.store.CountUsersByRole(ctx, RoleAdmin)
		if err != nil {
			return UserView{}, fmt.Errorf("counting admins: %w", err)
		}
		if admins <= 1 {
			return UserView{}, fmt.Errorf("cannot demote the last remaining admin: %w", ErrValidation)
		}
	}
	if err := s.store.UpdateUserRole(ctx, targetID, role, time.Now().UTC()); err != nil {
		return UserView{}, fmt.Errorf("updating user role: %w", err)
	}
	updated, err := s.store.GetUserByID(ctx, targetID)
	if err != nil {
		return UserView{}, fmt.Errorf("reloading user: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "user.role_updated", "user", targetID, map[string]any{"role": role}, ip)
	return toUserView(updated), nil
}

// DeleteUser removes a user account while preventing self-deletion and last-admin deletion (Admin only).
func (s *Service) DeleteUser(ctx context.Context, actor *Principal, targetID, ip string) error {
	if err := RequireMinRole(actor, RoleAdmin); err != nil {
		return err
	}
	if actor.User.ID == targetID {
		return fmt.Errorf("cannot delete your own account: %w", ErrValidation)
	}
	target, err := s.store.GetUserByID(ctx, targetID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("loading target user: %w", err)
	}
	if target.Role == RoleAdmin {
		admins, err := s.store.CountUsersByRole(ctx, RoleAdmin)
		if err != nil {
			return fmt.Errorf("counting admins: %w", err)
		}
		if admins <= 1 {
			return fmt.Errorf("cannot delete the last remaining admin: %w", ErrValidation)
		}
	}
	if err := s.store.DeleteUser(ctx, targetID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("deleting user: %w", err)
	}
	s.recordAudit(ctx, actor.User.ID, "user.deleted", "user", targetID, map[string]any{"username": target.Username}, ip)
	return nil
}

func (s *Service) createSessionForUser(ctx context.Context, user db.User, ip, userAgent string) (LoginResult, error) {
	rawToken, err := GenerateRandomToken(32)
	if err != nil {
		return LoginResult{}, err
	}
	csrfToken, err := GenerateRandomToken(32)
	if err != nil {
		return LoginResult{}, err
	}

	now := time.Now().UTC()
	expiresAt := now.Add(s.sessionLifetime(ctx))
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}

	sess := db.Session{
		ID:         db.NewID(),
		UserID:     user.ID,
		TokenHash:  HashToken(rawToken),
		CSRFToken:  csrfToken,
		IP:         ip,
		UserAgent:  userAgent,
		ExpiresAt:  expiresAt,
		CreatedAt:  now,
		LastSeenAt: now,
	}
	if err := s.store.CreateSession(ctx, sess); err != nil {
		return LoginResult{}, fmt.Errorf("creating session: %w", err)
	}

	return LoginResult{
		User:         toUserView(user),
		SessionToken: rawToken,
		CSRFToken:    csrfToken,
		ExpiresAt:    expiresAt,
	}, nil
}

func (s *Service) recordAudit(ctx context.Context, actorID, action, resourceType, resourceID string, meta map[string]any, ip string) {
	metaJSON := "{}"
	if meta != nil {
		if b, err := json.Marshal(meta); err == nil {
			metaJSON = string(b)
		}
	}
	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actorID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		MetaJSON:     metaJSON,
		IP:           ip,
		CreatedAt:    time.Now().UTC(),
	})
}

func validateUserIdentity(username, email, displayName string) (string, string, string, error) {
	username = strings.TrimSpace(username)
	email = strings.ToLower(strings.TrimSpace(email))
	displayName = strings.TrimSpace(displayName)

	if !usernamePattern.MatchString(username) {
		return "", "", "", fmt.Errorf("username must be 2-32 chars (letters, numbers, ., _, -): %w", ErrValidation)
	}
	if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, "@") {
		return "", "", "", fmt.Errorf("valid email address is required: %w", ErrValidation)
	}
	if displayName == "" {
		displayName = username
	}
	return username, email, displayName, nil
}

func toUserView(u db.User) UserView {
	social := map[string]string{}
	if u.SocialJSON != "" {
		_ = json.Unmarshal([]byte(u.SocialJSON), &social)
	}
	return UserView{
		ID:          u.ID,
		Username:    u.Username,
		Email:       u.Email,
		Role:        u.Role,
		DisplayName: u.DisplayName,
		Bio:         u.Bio,
		TOTPEnabled: u.TOTPEnabled,
		Social:      social,
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
	}
}

func toAPITokenView(t db.APIToken) APITokenView {
	var scopes []string
	if t.ScopesJSON != "" {
		_ = json.Unmarshal([]byte(t.ScopesJSON), &scopes)
	}
	if scopes == nil {
		scopes = []string{}
	}
	return APITokenView{
		ID:          t.ID,
		Name:        t.Name,
		TokenPrefix: t.TokenPrefix,
		Scopes:      scopes,
		LastUsedAt:  t.LastUsedAt,
		ExpiresAt:   t.ExpiresAt,
		CreatedAt:   t.CreatedAt,
	}
}
