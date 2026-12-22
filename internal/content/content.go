package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
)

const (
	// TypePost identifies blog posts.
	TypePost = "post"
	// TypePage identifies static pages.
	TypePage = "page"

	// StatusDraft is an unpublished work-in-progress item.
	StatusDraft = "draft"
	// StatusPending is submitted for editorial review.
	StatusPending = "pending"
	// StatusScheduled is queued for automatic publishing at published_at.
	StatusScheduled = "scheduled"
	// StatusPublished is live on the public site.
	StatusPublished = "published"
	// StatusTrash is soft-deleted and hidden from default lists.
	StatusTrash = "trash"

	// EditorDocument uses the Tiptap canonical JSON document editor.
	EditorDocument = "document"
	// EditorVisual uses the Craft.js visual layout editor.
	EditorVisual = "visual"

	// TaxonomyCategory identifies hierarchical categories.
	TaxonomyCategory = "category"
	// TaxonomyTag identifies flat tags.
	TaxonomyTag = "tag"
)

// SEOConfig holds per-content SEO metadata stored in seo_json.
type SEOConfig struct {
	Title        string `json:"title"`
	Description  string `json:"description"`
	CanonicalURL string `json:"canonical_url"`
	OGImageID    string `json:"og_image_id"`
	NoIndex      bool   `json:"no_index"`
}

// View is the API representation of a post or page.
type View struct {
	ID              string          `json:"id"`
	Type            string          `json:"type"`
	Slug            string          `json:"slug"`
	Path            string          `json:"path"`
	Title           string          `json:"title"`
	Excerpt         string          `json:"excerpt"`
	Status          string          `json:"status"`
	AuthorID        string          `json:"author_id"`
	EditorMode      string          `json:"editor_mode"`
	Layout          json.RawMessage `json:"layout"`
	SEO             SEOConfig       `json:"seo"`
	FeaturedMediaID string          `json:"featured_media_id"`
	TermIDs         []string        `json:"term_ids"`
	PublishedAt     *time.Time      `json:"published_at,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// RevisionView is the API representation of a content revision snapshot.
type RevisionView struct {
	ID        string          `json:"id"`
	ContentID string          `json:"content_id"`
	AuthorID  string          `json:"author_id"`
	Title     string          `json:"title"`
	Excerpt   string          `json:"excerpt"`
	Layout    json.RawMessage `json:"layout"`
	SEO       SEOConfig       `json:"seo"`
	CreatedAt time.Time       `json:"created_at"`
}

// CreateInput holds parameters for creating a post or page.
type CreateInput struct {
	Type            string          `json:"type"`
	Slug            string          `json:"slug"`
	Title           string          `json:"title"`
	Excerpt         string          `json:"excerpt"`
	Status          string          `json:"status"`
	EditorMode      string          `json:"editor_mode"`
	Layout          json.RawMessage `json:"layout"`
	SEO             SEOConfig       `json:"seo"`
	FeaturedMediaID string          `json:"featured_media_id"`
	TermIDs         []string        `json:"term_ids"`
	PublishedAt     *time.Time      `json:"published_at"`
}

// UpdateInput holds parameters for updating an existing post or page.
type UpdateInput struct {
	Slug            *string         `json:"slug"`
	Title           *string         `json:"title"`
	Excerpt         *string         `json:"excerpt"`
	Status          *string         `json:"status"`
	EditorMode      *string         `json:"editor_mode"`
	Layout          json.RawMessage `json:"layout"`
	SEO             *SEOConfig      `json:"seo"`
	FeaturedMediaID *string         `json:"featured_media_id"`
	TermIDs         []string        `json:"term_ids"`
	PublishedAt     *time.Time      `json:"published_at"`
	SkipRevision    bool            `json:"skip_revision"`
}

// BulkActionInput describes a bulk action on multiple content IDs.
type BulkActionInput struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"` // publish, draft, pending, trash, delete
}

// ServiceOptions configures the content Service.
type ServiceOptions struct {
	Store    db.Store
	OnChange func()
}

// Service manages posts, pages, revisions, taxonomies, menus, and scheduled publishing.
type Service struct {
	store    db.Store
	onChange func()
}

// NewService creates a content Service backed by store.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("content service requires a non-nil db.Store")
	}
	return &Service{
		store:    opts.Store,
		onChange: opts.OnChange,
	}, nil
}

func (s *Service) notifyChange() {
	if s.onChange != nil {
		s.onChange()
	}
}

// Create creates a new post or page with slug uniqueness enforcement, RBAC checks, and initial revision.
func (s *Service) Create(ctx context.Context, actor *auth.Principal, in CreateInput, ip string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}

	contentType := strings.TrimSpace(in.Type)
	if contentType == "" {
		contentType = TypePost
	}
	if !isValidContentType(contentType) {
		return View{}, fmt.Errorf("invalid content type %q: %w", contentType, auth.ErrValidation)
	}
	if contentType == TypePage {
		if err := auth.RequireMinRole(actor, auth.RoleEditor); err != nil {
			return View{}, err
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		return View{}, fmt.Errorf("title is required: %w", auth.ErrValidation)
	}

	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = StatusDraft
	}
	if !isValidStatus(status) {
		return View{}, fmt.Errorf("invalid status %q: %w", status, auth.ErrValidation)
	}
	if err := checkStatusPermission(actor, status); err != nil {
		return View{}, err
	}

	editorMode := strings.TrimSpace(in.EditorMode)
	if editorMode == "" {
		editorMode = EditorDocument
	}
	if editorMode != EditorDocument && editorMode != EditorVisual {
		return View{}, fmt.Errorf("invalid editor_mode %q: %w", editorMode, auth.ErrValidation)
	}

	explicitSlug := strings.TrimSpace(in.Slug) != ""
	slug := Slugify(in.Slug)
	if !explicitSlug {
		slug = Slugify(title)
		if slug == "" {
			slug = "untitled"
		}
	}
	if slug == "" {
		return View{}, fmt.Errorf("slug must contain alphanumeric characters: %w", auth.ErrValidation)
	}

	now := time.Now().UTC()
	var publishedAt *time.Time
	switch status {
	case StatusPublished:
		if in.PublishedAt != nil && !in.PublishedAt.IsZero() {
			t := in.PublishedAt.UTC()
			publishedAt = &t
		} else {
			t := now
			publishedAt = &t
		}
	case StatusScheduled:
		if in.PublishedAt == nil || in.PublishedAt.IsZero() {
			return View{}, fmt.Errorf("published_at is required when status is scheduled: %w", auth.ErrValidation)
		}
		t := in.PublishedAt.UTC()
		publishedAt = &t
	default:
		if in.PublishedAt != nil && !in.PublishedAt.IsZero() {
			t := in.PublishedAt.UTC()
			publishedAt = &t
		}
	}

	layoutJSON, err := normalizeCanonicalLayout(in.Layout)
	if err != nil {
		return View{}, err
	}
	seoBytes, err := json.Marshal(in.SEO)
	if err != nil {
		return View{}, fmt.Errorf("encoding seo metadata: %w", auth.ErrValidation)
	}

	// If slug was auto-generated from title, disambiguate collisions automatically.
	// If slug was explicitly specified, preserve strict uniqueness conflict reporting.
	if !explicitSlug {
		resolved, err := s.resolveUniqueSlug(ctx, contentType, slug, "")
		if err != nil {
			return View{}, err
		}
		slug = resolved
	} else if err := s.requireReachableSlug(ctx, contentType, slug); err != nil {
		return View{}, err
	}

	row := db.Content{
		ID:              db.NewID(),
		Type:            contentType,
		Slug:            slug,
		Title:           title,
		Excerpt:         strings.TrimSpace(in.Excerpt),
		Status:          status,
		AuthorID:        actor.User.ID,
		EditorMode:      editorMode,
		LayoutJSON:      layoutJSON,
		SEOJSON:         string(seoBytes),
		FeaturedMediaID: strings.TrimSpace(in.FeaturedMediaID),
		PublishedAt:     publishedAt,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if err := s.store.CreateContent(ctx, row, in.TermIDs); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return View{}, auth.ErrConflict
		}
		return View{}, err
	}

	_ = s.store.CreateContentRevision(ctx, db.ContentRevision{
		ID:         db.NewID(),
		ContentID:  row.ID,
		AuthorID:   actor.User.ID,
		Title:      row.Title,
		Excerpt:    row.Excerpt,
		LayoutJSON: row.LayoutJSON,
		SEOJSON:    row.SEOJSON,
		CreatedAt:  now,
	})

	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "content.created",
		ResourceType: row.Type,
		ResourceID:   row.ID,
		MetaJSON:     fmt.Sprintf(`{"slug":%q,"status":%q}`, row.Slug, row.Status),
		IP:           ip,
		CreatedAt:    now,
	})

	s.notifyChange()
	termIDs, _ := s.store.ListContentTermIDs(ctx, row.ID)
	return s.view(ctx, row, termIDs), nil
}

// GetByID retrieves a single content item by ID (Contributors/Authors see their own or published; Editors+ see all).
func (s *Service) GetByID(ctx context.Context, actor *auth.Principal, id string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}
	row, err := s.store.GetContentByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	if !auth.HasMinRole(actor.User.Role, auth.RoleEditor) && row.AuthorID != actor.User.ID && row.Status != StatusPublished {
		return View{}, auth.ErrForbidden
	}
	termIDs, err := s.store.ListContentTermIDs(ctx, row.ID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, row, termIDs), nil
}

// List returns filtered content items and total count.
func (s *Service) List(ctx context.Context, actor *auth.Principal, filter db.ContentFilter) ([]View, int, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return nil, 0, err
	}
	// Contributors/Authors only see their own items in the admin list unless Editor+.
	if !auth.HasMinRole(actor.User.Role, auth.RoleEditor) {
		filter.AuthorID = actor.User.ID
	}
	rows, total, err := s.store.ListContents(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	termMap, err := s.store.ListContentTermIDsBatch(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	links := permalink.Load(ctx, s.store)
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		v := toView(r, termMap[r.ID])
		v.Path = links.Path(r)
		out = append(out, v)
	}
	return out, total, nil
}

// Update modifies an existing post or page, enforcing RBAC ownership and creating a revision snapshot.
func (s *Service) Update(ctx context.Context, actor *auth.Principal, id string, in UpdateInput, ip string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}
	existing, err := s.store.GetContentByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	if err := checkContentMutationPermission(actor, existing); err != nil {
		return View{}, err
	}

	updated := existing
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			return View{}, fmt.Errorf("title cannot be empty: %w", auth.ErrValidation)
		}
		updated.Title = t
	}
	if in.Slug != nil {
		sl := Slugify(*in.Slug)
		if sl == "" {
			return View{}, fmt.Errorf("slug must contain alphanumeric characters: %w", auth.ErrValidation)
		}
		if sl != existing.Slug {
			if err := s.requireReachableSlug(ctx, existing.Type, sl); err != nil {
				return View{}, err
			}
		}
		updated.Slug = sl
	}
	if in.Excerpt != nil {
		updated.Excerpt = strings.TrimSpace(*in.Excerpt)
	}
	if in.EditorMode != nil {
		em := strings.TrimSpace(*in.EditorMode)
		if em != EditorDocument && em != EditorVisual {
			return View{}, fmt.Errorf("invalid editor_mode %q: %w", em, auth.ErrValidation)
		}
		updated.EditorMode = em
	}
	if in.FeaturedMediaID != nil {
		updated.FeaturedMediaID = strings.TrimSpace(*in.FeaturedMediaID)
	}
	if len(in.Layout) > 0 {
		layoutJSON, err := normalizeCanonicalLayout(in.Layout)
		if err != nil {
			return View{}, err
		}
		updated.LayoutJSON = layoutJSON
	}
	if in.SEO != nil {
		seoBytes, err := json.Marshal(*in.SEO)
		if err != nil {
			return View{}, fmt.Errorf("encoding seo metadata: %w", auth.ErrValidation)
		}
		updated.SEOJSON = string(seoBytes)
	}

	now := time.Now().UTC()
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if !isValidStatus(st) {
			return View{}, fmt.Errorf("invalid status %q: %w", st, auth.ErrValidation)
		}
		if err := checkStatusPermission(actor, st); err != nil {
			return View{}, err
		}
		updated.Status = st
	}
	if in.PublishedAt != nil {
		if in.PublishedAt.IsZero() {
			updated.PublishedAt = nil
		} else {
			t := in.PublishedAt.UTC()
			updated.PublishedAt = &t
		}
	}
	if updated.Status == StatusPublished && updated.PublishedAt == nil {
		t := now
		updated.PublishedAt = &t
	}
	if updated.Status == StatusScheduled && updated.PublishedAt == nil {
		return View{}, fmt.Errorf("published_at is required when status is scheduled: %w", auth.ErrValidation)
	}

	// Clear cached HTML whenever content changes.
	updated.HTMLCache = ""
	updated.UpdatedAt = now

	if err := s.store.UpdateContent(ctx, updated, in.TermIDs); err != nil {
		if errors.Is(err, db.ErrConflict) {
			return View{}, auth.ErrConflict
		}
		if errors.Is(err, db.ErrNotFound) {
			return View{}, auth.ErrNotFound
		}
		return View{}, err
	}

	changedContent := existing.Title != updated.Title ||
		existing.Excerpt != updated.Excerpt ||
		existing.LayoutJSON != updated.LayoutJSON ||
		existing.SEOJSON != updated.SEOJSON

	if !in.SkipRevision && changedContent {
		_ = s.store.CreateContentRevision(ctx, db.ContentRevision{
			ID:         db.NewID(),
			ContentID:  updated.ID,
			AuthorID:   actor.User.ID,
			Title:      updated.Title,
			Excerpt:    updated.Excerpt,
			LayoutJSON: updated.LayoutJSON,
			SEOJSON:    updated.SEOJSON,
			CreatedAt:  now,
		})
	}

	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "content.updated",
		ResourceType: updated.Type,
		ResourceID:   updated.ID,
		MetaJSON:     fmt.Sprintf(`{"slug":%q,"status":%q}`, updated.Slug, updated.Status),
		IP:           ip,
		CreatedAt:    now,
	})

	s.notifyChange()
	termIDs, _ := s.store.ListContentTermIDs(ctx, updated.ID)
	return s.view(ctx, updated, termIDs), nil
}

// Delete permanently removes a content item (owner Author+ or Editor+).
func (s *Service) Delete(ctx context.Context, actor *auth.Principal, id, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return err
	}
	existing, err := s.store.GetContentByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := checkContentMutationPermission(actor, existing); err != nil {
		return err
	}
	if err := s.store.DeleteContent(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "content.deleted",
		ResourceType: existing.Type,
		ResourceID:   id,
		MetaJSON:     fmt.Sprintf(`{"slug":%q}`, existing.Slug),
		IP:           ip,
		CreatedAt:    time.Now().UTC(),
	})
	s.notifyChange()
	return nil
}

// BulkAction applies a status transition or permanent deletion to multiple items with per-item RBAC checks.
func (s *Service) BulkAction(ctx context.Context, actor *auth.Principal, in BulkActionInput, ip string) (int, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return 0, err
	}
	if len(in.IDs) == 0 {
		return 0, fmt.Errorf("at least one id is required: %w", auth.ErrValidation)
	}
	if len(in.IDs) > 100 {
		return 0, fmt.Errorf("bulk action limited to 100 items: %w", auth.ErrValidation)
	}

	action := strings.TrimSpace(in.Action)
	var targetStatus string
	switch action {
	case "publish":
		targetStatus = StatusPublished
	case "draft":
		targetStatus = StatusDraft
	case "pending":
		targetStatus = StatusPending
	case "trash":
		targetStatus = StatusTrash
	case "delete":
		// Permanent delete
	default:
		return 0, fmt.Errorf("unsupported bulk action %q: %w", action, auth.ErrValidation)
	}

	if targetStatus != "" {
		if err := checkStatusPermission(actor, targetStatus); err != nil {
			return 0, err
		}
	}

	// Pre-verify ownership & role across all requested IDs before mutating.
	items := make([]db.Content, 0, len(in.IDs))
	for _, id := range in.IDs {
		row, err := s.store.GetContentByID(ctx, id)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if err := checkContentMutationPermission(actor, row); err != nil {
			return 0, err
		}
		items = append(items, row)
	}

	now := time.Now().UTC()
	affected := 0
	for _, item := range items {
		if action == "delete" {
			if err := s.store.DeleteContent(ctx, item.ID); err != nil {
				return affected, err
			}
			affected++
			continue
		}
		pubAt := item.PublishedAt
		if targetStatus == StatusPublished && pubAt == nil {
			t := now
			pubAt = &t
		}
		if err := s.store.UpdateContentStatus(ctx, item.ID, targetStatus, pubAt, now); err != nil {
			return affected, err
		}
		affected++
	}

	if affected > 0 {
		_ = s.store.CreateAuditLog(ctx, db.AuditLog{
			ID:           db.NewID(),
			ActorID:      actor.User.ID,
			Action:       "content.bulk_" + action,
			ResourceType: "content",
			ResourceID:   fmt.Sprintf("%d_items", affected),
			MetaJSON:     fmt.Sprintf(`{"count":%d}`, affected),
			IP:           ip,
			CreatedAt:    now,
		})
		s.notifyChange()
	}
	return affected, nil
}

// ListRevisions returns recent revision snapshots for contentID.
func (s *Service) ListRevisions(ctx context.Context, actor *auth.Principal, contentID string) ([]RevisionView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return nil, err
	}
	existing, err := s.store.GetContentByID(ctx, contentID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, auth.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := checkContentMutationPermission(actor, existing); err != nil {
		return nil, err
	}

	revs, err := s.store.ListContentRevisions(ctx, contentID, 50)
	if err != nil {
		return nil, err
	}
	out := make([]RevisionView, 0, len(revs))
	for _, r := range revs {
		out = append(out, toRevisionView(r))
	}
	return out, nil
}

// SaveRevision records an explicit autosave snapshot for contentID.
func (s *Service) SaveRevision(ctx context.Context, actor *auth.Principal, contentID string) (RevisionView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return RevisionView{}, err
	}
	existing, err := s.store.GetContentByID(ctx, contentID)
	if errors.Is(err, db.ErrNotFound) {
		return RevisionView{}, auth.ErrNotFound
	}
	if err != nil {
		return RevisionView{}, err
	}
	if err := checkContentMutationPermission(actor, existing); err != nil {
		return RevisionView{}, err
	}

	rev := db.ContentRevision{
		ID:         db.NewID(),
		ContentID:  existing.ID,
		AuthorID:   actor.User.ID,
		Title:      existing.Title,
		Excerpt:    existing.Excerpt,
		LayoutJSON: existing.LayoutJSON,
		SEOJSON:    existing.SEOJSON,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.store.CreateContentRevision(ctx, rev); err != nil {
		return RevisionView{}, err
	}
	return toRevisionView(rev), nil
}

// RestoreRevision rolls back contentID to revisionID and snapshots the restored state.
func (s *Service) RestoreRevision(ctx context.Context, actor *auth.Principal, contentID, revisionID, ip string) (View, error) {
	if err := auth.RequireMinRole(actor, auth.RoleContributor); err != nil {
		return View{}, err
	}
	existing, err := s.store.GetContentByID(ctx, contentID)
	if errors.Is(err, db.ErrNotFound) {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}
	if err := checkContentMutationPermission(actor, existing); err != nil {
		return View{}, err
	}

	rev, err := s.store.GetContentRevision(ctx, revisionID)
	if errors.Is(err, db.ErrNotFound) || rev.ContentID != contentID {
		return View{}, auth.ErrNotFound
	}
	if err != nil {
		return View{}, err
	}

	now := time.Now().UTC()
	existing.Title = rev.Title
	existing.Excerpt = rev.Excerpt
	existing.LayoutJSON = rev.LayoutJSON
	existing.SEOJSON = rev.SEOJSON
	existing.HTMLCache = ""
	existing.UpdatedAt = now

	if err := s.store.UpdateContent(ctx, existing, nil); err != nil {
		return View{}, err
	}

	// Record a new revision representing the restored state so history remains linear and reversible.
	_ = s.store.CreateContentRevision(ctx, db.ContentRevision{
		ID:         db.NewID(),
		ContentID:  existing.ID,
		AuthorID:   actor.User.ID,
		Title:      existing.Title,
		Excerpt:    existing.Excerpt,
		LayoutJSON: existing.LayoutJSON,
		SEOJSON:    existing.SEOJSON,
		CreatedAt:  now,
	})

	_ = s.store.CreateAuditLog(ctx, db.AuditLog{
		ID:           db.NewID(),
		ActorID:      actor.User.ID,
		Action:       "content.revision_restored",
		ResourceType: existing.Type,
		ResourceID:   existing.ID,
		MetaJSON:     fmt.Sprintf(`{"revision_id":%q}`, revisionID),
		IP:           ip,
		CreatedAt:    now,
	})

	s.notifyChange()
	termIDs, _ := s.store.ListContentTermIDs(ctx, existing.ID)
	return s.view(ctx, existing, termIDs), nil
}

// ListPublished returns published content items for feeds, sitemaps, and public rendering.
func (s *Service) ListPublished(ctx context.Context, contentType string, limit int) ([]db.Content, error) {
	return s.store.ListPublishedContents(ctx, contentType, limit)
}

// requireReachableSlug rejects slugs whose public address would belong to something else.
func (s *Service) requireReachableSlug(ctx context.Context, contentType, slug string) error {
	blocked, err := permalink.Load(ctx, s.store).SlugBlocked(ctx, s.store, contentType, slug)
	if err != nil {
		return err
	}
	if blocked {
		return fmt.Errorf("the address /%s is already in use, choose another slug: %w", slug, auth.ErrValidation)
	}
	return nil
}

func (s *Service) resolveUniqueSlug(ctx context.Context, contentType, base, excludeID string) (string, error) {
	links := permalink.Load(ctx, s.store)
	candidate := base
	for i := 2; i <= 100; i++ {
		blocked, err := links.SlugBlocked(ctx, s.store, contentType, candidate)
		if err != nil {
			return "", err
		}
		if blocked {
			candidate = fmt.Sprintf("%s-%d", base, i)
			continue
		}
		existing, err := s.store.GetContentBySlug(ctx, contentType, candidate)
		if errors.Is(err, db.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		if excludeID != "" && existing.ID == excludeID {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return fmt.Sprintf("%s-%s", base, strings.ToLower(db.NewID()[:6])), nil
}

// Slugify converts arbitrary text into a clean URL-safe lowercase hyphenated slug.
func Slugify(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	var b strings.Builder
	prevDash := false
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if r <= 127 {
				b.WriteRune(r)
				prevDash = false
			}
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func isValidContentType(t string) bool {
	return t == TypePost || t == TypePage
}

func isValidStatus(st string) bool {
	switch st {
	case StatusDraft, StatusPending, StatusScheduled, StatusPublished, StatusTrash:
		return true
	default:
		return false
	}
}

func checkStatusPermission(actor *auth.Principal, status string) error {
	if status == StatusPublished || status == StatusScheduled {
		if !auth.HasMinRole(actor.User.Role, auth.RoleAuthor) {
			return auth.ErrForbidden
		}
	}
	return nil
}

func checkContentMutationPermission(actor *auth.Principal, existing db.Content) error {
	if existing.Type == TypePage {
		return auth.RequireMinRole(actor, auth.RoleEditor)
	}
	return auth.RequireSelfOrMinRole(actor, existing.AuthorID, auth.RoleEditor)
}

func normalizeCanonicalLayout(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return `{"version":1,"editor":"document","doc":{"type":"doc","content":[{"type":"paragraph"}]}}`, nil
	}
	if !json.Valid([]byte(trimmed)) {
		return "", fmt.Errorf("layout must be valid JSON: %w", auth.ErrValidation)
	}
	return trimmed, nil
}

// Permalinks returns the configured public URL patterns.
func (s *Service) Permalinks(ctx context.Context) permalink.Set {
	return permalink.Load(ctx, s.store)
}

func (s *Service) view(ctx context.Context, c db.Content, termIDs []string) View {
	v := toView(c, termIDs)
	v.Path = permalink.Load(ctx, s.store).Path(c)
	return v
}

func toView(c db.Content, termIDs []string) View {
	var seo SEOConfig
	if c.SEOJSON != "" {
		_ = json.Unmarshal([]byte(c.SEOJSON), &seo)
	}
	layout := json.RawMessage(c.LayoutJSON)
	if len(layout) == 0 {
		layout = json.RawMessage(`{}`)
	}
	if termIDs == nil {
		termIDs = []string{}
	}
	return View{
		ID:              c.ID,
		Type:            c.Type,
		Slug:            c.Slug,
		Title:           c.Title,
		Excerpt:         c.Excerpt,
		Status:          c.Status,
		AuthorID:        c.AuthorID,
		EditorMode:      c.EditorMode,
		Layout:          layout,
		SEO:             seo,
		FeaturedMediaID: c.FeaturedMediaID,
		TermIDs:         termIDs,
		PublishedAt:     c.PublishedAt,
		CreatedAt:       c.CreatedAt,
		UpdatedAt:       c.UpdatedAt,
	}
}

func toRevisionView(r db.ContentRevision) RevisionView {
	var seo SEOConfig
	if r.SEOJSON != "" {
		_ = json.Unmarshal([]byte(r.SEOJSON), &seo)
	}
	layout := json.RawMessage(r.LayoutJSON)
	if len(layout) == 0 {
		layout = json.RawMessage(`{}`)
	}
	return RevisionView{
		ID:        r.ID,
		ContentID: r.ContentID,
		AuthorID:  r.AuthorID,
		Title:     r.Title,
		Excerpt:   r.Excerpt,
		Layout:    layout,
		SEO:       seo,
		CreatedAt: r.CreatedAt,
	}
}
