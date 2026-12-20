package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Comment represents a row in the comments table.
type Comment struct {
	ID          string
	ContentID   string
	ParentID    string
	AuthorName  string
	AuthorEmail string
	AuthorURL   string
	Body        string
	Status      string
	CreatedAt   time.Time
}

func (s *SQLStore) execContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if s.tx != nil {
		return s.tx.ExecContext(ctx, s.db.Rebind(query), args...)
	}
	return s.db.ExecContext(ctx, query, args...)
}

func (s *SQLStore) queryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if s.tx != nil {
		return s.tx.QueryContext(ctx, s.db.Rebind(query), args...)
	}
	return s.db.QueryContext(ctx, query, args...)
}

func (s *SQLStore) queryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if s.tx != nil {
		return s.tx.QueryRowContext(ctx, s.db.Rebind(query), args...)
	}
	return s.db.QueryRowContext(ctx, query, args...)
}

// WithTx executes fn inside a single SQL transaction, rolling back automatically on error.
func (s *SQLStore) WithTx(ctx context.Context, fn func(txStore Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	tx, err := s.db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	txStore := &SQLStore{db: s.db, tx: tx}
	if err := fn(txStore); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}
	return nil
}

// CreateComment inserts a comment row.
func (s *SQLStore) CreateComment(ctx context.Context, c Comment) error {
	if c.Status == "" {
		c.Status = "approved"
	}
	_, err := s.execContext(ctx, `
		INSERT INTO comments (
			id, content_id, parent_id, author_name, author_email, author_url,
			body, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ContentID, c.ParentID, c.AuthorName, c.AuthorEmail, c.AuthorURL,
		c.Body, c.Status, FormatTimeUTC(c.CreatedAt),
	)
	if err != nil {
		return fmt.Errorf("creating comment: %w", err)
	}
	return nil
}

// ListCommentsByContent returns all comments for a content item ordered chronologically.
func (s *SQLStore) ListCommentsByContent(ctx context.Context, contentID string) ([]Comment, error) {
	rows, err := s.queryContext(ctx, `
		SELECT id, content_id, parent_id, author_name, author_email, author_url,
		       body, status, created_at
		FROM comments
		WHERE content_id = ?
		ORDER BY created_at ASC, id ASC`, contentID)
	if err != nil {
		return nil, fmt.Errorf("listing comments: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Comment
	for rows.Next() {
		var c Comment
		var createdStr string
		if err := rows.Scan(
			&c.ID, &c.ContentID, &c.ParentID, &c.AuthorName, &c.AuthorEmail, &c.AuthorURL,
			&c.Body, &c.Status, &createdStr,
		); err != nil {
			return nil, fmt.Errorf("scanning comment: %w", err)
		}
		t, err := ParseTimeUTC(createdStr)
		if err != nil {
			return nil, err
		}
		c.CreatedAt = t
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating comments: %w", err)
	}
	return out, nil
}

// UpsertRedirect inserts or updates a redirect rule keyed by source_path.
func (s *SQLStore) UpsertRedirect(ctx context.Context, r Redirect) error {
	if r.StatusCode == 0 {
		r.StatusCode = 301
	}
	_, err := s.execContext(ctx, `
		INSERT INTO redirects (id, source_path, target_url, status_code, hit_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_path) DO UPDATE SET
			target_url = excluded.target_url,
			status_code = excluded.status_code,
			updated_at = excluded.updated_at`,
		r.ID, r.SourcePath, r.TargetURL, r.StatusCode, r.HitCount,
		FormatTimeUTC(r.CreatedAt), FormatTimeUTC(r.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("upserting redirect: %w", err)
	}
	return nil
}

// GetRedirectBySourcePath fetches a redirect rule by normalized source path.
func (s *SQLStore) GetRedirectBySourcePath(ctx context.Context, sourcePath string) (Redirect, error) {
	row := s.queryRowContext(ctx, `
		SELECT id, source_path, target_url, status_code, hit_count, created_at, updated_at
		FROM redirects WHERE source_path = ?`, sourcePath)
	var r Redirect
	var createdStr, updatedStr string
	err := row.Scan(&r.ID, &r.SourcePath, &r.TargetURL, &r.StatusCode, &r.HitCount, &createdStr, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return Redirect{}, ErrNotFound
	}
	if err != nil {
		return Redirect{}, fmt.Errorf("getting redirect by source path: %w", err)
	}
	if r.CreatedAt, err = ParseTimeUTC(createdStr); err != nil {
		return Redirect{}, err
	}
	if r.UpdatedAt, err = ParseTimeUTC(updatedStr); err != nil {
		return Redirect{}, err
	}
	return r, nil
}

// IncrementRedirectHit increments hit_count for a redirect rule.
func (s *SQLStore) IncrementRedirectHit(ctx context.Context, id string, updatedAt time.Time) error {
	_, err := s.execContext(ctx, `
		UPDATE redirects SET hit_count = hit_count + 1, updated_at = ? WHERE id = ?`,
		FormatTimeUTC(updatedAt), id)
	if err != nil {
		return fmt.Errorf("incrementing redirect hit: %w", err)
	}
	return nil
}
