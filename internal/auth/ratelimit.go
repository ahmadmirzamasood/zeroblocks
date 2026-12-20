package auth

import (
	"sync"
	"time"
)

type rateEntry struct {
	failures     int
	windowStart  time.Time
	blockedUntil time.Time
}

// RateLimiter tracks failed authentication attempts per key with exponential backoff.
type RateLimiter struct {
	mu          sync.Mutex
	entries     map[string]*rateEntry
	maxAttempts int
	window      time.Duration
	baseBackoff time.Duration
	maxBackoff  time.Duration
	nowFunc     func() time.Time
}

// NewRateLimiter constructs a RateLimiter with sensible defaults for login and setup protection.
func NewRateLimiter(maxAttempts int, window, baseBackoff, maxBackoff time.Duration) *RateLimiter {
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if baseBackoff <= 0 {
		baseBackoff = 30 * time.Second
	}
	if maxBackoff <= 0 {
		maxBackoff = 15 * time.Minute
	}
	return &RateLimiter{
		entries:     make(map[string]*rateEntry),
		maxAttempts: maxAttempts,
		window:      window,
		baseBackoff: baseBackoff,
		maxBackoff:  maxBackoff,
		nowFunc:     func() time.Time { return time.Now().UTC() },
	}
}

// Allow reports whether an attempt for key is permitted right now, and the retry duration if blocked.
func (r *RateLimiter) Allow(key string) (bool, time.Duration) {
	if key == "" {
		return true, 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowFunc()
	entry, ok := r.entries[key]
	if !ok {
		return true, 0
	}
	if now.Before(entry.blockedUntil) {
		return false, entry.blockedUntil.Sub(now)
	}
	if now.Sub(entry.windowStart) > r.window {
		delete(r.entries, key)
		return true, 0
	}
	return true, 0
}

// RecordFailure records a failed attempt for key and applies exponential backoff once maxAttempts is reached.
func (r *RateLimiter) RecordFailure(key string) {
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowFunc()
	entry, ok := r.entries[key]
	if !ok || now.Sub(entry.windowStart) > r.window {
		entry = &rateEntry{
			failures:    0,
			windowStart: now,
		}
		r.entries[key] = entry
	}

	entry.failures++
	if entry.failures >= r.maxAttempts {
		shift := entry.failures - r.maxAttempts
		if shift > 10 {
			shift = 10
		}
		backoff := r.baseBackoff << shift
		if backoff > r.maxBackoff {
			backoff = r.maxBackoff
		}
		entry.blockedUntil = now.Add(backoff)
	}
}

// Reset clears failure tracking for key after a successful authentication.
func (r *RateLimiter) Reset(key string) {
	if key == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.entries, key)
}
