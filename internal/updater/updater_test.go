package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"v0.1.0", "v0.2.0", -1, true},
		{"v1.0.0", "v1.0.0", 0, true},
		{"v1.2.0", "v1.1.9", 1, true},
		{"1.0.0-rc.1", "1.0.0", -1, true},
		{"v1.0.0", "v1.0.0-alpha", 1, true},
		{"dev", "v1.0.0", 0, false},
		{"v1.0.0", "not-a-version", 0, false},
	}

	for _, tc := range cases {
		got, ok := CompareSemver(tc.a, tc.b)
		if ok != tc.ok || got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCheckerCachesFor24Hours(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":     "v1.2.0",
			"html_url":     "https://github.com/ahmadmirzamasood/zeroblocks/releases/tag/v1.2.0",
			"published_at": "2026-12-20T12:00:00Z",
		})
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	checker := NewChecker(Options{
		CurrentVersion: "v1.0.0",
		APIURL:         srv.URL,
		HTTPClient:     srv.Client(),
		Now:            func() time.Time { return now },
	})

	s1 := checker.Check(context.Background())
	if !s1.UpdateAvailable || s1.LatestVersion != "v1.2.0" {
		t.Fatalf("unexpected initial status: %+v", s1)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// 12 hours later: still cached.
	now = now.Add(12 * time.Hour)
	s2 := checker.Check(context.Background())
	if !s2.UpdateAvailable || hits.Load() != 1 {
		t.Fatalf("expected cached status with 1 HTTP hit, got hits=%d status=%+v", hits.Load(), s2)
	}

	// 25 hours after initial check: cache expired, re-fetched.
	now = now.Add(13 * time.Hour)
	_ = checker.Check(context.Background())
	if hits.Load() != 2 {
		t.Fatalf("expected 2 HTTP hits after 24h TTL, got %d", hits.Load())
	}
}

func TestCheckerDevVersionDoesNotNag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9",
			"html_url": "https://github.com/ahmadmirzamasood/zeroblocks/releases/tag/v9.9.9",
		})
	}))
	defer srv.Close()

	checker := NewChecker(Options{
		CurrentVersion: "dev",
		APIURL:         srv.URL,
		HTTPClient:     srv.Client(),
	})

	st := checker.Check(context.Background())
	if st.UpdateAvailable {
		t.Fatalf("expected dev version not to flag update_available, got %+v", st)
	}
	if st.LatestVersion != "v9.9.9" {
		t.Fatalf("expected latest_version v9.9.9, got %q", st.LatestVersion)
	}
}

func TestCheckerDisabled(t *testing.T) {
	checker := NewChecker(Options{
		CurrentVersion: "v0.1.0",
		Disabled:       true,
	})
	st := checker.Check(context.Background())
	if !st.Disabled || st.UpdateAvailable {
		t.Fatalf("expected disabled status, got %+v", st)
	}
}
