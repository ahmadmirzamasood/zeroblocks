package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// User represents a row in the users table.
type User struct {
	ID            string
	Username      string
	Email         string
	PasswordHash  string
	Role          string
	DisplayName   string
	Bio           string
	AvatarMediaID string
	TOTPSecretEnc string
	TOTPEnabled   bool
	SocialJSON    string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Session represents a row in the sessions table.
type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	CSRFToken  string
	IP         string
	UserAgent  string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	LastSeenAt time.Time
}

// APIToken represents a row in the api_tokens table.
type APIToken struct {
	ID          string
	UserID      string
	Name        string
	TokenPrefix string
	TokenHash   string
	ScopesJSON  string
	LastUsedAt  *time.Time
	ExpiresAt   *time.Time
	CreatedAt   time.Time
}

// Setting represents a row in the settings table.
type Setting struct {
	Key       string
	ValueJSON string
	Group     string
	UpdatedAt time.Time
}

// AuditLog represents a row in the audit_logs table.
type AuditLog struct {
	ID           string
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	MetaJSON     string
	IP           string
	CreatedAt    time.Time
}

// Store defines the database-agnostic repository interface compatible with SQLite and PostgreSQL.
type Store interface {
	// Users
	CountUsers(ctx context.Context) (int, error)
	CountUsersByRole(ctx context.Context, role string) (int, error)
	CreateUser(ctx context.Context, u User) error
	CreateInitialAdmin(ctx context.Context, u User, initialSettings []Setting) error
	GetUserByID(ctx context.Context, id string) (User, error)
	GetUserByEmailOrUsername(ctx context.Context, identifier string) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateUserProfile(ctx context.Context, id, displayName, bio, socialJSON string, updatedAt time.Time) error
	UpdateUserPassword(ctx context.Context, id, passwordHash string, updatedAt time.Time) error
	UpdateUserRole(ctx context.Context, id, role string, updatedAt time.Time) error
	UpdateUserTOTP(ctx context.Context, id, secretEnc string, enabled bool, updatedAt time.Time) error
	DeleteUser(ctx context.Context, id string) error

	// Sessions
	CreateSession(ctx context.Context, s Session) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (Session, error)
	ListSessionsByUser(ctx context.Context, userID string) ([]Session, error)
	TouchSession(ctx context.Context, id string, lastSeenAt time.Time) error
	DeleteSessionByID(ctx context.Context, id, userID string) error
	DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error
	DeleteSessionsByUser(ctx context.Context, userID string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	// API Tokens
	CreateAPIToken(ctx context.Context, t APIToken) error
	GetAPITokenByHash(ctx context.Context, tokenHash string) (APIToken, error)
	ListAPITokensByUser(ctx context.Context, userID string) ([]APIToken, error)
	TouchAPIToken(ctx context.Context, id string, lastUsedAt time.Time) error
	DeleteAPIToken(ctx context.Context, id, userID string) error

	// Settings
	GetSetting(ctx context.Context, key string) (Setting, error)
	ListSettings(ctx context.Context) ([]Setting, error)
	ListSettingsByGroup(ctx context.Context, group string) ([]Setting, error)
	UpsertSetting(ctx context.Context, s Setting) error

	// Audit Logs
	CreateAuditLog(ctx context.Context, entry AuditLog) error
	ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error)

	// Contents
	CreateContent(ctx context.Context, c Content, termIDs []string) error
	GetContentByID(ctx context.Context, id string) (Content, error)
	GetContentBySlug(ctx context.Context, contentType, slug string) (Content, error)
	ListContents(ctx context.Context, filter ContentFilter) ([]Content, int, error)
	UpdateContent(ctx context.Context, c Content, termIDs []string) error
	UpdateContentStatus(ctx context.Context, id, status string, publishedAt *time.Time, updatedAt time.Time) error
	DeleteContent(ctx context.Context, id string) error
	PublishDueScheduledContents(ctx context.Context, now time.Time) (int, error)
	ListPublishedContents(ctx context.Context, contentType string, limit int) ([]Content, error)
	ListPublishedPosts(ctx context.Context, limit, offset int) ([]Content, error)
	FindSharedSlug(ctx context.Context) (string, error)
	ListContentTermIDs(ctx context.Context, contentID string) ([]string, error)
	ListContentTermIDsBatch(ctx context.Context, contentIDs []string) (map[string][]string, error)

	// Content Revisions
	CreateContentRevision(ctx context.Context, rev ContentRevision) error
	ListContentRevisions(ctx context.Context, contentID string, limit int) ([]ContentRevision, error)
	GetContentRevision(ctx context.Context, id string) (ContentRevision, error)

	// Terms
	CreateTerm(ctx context.Context, t Term) error
	GetTermByID(ctx context.Context, id string) (Term, error)
	ListTerms(ctx context.Context, taxonomy string) ([]Term, error)
	UpdateTerm(ctx context.Context, t Term) error
	DeleteTerm(ctx context.Context, id string) error

	// Menus
	UpsertMenu(ctx context.Context, m Menu) error
	GetMenuByLocation(ctx context.Context, location string) (Menu, error)
	GetMenuByID(ctx context.Context, id string) (Menu, error)
	ListMenus(ctx context.Context) ([]Menu, error)
	DeleteMenu(ctx context.Context, id string) error

	// Media
	CreateMedia(ctx context.Context, m Media) error
	GetMediaByID(ctx context.Context, id string) (Media, error)
	GetMediaByStorageKey(ctx context.Context, key string) (Media, error)
	ListMedia(ctx context.Context, filter MediaFilter) ([]Media, int, error)
	UpdateMediaMeta(ctx context.Context, id, altText string, updatedAt time.Time) error
	DeleteMedia(ctx context.Context, id string) error

	// Redirects
	CreateRedirect(ctx context.Context, r Redirect) error
	UpsertRedirect(ctx context.Context, r Redirect) error
	GetRedirectBySourcePath(ctx context.Context, sourcePath string) (Redirect, error)
	IncrementRedirectHit(ctx context.Context, id string, updatedAt time.Time) error
	ListRedirects(ctx context.Context) ([]Redirect, error)
	DeleteRedirect(ctx context.Context, id string) error

	// Comments
	CreateComment(ctx context.Context, c Comment) error
	ListCommentsByContent(ctx context.Context, contentID string) ([]Comment, error)

	// Transactions
	WithTx(ctx context.Context, fn func(txStore Store) error) error

	// Templates & HTML Cache
	UpsertTemplate(ctx context.Context, t Template) error
	GetTemplateBySlot(ctx context.Context, themeSlug, slot string) (Template, error)
	GetTemplateByID(ctx context.Context, id string) (Template, error)
	ListTemplates(ctx context.Context, themeSlug string) ([]Template, error)
	DeleteTemplate(ctx context.Context, id string) error
	DeleteTemplateBySlot(ctx context.Context, themeSlug, slot string) error
	UpdateContentHTMLCache(ctx context.Context, id, htmlCache string) error
	ClearAllContentHTMLCache(ctx context.Context) error
	ListPublishedContentsByTermSlug(ctx context.Context, taxonomy, termSlug string, limit, offset int) ([]Content, Term, error)

	// Audit Logs (filtered)
	ListAuditLogsFiltered(ctx context.Context, filter AuditLogFilter) ([]AuditLog, int, error)

	// Plugins
	UpsertPlugin(ctx context.Context, p Plugin) error
	GetPluginByID(ctx context.Context, id string) (Plugin, error)
	ListPlugins(ctx context.Context) ([]Plugin, error)
	ListEnabledPlugins(ctx context.Context) ([]Plugin, error)
	UpdatePluginEnabled(ctx context.Context, id string, enabled bool, updatedAt time.Time) error
	UpdatePluginPermissions(ctx context.Context, id, grantedJSON string, updatedAt time.Time) error
	UpdatePluginConfig(ctx context.Context, id, configJSON string, updatedAt time.Time) error
	DeletePlugin(ctx context.Context, id string) error

	// Webhooks & Deliveries
	CreateWebhook(ctx context.Context, w Webhook) error
	GetWebhookByID(ctx context.Context, id string) (Webhook, error)
	ListWebhooks(ctx context.Context) ([]Webhook, error)
	ListEnabledWebhooks(ctx context.Context) ([]Webhook, error)
	UpdateWebhook(ctx context.Context, w Webhook) error
	DeleteWebhook(ctx context.Context, id string) error
	CreateWebhookDelivery(ctx context.Context, d WebhookDelivery) error
	ListWebhookDeliveries(ctx context.Context, webhookID string, limit int) ([]WebhookDelivery, error)

	// Backups
	CreateBackupRecord(ctx context.Context, b BackupRecord) error
	GetBackupRecord(ctx context.Context, id string) (BackupRecord, error)
	ListBackupRecords(ctx context.Context, limit int) ([]BackupRecord, error)
	DeleteBackupRecord(ctx context.Context, id string) error
}

// SQLStore implements Store on top of *DB (SQLite or PostgreSQL).
type SQLStore struct {
	db *DB
	tx *sql.Tx
}

// NewStore returns a Store backed by the provided DB.
func NewStore(d *DB) *SQLStore {
	return &SQLStore{db: d}
}

// CountUsers returns the total number of users.
func (s *SQLStore) CountUsers(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting users: %w", err)
	}
	return count, nil
}

// CountUsersByRole returns the number of users holding the given role.
func (s *SQLStore) CountUsersByRole(ctx context.Context, role string) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ?`, role).Scan(&count); err != nil {
		return 0, fmt.Errorf("counting users by role: %w", err)
	}
	return count, nil
}

// CreateUser inserts a new user row.
func (s *SQLStore) CreateUser(ctx context.Context, u User) error {
	if u.SocialJSON == "" {
		u.SocialJSON = "{}"
	}
	totpEnabled := 0
	if u.TOTPEnabled {
		totpEnabled = 1
	}
	_, err := s.execContext(ctx, `
		INSERT INTO users (
			id, username, email, password_hash, role, display_name, bio,
			avatar_media_id, totp_secret_enc, totp_enabled, social_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.Email, u.PasswordHash, u.Role, u.DisplayName, u.Bio,
		u.AvatarMediaID, u.TOTPSecretEnc, totpEnabled, u.SocialJSON,
		FormatTimeUTC(u.CreatedAt), FormatTimeUTC(u.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating user: %w", ErrConflict)
		}
		return fmt.Errorf("creating user: %w", err)
	}
	return nil
}

// CreateInitialAdmin atomically creates the first admin user and initial settings
// only if no users currently exist, returning ErrConflict otherwise.
func (s *SQLStore) CreateInitialAdmin(ctx context.Context, u User, initialSettings []Setting) error {
	tx, err := s.db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning setup transaction: %w", err)
	}

	var count int
	if err := tx.QueryRowContext(ctx, s.db.Rebind(`SELECT COUNT(*) FROM users`)).Scan(&count); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("checking existing users: %w", err)
	}
	if count > 0 {
		_ = tx.Rollback()
		return fmt.Errorf("setup already completed: %w", ErrConflict)
	}

	if u.SocialJSON == "" {
		u.SocialJSON = "{}"
	}
	totpEnabled := 0
	if u.TOTPEnabled {
		totpEnabled = 1
	}

	_, err = tx.ExecContext(ctx, s.db.Rebind(`
		INSERT INTO users (
			id, username, email, password_hash, role, display_name, bio,
			avatar_media_id, totp_secret_enc, totp_enabled, social_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		u.ID, u.Username, u.Email, u.PasswordHash, u.Role, u.DisplayName, u.Bio,
		u.AvatarMediaID, u.TOTPSecretEnc, totpEnabled, u.SocialJSON,
		FormatTimeUTC(u.CreatedAt), FormatTimeUTC(u.UpdatedAt),
	)
	if err != nil {
		_ = tx.Rollback()
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating initial admin: %w", ErrConflict)
		}
		return fmt.Errorf("creating initial admin: %w", err)
	}

	upsertSQL := s.db.Rebind(`
		INSERT INTO settings (key, value_json, "group", updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value_json = excluded.value_json,
			"group" = excluded."group",
			updated_at = excluded.updated_at`)

	for _, st := range initialSettings {
		if _, err := tx.ExecContext(ctx, upsertSQL, st.Key, st.ValueJSON, st.Group, FormatTimeUTC(st.UpdatedAt)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("saving initial setting %s: %w", st.Key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing setup transaction: %w", err)
	}
	return nil
}

// GetUserByID fetches a single user by primary key.
func (s *SQLStore) GetUserByID(ctx context.Context, id string) (User, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, username, email, password_hash, role, display_name, bio,
		       avatar_media_id, totp_secret_enc, totp_enabled, social_json, created_at, updated_at
		FROM users WHERE id = ?`, id)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by id: %w", err)
	}
	return u, nil
}

// GetUserByEmailOrUsername fetches a user matching either email or username (case-insensitive).
func (s *SQLStore) GetUserByEmailOrUsername(ctx context.Context, identifier string) (User, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, username, email, password_hash, role, display_name, bio,
		       avatar_media_id, totp_secret_enc, totp_enabled, social_json, created_at, updated_at
		FROM users
		WHERE LOWER(email) = LOWER(?) OR LOWER(username) = LOWER(?)
		LIMIT 1`, identifier, identifier)
	u, err := scanUser(row)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by identifier: %w", err)
	}
	return u, nil
}

// ListUsers returns all users ordered by creation timestamp.
func (s *SQLStore) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, username, email, password_hash, role, display_name, bio,
		       avatar_media_id, totp_secret_enc, totp_enabled, social_json, created_at, updated_at
		FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var users []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating users: %w", err)
	}
	return users, nil
}

// UpdateUserProfile updates a user's display name, bio, and social metadata.
func (s *SQLStore) UpdateUserProfile(ctx context.Context, id, displayName, bio, socialJSON string, updatedAt time.Time) error {
	if socialJSON == "" {
		socialJSON = "{}"
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET display_name = ?, bio = ?, social_json = ?, updated_at = ?
		WHERE id = ?`, displayName, bio, socialJSON, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating user profile: %w", err)
	}
	return requireAffected(res)
}

// UpdateUserPassword updates a user's hashed password.
func (s *SQLStore) UpdateUserPassword(ctx context.Context, id, passwordHash string, updatedAt time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		passwordHash, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating user password: %w", err)
	}
	return requireAffected(res)
}

// UpdateUserRole updates a user's RBAC role.
func (s *SQLStore) UpdateUserRole(ctx context.Context, id, role string, updatedAt time.Time) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET role = ?, updated_at = ? WHERE id = ?`,
		role, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating user role: %w", err)
	}
	return requireAffected(res)
}

// UpdateUserTOTP updates a user's encrypted TOTP secret and enabled flag.
func (s *SQLStore) UpdateUserTOTP(ctx context.Context, id, secretEnc string, enabled bool, updatedAt time.Time) error {
	en := 0
	if enabled {
		en = 1
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE users SET totp_secret_enc = ?, totp_enabled = ?, updated_at = ? WHERE id = ?`,
		secretEnc, en, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating user totp: %w", err)
	}
	return requireAffected(res)
}

// DeleteUser deletes a user by ID.
func (s *SQLStore) DeleteUser(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting user: %w", err)
	}
	return requireAffected(res)
}

// CreateSession inserts a new hashed session row.
func (s *SQLStore) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, csrf_token, ip, user_agent, expires_at, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.ID, sess.UserID, sess.TokenHash, sess.CSRFToken, sess.IP, sess.UserAgent,
		FormatTimeUTC(sess.ExpiresAt), FormatTimeUTC(sess.CreatedAt), FormatTimeUTC(sess.LastSeenAt),
	)
	if err != nil {
		return fmt.Errorf("creating session: %w", err)
	}
	return nil
}

// GetSessionByTokenHash retrieves a session by its SHA-256 token hash.
func (s *SQLStore) GetSessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, token_hash, csrf_token, ip, user_agent, expires_at, created_at, last_seen_at
		FROM sessions WHERE token_hash = ?`, tokenHash)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("getting session: %w", err)
	}
	return sess, nil
}

// ListSessionsByUser returns all sessions belonging to a user ordered by most recently seen.
func (s *SQLStore) ListSessionsByUser(ctx context.Context, userID string) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, token_hash, csrf_token, ip, user_agent, expires_at, created_at, last_seen_at
		FROM sessions WHERE user_id = ? ORDER BY last_seen_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning session: %w", err)
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating sessions: %w", err)
	}
	return out, nil
}

// TouchSession updates a session's last_seen_at timestamp.
func (s *SQLStore) TouchSession(ctx context.Context, id string, lastSeenAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, FormatTimeUTC(lastSeenAt), id)
	if err != nil {
		return fmt.Errorf("touching session: %w", err)
	}
	return nil
}

// DeleteSessionByID revokes a single session owned by userID.
func (s *SQLStore) DeleteSessionByID(ctx context.Context, id, userID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	return requireAffected(res)
}

// DeleteSessionByTokenHash revokes a session by its token hash.
func (s *SQLStore) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	if err != nil {
		return fmt.Errorf("deleting session by token hash: %w", err)
	}
	return nil
}

// DeleteSessionsByUser revokes all sessions for a user.
func (s *SQLStore) DeleteSessionsByUser(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return fmt.Errorf("deleting user sessions: %w", err)
	}
	return nil
}

// DeleteExpiredSessions purges sessions expired before now.
func (s *SQLStore) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, FormatTimeUTC(now))
	if err != nil {
		return fmt.Errorf("deleting expired sessions: %w", err)
	}
	return nil
}

// CreateAPIToken inserts a new hashed personal API token.
func (s *SQLStore) CreateAPIToken(ctx context.Context, t APIToken) error {
	if t.ScopesJSON == "" {
		t.ScopesJSON = "[]"
	}
	lastUsed := ""
	if t.LastUsedAt != nil {
		lastUsed = FormatTimeUTC(*t.LastUsedAt)
	}
	expires := ""
	if t.ExpiresAt != nil {
		expires = FormatTimeUTC(*t.ExpiresAt)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_prefix, token_hash, scopes_json, last_used_at, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.UserID, t.Name, t.TokenPrefix, t.TokenHash, t.ScopesJSON,
		lastUsed, expires, FormatTimeUTC(t.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating api token: %w", err)
	}
	return nil
}

// GetAPITokenByHash retrieves an API token by its SHA-256 hash.
func (s *SQLStore) GetAPITokenByHash(ctx context.Context, tokenHash string) (APIToken, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, name, token_prefix, token_hash, scopes_json, last_used_at, expires_at, created_at
		FROM api_tokens WHERE token_hash = ?`, tokenHash)
	tok, err := scanAPIToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNotFound
	}
	if err != nil {
		return APIToken{}, fmt.Errorf("getting api token: %w", err)
	}
	return tok, nil
}

// ListAPITokensByUser returns all personal API tokens for a user.
func (s *SQLStore) ListAPITokensByUser(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, name, token_prefix, token_hash, scopes_json, last_used_at, expires_at, created_at
		FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing api tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []APIToken
	for rows.Next() {
		tok, err := scanAPIToken(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning api token: %w", err)
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating api tokens: %w", err)
	}
	return out, nil
}

// TouchAPIToken updates an API token's last_used_at timestamp.
func (s *SQLStore) TouchAPIToken(ctx context.Context, id string, lastUsedAt time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, FormatTimeUTC(lastUsedAt), id)
	if err != nil {
		return fmt.Errorf("touching api token: %w", err)
	}
	return nil
}

// DeleteAPIToken revokes an API token owned by userID.
func (s *SQLStore) DeleteAPIToken(ctx context.Context, id, userID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return fmt.Errorf("deleting api token: %w", err)
	}
	return requireAffected(res)
}

// GetSetting fetches a single setting by key.
func (s *SQLStore) GetSetting(ctx context.Context, key string) (Setting, error) {
	row := s.db.QueryRowContext(ctx, `SELECT key, value_json, "group", updated_at FROM settings WHERE key = ?`, key)
	st, err := scanSetting(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Setting{}, ErrNotFound
	}
	if err != nil {
		return Setting{}, fmt.Errorf("getting setting %s: %w", key, err)
	}
	return st, nil
}

// ListSettings returns all settings ordered by group and key.
func (s *SQLStore) ListSettings(ctx context.Context) ([]Setting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value_json, "group", updated_at FROM settings ORDER BY "group" ASC, key ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing settings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Setting
	for rows.Next() {
		st, err := scanSetting(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning setting: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating settings: %w", err)
	}
	return out, nil
}

// ListSettingsByGroup returns all settings belonging to a group.
func (s *SQLStore) ListSettingsByGroup(ctx context.Context, group string) ([]Setting, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value_json, "group", updated_at FROM settings WHERE "group" = ? ORDER BY key ASC`, group)
	if err != nil {
		return nil, fmt.Errorf("listing settings by group: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Setting
	for rows.Next() {
		st, err := scanSetting(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning setting: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating settings by group: %w", err)
	}
	return out, nil
}

// UpsertSetting inserts or updates a setting row.
func (s *SQLStore) UpsertSetting(ctx context.Context, st Setting) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (key, value_json, "group", updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			value_json = excluded.value_json,
			"group" = excluded."group",
			updated_at = excluded.updated_at`,
		st.Key, st.ValueJSON, st.Group, FormatTimeUTC(st.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("upserting setting %s: %w", st.Key, err)
	}
	return nil
}

// CreateAuditLog records an audit log event.
func (s *SQLStore) CreateAuditLog(ctx context.Context, entry AuditLog) error {
	if entry.MetaJSON == "" {
		entry.MetaJSON = "{}"
	}
	_, err := s.execContext(ctx, `
		INSERT INTO audit_logs (id, actor_id, action, resource_type, resource_id, meta_json, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.ActorID, entry.Action, entry.ResourceType, entry.ResourceID,
		entry.MetaJSON, entry.IP, FormatTimeUTC(entry.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating audit log: %w", err)
	}
	return nil
}

// ListAuditLogs returns the most recent audit log entries up to limit.
func (s *SQLStore) ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, actor_id, action, resource_type, resource_id, meta_json, ip, created_at
		FROM audit_logs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing audit logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []AuditLog
	for rows.Next() {
		var a AuditLog
		var createdStr string
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Action, &a.ResourceType, &a.ResourceID, &a.MetaJSON, &a.IP, &createdStr); err != nil {
			return nil, fmt.Errorf("scanning audit log: %w", err)
		}
		t, err := ParseTimeUTC(createdStr)
		if err != nil {
			return nil, err
		}
		a.CreatedAt = t
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating audit logs: %w", err)
	}
	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(r rowScanner) (User, error) {
	var (
		u           User
		totpEnabled int
		createdStr  string
		updatedStr  string
	)
	err := r.Scan(
		&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.DisplayName, &u.Bio,
		&u.AvatarMediaID, &u.TOTPSecretEnc, &totpEnabled, &u.SocialJSON, &createdStr, &updatedStr,
	)
	if err != nil {
		return User{}, err
	}
	u.TOTPEnabled = totpEnabled != 0
	if u.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return User{}, err
	}
	if u.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return User{}, err
	}
	return u, nil
}

func scanSession(r rowScanner) (Session, error) {
	var (
		s           Session
		expiresStr  string
		createdStr  string
		lastSeenStr string
	)
	err := r.Scan(&s.ID, &s.UserID, &s.TokenHash, &s.CSRFToken, &s.IP, &s.UserAgent, &expiresStr, &createdStr, &lastSeenStr)
	if err != nil {
		return Session{}, err
	}
	if s.ExpiresAt, err = ParseTimeUTC(expiresStr); err != nil {
		return Session{}, err
	}
	if s.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Session{}, err
	}
	if s.LastSeenAt, err = ParseTimeUTC(lastSeenStr); err != nil {
		return Session{}, err
	}
	return s, nil
}

func scanAPIToken(r rowScanner) (APIToken, error) {
	var (
		t           APIToken
		lastUsedStr string
		expiresStr  string
		createdStr  string
	)
	err := r.Scan(&t.ID, &t.UserID, &t.Name, &t.TokenPrefix, &t.TokenHash, &t.ScopesJSON, &lastUsedStr, &expiresStr, &createdStr)
	if err != nil {
		return APIToken{}, err
	}
	if lastUsedStr != "" {
		parsed, err := ParseTimeUTC(lastUsedStr)
		if err != nil {
			return APIToken{}, err
		}
		t.LastUsedAt = &parsed
	}
	if expiresStr != "" {
		parsed, err := ParseTimeUTC(expiresStr)
		if err != nil {
			return APIToken{}, err
		}
		t.ExpiresAt = &parsed
	}
	if t.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return APIToken{}, err
	}
	return t, nil
}

func scanSetting(r rowScanner) (Setting, error) {
	var (
		st         Setting
		updatedStr string
	)
	if err := r.Scan(&st.Key, &st.ValueJSON, &st.Group, &updatedStr); err != nil {
		return Setting{}, err
	}
	t, err := ParseTimeUTC(updatedStr)
	if err != nil {
		return Setting{}, err
	}
	st.UpdatedAt = t
	return st, nil
}

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking affected rows: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
