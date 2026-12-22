package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Content represents a row in the contents table (post or page).
type Content struct {
	ID              string
	Type            string
	Slug            string
	Title           string
	Excerpt         string
	Status          string
	AuthorID        string
	EditorMode      string
	LayoutJSON      string
	HTMLCache       string
	SEOJSON         string
	FeaturedMediaID string
	PublishedAt     *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ContentFilter filters content list queries.
type ContentFilter struct {
	Type     string
	Status   string
	AuthorID string
	TermID   string
	Search   string
	Limit    int
	Offset   int
}

// ContentRevision represents a snapshot row in content_revisions.
type ContentRevision struct {
	ID         string
	ContentID  string
	AuthorID   string
	Title      string
	Excerpt    string
	LayoutJSON string
	SEOJSON    string
	CreatedAt  time.Time
}

// Term represents a row in the terms table (category or tag).
type Term struct {
	ID          string
	Taxonomy    string
	Slug        string
	Name        string
	ParentID    string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Menu represents a row in the menus table.
type Menu struct {
	ID        string
	Location  string
	Name      string
	ItemsJSON string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Media represents a row in the media table.
type Media struct {
	ID            string
	Filename      string
	StorageKey    string
	StorageDriver string
	MimeType      string
	SizeBytes     int64
	Width         int
	Height        int
	AltText       string
	VariantsJSON  string
	UploaderID    string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// MediaFilter filters media list queries.
type MediaFilter struct {
	MimePrefix string
	UploaderID string
	Search     string
	Limit      int
	Offset     int
}

// Redirect represents a row in the redirects table.
type Redirect struct {
	ID         string
	SourcePath string
	TargetURL  string
	StatusCode int
	HitCount   int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateContent inserts a content row and its term associations atomically.
func (s *SQLStore) CreateContent(ctx context.Context, c Content, termIDs []string) error {
	if c.LayoutJSON == "" {
		c.LayoutJSON = "{}"
	}
	if c.SEOJSON == "" {
		c.SEOJSON = "{}"
	}
	if c.EditorMode == "" {
		c.EditorMode = "document"
	}
	pubStr := ""
	if c.PublishedAt != nil {
		pubStr = FormatTimeUTC(*c.PublishedAt)
	}

	tx := s.tx
	ownsTx := false
	if tx == nil {
		var err error
		tx, err = s.db.sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning create content tx: %w", err)
		}
		ownsTx = true
	}

	_, err := tx.ExecContext(ctx, s.db.Rebind(`
		INSERT INTO contents (
			id, type, slug, title, excerpt, status, author_id, editor_mode,
			layout_json, html_cache, seo_json, featured_media_id, published_at,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		c.ID, c.Type, c.Slug, c.Title, c.Excerpt, c.Status, c.AuthorID, c.EditorMode,
		c.LayoutJSON, c.HTMLCache, c.SEOJSON, c.FeaturedMediaID, pubStr,
		FormatTimeUTC(c.CreatedAt), FormatTimeUTC(c.UpdatedAt),
	)
	if err != nil {
		if ownsTx {
			_ = tx.Rollback()
		}
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating content: %w", ErrConflict)
		}
		return fmt.Errorf("creating content: %w", err)
	}

	if err := replaceContentTermsTx(ctx, tx, s.db, c.ID, termIDs); err != nil {
		if ownsTx {
			_ = tx.Rollback()
		}
		return err
	}

	if ownsTx {
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing create content tx: %w", err)
		}
	}
	return nil
}

// GetContentByID fetches a single content row by ID.
func (s *SQLStore) GetContentByID(ctx context.Context, id string) (Content, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, type, slug, title, excerpt, status, author_id, editor_mode,
		       layout_json, html_cache, seo_json, featured_media_id, published_at,
		       created_at, updated_at
		FROM contents WHERE id = ?`, id)
	c, err := scanContent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Content{}, ErrNotFound
	}
	if err != nil {
		return Content{}, fmt.Errorf("getting content by id: %w", err)
	}
	return c, nil
}

// GetContentBySlug fetches a single content row by type and slug.
func (s *SQLStore) GetContentBySlug(ctx context.Context, contentType, slug string) (Content, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, type, slug, title, excerpt, status, author_id, editor_mode,
		       layout_json, html_cache, seo_json, featured_media_id, published_at,
		       created_at, updated_at
		FROM contents WHERE type = ? AND slug = ?`, contentType, slug)
	c, err := scanContent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Content{}, ErrNotFound
	}
	if err != nil {
		return Content{}, fmt.Errorf("getting content by slug: %w", err)
	}
	return c, nil
}

// ListContents returns filtered content items and total matching count.
func (s *SQLStore) ListContents(ctx context.Context, filter ContentFilter) ([]Content, int, error) {
	var (
		where []string
		args  []any
	)

	if filter.Type != "" {
		where = append(where, "c.type = ?")
		args = append(args, filter.Type)
	}
	if filter.Status != "" {
		where = append(where, "c.status = ?")
		args = append(args, filter.Status)
	} else {
		where = append(where, "c.status != ?")
		args = append(args, "trash")
	}
	if filter.AuthorID != "" {
		where = append(where, "c.author_id = ?")
		args = append(args, filter.AuthorID)
	}
	if filter.TermID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM content_terms ct WHERE ct.content_id = c.id AND ct.term_id = ?)")
		args = append(args, filter.TermID)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		where = append(where, "(LOWER(c.title) LIKE ? OR LOWER(c.slug) LIKE ? OR LOWER(c.excerpt) LIKE ?)")
		args = append(args, pattern, pattern, pattern)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM contents c" + whereClause
	if err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting contents: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	listArgs := append(append([]any(nil), args...), limit, offset)
	listQuery := `
		SELECT c.id, c.type, c.slug, c.title, c.excerpt, c.status, c.author_id, c.editor_mode,
		       c.layout_json, c.html_cache, c.seo_json, c.featured_media_id, c.published_at,
		       c.created_at, c.updated_at
		FROM contents c` + whereClause + ` ORDER BY c.updated_at DESC LIMIT ? OFFSET ?`

	rows, err := s.db.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing contents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning content: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating contents: %w", err)
	}
	return out, total, nil
}

// UpdateContent updates a content row and replaces its term associations atomically.
func (s *SQLStore) UpdateContent(ctx context.Context, c Content, termIDs []string) error {
	if c.LayoutJSON == "" {
		c.LayoutJSON = "{}"
	}
	if c.SEOJSON == "" {
		c.SEOJSON = "{}"
	}
	if c.EditorMode == "" {
		c.EditorMode = "document"
	}
	pubStr := ""
	if c.PublishedAt != nil {
		pubStr = FormatTimeUTC(*c.PublishedAt)
	}

	tx, err := s.db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning update content tx: %w", err)
	}

	res, err := tx.ExecContext(ctx, s.db.Rebind(`
		UPDATE contents
		SET slug = ?, title = ?, excerpt = ?, status = ?, editor_mode = ?,
		    layout_json = ?, html_cache = ?, seo_json = ?, featured_media_id = ?,
		    published_at = ?, updated_at = ?
		WHERE id = ?`),
		c.Slug, c.Title, c.Excerpt, c.Status, c.EditorMode,
		c.LayoutJSON, c.HTMLCache, c.SEOJSON, c.FeaturedMediaID,
		pubStr, FormatTimeUTC(c.UpdatedAt), c.ID,
	)
	if err != nil {
		_ = tx.Rollback()
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("updating content: %w", ErrConflict)
		}
		return fmt.Errorf("updating content: %w", err)
	}
	if err := requireAffected(res); err != nil {
		_ = tx.Rollback()
		return err
	}

	if termIDs != nil {
		if err := replaceContentTermsTx(ctx, tx, s.db, c.ID, termIDs); err != nil {
			_ = tx.Rollback()
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing update content tx: %w", err)
	}
	return nil
}

// UpdateContentStatus updates only the status, published_at, and updated_at of a content item.
func (s *SQLStore) UpdateContentStatus(ctx context.Context, id, status string, publishedAt *time.Time, updatedAt time.Time) error {
	pubStr := ""
	if publishedAt != nil {
		pubStr = FormatTimeUTC(*publishedAt)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE contents SET status = ?, published_at = ?, updated_at = ? WHERE id = ?`,
		status, pubStr, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating content status: %w", err)
	}
	return requireAffected(res)
}

// DeleteContent permanently deletes a content row (cascading revisions and term links).
func (s *SQLStore) DeleteContent(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM contents WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting content: %w", err)
	}
	return requireAffected(res)
}

// PublishDueScheduledContents transitions all scheduled items whose published_at <= now to published.
func (s *SQLStore) PublishDueScheduledContents(ctx context.Context, now time.Time) (int, error) {
	nowStr := FormatTimeUTC(now)
	res, err := s.db.ExecContext(ctx, `
		UPDATE contents
		SET status = 'published', updated_at = ?
		WHERE status = 'scheduled' AND published_at != '' AND published_at <= ?`,
		nowStr, nowStr)
	if err != nil {
		return 0, fmt.Errorf("publishing scheduled contents: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting published scheduled contents: %w", err)
	}
	return int(n), nil
}

// ListPublishedContents returns published content items ordered by published_at DESC.
func (s *SQLStore) ListPublishedContents(ctx context.Context, contentType string, limit int) ([]Content, error) {
	if limit <= 0 || limit > 5000 {
		limit = 500
	}
	var (
		query string
		args  []any
	)
	if contentType != "" {
		query = `
			SELECT id, type, slug, title, excerpt, status, author_id, editor_mode,
			       layout_json, html_cache, seo_json, featured_media_id, published_at,
			       created_at, updated_at
			FROM contents
			WHERE status = 'published' AND type = ?
			ORDER BY published_at DESC, updated_at DESC
			LIMIT ?`
		args = []any{contentType, limit}
	} else {
		query = `
			SELECT id, type, slug, title, excerpt, status, author_id, editor_mode,
			       layout_json, html_cache, seo_json, featured_media_id, published_at,
			       created_at, updated_at
			FROM contents
			WHERE status = 'published'
			ORDER BY published_at DESC, updated_at DESC
			LIMIT ?`
		args = []any{limit}
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing published contents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning published content: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating published contents: %w", err)
	}
	return out, nil
}

// ListContentTermIDs returns all term IDs associated with contentID.
func (s *SQLStore) ListContentTermIDs(ctx context.Context, contentID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT term_id FROM content_terms WHERE content_id = ?`, contentID)
	if err != nil {
		return nil, fmt.Errorf("listing content terms: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning content term id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating content term ids: %w", err)
	}
	return ids, nil
}

// ListContentTermIDsBatch returns a map of contentID -> termIDs for the provided content IDs.
func (s *SQLStore) ListContentTermIDsBatch(ctx context.Context, contentIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(contentIDs))
	if len(contentIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(contentIDs))
	args := make([]any, len(contentIDs))
	for i, id := range contentIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	// #nosec G202 -- placeholders are fixed '?' markers only; all values are bound via args.
	query := "SELECT content_id, term_id FROM content_terms WHERE content_id IN (" + strings.Join(placeholders, ",") + ")"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing batch content terms: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var cid, tid string
		if err := rows.Scan(&cid, &tid); err != nil {
			return nil, fmt.Errorf("scanning batch content term: %w", err)
		}
		out[cid] = append(out[cid], tid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating batch content terms: %w", err)
	}
	return out, nil
}

func replaceContentTermsTx(ctx context.Context, tx *sql.Tx, d *DB, contentID string, termIDs []string) error {
	if _, err := tx.ExecContext(ctx, d.Rebind(`DELETE FROM content_terms WHERE content_id = ?`), contentID); err != nil {
		return fmt.Errorf("clearing content terms: %w", err)
	}
	if len(termIDs) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(termIDs))
	insertSQL := d.Rebind(`INSERT INTO content_terms (content_id, term_id) VALUES (?, ?)`)
	for _, tid := range termIDs {
		tid = strings.TrimSpace(tid)
		if tid == "" || seen[tid] {
			continue
		}
		seen[tid] = true
		if _, err := tx.ExecContext(ctx, insertSQL, contentID, tid); err != nil {
			return fmt.Errorf("linking content term %s: %w", tid, err)
		}
	}
	return nil
}

// CreateContentRevision inserts a content revision snapshot.
func (s *SQLStore) CreateContentRevision(ctx context.Context, rev ContentRevision) error {
	if rev.LayoutJSON == "" {
		rev.LayoutJSON = "{}"
	}
	if rev.SEOJSON == "" {
		rev.SEOJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO content_revisions (id, content_id, author_id, title, excerpt, layout_json, seo_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rev.ID, rev.ContentID, rev.AuthorID, rev.Title, rev.Excerpt, rev.LayoutJSON, rev.SEOJSON, FormatTimeUTC(rev.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating content revision: %w", err)
	}
	return nil
}

// ListContentRevisions returns recent revisions for a content item newest-first.
func (s *SQLStore) ListContentRevisions(ctx context.Context, contentID string, limit int) ([]ContentRevision, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, content_id, author_id, title, excerpt, layout_json, seo_json, created_at
		FROM content_revisions
		WHERE content_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, contentID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing content revisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ContentRevision
	for rows.Next() {
		rev, err := scanRevision(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning content revision: %w", err)
		}
		out = append(out, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating content revisions: %w", err)
	}
	return out, nil
}

// GetContentRevision fetches a single revision by ID.
func (s *SQLStore) GetContentRevision(ctx context.Context, id string) (ContentRevision, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, content_id, author_id, title, excerpt, layout_json, seo_json, created_at
		FROM content_revisions WHERE id = ?`, id)
	rev, err := scanRevision(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ContentRevision{}, ErrNotFound
	}
	if err != nil {
		return ContentRevision{}, fmt.Errorf("getting content revision: %w", err)
	}
	return rev, nil
}

// CreateTerm inserts a taxonomy term (category or tag).
func (s *SQLStore) CreateTerm(ctx context.Context, t Term) error {
	_, err := s.execContext(ctx, `
		INSERT INTO terms (id, taxonomy, slug, name, parent_id, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Taxonomy, t.Slug, t.Name, t.ParentID, t.Description,
		FormatTimeUTC(t.CreatedAt), FormatTimeUTC(t.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating term: %w", ErrConflict)
		}
		return fmt.Errorf("creating term: %w", err)
	}
	return nil
}

// GetTermByID fetches a term by ID.
func (s *SQLStore) GetTermByID(ctx context.Context, id string) (Term, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, taxonomy, slug, name, parent_id, description, created_at, updated_at
		FROM terms WHERE id = ?`, id)
	t, err := scanTerm(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Term{}, ErrNotFound
	}
	if err != nil {
		return Term{}, fmt.Errorf("getting term: %w", err)
	}
	return t, nil
}

// ListTerms lists all terms, optionally filtered by taxonomy.
func (s *SQLStore) ListTerms(ctx context.Context, taxonomy string) ([]Term, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if taxonomy != "" {
		rows, err = s.queryContext(ctx, `
			SELECT id, taxonomy, slug, name, parent_id, description, created_at, updated_at
			FROM terms WHERE taxonomy = ? ORDER BY name ASC`, taxonomy)
	} else {
		rows, err = s.queryContext(ctx, `
			SELECT id, taxonomy, slug, name, parent_id, description, created_at, updated_at
			FROM terms ORDER BY taxonomy ASC, name ASC`)
	}
	if err != nil {
		return nil, fmt.Errorf("listing terms: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Term
	for rows.Next() {
		t, err := scanTerm(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning term: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating terms: %w", err)
	}
	return out, nil
}

// UpdateTerm updates a term's name, slug, parent_id, and description.
func (s *SQLStore) UpdateTerm(ctx context.Context, t Term) error {
	res, err := s.execContext(ctx, `
		UPDATE terms SET slug = ?, name = ?, parent_id = ?, description = ?, updated_at = ?
		WHERE id = ?`,
		t.Slug, t.Name, t.ParentID, t.Description, FormatTimeUTC(t.UpdatedAt), t.ID)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("updating term: %w", ErrConflict)
		}
		return fmt.Errorf("updating term: %w", err)
	}
	return requireAffected(res)
}

// DeleteTerm deletes a term by ID and detaches any children pointing to it.
func (s *SQLStore) DeleteTerm(ctx context.Context, id string) error {
	tx, err := s.db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning delete term tx: %w", err)
	}
	if _, err := tx.ExecContext(ctx, s.db.Rebind(`UPDATE terms SET parent_id = '' WHERE parent_id = ?`), id); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("detaching child terms: %w", err)
	}
	res, err := tx.ExecContext(ctx, s.db.Rebind(`DELETE FROM terms WHERE id = ?`), id)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("deleting term: %w", err)
	}
	if err := requireAffected(res); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing delete term tx: %w", err)
	}
	return nil
}

// UpsertMenu inserts or updates a menu by location.
func (s *SQLStore) UpsertMenu(ctx context.Context, m Menu) error {
	if m.ItemsJSON == "" {
		m.ItemsJSON = "[]"
	}
	_, err := s.execContext(ctx, `
		INSERT INTO menus (id, location, name, items_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(location) DO UPDATE SET
			name = excluded.name,
			items_json = excluded.items_json,
			updated_at = excluded.updated_at`,
		m.ID, m.Location, m.Name, m.ItemsJSON, FormatTimeUTC(m.CreatedAt), FormatTimeUTC(m.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("upserting menu: %w", err)
	}
	return nil
}

// GetMenuByLocation fetches a menu by its location key.
func (s *SQLStore) GetMenuByLocation(ctx context.Context, location string) (Menu, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, location, name, items_json, created_at, updated_at
		FROM menus WHERE location = ?`, location)
	m, err := scanMenu(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Menu{}, ErrNotFound
	}
	if err != nil {
		return Menu{}, fmt.Errorf("getting menu by location: %w", err)
	}
	return m, nil
}

// GetMenuByID fetches a menu by ID.
func (s *SQLStore) GetMenuByID(ctx context.Context, id string) (Menu, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, location, name, items_json, created_at, updated_at
		FROM menus WHERE id = ?`, id)
	m, err := scanMenu(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Menu{}, ErrNotFound
	}
	if err != nil {
		return Menu{}, fmt.Errorf("getting menu by id: %w", err)
	}
	return m, nil
}

// ListMenus returns all menus ordered by location.
func (s *SQLStore) ListMenus(ctx context.Context) ([]Menu, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, location, name, items_json, created_at, updated_at
		FROM menus ORDER BY location ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing menus: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Menu
	for rows.Next() {
		m, err := scanMenu(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning menu: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating menus: %w", err)
	}
	return out, nil
}

// DeleteMenu deletes a menu by ID.
func (s *SQLStore) DeleteMenu(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM menus WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting menu: %w", err)
	}
	return requireAffected(res)
}

// CreateMedia inserts a media metadata row.
func (s *SQLStore) CreateMedia(ctx context.Context, m Media) error {
	if m.VariantsJSON == "" {
		m.VariantsJSON = "{}"
	}
	if m.StorageDriver == "" {
		m.StorageDriver = "local"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO media (
			id, filename, storage_key, storage_driver, mime_type, size_bytes,
			width, height, alt_text, variants_json, uploader_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.Filename, m.StorageKey, m.StorageDriver, m.MimeType, m.SizeBytes,
		m.Width, m.Height, m.AltText, m.VariantsJSON, m.UploaderID,
		FormatTimeUTC(m.CreatedAt), FormatTimeUTC(m.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating media: %w", ErrConflict)
		}
		return fmt.Errorf("creating media: %w", err)
	}
	return nil
}

// GetMediaByID fetches a media item by ID.
func (s *SQLStore) GetMediaByID(ctx context.Context, id string) (Media, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, filename, storage_key, storage_driver, mime_type, size_bytes,
		       width, height, alt_text, variants_json, uploader_id, created_at, updated_at
		FROM media WHERE id = ?`, id)
	m, err := scanMedia(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, fmt.Errorf("getting media by id: %w", err)
	}
	return m, nil
}

// GetMediaByStorageKey fetches a media item by its storage key.
func (s *SQLStore) GetMediaByStorageKey(ctx context.Context, key string) (Media, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, filename, storage_key, storage_driver, mime_type, size_bytes,
		       width, height, alt_text, variants_json, uploader_id, created_at, updated_at
		FROM media WHERE storage_key = ?`, key)
	m, err := scanMedia(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, fmt.Errorf("getting media by storage key: %w", err)
	}
	return m, nil
}

// ListMedia returns filtered media rows and total count.
func (s *SQLStore) ListMedia(ctx context.Context, filter MediaFilter) ([]Media, int, error) {
	var (
		where []string
		args  []any
	)
	if filter.MimePrefix != "" {
		where = append(where, "LOWER(mime_type) LIKE ?")
		args = append(args, strings.ToLower(filter.MimePrefix)+"%")
	}
	if filter.UploaderID != "" {
		where = append(where, "uploader_id = ?")
		args = append(args, filter.UploaderID)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		where = append(where, "(LOWER(filename) LIKE ? OR LOWER(alt_text) LIKE ?)")
		args = append(args, pattern, pattern)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media"+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting media: %w", err)
	}

	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	listArgs := append(append([]any(nil), args...), limit, offset)
	query := `
		SELECT id, filename, storage_key, storage_driver, mime_type, size_bytes,
		       width, height, alt_text, variants_json, uploader_id, created_at, updated_at
		FROM media` + whereClause + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`

	rows, err := s.db.QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing media: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning media: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating media: %w", err)
	}
	return out, total, nil
}

// UpdateMediaMeta updates a media item's alt_text.
func (s *SQLStore) UpdateMediaMeta(ctx context.Context, id, altText string, updatedAt time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE media SET alt_text = ?, updated_at = ? WHERE id = ?`,
		altText, FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("updating media metadata: %w", err)
	}
	return requireAffected(res)
}

// DeleteMedia deletes a media metadata row.
func (s *SQLStore) DeleteMedia(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting media: %w", err)
	}
	return requireAffected(res)
}

// CreateRedirect inserts a redirect rule.
func (s *SQLStore) CreateRedirect(ctx context.Context, r Redirect) error {
	if r.StatusCode == 0 {
		r.StatusCode = 301
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO redirects (id, source_path, target_url, status_code, hit_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.SourcePath, r.TargetURL, r.StatusCode, r.HitCount,
		FormatTimeUTC(r.CreatedAt), FormatTimeUTC(r.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("creating redirect: %w", ErrConflict)
		}
		return fmt.Errorf("creating redirect: %w", err)
	}
	return nil
}

// ListRedirects returns all redirects ordered by creation time.
func (s *SQLStore) ListRedirects(ctx context.Context) ([]Redirect, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, source_path, target_url, status_code, hit_count, created_at, updated_at
		FROM redirects ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("listing redirects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Redirect
	for rows.Next() {
		var r Redirect
		var createdStr, updatedStr string
		if err := rows.Scan(&r.ID, &r.SourcePath, &r.TargetURL, &r.StatusCode, &r.HitCount, &createdStr, &updatedStr); err != nil {
			return nil, fmt.Errorf("scanning redirect: %w", err)
		}
		var err error
		if r.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
			return nil, err
		}
		if r.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating redirects: %w", err)
	}
	return out, nil
}

// DeleteRedirect deletes a redirect rule by ID.
func (s *SQLStore) DeleteRedirect(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM redirects WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting redirect: %w", err)
	}
	return requireAffected(res)
}

func scanContent(r rowScanner) (Content, error) {
	var (
		c          Content
		pubStr     string
		createdStr string
		updatedStr string
	)
	err := r.Scan(
		&c.ID, &c.Type, &c.Slug, &c.Title, &c.Excerpt, &c.Status, &c.AuthorID, &c.EditorMode,
		&c.LayoutJSON, &c.HTMLCache, &c.SEOJSON, &c.FeaturedMediaID, &pubStr,
		&createdStr, &updatedStr,
	)
	if err != nil {
		return Content{}, err
	}
	if pubStr != "" {
		t, err := ParseTimeUTC(pubStr)
		if err != nil {
			return Content{}, err
		}
		c.PublishedAt = &t
	}
	if c.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Content{}, err
	}
	if c.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Content{}, err
	}
	return c, nil
}

func scanRevision(r rowScanner) (ContentRevision, error) {
	var (
		rev        ContentRevision
		createdStr string
	)
	err := r.Scan(&rev.ID, &rev.ContentID, &rev.AuthorID, &rev.Title, &rev.Excerpt, &rev.LayoutJSON, &rev.SEOJSON, &createdStr)
	if err != nil {
		return ContentRevision{}, err
	}
	if rev.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return ContentRevision{}, err
	}
	return rev, nil
}

func scanTerm(r rowScanner) (Term, error) {
	var (
		t          Term
		createdStr string
		updatedStr string
	)
	err := r.Scan(&t.ID, &t.Taxonomy, &t.Slug, &t.Name, &t.ParentID, &t.Description, &createdStr, &updatedStr)
	if err != nil {
		return Term{}, err
	}
	if t.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Term{}, err
	}
	if t.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Term{}, err
	}
	return t, nil
}

func scanMenu(r rowScanner) (Menu, error) {
	var (
		m          Menu
		createdStr string
		updatedStr string
	)
	err := r.Scan(&m.ID, &m.Location, &m.Name, &m.ItemsJSON, &createdStr, &updatedStr)
	if err != nil {
		return Menu{}, err
	}
	if m.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Menu{}, err
	}
	if m.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Menu{}, err
	}
	return m, nil
}

func scanMedia(r rowScanner) (Media, error) {
	var (
		m          Media
		createdStr string
		updatedStr string
	)
	err := r.Scan(
		&m.ID, &m.Filename, &m.StorageKey, &m.StorageDriver, &m.MimeType, &m.SizeBytes,
		&m.Width, &m.Height, &m.AltText, &m.VariantsJSON, &m.UploaderID, &createdStr, &updatedStr,
	)
	if err != nil {
		return Media{}, err
	}
	if m.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Media{}, err
	}
	if m.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Media{}, err
	}
	return m, nil
}

// ListPublishedPosts returns one page of published posts, newest first.
func (s *SQLStore) ListPublishedPosts(ctx context.Context, limit, offset int) ([]Content, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, type, slug, title, excerpt, status, author_id, editor_mode,
		       layout_json, html_cache, seo_json, featured_media_id, published_at,
		       created_at, updated_at
		FROM contents
		WHERE status = 'published' AND type = 'post'
		ORDER BY published_at DESC, updated_at DESC, id DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("listing published posts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning published post: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating published posts: %w", err)
	}
	return out, nil
}

// FindSharedSlug returns a slug used by both a post and a page, or "" when there is none.
func (s *SQLStore) FindSharedSlug(ctx context.Context) (string, error) {
	var slug string
	err := s.db.QueryRowContext(ctx, `
		SELECT p.slug FROM contents p
		INNER JOIN contents g ON g.slug = p.slug AND g.type = 'page'
		WHERE p.type = 'post'
		ORDER BY p.slug LIMIT 1`).Scan(&slug)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finding slugs shared by posts and pages: %w", err)
	}
	return slug, nil
}
