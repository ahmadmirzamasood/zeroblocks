package themes

import (
	"sync"
	"time"
)

const (
	defaultHTMLCacheTTL = 5 * time.Minute
	maxHTMLCacheEntries = 512
)

// CachedPage stores a rendered HTML page payload and its HTTP status code.
type CachedPage struct {
	HTML      []byte
	Status    int
	ExpiresAt time.Time
}

// HTMLCache is a thread-safe in-memory per-page HTML cache with TTL and full invalidation.
type HTMLCache struct {
	mu      sync.RWMutex
	ttl     time.Duration
	entries map[string]CachedPage
}

// NewHTMLCache creates an HTMLCache with the given TTL (defaults to 5 minutes).
func NewHTMLCache(ttl time.Duration) *HTMLCache {
	if ttl <= 0 {
		ttl = defaultHTMLCacheTTL
	}
	return &HTMLCache{
		ttl:     ttl,
		entries: make(map[string]CachedPage),
	}
}

// Get retrieves a non-expired cached page for key.
func (c *HTMLCache) Get(key string) (CachedPage, bool) {
	c.mu.RLock()
	p, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || time.Now().UTC().After(p.ExpiresAt) {
		return CachedPage{}, false
	}
	return p, true
}

// Set stores a rendered page under key.
func (c *HTMLCache) Set(key string, status int, html []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxHTMLCacheEntries {
		// Evict expired entries first; if still full, reset map to bound memory.
		now := time.Now().UTC()
		for k, v := range c.entries {
			if now.After(v.ExpiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= maxHTMLCacheEntries {
			c.entries = make(map[string]CachedPage)
		}
	}
	cp := make([]byte, len(html))
	copy(cp, html)
	c.entries[key] = CachedPage{
		HTML:      cp,
		Status:    status,
		ExpiresAt: time.Now().UTC().Add(c.ttl),
	}
}

// Invalidate clears all cached HTML entries.
func (c *HTMLCache) Invalidate() {
	c.mu.Lock()
	c.entries = make(map[string]CachedPage)
	c.mu.Unlock()
}

// Size returns the current number of entries in the cache.
func (c *HTMLCache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}
