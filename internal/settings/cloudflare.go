package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

const (
	defaultCloudflareAPIBase  = "https://api.cloudflare.com/client/v4"
	defaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
)

// ErrCaptchaFailed is returned when Turnstile verification fails or token is missing.
var ErrCaptchaFailed = errors.New("captcha verification failed")

// CachePurger abstracts edge CDN cache invalidation (V1: Cloudflare CDN).
type CachePurger interface {
	PurgeAll(ctx context.Context) error
	PurgeURLs(ctx context.Context, urls []string) error
}

// CaptchaProvider abstracts human verification challenges (V1: Cloudflare Turnstile).
type CaptchaProvider interface {
	Verify(ctx context.Context, token, remoteIP string) error
}

// CloudflareCachePurger implements CachePurger against the Cloudflare Zone Purge API.
type CloudflareCachePurger struct {
	ZoneID     string
	APIToken   string
	APIBaseURL string
	HTTPClient *http.Client
}

// PurgeAll purges the entire Cloudflare zone cache.
func (c *CloudflareCachePurger) PurgeAll(ctx context.Context) error {
	return c.purgePayload(ctx, map[string]any{"purge_everything": true})
}

// PurgeURLs purges specific absolute URLs from the Cloudflare zone cache.
func (c *CloudflareCachePurger) PurgeURLs(ctx context.Context, urls []string) error {
	if len(urls) == 0 {
		return c.PurgeAll(ctx)
	}
	return c.purgePayload(ctx, map[string]any{"files": urls})
}

func (c *CloudflareCachePurger) purgePayload(ctx context.Context, payload map[string]any) error {
	zoneID := strings.TrimSpace(c.ZoneID)
	token := strings.TrimSpace(c.APIToken)
	if zoneID == "" || token == "" {
		return errors.New("cloudflare zone_id and api_token are required for cache purge")
	}
	base := strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if base == "" {
		base = defaultCloudflareAPIBase
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshaling purge payload: %w", err)
	}
	endpoint := fmt.Sprintf("%s/zones/%s/purge_cache", base, url.PathEscape(zoneID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("building cloudflare purge request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("calling cloudflare purge api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("cloudflare purge returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && !parsed.Success {
		return fmt.Errorf("cloudflare purge rejected: %s", strings.TrimSpace(string(body)))
	}
	return nil
}

// CloudflareTurnstile implements CaptchaProvider using Cloudflare Turnstile siteverify.
type CloudflareTurnstile struct {
	SecretKey  string
	VerifyURL  string
	HTTPClient *http.Client
}

// Verify validates a Turnstile response token against Cloudflare's siteverify endpoint.
func (t *CloudflareTurnstile) Verify(ctx context.Context, token, remoteIP string) error {
	secret := strings.TrimSpace(t.SecretKey)
	if secret == "" {
		return nil
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("%w: missing turnstile token", ErrCaptchaFailed)
	}
	verifyURL := strings.TrimSpace(t.VerifyURL)
	if verifyURL == "" {
		verifyURL = defaultTurnstileVerifyURL
	}
	client := t.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}

	form := url.Values{}
	form.Set("secret", secret)
	form.Set("response", token)
	if ip := strings.TrimSpace(remoteIP); ip != "" {
		form.Set("remoteip", ip)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("building turnstile verify request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("verifying turnstile token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var parsed struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&parsed); err != nil {
		return fmt.Errorf("%w: invalid turnstile response", ErrCaptchaFailed)
	}
	if !parsed.Success {
		return fmt.Errorf("%w: %s", ErrCaptchaFailed, strings.Join(parsed.ErrorCodes, ","))
	}
	return nil
}

// PurgeCDNCache purges Cloudflare CDN cache if Cloudflare integration is enabled and configured.
func (s *Service) PurgeCDNCache(ctx context.Context, urls []string) error {
	if s.purger != nil {
		if len(urls) == 0 {
			return s.purger.PurgeAll(ctx)
		}
		return s.purger.PurgeURLs(ctx, urls)
	}
	cf := s.GetCloudflareConfig(ctx)
	if !cf.Enabled || cf.ZoneID == "" || cf.APIToken == "" {
		return nil
	}
	purger := &CloudflareCachePurger{
		ZoneID:     cf.ZoneID,
		APIToken:   cf.APIToken,
		HTTPClient: s.httpClient,
	}
	if len(urls) == 0 {
		return purger.PurgeAll(ctx)
	}
	return purger.PurgeURLs(ctx, urls)
}

// PurgeCDNCacheManual triggers a full Cloudflare CDN cache purge (Admin only).
func (s *Service) PurgeCDNCacheManual(ctx context.Context, actor *auth.Principal, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	if s.purger == nil {
		cf := s.GetCloudflareConfig(ctx)
		if !cf.Enabled || cf.ZoneID == "" || cf.APIToken == "" {
			return fmt.Errorf("cloudflare CDN cache purge is not configured: %w", auth.ErrValidation)
		}
	}
	if err := s.PurgeCDNCache(ctx, nil); err != nil {
		return err
	}
	return nil
}

// VerifyCaptcha checks Turnstile when Cloudflare Turnstile is enabled; returns nil when disabled.
func (s *Service) VerifyCaptcha(ctx context.Context, token, remoteIP string) error {
	if s.captcha != nil {
		return s.captcha.Verify(ctx, token, remoteIP)
	}
	cf := s.GetCloudflareConfig(ctx)
	if !cf.Enabled || cf.TurnstileSiteKey == "" || cf.TurnstileSecret == "" {
		return nil
	}
	verifier := &CloudflareTurnstile{
		SecretKey:  cf.TurnstileSecret,
		HTTPClient: s.httpClient,
	}
	return verifier.Verify(ctx, token, remoteIP)
}
