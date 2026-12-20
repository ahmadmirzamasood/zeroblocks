package content

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

// TermView is the JSON representation of a category or tag.
type TermView struct {
	ID          string    `json:"id"`
	Taxonomy    string    `json:"taxonomy"`
	Slug        string    `json:"slug"`
	Name        string    `json:"name"`
	ParentID    string    `json:"parent_id"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TermInput holds fields for creating or updating a term.
type TermInput struct {
	Taxonomy    string `json:"taxonomy"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	ParentID    string `json:"parent_id"`
	Description string `json:"description"`
}

// ListTerms returns all terms, optionally filtered by taxonomy ("category" or "tag").
func (s *Service) ListTerms(ctx context.Context, actor *auth.Principal, taxonomy string) ([]TermView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return nil, err
	}
	taxonomy = strings.TrimSpace(taxonomy)
	if taxonomy != "" && taxonomy != TaxonomyCategory && taxonomy != TaxonomyTag {
		return nil, fmt.Errorf("invalid taxonomy %q: %w", taxonomy, auth.ErrValidation)
	}
	rows, err := s.store.ListTerms(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	out := make([]TermView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toTermView(r))
	}
	return out, nil
}

// CreateTerm creates a hierarchical category (Editor+) or flat tag (Author+).
func (s *Service) CreateTerm(ctx context.Context, actor *auth.Principal, in TermInput) (TermView, error) {
	taxonomy := strings.TrimSpace(in.Taxonomy)
	if taxonomy != TaxonomyCategory && taxonomy != TaxonomyTag {
		return TermView{}, fmt.Errorf("taxonomy must be 'category' or 'tag': %w", auth.ErrValidation)
	}
	if taxonomy == TaxonomyCategory {
		if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
			return TermView{}, err
		}
	} else {
		if err := auth.RequireMinRole(actor, auth.RoleAuthor); err != nil {
			return TermView{}, err
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return TermView{}, fmt.Errorf("term name is required: %w", auth.ErrValidation)
	}
	slug := Slugify(in.Slug)
	if slug == "" {
		slug = Slugify(name)
	}
	if slug == "" {
		return TermView{}, fmt.Errorf("term slug is invalid: %w", auth.ErrValidation)
	}

	parentID := ""
	if taxonomy == TaxonomyCategory {
		parentID = strings.TrimSpace(in.ParentID)
		if parentID != "" {
			parent, err := s.store.GetTermByID(ctx, parentID)
			if errors.Is(err, db.ErrNotFound) || parent.Taxonomy != TaxonomyCategory {
				return TermView{}, fmt.Errorf("invalid parent category: %w", auth.ErrValidation)
			}
			if err != nil {
				return TermView{}, err
			}
		}
	}

	now := time.Now().UTC()
	row := db.Term{
		ID:          db.NewID(),
		Taxonomy:    taxonomy,
		Slug:        slug,
		Name:        name,
		ParentID:    parentID,
		Description: strings.TrimSpace(in.Description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateTerm(ctx, row); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return TermView{}, auth.ErrConflict
		}
		return TermView{}, err
	}
	return toTermView(row), nil
}

// UpdateTerm modifies a category or tag (Editor+ only).
func (s *Service) UpdateTerm(ctx context.Context, actor *auth.Principal, id string, in TermInput) (TermView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return TermView{}, err
	}
	existing, err := s.store.GetTermByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return TermView{}, auth.ErrNotFound
	}
	if err != nil {
		return TermView{}, err
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return TermView{}, fmt.Errorf("term name is required: %w", auth.ErrValidation)
	}
	slug := Slugify(in.Slug)
	if slug == "" {
		slug = Slugify(name)
	}
	if slug == "" {
		return TermView{}, fmt.Errorf("term slug is invalid: %w", auth.ErrValidation)
	}

	parentID := ""
	if existing.Taxonomy == TaxonomyCategory {
		parentID = strings.TrimSpace(in.ParentID)
		if parentID == id {
			return TermView{}, fmt.Errorf("a category cannot be its own parent: %w", auth.ErrValidation)
		}
		if parentID != "" {
			if err := s.validateCategoryParent(ctx, id, parentID); err != nil {
				return TermView{}, err
			}
		}
	}

	existing.Name = name
	existing.Slug = slug
	existing.ParentID = parentID
	existing.Description = strings.TrimSpace(in.Description)
	existing.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateTerm(ctx, existing); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return TermView{}, auth.ErrConflict
		}
		if errors.Is(err, db.ErrNotFound) {
			return TermView{}, auth.ErrNotFound
		}
		return TermView{}, err
	}
	return toTermView(existing), nil
}

// DeleteTerm deletes a category or tag (Editor+ only).
func (s *Service) DeleteTerm(ctx context.Context, actor *auth.Principal, id string) error {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return err
	}
	if err := s.store.DeleteTerm(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	return nil
}

func (s *Service) validateCategoryParent(ctx context.Context, termID, parentID string) error {
	visited := map[string]bool{termID: true}
	cur := parentID
	for cur != "" {
		if visited[cur] {
			return fmt.Errorf("circular category hierarchy detected: %w", auth.ErrValidation)
		}
		visited[cur] = true
		p, err := s.store.GetTermByID(ctx, cur)
		if errors.Is(err, db.ErrNotFound) || p.Taxonomy != TaxonomyCategory {
			return fmt.Errorf("invalid parent category: %w", auth.ErrValidation)
		}
		if err != nil {
			return err
		}
		cur = p.ParentID
	}
	return nil
}

func toTermView(t db.Term) TermView {
	return TermView{
		ID:          t.ID,
		Taxonomy:    t.Taxonomy,
		Slug:        t.Slug,
		Name:        t.Name,
		ParentID:    t.ParentID,
		Description: t.Description,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}
