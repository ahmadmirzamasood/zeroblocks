package content

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
)

func setupTestContentService(t *testing.T) *Service {
	t.Helper()
	database, err := db.Open(context.Background(), config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	svc, err := NewService(ServiceOptions{Store: db.NewStore(database)})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func actorWith(id, role string) *auth.Principal {
	return &auth.Principal{
		User: auth.UserView{ID: id, Username: id, Role: role},
	}
}

func TestSlugUniquenessAndAutoDisambiguation(t *testing.T) {
	svc := setupTestContentService(t)
	ctx := context.Background()
	admin := actorWith("admin-1", auth.RoleAdmin)

	first, err := svc.Create(ctx, admin, CreateInput{
		Type:  TypePost,
		Title: "Hello ZeroBlocks",
		Slug:  "hello-zeroblocks",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create first: %v", err)
	}
	if first.Slug != "hello-zeroblocks" {
		t.Fatalf("expected slug hello-zeroblocks, got %q", first.Slug)
	}

	// Explicit duplicate slug must fail with ErrConflict.
	_, err = svc.Create(ctx, admin, CreateInput{
		Type:  TypePost,
		Title: "Duplicate Explicit",
		Slug:  "hello-zeroblocks",
	}, "127.0.0.1")
	if !errors.Is(err, auth.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate explicit slug, got %v", err)
	}

	// Auto-generated slug from duplicate title should disambiguate cleanly.
	autoSecond, err := svc.Create(ctx, admin, CreateInput{
		Type:  TypePost,
		Title: "Hello ZeroBlocks",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create auto-disambiguated: %v", err)
	}
	if autoSecond.Slug != "hello-zeroblocks-2" {
		t.Fatalf("expected hello-zeroblocks-2, got %q", autoSecond.Slug)
	}
}

func TestRBACOwnershipRules(t *testing.T) {
	svc := setupTestContentService(t)
	ctx := context.Background()
	authorA := actorWith("author-a", auth.RoleAuthor)
	authorB := actorWith("author-b", auth.RoleAuthor)
	contributor := actorWith("contrib-1", auth.RoleContributor)
	editor := actorWith("editor-1", auth.RoleEditor)

	// Contributor cannot publish directly.
	if _, err := svc.Create(ctx, contributor, CreateInput{
		Type:   TypePost,
		Title:  "Unauthorized Publish",
		Status: StatusPublished,
	}, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when contributor publishes, got %v", err)
	}

	// Author cannot create pages.
	if _, err := svc.Create(ctx, authorA, CreateInput{
		Type:  TypePage,
		Title: "About Us",
	}, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when author creates page, got %v", err)
	}

	// Author A creates a post.
	postA, err := svc.Create(ctx, authorA, CreateInput{
		Type:   TypePost,
		Title:  "Author A Post",
		Status: StatusDraft,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Author A create: %v", err)
	}

	// Author B cannot update or delete Author A's post.
	newTitle := "Hijacked Title"
	if _, err := svc.Update(ctx, authorB, postA.ID, UpdateInput{Title: &newTitle}, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when author B updates author A's post, got %v", err)
	}
	if err := svc.Delete(ctx, authorB, postA.ID, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when author B deletes author A's post, got %v", err)
	}
	if _, err := svc.BulkAction(ctx, authorB, BulkActionInput{IDs: []string{postA.ID}, Action: "trash"}, "127.0.0.1"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when author B bulk-trashes author A's post, got %v", err)
	}

	// Editor CAN update Author A's post.
	editorTitle := "Reviewed by Editor"
	updated, err := svc.Update(ctx, editor, postA.ID, UpdateInput{Title: &editorTitle}, "127.0.0.1")
	if err != nil {
		t.Fatalf("expected editor update to succeed, got %v", err)
	}
	if updated.Title != editorTitle {
		t.Fatalf("expected title %q, got %q", editorTitle, updated.Title)
	}
}

func TestScheduledPublishing(t *testing.T) {
	svc := setupTestContentService(t)
	ctx := context.Background()
	author := actorWith("author-1", auth.RoleAuthor)

	past := time.Now().UTC().Add(-2 * time.Minute)
	future := time.Now().UTC().Add(2 * time.Hour)

	duePost, err := svc.Create(ctx, author, CreateInput{
		Type:        TypePost,
		Title:       "Due Scheduled Post",
		Status:      StatusScheduled,
		PublishedAt: &past,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create due scheduled post: %v", err)
	}

	futurePost, err := svc.Create(ctx, author, CreateInput{
		Type:        TypePost,
		Title:       "Future Scheduled Post",
		Status:      StatusScheduled,
		PublishedAt: &future,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create future scheduled post: %v", err)
	}

	publishedCount, err := svc.PublishDueScheduled(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("PublishDueScheduled: %v", err)
	}
	if publishedCount != 1 {
		t.Fatalf("expected 1 scheduled post published, got %d", publishedCount)
	}

	gotDue, err := svc.GetByID(ctx, author, duePost.ID)
	if err != nil {
		t.Fatalf("GetByID duePost: %v", err)
	}
	if gotDue.Status != StatusPublished {
		t.Fatalf("expected duePost status 'published', got %q", gotDue.Status)
	}

	gotFuture, err := svc.GetByID(ctx, author, futurePost.ID)
	if err != nil {
		t.Fatalf("GetByID futurePost: %v", err)
	}
	if gotFuture.Status != StatusScheduled {
		t.Fatalf("expected futurePost to remain 'scheduled', got %q", gotFuture.Status)
	}
}

func TestRevisionSnapshotsAndRollback(t *testing.T) {
	svc := setupTestContentService(t)
	ctx := context.Background()
	author := actorWith("author-1", auth.RoleAuthor)

	v1Layout := json.RawMessage(`{"version":1,"editor":"document","doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Version One"}]}]}}`)
	v2Layout := json.RawMessage(`{"version":1,"editor":"document","doc":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Version Two"}]}]}}`)

	created, err := svc.Create(ctx, author, CreateInput{
		Type:   TypePost,
		Title:  "Title V1",
		Layout: v1Layout,
		SEO:    SEOConfig{Title: "SEO V1"},
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	v2Title := "Title V2"
	v2SEO := SEOConfig{Title: "SEO V2"}
	if _, err := svc.Update(ctx, author, created.ID, UpdateInput{
		Title:  &v2Title,
		Layout: v2Layout,
		SEO:    &v2SEO,
	}, "127.0.0.1"); err != nil {
		t.Fatalf("Update v2: %v", err)
	}

	revs, err := svc.ListRevisions(ctx, author, created.ID)
	if err != nil {
		t.Fatalf("ListRevisions: %v", err)
	}
	if len(revs) < 2 {
		t.Fatalf("expected at least 2 revisions, got %d", len(revs))
	}

	// Oldest revision is V1.
	v1Rev := revs[len(revs)-1]
	restored, err := svc.RestoreRevision(ctx, author, created.ID, v1Rev.ID, "127.0.0.1")
	if err != nil {
		t.Fatalf("RestoreRevision: %v", err)
	}
	if restored.Title != "Title V1" || restored.SEO.Title != "SEO V1" {
		t.Fatalf("expected restored V1 title/SEO, got %q / %q", restored.Title, restored.SEO.Title)
	}
	if string(restored.Layout) != string(v1Layout) {
		t.Fatalf("expected restored V1 layout, got %s", string(restored.Layout))
	}
}

func TestHierarchicalCategoriesFlatTagsAndNestedMenus(t *testing.T) {
	svc := setupTestContentService(t)
	ctx := context.Background()
	editor := actorWith("editor-1", auth.RoleEditor)

	parentCat, err := svc.CreateTerm(ctx, editor, TermInput{Taxonomy: TaxonomyCategory, Name: "Engineering"})
	if err != nil {
		t.Fatalf("CreateTerm parent: %v", err)
	}
	childCat, err := svc.CreateTerm(ctx, editor, TermInput{Taxonomy: TaxonomyCategory, Name: "Go", ParentID: parentCat.ID})
	if err != nil {
		t.Fatalf("CreateTerm child: %v", err)
	}
	if childCat.ParentID != parentCat.ID {
		t.Fatalf("expected child ParentID %q, got %q", parentCat.ID, childCat.ParentID)
	}

	// Circular hierarchy must be rejected.
	if _, err := svc.UpdateTerm(ctx, editor, parentCat.ID, TermInput{
		Taxonomy: TaxonomyCategory,
		Name:     "Engineering",
		ParentID: childCat.ID,
	}); !errors.Is(err, auth.ErrValidation) {
		t.Fatalf("expected circular hierarchy validation error, got %v", err)
	}

	// Tags force flat hierarchy (ParentID cleared).
	tag, err := svc.CreateTerm(ctx, editor, TermInput{Taxonomy: TaxonomyTag, Name: "release", ParentID: parentCat.ID})
	if err != nil {
		t.Fatalf("CreateTerm tag: %v", err)
	}
	if tag.ParentID != "" {
		t.Fatalf("expected flat tag with empty parent_id, got %q", tag.ParentID)
	}

	// Nested menu saved cleanly.
	menu, err := svc.UpsertMenu(ctx, editor, UpsertMenuInput{
		Location: "primary",
		Name:     "Main Nav",
		Items: []MenuItem{
			{
				Label: "Docs",
				URL:   "/docs",
				Children: []MenuItem{
					{Label: "Getting Started", URL: "/docs/start"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertMenu: %v", err)
	}
	if len(menu.Items) != 1 || len(menu.Items[0].Children) != 1 {
		t.Fatalf("expected nested menu items preserved, got %+v", menu.Items)
	}

	// Unsafe javascript: menu URL rejected.
	if _, err := svc.UpsertMenu(ctx, editor, UpsertMenuInput{
		Location: "primary",
		Name:     "Main Nav",
		Items:    []MenuItem{{Label: "Bad", URL: "javascript:alert(1)"}},
	}); !errors.Is(err, auth.ErrValidation) {
		t.Fatalf("expected validation error for javascript: menu URL, got %v", err)
	}
}
