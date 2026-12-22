// Package importer implements streaming WordPress WXR (.xml) parsing,
// dry-run previews, bluemonday-sanitized canonical JSON conversion,
// SSRF-safe media downloading, transactional DB imports, and 301 redirect generation.
package importer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/content"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/media"
	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
	"github.com/ahmadmirzamasood/zeroblocks/internal/permalink"
)

// ImportOptions controls optional behaviors during a WXR import.
type ImportOptions struct {
	DownloadMedia   bool `json:"download_media"`
	ImportComments  bool `json:"import_comments"`
	ImportMenus     bool `json:"import_menus"`
	CreateRedirects bool `json:"create_redirects"`
}

// DefaultImportOptions returns the recommended import settings.
func DefaultImportOptions() ImportOptions {
	return ImportOptions{
		DownloadMedia:   true,
		ImportComments:  true,
		ImportMenus:     true,
		CreateRedirects: true,
	}
}

// ImportedCounts records how many entities were committed to the database.
type ImportedCounts struct {
	Posts            int `json:"posts"`
	Pages            int `json:"pages"`
	Drafts           int `json:"drafts"`
	Categories       int `json:"categories"`
	Tags             int `json:"tags"`
	Authors          int `json:"authors"`
	Menus            int `json:"menus"`
	Comments         int `json:"comments"`
	MediaDownloaded  int `json:"media_downloaded"`
	MediaBlockedSSRF int `json:"media_blocked_ssrf"`
	MediaFailed      int `json:"media_failed"`
	RedirectsCreated int `json:"redirects_created"`
}

// MediaResult records the outcome of downloading a single referenced media URL.
type MediaResult struct {
	SourceURL string `json:"source_url"`
	NewURL    string `json:"new_url,omitempty"`
	MediaID   string `json:"media_id,omitempty"`
	Status    string `json:"status"` // downloaded, blocked_ssrf, failed, skipped
	Error     string `json:"error,omitempty"`
}

// RedirectEntry records a generated 301 redirect rule.
type RedirectEntry struct {
	SourcePath string `json:"source_path"`
	TargetURL  string `json:"target_url"`
	StatusCode int    `json:"status_code"`
}

// MigrationReport is the structured, downloadable report produced after an import.
type MigrationReport struct {
	JobID                 string                `json:"job_id"`
	SiteTitle             string                `json:"site_title"`
	SiteURL               string                `json:"site_url"`
	CompletedAt           time.Time             `json:"completed_at"`
	Counts                ImportedCounts        `json:"counts"`
	Media                 []MediaResult         `json:"media"`
	Redirects             []RedirectEntry       `json:"redirects"`
	UnsupportedShortcodes []ShortcodeOccurrence `json:"unsupported_shortcodes"`
	Warnings              []string              `json:"warnings"`
}

// JobStatus represents the live state of an asynchronous import job for UI polling.
type JobStatus struct {
	ID             string           `json:"id"`
	Filename       string           `json:"filename"`
	Status         string           `json:"status"` // queued, running, completed, failed
	Stage          string           `json:"stage"`
	ProgressPct    int              `json:"progress_pct"`
	ProcessedItems int              `json:"processed_items"`
	TotalItems     int              `json:"total_items"`
	Options        ImportOptions    `json:"options"`
	StartedAt      time.Time        `json:"started_at"`
	CompletedAt    *time.Time       `json:"completed_at,omitempty"`
	Error          string           `json:"error,omitempty"`
	Report         *MigrationReport `json:"report,omitempty"`
}

// ServiceOptions configures the importer Service.
type ServiceOptions struct {
	Store      db.Store
	Media      *media.Service
	HTTPClient *http.Client
	OnChange   func()
}

// Service orchestrates WXR dry-run previews, media downloads, transactional imports,
// and in-memory progress tracking for asynchronous import jobs.
type Service struct {
	store      db.Store
	media      *media.Service
	httpClient *http.Client
	onChange   func()

	mu   sync.RWMutex
	jobs map[string]*JobStatus
}

// NewService creates a configured importer Service.
func NewService(opts ServiceOptions) (*Service, error) {
	if opts.Store == nil {
		return nil, errors.New("importer service requires a non-nil db.Store")
	}
	client := opts.HTTPClient
	if client == nil {
		client = netutil.NewSafeHTTPClient(netutil.SafeClientOptions{})
	}
	return &Service{
		store:      opts.Store,
		media:      opts.Media,
		httpClient: client,
		onChange:   opts.OnChange,
		jobs:       make(map[string]*JobStatus),
	}, nil
}

// PreviewXML streams a WXR XML reader and returns dry-run counts without writing to the DB.
func (s *Service) PreviewXML(_ context.Context, actor *auth.Principal, r io.Reader) (Preview, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return Preview{}, err
	}
	doc, err := ParseWXR(r)
	if err != nil {
		return Preview{}, err
	}
	return BuildPreview(doc), nil
}

// StartImportJob parses the uploaded XML, registers a tracked job, and executes the import asynchronously.
func (s *Service) StartImportJob(
	ctx context.Context,
	actor *auth.Principal,
	filename string,
	xmlBytes []byte,
	opts ImportOptions,
	ip string,
) (JobStatus, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return JobStatus{}, err
	}
	// Validate XML upfront so malformed uploads fail immediately with 400.
	doc, err := ParseWXR(bytes.NewReader(xmlBytes))
	if err != nil {
		return JobStatus{}, err
	}

	preview := BuildPreview(doc)
	totalItems := preview.Counts.Posts + preview.Counts.Pages + preview.Counts.Drafts + preview.Counts.MediaURLs
	if totalItems == 0 {
		totalItems = 1
	}

	jobID := db.NewID()
	job := &JobStatus{
		ID:          jobID,
		Filename:    filename,
		Status:      "queued",
		Stage:       "Queued for import",
		ProgressPct: 0,
		TotalItems:  totalItems,
		Options:     opts,
		StartedAt:   time.Now().UTC(),
	}

	s.mu.Lock()
	s.jobs[jobID] = job
	snapshot := cloneJob(job)
	s.mu.Unlock()

	// Run import in a background goroutine with a detached timeout context derived from ctx.
	actorCopy := *actor
	bgBase := context.WithoutCancel(ctx)
	go func() {
		bgCtx, cancel := context.WithTimeout(bgBase, 10*time.Minute)
		defer cancel()

		report, runErr := s.executeImport(bgCtx, &actorCopy, doc, opts, ip, jobID)
		now := time.Now().UTC()

		s.mu.Lock()
		defer s.mu.Unlock()
		if runErr != nil {
			job.Status = "failed"
			job.Stage = "Import failed"
			job.Error = runErr.Error()
			job.CompletedAt = &now
			return
		}
		job.Status = "completed"
		job.Stage = "Import completed"
		job.ProgressPct = 100
		job.ProcessedItems = job.TotalItems
		job.CompletedAt = &now
		job.Report = &report
	}()

	return snapshot, nil
}

// ImportXML runs a complete WXR import synchronously and returns the structured MigrationReport.
func (s *Service) ImportXML(
	ctx context.Context,
	actor *auth.Principal,
	r io.Reader,
	opts ImportOptions,
	ip string,
) (MigrationReport, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return MigrationReport{}, err
	}
	doc, err := ParseWXR(r)
	if err != nil {
		return MigrationReport{}, err
	}
	return s.executeImport(ctx, actor, doc, opts, ip, db.NewID())
}

// GetJob returns the current status snapshot for an import job.
func (s *Service) GetJob(_ context.Context, actor *auth.Principal, jobID string) (JobStatus, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return JobStatus{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return JobStatus{}, db.ErrNotFound
	}
	return cloneJob(job), nil
}

// ListJobs returns recent import jobs newest-first.
func (s *Service) ListJobs(_ context.Context, actor *auth.Principal) ([]JobStatus, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]JobStatus, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, cloneJob(j))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	return out, nil
}

func (s *Service) updateProgress(jobID, stage string, processed, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	job, ok := s.jobs[jobID]
	if !ok {
		return
	}
	job.Status = "running"
	job.Stage = stage
	job.ProcessedItems = processed
	if total > 0 {
		job.TotalItems = total
		pct := (processed * 100) / total
		if pct > 99 {
			pct = 99
		}
		if pct < 0 {
			pct = 0
		}
		job.ProgressPct = pct
	}
}

func (s *Service) executeImport(
	ctx context.Context,
	actor *auth.Principal,
	doc *WXRDocument,
	opts ImportOptions,
	ip string,
	jobID string,
) (MigrationReport, error) {
	report := MigrationReport{
		JobID:                 jobID,
		SiteTitle:             doc.SiteTitle,
		SiteURL:               doc.SiteURL,
		Media:                 []MediaResult{},
		Redirects:             []RedirectEntry{},
		UnsupportedShortcodes: []ShortcodeOccurrence{},
		Warnings:              []string{},
	}

	// Collect all referenced media URLs and map wpAttachmentID -> source URL.
	preview := BuildPreview(doc)
	attachmentURLByPostID := make(map[string]string)
	for _, item := range doc.Items {
		if item.PostType == "attachment" {
			u := strings.TrimSpace(item.AttachmentURL)
			if u == "" {
				u = strings.TrimSpace(item.GUID)
			}
			if u != "" && item.PostID != "" {
				attachmentURLByPostID[item.PostID] = u
			}
		}
	}

	totalSteps := len(preview.MediaURLs) + preview.Counts.Posts + preview.Counts.Pages + preview.Counts.Drafts + 2
	processed := 0

	// Phase A: Download referenced media outside the SQLite write transaction.
	urlRewrites := make(map[string]string)
	mediaIDByURL := make(map[string]string)

	if opts.DownloadMedia && s.media != nil && len(preview.MediaURLs) > 0 {
		s.updateProgress(jobID, "Downloading referenced media", processed, totalSteps)
		for _, srcURL := range preview.MediaURLs {
			res := s.downloadAndStoreMedia(ctx, actor, srcURL, ip)
			report.Media = append(report.Media, res)
			switch res.Status {
			case "downloaded":
				report.Counts.MediaDownloaded++
				urlRewrites[srcURL] = res.NewURL
				mediaIDByURL[srcURL] = res.MediaID
			case "blocked_ssrf":
				report.Counts.MediaBlockedSSRF++
				report.Warnings = append(report.Warnings, fmt.Sprintf("Blocked SSRF media URL: %s", srcURL))
			default:
				report.Counts.MediaFailed++
			}
			processed++
			s.updateProgress(jobID, "Downloading referenced media", processed, totalSteps)
		}
	}

	// Phase B: Transactional database commit for authors, taxonomies, content, comments, menus, redirects.
	s.updateProgress(jobID, "Committing authors, taxonomies, and content", processed, totalSteps)

	links := permalink.Load(ctx, s.store)
	err := s.store.WithTx(ctx, func(txStore db.Store) error {
		now := time.Now().UTC()

		// 1. Authors
		authorMap, createdAuthors, err := importAuthorsTx(ctx, txStore, doc, actor.User.ID, now)
		if err != nil {
			return err
		}
		report.Counts.Authors = createdAuthors

		// 2. Taxonomies (categories with hierarchy + tags)
		catIDBySlug, tagIDBySlug, createdCats, createdTags, err := importTaxonomiesTx(ctx, txStore, doc, now)
		if err != nil {
			return err
		}
		report.Counts.Categories = createdCats
		report.Counts.Tags = createdTags

		// 3. Posts, Pages, Drafts, SEO metadata, Comments, and 301 Redirects
		wpPostIDToPath := make(map[string]string)

		for _, item := range doc.Items {
			if item.PostType != "post" && item.PostType != "page" {
				continue
			}
			zbStatus, skip := mapWPStatus(item.Status)
			if skip {
				continue
			}

			contentType := content.TypePost
			if item.PostType == "page" {
				contentType = content.TypePage
			}

			title := strings.TrimSpace(item.Title)
			if title == "" {
				title = "Untitled"
			}

			baseSlug := content.Slugify(item.PostName)
			if baseSlug == "" {
				baseSlug = content.Slugify(title)
			}
			if baseSlug == "" {
				baseSlug = "untitled"
			}
			slug, err := resolveUniqueSlugTx(ctx, txStore, links, contentType, baseSlug)
			if err != nil {
				return err
			}

			layoutJSON, shortcodes, err := ConvertHTMLToCanonicalJSON(item.ContentHTML, urlRewrites, title, slug)
			if err != nil {
				return fmt.Errorf("converting content %q: %w", title, err)
			}
			report.UnsupportedShortcodes = append(report.UnsupportedShortcodes, shortcodes...)

			seoCfg := extractSEOMetadata(item.PostMeta)
			seoBytes, err := json.Marshal(seoCfg)
			if err != nil {
				seoBytes = []byte("{}")
			}

			authorID := actor.User.ID
			if mapped, ok := authorMap[strings.ToLower(strings.TrimSpace(item.Creator))]; ok && mapped != "" {
				authorID = mapped
			}

			var featuredMediaID string
			if thumbID := strings.TrimSpace(item.PostMeta["_thumbnail_id"]); thumbID != "" {
				if attachURL, ok := attachmentURLByPostID[thumbID]; ok {
					featuredMediaID = mediaIDByURL[attachURL]
				}
			}

			createdAt := parseWPTime(item.PostDateGMT, item.PostDate, item.PubDate, now)
			var publishedAt *time.Time
			if zbStatus == content.StatusPublished || zbStatus == content.StatusScheduled {
				t := createdAt
				publishedAt = &t
			}

			// Collect term IDs for this content item.
			var termIDs []string
			for _, c := range item.Categories {
				sSlug := content.Slugify(c.Nicename)
				if sSlug == "" {
					sSlug = content.Slugify(c.Name)
				}
				if sSlug == "" {
					continue
				}
				switch c.Domain {
				case "category":
					if id, ok := catIDBySlug[sSlug]; ok {
						termIDs = append(termIDs, id)
					}
				case "post_tag":
					if id, ok := tagIDBySlug[sSlug]; ok {
						termIDs = append(termIDs, id)
					}
				}
			}

			excerpt := strings.TrimSpace(SanitizeCommentBody(item.ExcerptHTML))
			if excerpt == "" {
				excerpt = strings.TrimSpace(SanitizeCommentBody(item.Description))
			}

			contentID := db.NewID()
			row := db.Content{
				ID:              contentID,
				Type:            contentType,
				Slug:            slug,
				Title:           title,
				Excerpt:         excerpt,
				Status:          zbStatus,
				AuthorID:        authorID,
				EditorMode:      content.EditorDocument,
				LayoutJSON:      string(layoutJSON),
				SEOJSON:         string(seoBytes),
				FeaturedMediaID: featuredMediaID,
				PublishedAt:     publishedAt,
				CreatedAt:       createdAt,
				UpdatedAt:       now,
			}

			if err := txStore.CreateContent(ctx, row, termIDs); err != nil {
				return fmt.Errorf("inserting imported %s %q: %w", contentType, slug, err)
			}

			if zbStatus == content.StatusDraft || zbStatus == content.StatusPending {
				report.Counts.Drafts++
			} else if contentType == content.TypePost {
				report.Counts.Posts++
			} else {
				report.Counts.Pages++
			}

			targetPath := links.Path(row)
			if item.PostID != "" {
				wpPostIDToPath[item.PostID] = targetPath
			}

			// Auto-generate 301 redirect if the old WordPress permalink path differs.
			if opts.CreateRedirects && item.Link != "" {
				if oldPath := normalizeURLPath(item.Link); oldPath != "" && oldPath != "/" && oldPath != targetPath {
					redir := db.Redirect{
						ID:         db.NewID(),
						SourcePath: oldPath,
						TargetURL:  targetPath,
						StatusCode: http.StatusMovedPermanently,
						CreatedAt:  now,
						UpdatedAt:  now,
					}
					if err := txStore.UpsertRedirect(ctx, redir); err != nil {
						return fmt.Errorf("creating redirect %s -> %s: %w", oldPath, targetPath, err)
					}
					report.Counts.RedirectsCreated++
					report.Redirects = append(report.Redirects, RedirectEntry{
						SourcePath: oldPath,
						TargetURL:  targetPath,
						StatusCode: http.StatusMovedPermanently,
					})
				}
			}

			// Import comments attached to this content item (preserving parent hierarchy).
			if opts.ImportComments && len(item.Comments) > 0 {
				importedComments, err := importCommentsTx(ctx, txStore, contentID, item.Comments, now)
				if err != nil {
					return err
				}
				report.Counts.Comments += importedComments
			}

			processed++
			s.updateProgress(jobID, "Importing posts, pages, and comments", processed, totalSteps)
		}

		// 4. Menus
		if opts.ImportMenus {
			menusImported, err := importMenusTx(ctx, txStore, doc, wpPostIDToPath, now)
			if err != nil {
				return err
			}
			report.Counts.Menus = menusImported
		}

		// 5. Audit log
		metaBytes, _ := json.Marshal(report.Counts)
		_ = txStore.CreateAuditLog(ctx, db.AuditLog{
			ID:           db.NewID(),
			ActorID:      actor.User.ID,
			Action:       "importer.wxr_completed",
			ResourceType: "import",
			ResourceID:   jobID,
			MetaJSON:     string(metaBytes),
			IP:           ip,
			CreatedAt:    now,
		})

		return nil
	})
	if err != nil {
		return MigrationReport{}, err
	}

	report.CompletedAt = time.Now().UTC()
	if s.onChange != nil {
		s.onChange()
	}

	return report, nil
}

func (s *Service) downloadAndStoreMedia(ctx context.Context, actor *auth.Principal, srcURL, ip string) MediaResult {
	if _, err := netutil.ValidateURL(srcURL); err != nil {
		return MediaResult{
			SourceURL: srcURL,
			Status:    "blocked_ssrf",
			Error:     err.Error(),
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
	if err != nil {
		return MediaResult{
			SourceURL: srcURL,
			Status:    "failed",
			Error:     err.Error(),
		}
	}
	req.Header.Set("User-Agent", "ZeroBlocks-Importer/1.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		status := "failed"
		if errors.Is(err, netutil.ErrSSRFBlocked) {
			status = "blocked_ssrf"
		}
		return MediaResult{
			SourceURL: srcURL,
			Status:    status,
			Error:     err.Error(),
		}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MediaResult{
			SourceURL: srcURL,
			Status:    "failed",
			Error:     fmt.Sprintf("HTTP status %d", resp.StatusCode),
		}
	}

	body, err := netutil.ReadBodyLimited(resp.Body, s.media.MaxUploadBytes())
	if err != nil {
		return MediaResult{
			SourceURL: srcURL,
			Status:    "failed",
			Error:     err.Error(),
		}
	}

	filename := filenameFromURL(srcURL)
	uploaded, err := s.media.Upload(ctx, actor, filename, bytes.NewReader(body), "", ip)
	if err != nil {
		return MediaResult{
			SourceURL: srcURL,
			Status:    "failed",
			Error:     err.Error(),
		}
	}

	return MediaResult{
		SourceURL: srcURL,
		NewURL:    uploaded.URL,
		MediaID:   uploaded.ID,
		Status:    "downloaded",
	}
}

func importAuthorsTx(ctx context.Context, txStore db.Store, doc *WXRDocument, fallbackUserID string, now time.Time) (map[string]string, int, error) {
	authorMap := make(map[string]string)
	created := 0

	for _, a := range doc.Authors {
		login := strings.ToLower(strings.TrimSpace(a.Login))
		email := strings.ToLower(strings.TrimSpace(a.Email))
		if login == "" && email == "" {
			continue
		}

		// Try matching existing user by email first, then username.
		if email != "" {
			if existing, err := txStore.GetUserByEmailOrUsername(ctx, email); err == nil {
				if login != "" {
					authorMap[login] = existing.ID
				}
				continue
			}
		}
		if login != "" {
			if existing, err := txStore.GetUserByEmailOrUsername(ctx, login); err == nil {
				authorMap[login] = existing.ID
				continue
			}
		}

		username := sanitizeUsername(login)
		if username == "" {
			username = "imported-" + strings.ToLower(db.NewID()[:8])
		}
		if email == "" {
			email = username + "@imported.local"
		}
		displayName := strings.TrimSpace(a.DisplayName)
		if displayName == "" {
			displayName = strings.TrimSpace(a.FirstName + " " + a.LastName)
		}
		if displayName == "" {
			displayName = username
		}

		// Generate a high-entropy random password so imported accounts cannot be guessed.
		var randBuf [24]byte
		_, _ = rand.Read(randBuf[:])
		pwHash, err := auth.HashPassword(hex.EncodeToString(randBuf[:]))
		if err != nil {
			return nil, 0, fmt.Errorf("hashing imported author password: %w", err)
		}

		uid := db.NewID()
		u := db.User{
			ID:           uid,
			Username:     username,
			Email:        email,
			PasswordHash: pwHash,
			Role:         string(auth.RoleAuthor),
			DisplayName:  displayName,
			SocialJSON:   "{}",
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := txStore.CreateUser(ctx, u); err != nil {
			if errors.Is(err, db.ErrConflict) {
				// Disambiguate username/email collision.
				suffix := strings.ToLower(db.NewID()[:6])
				u.Username = username + "-" + suffix
				u.Email = u.Username + "@imported.local"
				if retryErr := txStore.CreateUser(ctx, u); retryErr != nil {
					authorMap[login] = fallbackUserID
					continue
				}
			} else {
				return nil, 0, fmt.Errorf("creating imported author %q: %w", username, err)
			}
		}
		if login != "" {
			authorMap[login] = uid
		}
		created++
	}

	return authorMap, created, nil
}

func importTaxonomiesTx(
	ctx context.Context,
	txStore db.Store,
	doc *WXRDocument,
	now time.Time,
) (map[string]string, map[string]string, int, int, error) {
	existingCats, err := txStore.ListTerms(ctx, content.TaxonomyCategory)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	existingTags, err := txStore.ListTerms(ctx, content.TaxonomyTag)
	if err != nil {
		return nil, nil, 0, 0, err
	}

	catIDBySlug := make(map[string]string, len(existingCats))
	catBySlug := make(map[string]db.Term, len(existingCats))
	for _, t := range existingCats {
		catIDBySlug[t.Slug] = t.ID
		catBySlug[t.Slug] = t
	}

	tagIDBySlug := make(map[string]string, len(existingTags))
	for _, t := range existingTags {
		tagIDBySlug[t.Slug] = t.ID
	}

	// Collect all categories from <wp:category> and item <category domain="category">.
	type pendingCat struct {
		slug        string
		name        string
		parentSlug  string
		description string
	}
	pendingCats := make(map[string]pendingCat)
	var catOrder []string
	for _, c := range doc.Categories {
		slug := content.Slugify(c.Slug)
		if slug == "" {
			slug = content.Slugify(c.Name)
		}
		if slug == "" {
			continue
		}
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = slug
		}
		if _, exists := pendingCats[slug]; !exists {
			catOrder = append(catOrder, slug)
		}
		pendingCats[slug] = pendingCat{
			slug:        slug,
			name:        name,
			parentSlug:  content.Slugify(c.ParentSlug),
			description: strings.TrimSpace(c.Description),
		}
	}
	for _, item := range doc.Items {
		for _, c := range item.Categories {
			if c.Domain != "category" {
				continue
			}
			slug := content.Slugify(c.Nicename)
			if slug == "" {
				slug = content.Slugify(c.Name)
			}
			if slug == "" {
				continue
			}
			if _, exists := pendingCats[slug]; !exists {
				catOrder = append(catOrder, slug)
				name := strings.TrimSpace(c.Name)
				if name == "" {
					name = slug
				}
				pendingCats[slug] = pendingCat{slug: slug, name: name}
			}
		}
	}

	// Pass 1: create missing categories.
	createdCats := 0
	for _, slug := range catOrder {
		if _, exists := catIDBySlug[slug]; exists {
			continue
		}
		pc := pendingCats[slug]
		term := db.Term{
			ID:          db.NewID(),
			Taxonomy:    content.TaxonomyCategory,
			Slug:        pc.slug,
			Name:        pc.name,
			Description: pc.description,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := txStore.CreateTerm(ctx, term); err != nil {
			return nil, nil, 0, 0, fmt.Errorf("creating category %q: %w", pc.slug, err)
		}
		catIDBySlug[pc.slug] = term.ID
		catBySlug[pc.slug] = term
		createdCats++
	}

	// Pass 2: link category parent_id to preserve hierarchy.
	for _, slug := range catOrder {
		pc := pendingCats[slug]
		if pc.parentSlug == "" || pc.parentSlug == pc.slug {
			continue
		}
		parentID, ok := catIDBySlug[pc.parentSlug]
		if !ok || parentID == "" {
			continue
		}
		term, ok := catBySlug[slug]
		if !ok || term.ParentID == parentID {
			continue
		}
		term.ParentID = parentID
		term.UpdatedAt = now
		if err := txStore.UpdateTerm(ctx, term); err != nil {
			return nil, nil, 0, 0, fmt.Errorf("linking category parent %q -> %q: %w", pc.slug, pc.parentSlug, err)
		}
		catBySlug[slug] = term
	}

	// Create tags.
	createdTags := 0
	ensureTag := func(rawSlug, rawName, desc string) error {
		slug := content.Slugify(rawSlug)
		if slug == "" {
			slug = content.Slugify(rawName)
		}
		if slug == "" {
			return nil
		}
		if _, exists := tagIDBySlug[slug]; exists {
			return nil
		}
		name := strings.TrimSpace(rawName)
		if name == "" {
			name = slug
		}
		term := db.Term{
			ID:          db.NewID(),
			Taxonomy:    content.TaxonomyTag,
			Slug:        slug,
			Name:        name,
			Description: strings.TrimSpace(desc),
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := txStore.CreateTerm(ctx, term); err != nil {
			return fmt.Errorf("creating tag %q: %w", slug, err)
		}
		tagIDBySlug[slug] = term.ID
		createdTags++
		return nil
	}

	for _, tg := range doc.Tags {
		if err := ensureTag(tg.Slug, tg.Name, tg.Description); err != nil {
			return nil, nil, 0, 0, err
		}
	}
	for _, item := range doc.Items {
		for _, c := range item.Categories {
			if c.Domain == "post_tag" {
				if err := ensureTag(c.Nicename, c.Name, ""); err != nil {
					return nil, nil, 0, 0, err
				}
			}
		}
	}

	return catIDBySlug, tagIDBySlug, createdCats, createdTags, nil
}

func importCommentsTx(ctx context.Context, txStore db.Store, contentID string, comments []WXRComment, now time.Time) (int, error) {
	wpIDToNewID := make(map[string]string, len(comments))
	for _, cm := range comments {
		if cm.ID != "" {
			wpIDToNewID[cm.ID] = db.NewID()
		}
	}

	count := 0
	for _, cm := range comments {
		// Skip pingbacks/trackbacks or spam/trash comments.
		approved := strings.ToLower(strings.TrimSpace(cm.Approved))
		if approved == "spam" || approved == "trash" {
			continue
		}
		status := "approved"
		if approved == "0" || approved == "hold" {
			status = "pending"
		}

		body := SanitizeCommentBody(cm.Content)
		if body == "" {
			continue
		}

		newID := wpIDToNewID[cm.ID]
		if newID == "" {
			newID = db.NewID()
		}
		parentID := ""
		if cm.ParentID != "" && cm.ParentID != "0" {
			parentID = wpIDToNewID[cm.ParentID]
		}

		createdAt := parseWPTime(cm.DateGMT, cm.Date, "", now)
		row := db.Comment{
			ID:          newID,
			ContentID:   contentID,
			ParentID:    parentID,
			AuthorName:  strings.TrimSpace(cm.Author),
			AuthorEmail: strings.TrimSpace(cm.AuthorEmail),
			AuthorURL:   strings.TrimSpace(cm.AuthorURL),
			Body:        body,
			Status:      status,
			CreatedAt:   createdAt,
		}
		if err := txStore.CreateComment(ctx, row); err != nil {
			return count, fmt.Errorf("inserting comment: %w", err)
		}
		count++
	}
	return count, nil
}

func importMenusTx(
	ctx context.Context,
	txStore db.Store,
	doc *WXRDocument,
	wpPostIDToPath map[string]string,
	now time.Time,
) (int, error) {
	menuNames := make(map[string]string)
	for _, term := range doc.Terms {
		if term.Taxonomy == "nav_menu" && strings.TrimSpace(term.Slug) != "" {
			menuNames[term.Slug] = strings.TrimSpace(term.Name)
		}
	}

	type rawMenuNode struct {
		wpID     string
		parentID string
		order    int
		label    string
		url      string
	}
	nodesByMenu := make(map[string][]rawMenuNode)

	for _, item := range doc.Items {
		if item.PostType != "nav_menu_item" {
			continue
		}
		var menuSlug string
		for _, c := range item.Categories {
			if c.Domain == "nav_menu" && strings.TrimSpace(c.Nicename) != "" {
				menuSlug = strings.TrimSpace(c.Nicename)
				if _, ok := menuNames[menuSlug]; !ok {
					menuNames[menuSlug] = strings.TrimSpace(c.Name)
				}
				break
			}
		}
		if menuSlug == "" {
			menuSlug = "primary"
			if _, ok := menuNames[menuSlug]; !ok {
				menuNames[menuSlug] = "Primary Menu"
			}
		}

		label := strings.TrimSpace(item.Title)
		targetURL := strings.TrimSpace(item.PostMeta["_menu_item_url"])
		objID := strings.TrimSpace(item.PostMeta["_menu_item_object_id"])
		if targetURL == "" && objID != "" {
			if mapped, ok := wpPostIDToPath[objID]; ok {
				targetURL = mapped
			}
		}
		if targetURL == "" {
			targetURL = "/"
		}
		if label == "" {
			label = targetURL
		}

		nodesByMenu[menuSlug] = append(nodesByMenu[menuSlug], rawMenuNode{
			wpID:     item.PostID,
			parentID: strings.TrimSpace(item.PostMeta["_menu_item_menu_item_parent"]),
			order:    item.MenuOrder,
			label:    label,
			url:      targetURL,
		})
	}

	imported := 0
	for slug, rawNodes := range nodesByMenu {
		sort.Slice(rawNodes, func(i, j int) bool {
			return rawNodes[i].order < rawNodes[j].order
		})

		childrenByParent := make(map[string][]rawMenuNode)
		for _, rn := range rawNodes {
			p := rn.parentID
			if p == "0" {
				p = ""
			}
			childrenByParent[p] = append(childrenByParent[p], rn)
		}

		var buildTree func(parentID string, depth int) []content.MenuItem
		buildTree = func(parentID string, depth int) []content.MenuItem {
			if depth > 6 {
				return nil
			}
			list := childrenByParent[parentID]
			if len(list) == 0 {
				return nil
			}
			out := make([]content.MenuItem, 0, len(list))
			for _, rn := range list {
				out = append(out, content.MenuItem{
					ID:       db.NewID(),
					Label:    rn.label,
					URL:      rn.url,
					Children: buildTree(rn.wpID, depth+1),
				})
			}
			return out
		}

		tree := buildTree("", 0)
		itemsBytes, err := json.Marshal(tree)
		if err != nil {
			itemsBytes = []byte("[]")
		}
		location := content.Slugify(slug)
		if location == "" {
			location = "primary"
		}
		name := menuNames[slug]
		if name == "" {
			name = location
		}

		menu := db.Menu{
			ID:        db.NewID(),
			Location:  location,
			Name:      name,
			ItemsJSON: string(itemsBytes),
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := txStore.UpsertMenu(ctx, menu); err != nil {
			return imported, fmt.Errorf("upserting menu %q: %w", location, err)
		}
		imported++
	}

	return imported, nil
}

func resolveUniqueSlugTx(ctx context.Context, txStore db.Store, links permalink.Set, contentType, base string) (string, error) {
	candidate := base
	for i := 2; i < 1000; i++ {
		blocked, err := links.SlugBlocked(ctx, txStore, contentType, candidate)
		if err != nil {
			return "", err
		}
		if blocked {
			candidate = fmt.Sprintf("%s-%d", base, i)
			continue
		}
		_, err = txStore.GetContentBySlug(ctx, contentType, candidate)
		if errors.Is(err, db.ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return fmt.Sprintf("%s-%s", base, strings.ToLower(db.NewID()[:6])), nil
}

func mapWPStatus(wpStatus string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(wpStatus)) {
	case "publish":
		return content.StatusPublished, false
	case "draft", "private":
		return content.StatusDraft, false
	case "pending":
		return content.StatusPending, false
	case "future":
		return content.StatusScheduled, false
	default:
		return "", true
	}
}

func extractSEOMetadata(meta map[string]string) content.SEOConfig {
	var seo content.SEOConfig
	seo.Title = firstNonEmpty(
		meta["_yoast_wpseo_title"],
		meta["rank_math_title"],
		meta["_aioseo_title"],
	)
	seo.Description = firstNonEmpty(
		meta["_yoast_wpseo_metadesc"],
		meta["rank_math_description"],
		meta["_aioseo_description"],
	)
	seo.CanonicalURL = firstNonEmpty(
		meta["_yoast_wpseo_canonical"],
		meta["rank_math_canonical_url"],
		meta["_aioseo_canonical_url"],
	)
	if meta["_yoast_wpseo_meta-robots-noindex"] == "1" || strings.Contains(strings.ToLower(meta["rank_math_robots"]), "noindex") {
		seo.NoIndex = true
	}
	return seo
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseWPTime(gmt, local, pubDate string, fallback time.Time) time.Time {
	layouts := []string{
		"2006-01-02 15:04:05",
		time.RFC1123Z,
		time.RFC1123,
		time.RFC3339,
	}
	for _, candidate := range []string{gmt, local, pubDate} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.HasPrefix(candidate, "0000-00-00") {
			continue
		}
		for _, layout := range layouts {
			if t, err := time.Parse(layout, candidate); err == nil {
				return t.UTC()
			}
		}
	}
	return fallback.UTC()
}

func normalizeURLPath(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(u.Path)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = path.Clean(p)
	if p != "/" {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func filenameFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "imported-media"
	}
	base := path.Base(u.Path)
	if base == "" || base == "/" || base == "." {
		return "imported-media"
	}
	return base
}

func sanitizeUsername(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func cloneJob(j *JobStatus) JobStatus {
	cp := *j
	if j.CompletedAt != nil {
		t := *j.CompletedAt
		cp.CompletedAt = &t
	}
	if j.Report != nil {
		rep := *j.Report
		cp.Report = &rep
	}
	return cp
}
