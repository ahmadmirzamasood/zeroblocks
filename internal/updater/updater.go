// Package updater provides a read-only GitHub Releases update checker with a 24-hour cache.
package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
)

const (
	// DefaultRepo is the canonical GitHub repository checked for releases.
	DefaultRepo = "ahmadmirzamasood/zeroblocks"
	// DefaultCacheTTL is the duration successful update checks are cached in memory.
	DefaultCacheTTL = 24 * time.Hour
	// ErrorCacheTTL prevents hammering GitHub when offline or rate-limited.
	ErrorCacheTTL = 15 * time.Minute
	// maxReleaseBodyBytes bounds the GitHub API JSON payload.
	maxReleaseBodyBytes int64 = 1 << 20
)

// Options configures a GitHub Releases update Checker.
type Options struct {
	CurrentVersion string
	Repo           string
	APIURL         string
	CacheTTL       time.Duration
	HTTPClient     *http.Client
	Disabled       bool
	Now            func() time.Time
}

// Status describes the latest available release compared against the running version.
type Status struct {
	CurrentVersion  string     `json:"current_version"`
	LatestVersion   string     `json:"latest_version,omitempty"`
	UpdateAvailable bool       `json:"update_available"`
	ReleaseURL      string     `json:"release_url,omitempty"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	CheckedAt       time.Time  `json:"checked_at"`
	Disabled        bool       `json:"disabled,omitempty"`
	Error           string     `json:"error,omitempty"`
}

// Checker queries GitHub Releases in read-only mode and caches the result for 24 hours.
type Checker struct {
	currentVersion string
	repo           string
	apiURL         string
	cacheTTL       time.Duration
	httpClient     *http.Client
	disabled       bool
	nowFn          func() time.Time

	mu        sync.RWMutex
	cached    *Status
	expiresAt time.Time
}

type githubReleasePayload struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
}

// NewChecker creates a read-only GitHub Releases update checker.
func NewChecker(opts Options) *Checker {
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	apiURL := strings.TrimSpace(opts.APIURL)
	if apiURL == "" {
		apiURL = fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	}
	ttl := opts.CacheTTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	client := opts.HTTPClient
	if client == nil {
		client = netutil.NewSafeHTTPClient(netutil.SafeClientOptions{
			Timeout: 8 * time.Second,
		})
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	disabled := opts.Disabled || isUpdateCheckDisabledEnv()

	return &Checker{
		currentVersion: strings.TrimSpace(opts.CurrentVersion),
		repo:           repo,
		apiURL:         apiURL,
		cacheTTL:       ttl,
		httpClient:     client,
		disabled:       disabled,
		nowFn:          nowFn,
	}
}

func isUpdateCheckDisabledEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZEROBLOCKS_DISABLE_UPDATE_CHECK"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// Check returns the cached update status or fetches the latest release from GitHub if expired.
func (c *Checker) Check(ctx context.Context) Status {
	now := c.nowFn()
	if c.disabled {
		return Status{
			CurrentVersion: c.currentVersion,
			CheckedAt:      now,
			Disabled:       true,
		}
	}

	c.mu.RLock()
	if c.cached != nil && now.Before(c.expiresAt) {
		res := *c.cached
		c.mu.RUnlock()
		return res
	}
	c.mu.RUnlock()

	status, ttl := c.fetchLatest(ctx, now)

	c.mu.Lock()
	copyStatus := status
	c.cached = &copyStatus
	c.expiresAt = now.Add(ttl)
	c.mu.Unlock()

	return status
}

func (c *Checker) fetchLatest(ctx context.Context, now time.Time) (Status, time.Duration) {
	base := Status{
		CurrentVersion: c.currentVersion,
		CheckedAt:      now,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL, nil)
	if err != nil {
		base.Error = "failed to build update check request"
		return base, ErrorCacheTTL
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ZeroBlocks/"+c.currentVersion)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		base.Error = "update check unavailable"
		return base, ErrorCacheTTL
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		// Repository has no published releases yet.
		return base, c.cacheTTL
	}
	if resp.StatusCode != http.StatusOK {
		base.Error = fmt.Sprintf("github releases returned status %d", resp.StatusCode)
		return base, ErrorCacheTTL
	}

	body, err := netutil.ReadBodyLimited(resp.Body, maxReleaseBodyBytes)
	if err != nil {
		base.Error = "failed to read release response"
		return base, ErrorCacheTTL
	}

	var rel githubReleasePayload
	if err := json.Unmarshal(body, &rel); err != nil {
		base.Error = "failed to parse release response"
		return base, ErrorCacheTTL
	}

	if rel.Draft || rel.Prerelease || strings.TrimSpace(rel.TagName) == "" {
		return base, c.cacheTTL
	}

	base.LatestVersion = strings.TrimSpace(rel.TagName)
	if strings.HasPrefix(rel.HTMLURL, "https://github.com/") {
		base.ReleaseURL = rel.HTMLURL
	} else {
		base.ReleaseURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", c.repo, base.LatestVersion)
	}
	if rel.PublishedAt != "" {
		if t, parseErr := time.Parse(time.RFC3339, rel.PublishedAt); parseErr == nil {
			utc := t.UTC()
			base.PublishedAt = &utc
		}
	}

	if cmp, ok := CompareSemver(c.currentVersion, base.LatestVersion); ok && cmp < 0 {
		base.UpdateAvailable = true
	}

	return base, c.cacheTTL
}

type semver struct {
	major int
	minor int
	patch int
	pre   string
}

func parseSemver(raw string) (semver, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return semver{}, false
	}
	// Strip build metadata (+...)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return semver{}, false
	}
	return semver{major: maj, minor: min, patch: pat, pre: pre}, true
}

// CompareSemver compares two semantic versions (vMAJOR.MINOR.PATCH[-pre]).
// It returns -1 if a < b, 0 if a == b, 1 if a > b, and ok=false if either is not valid semver.
func CompareSemver(a, b string) (int, bool) {
	va, okA := parseSemver(a)
	vb, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	if va.major != vb.major {
		return cmpInt(va.major, vb.major), true
	}
	if va.minor != vb.minor {
		return cmpInt(va.minor, vb.minor), true
	}
	if va.patch != vb.patch {
		return cmpInt(va.patch, vb.patch), true
	}
	// Pre-release has lower precedence than normal release.
	if va.pre == vb.pre {
		return 0, true
	}
	if va.pre == "" {
		return 1, true
	}
	if vb.pre == "" {
		return -1, true
	}
	return strings.Compare(va.pre, vb.pre), true
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
