package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Template represents a row in the templates table for a global theme slot.
type Template struct {
	ID         string
	ThemeSlug  string
	Slot       string
	Name       string
	LayoutJSON string
	RulesJSON  string
	IsActive   bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// UpsertTemplate inserts or updates a global template for a (theme_slug, slot) pair.
func (s *SQLStore) UpsertTemplate(ctx context.Context, t Template) error {
	if t.LayoutJSON == "" {
		t.LayoutJSON = "{}"
	}
	if t.RulesJSON == "" {
		t.RulesJSON = "{}"
	}
	active := 0
	if t.IsActive {
		active = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO templates (id, theme_slug, slot, name, layout_json, rules_json, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(theme_slug, slot) DO UPDATE SET
			name = excluded.name,
			layout_json = excluded.layout_json,
			rules_json = excluded.rules_json,
			is_active = excluded.is_active,
			updated_at = excluded.updated_at`,
		t.ID, t.ThemeSlug, t.Slot, t.Name, t.LayoutJSON, t.RulesJSON, active,
		FormatTimeUTC(t.CreatedAt), FormatTimeUTC(t.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("upserting template %s/%s: %w", t.ThemeSlug, t.Slot, err)
	}
	return nil
}

// GetTemplateBySlot fetches a template by theme slug and slot name.
func (s *SQLStore) GetTemplateBySlot(ctx context.Context, themeSlug, slot string) (Template, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, theme_slug, slot, name, layout_json, rules_json, is_active, created_at, updated_at
		FROM templates WHERE theme_slug = ? AND slot = ?`, themeSlug, slot)
	tpl, err := scanTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, ErrNotFound
	}
	if err != nil {
		return Template{}, fmt.Errorf("getting template %s/%s: %w", themeSlug, slot, err)
	}
	return tpl, nil
}

// GetTemplateByID fetches a template by primary key.
func (s *SQLStore) GetTemplateByID(ctx context.Context, id string) (Template, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, theme_slug, slot, name, layout_json, rules_json, is_active, created_at, updated_at
		FROM templates WHERE id = ?`, id)
	tpl, err := scanTemplate(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, ErrNotFound
	}
	if err != nil {
		return Template{}, fmt.Errorf("getting template by id: %w", err)
	}
	return tpl, nil
}

// ListTemplates returns all saved templates for a theme ordered by slot.
func (s *SQLStore) ListTemplates(ctx context.Context, themeSlug string) ([]Template, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, theme_slug, slot, name, layout_json, rules_json, is_active, created_at, updated_at
		FROM templates WHERE theme_slug = ? ORDER BY slot ASC`, themeSlug)
	if err != nil {
		return nil, fmt.Errorf("listing templates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Template
	for rows.Next() {
		tpl, err := scanTemplate(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning template: %w", err)
		}
		out = append(out, tpl)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating templates: %w", err)
	}
	return out, nil
}

// DeleteTemplate removes a template by ID.
func (s *SQLStore) DeleteTemplate(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM templates WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting template: %w", err)
	}
	return requireAffected(res)
}

// DeleteTemplateBySlot removes a saved template override for a (theme_slug, slot) pair.
func (s *SQLStore) DeleteTemplateBySlot(ctx context.Context, themeSlug, slot string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM templates WHERE theme_slug = ? AND slot = ?`, themeSlug, slot)
	if err != nil {
		return fmt.Errorf("deleting template %s/%s: %w", themeSlug, slot, err)
	}
	return nil
}

// UpdateContentHTMLCache stores rendered HTML for a content item.
func (s *SQLStore) UpdateContentHTMLCache(ctx context.Context, id, htmlCache string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE contents SET html_cache = ? WHERE id = ?`, htmlCache, id)
	if err != nil {
		return fmt.Errorf("updating content html_cache: %w", err)
	}
	return nil
}

// ClearAllContentHTMLCache invalidates stored html_cache across all content items.
func (s *SQLStore) ClearAllContentHTMLCache(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE contents SET html_cache = '' WHERE html_cache != ''`)
	if err != nil {
		return fmt.Errorf("clearing content html_cache: %w", err)
	}
	return nil
}

// ListPublishedContentsByTermSlug returns published posts associated with a taxonomy term slug.
func (s *SQLStore) ListPublishedContentsByTermSlug(ctx context.Context, taxonomy, termSlug string, limit, offset int) ([]Content, Term, error) {
	if limit <= 0 {
		limit = 50
	}
	termRow := s.db.QueryRowContext(ctx, `
		SELECT id, taxonomy, slug, name, parent_id, description, created_at, updated_at
		FROM terms WHERE taxonomy = ? AND slug = ?`, taxonomy, termSlug)
	term, err := scanTerm(termRow)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, Term{}, ErrNotFound
	}
	if err != nil {
		return nil, Term{}, fmt.Errorf("getting term %s/%s: %w", taxonomy, termSlug, err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.type, c.slug, c.title, c.excerpt, c.status, c.author_id, c.editor_mode,
		       c.layout_json, c.html_cache, c.seo_json, c.featured_media_id, c.published_at,
		       c.created_at, c.updated_at
		FROM contents c
		INNER JOIN content_terms ct ON ct.content_id = c.id
		WHERE ct.term_id = ? AND c.status = 'published'
		ORDER BY c.published_at DESC, c.created_at DESC, c.id DESC
		LIMIT ? OFFSET ?`, term.ID, limit, offset)
	if err != nil {
		return nil, Term{}, fmt.Errorf("listing published contents by term: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Content
	for rows.Next() {
		c, err := scanContent(rows)
		if err != nil {
			return nil, Term{}, fmt.Errorf("scanning content: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, Term{}, fmt.Errorf("iterating contents by term: %w", err)
	}
	return out, term, nil
}

func scanTemplate(r rowScanner) (Template, error) {
	var (
		t          Template
		isActive   int
		createdStr string
		updatedStr string
	)
	if err := r.Scan(
		&t.ID, &t.ThemeSlug, &t.Slot, &t.Name, &t.LayoutJSON, &t.RulesJSON,
		&isActive, &createdStr, &updatedStr,
	); err != nil {
		return Template{}, err
	}
	t.IsActive = isActive != 0
	var err error
	if t.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Template{}, err
	}
	if t.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Template{}, err
	}
	return t, nil
}
