package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Plugin represents a row in the plugins table.
type Plugin struct {
	ID                     string
	Slug                   string
	Name                   string
	Description            string
	Author                 string
	Version                string
	Entrypoint             string
	Enabled                bool
	PermissionsJSON        string
	GrantedPermissionsJSON string
	HooksJSON              string
	ConfigJSON             string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// Webhook represents a row in the webhooks table.
type Webhook struct {
	ID         string
	Name       string
	URL        string
	EventsJSON string
	SecretEnc  string
	Enabled    bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// WebhookDelivery represents a row in the webhook_deliveries table.
type WebhookDelivery struct {
	ID              string
	WebhookID       string
	Event           string
	RequestURL      string
	StatusCode      int
	Attempts        int
	Success         bool
	ErrorMessage    string
	ResponseSnippet string
	DurationMs      int64
	CreatedAt       time.Time
}

// BackupRecord represents a row in the backups table.
type BackupRecord struct {
	ID            string
	Filename      string
	StorageDriver string
	StorageKey    string
	SizeBytes     int64
	SHA256        string
	Encrypted     bool
	Status        string
	ErrorMessage  string
	CreatedAt     time.Time
}

// AuditLogFilter specifies query filters and pagination for audit logs.
type AuditLogFilter struct {
	Action       string
	ResourceType string
	ActorID      string
	Search       string
	Limit        int
	Offset       int
}

// DB returns the underlying *DB handle for backup/restore operations.
func (s *SQLStore) DB() *DB {
	return s.db
}

// ListAuditLogsFiltered returns audit log entries matching filter with total count.
func (s *SQLStore) ListAuditLogsFiltered(ctx context.Context, filter AuditLogFilter) ([]AuditLog, int, error) {
	var (
		clauses []string
		args    []any
	)
	if a := strings.TrimSpace(filter.Action); a != "" {
		clauses = append(clauses, "action = ?")
		args = append(args, a)
	}
	if rt := strings.TrimSpace(filter.ResourceType); rt != "" {
		clauses = append(clauses, "resource_type = ?")
		args = append(args, rt)
	}
	if actor := strings.TrimSpace(filter.ActorID); actor != "" {
		clauses = append(clauses, "actor_id = ?")
		args = append(args, actor)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		clauses = append(clauses, "(LOWER(action) LIKE ? OR LOWER(resource_type) LIKE ? OR LOWER(resource_id) LIKE ? OR LOWER(meta_json) LIKE ? OR LOWER(ip) LIKE ?)")
		args = append(args, like, like, like, like, like)
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	// #nosec G201,G202 -- where clauses contain only static column filters with parameterized placeholders.
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting audit logs: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	// #nosec G201,G202 -- where clauses contain only static column filters with parameterized placeholders.
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, actor_id, action, resource_type, resource_id, meta_json, ip, created_at
		FROM audit_logs`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing filtered audit logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []AuditLog
	for rows.Next() {
		var (
			a          AuditLog
			createdStr string
		)
		if err := rows.Scan(&a.ID, &a.ActorID, &a.Action, &a.ResourceType, &a.ResourceID, &a.MetaJSON, &a.IP, &createdStr); err != nil {
			return nil, 0, fmt.Errorf("scanning audit log: %w", err)
		}
		t, err := ParseTimeUTC(createdStr)
		if err != nil {
			return nil, 0, err
		}
		a.CreatedAt = t
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating audit logs: %w", err)
	}
	return out, total, nil
}

// UpsertPlugin inserts or updates a plugin metadata row.
func (s *SQLStore) UpsertPlugin(ctx context.Context, p Plugin) error {
	if p.PermissionsJSON == "" {
		p.PermissionsJSON = "[]"
	}
	if p.GrantedPermissionsJSON == "" {
		p.GrantedPermissionsJSON = "[]"
	}
	if p.HooksJSON == "" {
		p.HooksJSON = "[]"
	}
	if p.ConfigJSON == "" {
		p.ConfigJSON = "{}"
	}
	enabled := 0
	if p.Enabled {
		enabled = 1
	}
	_, err := s.execContext(ctx, `
		INSERT INTO plugins (
			id, slug, name, description, author, version, entrypoint, enabled,
			permissions_json, granted_permissions_json, hooks_json, config_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			slug = excluded.slug,
			name = excluded.name,
			description = excluded.description,
			author = excluded.author,
			version = excluded.version,
			entrypoint = excluded.entrypoint,
			permissions_json = excluded.permissions_json,
			hooks_json = excluded.hooks_json,
			updated_at = excluded.updated_at`,
		p.ID, p.Slug, p.Name, p.Description, p.Author, p.Version, p.Entrypoint, enabled,
		p.PermissionsJSON, p.GrantedPermissionsJSON, p.HooksJSON, p.ConfigJSON,
		FormatTimeUTC(p.CreatedAt), FormatTimeUTC(p.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("upserting plugin %s: %w", p.ID, err)
	}
	return nil
}

// GetPluginByID returns a single plugin by ID.
func (s *SQLStore) GetPluginByID(ctx context.Context, id string) (Plugin, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, slug, name, description, author, version, entrypoint, enabled,
		       permissions_json, granted_permissions_json, hooks_json, config_json, created_at, updated_at
		FROM plugins WHERE id = ?`, id)
	p, err := scanPlugin(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Plugin{}, ErrNotFound
	}
	if err != nil {
		return Plugin{}, fmt.Errorf("getting plugin %s: %w", id, err)
	}
	return p, nil
}

// ListPlugins returns all installed plugins ordered by name/id.
func (s *SQLStore) ListPlugins(ctx context.Context) ([]Plugin, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, name, description, author, version, entrypoint, enabled,
		       permissions_json, granted_permissions_json, hooks_json, config_json, created_at, updated_at
		FROM plugins ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing plugins: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Plugin
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning plugin: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating plugins: %w", err)
	}
	return out, nil
}

// ListEnabledPlugins returns all enabled plugins ordered by id.
func (s *SQLStore) ListEnabledPlugins(ctx context.Context) ([]Plugin, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, slug, name, description, author, version, entrypoint, enabled,
		       permissions_json, granted_permissions_json, hooks_json, config_json, created_at, updated_at
		FROM plugins WHERE enabled = 1 ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing enabled plugins: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Plugin
	for rows.Next() {
		p, err := scanPlugin(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning enabled plugin: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating enabled plugins: %w", err)
	}
	return out, nil
}

// UpdatePluginEnabled toggles a plugin's enabled state.
func (s *SQLStore) UpdatePluginEnabled(ctx context.Context, id string, enabled bool, updatedAt time.Time) error {
	val := 0
	if enabled {
		val = 1
	}
	res, err := s.execContext(ctx, `UPDATE plugins SET enabled = ?, updated_at = ? WHERE id = ?`, val, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating plugin enabled state: %w", err)
	}
	return requireAffected(res)
}

// UpdatePluginPermissions updates the admin-granted permissions JSON array for a plugin.
func (s *SQLStore) UpdatePluginPermissions(ctx context.Context, id, grantedJSON string, updatedAt time.Time) error {
	if grantedJSON == "" {
		grantedJSON = "[]"
	}
	res, err := s.execContext(ctx, `UPDATE plugins SET granted_permissions_json = ?, updated_at = ? WHERE id = ?`, grantedJSON, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating plugin permissions: %w", err)
	}
	return requireAffected(res)
}

// UpdatePluginConfig updates the config JSON for a plugin.
func (s *SQLStore) UpdatePluginConfig(ctx context.Context, id, configJSON string, updatedAt time.Time) error {
	if configJSON == "" {
		configJSON = "{}"
	}
	res, err := s.execContext(ctx, `UPDATE plugins SET config_json = ?, updated_at = ? WHERE id = ?`, configJSON, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating plugin config: %w", err)
	}
	return requireAffected(res)
}

// DeletePlugin removes a plugin record by ID.
func (s *SQLStore) DeletePlugin(ctx context.Context, id string) error {
	res, err := s.execContext(ctx, `DELETE FROM plugins WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting plugin: %w", err)
	}
	return requireAffected(res)
}

// CreateWebhook inserts a new webhook subscription.
func (s *SQLStore) CreateWebhook(ctx context.Context, w Webhook) error {
	if w.EventsJSON == "" {
		w.EventsJSON = "[]"
	}
	en := 0
	if w.Enabled {
		en = 1
	}
	_, err := s.execContext(ctx, `
		INSERT INTO webhooks (id, name, url, events_json, secret_enc, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.Name, w.URL, w.EventsJSON, w.SecretEnc, en,
		FormatTimeUTC(w.CreatedAt), FormatTimeUTC(w.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating webhook: %w", err)
	}
	return nil
}

// GetWebhookByID fetches a single webhook by ID.
func (s *SQLStore) GetWebhookByID(ctx context.Context, id string) (Webhook, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, name, url, events_json, secret_enc, enabled, created_at, updated_at
		FROM webhooks WHERE id = ?`, id)
	w, err := scanWebhook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Webhook{}, ErrNotFound
	}
	if err != nil {
		return Webhook{}, fmt.Errorf("getting webhook: %w", err)
	}
	return w, nil
}

// ListWebhooks returns all configured webhooks ordered by creation time.
func (s *SQLStore) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, url, events_json, secret_enc, enabled, created_at, updated_at
		FROM webhooks ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning webhook: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhooks: %w", err)
	}
	return out, nil
}

// ListEnabledWebhooks returns all active webhooks.
func (s *SQLStore) ListEnabledWebhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, url, events_json, secret_enc, enabled, created_at, updated_at
		FROM webhooks WHERE enabled = 1 ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing enabled webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning enabled webhook: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating enabled webhooks: %w", err)
	}
	return out, nil
}

// UpdateWebhook updates an existing webhook's fields.
func (s *SQLStore) UpdateWebhook(ctx context.Context, w Webhook) error {
	if w.EventsJSON == "" {
		w.EventsJSON = "[]"
	}
	en := 0
	if w.Enabled {
		en = 1
	}
	res, err := s.execContext(ctx, `
		UPDATE webhooks
		SET name = ?, url = ?, events_json = ?, secret_enc = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		w.Name, w.URL, w.EventsJSON, w.SecretEnc, en, FormatTimeUTC(w.UpdatedAt), w.ID,
	)
	if err != nil {
		return fmt.Errorf("updating webhook: %w", err)
	}
	return requireAffected(res)
}

// DeleteWebhook deletes a webhook and its cascaded delivery logs.
func (s *SQLStore) DeleteWebhook(ctx context.Context, id string) error {
	res, err := s.execContext(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting webhook: %w", err)
	}
	return requireAffected(res)
}

// CreateWebhookDelivery records a webhook delivery attempt outcome.
func (s *SQLStore) CreateWebhookDelivery(ctx context.Context, d WebhookDelivery) error {
	succ := 0
	if d.Success {
		succ = 1
	}
	_, err := s.execContext(ctx, `
		INSERT INTO webhook_deliveries (
			id, webhook_id, event, request_url, status_code, attempts, success,
			error_message, response_snippet, duration_ms, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.WebhookID, d.Event, d.RequestURL, d.StatusCode, d.Attempts, succ,
		d.ErrorMessage, d.ResponseSnippet, d.DurationMs, FormatTimeUTC(d.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating webhook delivery log: %w", err)
	}
	return nil
}

// ListWebhookDeliveries returns recent delivery logs for webhookID (or all if empty).
func (s *SQLStore) ListWebhookDeliveries(ctx context.Context, webhookID string, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(webhookID) != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, webhook_id, event, request_url, status_code, attempts, success,
			       error_message, response_snippet, duration_ms, created_at
			FROM webhook_deliveries WHERE webhook_id = ? ORDER BY created_at DESC LIMIT ?`,
			webhookID, limit,
		)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, webhook_id, event, request_url, status_code, attempts, success,
			       error_message, response_snippet, duration_ms, created_at
			FROM webhook_deliveries ORDER BY created_at DESC LIMIT ?`,
			limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("listing webhook deliveries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []WebhookDelivery
	for rows.Next() {
		var (
			d          WebhookDelivery
			succInt    int
			createdStr string
		)
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.Event, &d.RequestURL, &d.StatusCode,
			&d.Attempts, &succInt, &d.ErrorMessage, &d.ResponseSnippet, &d.DurationMs, &createdStr,
		); err != nil {
			return nil, fmt.Errorf("scanning webhook delivery: %w", err)
		}
		d.Success = succInt != 0
		t, err := ParseTimeUTC(createdStr)
		if err != nil {
			return nil, err
		}
		d.CreatedAt = t
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating webhook deliveries: %w", err)
	}
	return out, nil
}

// CreateBackupRecord inserts a backup history record.
func (s *SQLStore) CreateBackupRecord(ctx context.Context, b BackupRecord) error {
	enc := 0
	if b.Encrypted {
		enc = 1
	}
	_, err := s.execContext(ctx, `
		INSERT INTO backups (
			id, filename, storage_driver, storage_key, size_bytes, sha256,
			encrypted, status, error_message, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.Filename, b.StorageDriver, b.StorageKey, b.SizeBytes, b.SHA256,
		enc, b.Status, b.ErrorMessage, FormatTimeUTC(b.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating backup record: %w", err)
	}
	return nil
}

// GetBackupRecord fetches a single backup record by ID.
func (s *SQLStore) GetBackupRecord(ctx context.Context, id string) (BackupRecord, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, filename, storage_driver, storage_key, size_bytes, sha256,
		       encrypted, status, error_message, created_at
		FROM backups WHERE id = ?`, id)
	b, err := scanBackupRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupRecord{}, ErrNotFound
	}
	if err != nil {
		return BackupRecord{}, fmt.Errorf("getting backup record: %w", err)
	}
	return b, nil
}

// ListBackupRecords returns recent backup records ordered newest first.
func (s *SQLStore) ListBackupRecords(ctx context.Context, limit int) ([]BackupRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, filename, storage_driver, storage_key, size_bytes, sha256,
		       encrypted, status, error_message, created_at
		FROM backups ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing backup records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []BackupRecord
	for rows.Next() {
		b, err := scanBackupRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning backup record: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating backup records: %w", err)
	}
	return out, nil
}

// DeleteBackupRecord removes a backup record by ID.
func (s *SQLStore) DeleteBackupRecord(ctx context.Context, id string) error {
	res, err := s.execContext(ctx, `DELETE FROM backups WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting backup record: %w", err)
	}
	return requireAffected(res)
}

func scanPlugin(r rowScanner) (Plugin, error) {
	var (
		p          Plugin
		enabledInt int
		createdStr string
		updatedStr string
	)
	err := r.Scan(
		&p.ID, &p.Slug, &p.Name, &p.Description, &p.Author, &p.Version, &p.Entrypoint, &enabledInt,
		&p.PermissionsJSON, &p.GrantedPermissionsJSON, &p.HooksJSON, &p.ConfigJSON, &createdStr, &updatedStr,
	)
	if err != nil {
		return Plugin{}, err
	}
	p.Enabled = enabledInt != 0
	if p.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Plugin{}, err
	}
	if p.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Plugin{}, err
	}
	return p, nil
}

func scanWebhook(r rowScanner) (Webhook, error) {
	var (
		w          Webhook
		enabledInt int
		createdStr string
		updatedStr string
	)
	err := r.Scan(&w.ID, &w.Name, &w.URL, &w.EventsJSON, &w.SecretEnc, &enabledInt, &createdStr, &updatedStr)
	if err != nil {
		return Webhook{}, err
	}
	w.Enabled = enabledInt != 0
	if w.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Webhook{}, err
	}
	if w.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Webhook{}, err
	}
	return w, nil
}

func scanBackupRecord(r rowScanner) (BackupRecord, error) {
	var (
		b          BackupRecord
		encInt     int
		createdStr string
	)
	err := r.Scan(
		&b.ID, &b.Filename, &b.StorageDriver, &b.StorageKey, &b.SizeBytes,
		&b.SHA256, &encInt, &b.Status, &b.ErrorMessage, &createdStr,
	)
	if err != nil {
		return BackupRecord{}, err
	}
	b.Encrypted = encInt != 0
	if b.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return BackupRecord{}, err
	}
	return b, nil
}
