package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

const maxMenuDepth = 5

// MenuItem represents a node in a nested navigation menu tree.
type MenuItem struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	URL       string     `json:"url"`
	Target    string     `json:"target,omitempty"`
	ContentID string     `json:"content_id,omitempty"`
	Children  []MenuItem `json:"children,omitempty"`
}

// MenuView is the API representation of a navigation menu.
type MenuView struct {
	ID        string     `json:"id"`
	Location  string     `json:"location"`
	Name      string     `json:"name"`
	Items     []MenuItem `json:"items"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// UpsertMenuInput holds parameters for creating or updating a menu by location.
type UpsertMenuInput struct {
	Location string     `json:"location"`
	Name     string     `json:"name"`
	Items    []MenuItem `json:"items"`
}

// ListMenus returns all configured navigation menus.
func (s *Service) ListMenus(ctx context.Context, actor *auth.Principal) ([]MenuView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return nil, err
	}
	rows, err := s.store.ListMenus(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MenuView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toMenuView(r))
	}
	return out, nil
}

// UpsertMenu creates or updates a nested menu at a location (Editor+ only).
func (s *Service) UpsertMenu(ctx context.Context, actor *auth.Principal, in UpsertMenuInput) (MenuView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return MenuView{}, err
	}

	location := Slugify(in.Location)
	if location == "" {
		return MenuView{}, fmt.Errorf("menu location is required: %w", auth.ErrValidation)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = location
	}

	sanitizedItems, err := validateMenuItems(in.Items, 1)
	if err != nil {
		return MenuView{}, err
	}
	itemsBytes, err := json.Marshal(sanitizedItems)
	if err != nil {
		return MenuView{}, fmt.Errorf("encoding menu items: %w", auth.ErrValidation)
	}

	now := time.Now().UTC()
	id := db.NewID()
	createdAt := now
	if existing, err := s.store.GetMenuByLocation(ctx, location); err == nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	}

	row := db.Menu{
		ID:        id,
		Location:  location,
		Name:      name,
		ItemsJSON: string(itemsBytes),
		CreatedAt: createdAt,
		UpdatedAt: now,
	}
	if err := s.store.UpsertMenu(ctx, row); err != nil {
		return MenuView{}, err
	}
	return toMenuView(row), nil
}

// DeleteMenu deletes a menu by ID (Editor+ only).
func (s *Service) DeleteMenu(ctx context.Context, actor *auth.Principal, id string) error {
	if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
		return err
	}
	if err := s.store.DeleteMenu(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	return nil
}

func validateMenuItems(items []MenuItem, depth int) ([]MenuItem, error) {
	if depth > maxMenuDepth {
		return nil, fmt.Errorf("menu nesting exceeds maximum depth of %d: %w", maxMenuDepth, auth.ErrValidation)
	}
	out := make([]MenuItem, 0, len(items))
	for _, it := range items {
		label := strings.TrimSpace(it.Label)
		if label == "" {
			return nil, fmt.Errorf("menu item label is required: %w", auth.ErrValidation)
		}
		u := strings.TrimSpace(it.URL)
		lowerU := strings.ToLower(u)
		if strings.HasPrefix(lowerU, "javascript:") || strings.HasPrefix(lowerU, "vbscript:") || strings.HasPrefix(lowerU, "data:") {
			return nil, fmt.Errorf("unsafe menu item URL scheme: %w", auth.ErrValidation)
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			id = db.NewID()
		}
		target := ""
		if it.Target == "_blank" {
			target = "_blank"
		}
		children, err := validateMenuItems(it.Children, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, MenuItem{
			ID:        id,
			Label:     label,
			URL:       u,
			Target:    target,
			ContentID: strings.TrimSpace(it.ContentID),
			Children:  children,
		})
	}
	return out, nil
}

func toMenuView(m db.Menu) MenuView {
	items := []MenuItem{}
	if m.ItemsJSON != "" {
		_ = json.Unmarshal([]byte(m.ItemsJSON), &items)
	}
	return MenuView{
		ID:        m.ID,
		Location:  m.Location,
		Name:      m.Name,
		Items:     items,
		CreatedAt: m.CreatedAt,
		UpdatedAt: m.UpdatedAt,
	}
}
