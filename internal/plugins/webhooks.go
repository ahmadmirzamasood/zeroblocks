package plugins

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
)

const (
	// SignatureHeader is the HMAC-SHA256 signature header sent with every outgoing webhook.
	SignatureHeader = "X-ZeroBlocks-Signature"
	// EventHeader identifies the event name on outgoing webhooks.
	EventHeader = "X-ZeroBlocks-Event"
	// DeliveryHeader carries the unique delivery ULID.
	DeliveryHeader = "X-ZeroBlocks-Delivery"
	// TimestampHeader carries the UNIX timestamp (seconds) of the delivery.
	TimestampHeader = "X-ZeroBlocks-Timestamp"

	defaultWebhookMaxAttempts = 3
	defaultWebhookBaseDelay   = 250 * time.Millisecond
)

// ValidWebhookEvents lists the supported outgoing webhook event names.
var ValidWebhookEvents = map[string]bool{
	"post.published": true,
	"post.updated":   true,
	"media.uploaded": true,
	"theme.updated":  true,
	"webhook.test":   true,
}

// WebhookView is the API representation of a configured webhook (never exposing the decrypted secret).
type WebhookView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// WebhookCreateResult returns the created webhook along with its one-time plaintext signing secret.
type WebhookCreateResult struct {
	Webhook WebhookView `json:"webhook"`
	Secret  string      `json:"secret"`
}

// WebhookDeliveryView is the API representation of a webhook delivery log entry.
type WebhookDeliveryView struct {
	ID              string    `json:"id"`
	WebhookID       string    `json:"webhook_id"`
	Event           string    `json:"event"`
	RequestURL      string    `json:"request_url"`
	StatusCode      int       `json:"status_code"`
	Attempts        int       `json:"attempts"`
	Success         bool      `json:"success"`
	ErrorMessage    string    `json:"error_message"`
	ResponseSnippet string    `json:"response_snippet"`
	DurationMs      int64     `json:"duration_ms"`
	CreatedAt       time.Time `json:"created_at"`
}

// WebhookInput is the payload for creating or updating a webhook.
type WebhookInput struct {
	Name    string   `json:"name"`
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Secret  string   `json:"secret,omitempty"`
	Enabled bool     `json:"enabled"`
}

// SignPayload computes the X-ZeroBlocks-Signature header value ("sha256=<hex>").
func SignPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks a received X-ZeroBlocks-Signature header in constant time.
func VerifySignature(secret string, body []byte, signatureHeader string) bool {
	expected := SignPayload(secret, body)
	return hmac.Equal([]byte(expected), []byte(strings.TrimSpace(signatureHeader)))
}

// CreateWebhook creates a new outgoing webhook with an encrypted signing secret (Admin only).
func (s *Service) CreateWebhook(ctx context.Context, actor *auth.Principal, in WebhookInput, ip string) (WebhookCreateResult, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return WebhookCreateResult{}, err
	}
	name, targetURL, events, err := validateWebhookInput(in)
	if err != nil {
		return WebhookCreateResult{}, err
	}

	secret := strings.TrimSpace(in.Secret)
	if secret == "" {
		secret, err = generateWebhookSecret()
		if err != nil {
			return WebhookCreateResult{}, fmt.Errorf("generating webhook secret: %w", err)
		}
	}

	secretEnc, err := s.encryptSecret(secret)
	if err != nil {
		return WebhookCreateResult{}, fmt.Errorf("encrypting webhook secret: %w", err)
	}

	eventsJSON, _ := json.Marshal(events)
	now := time.Now().UTC()
	rec := db.Webhook{
		ID:         db.NewID(),
		Name:       name,
		URL:        targetURL,
		EventsJSON: string(eventsJSON),
		SecretEnc:  secretEnc,
		Enabled:    in.Enabled,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := s.store.CreateWebhook(ctx, rec); err != nil {
		return WebhookCreateResult{}, err
	}

	s.audit(ctx, actor.User.ID, "webhook.created", "webhook", rec.ID, map[string]any{
		"name":   rec.Name,
		"events": events,
	}, ip)

	return WebhookCreateResult{
		Webhook: toWebhookView(rec),
		Secret:  secret,
	}, nil
}

// ListWebhooks returns all configured webhooks (Admin only).
func (s *Service) ListWebhooks(ctx context.Context, actor *auth.Principal) ([]WebhookView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	rows, err := s.store.ListWebhooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toWebhookView(r))
	}
	return out, nil
}

// UpdateWebhook updates a webhook's name, URL, events, enabled state, and optional new secret (Admin only).
func (s *Service) UpdateWebhook(ctx context.Context, actor *auth.Principal, id string, in WebhookInput, ip string) (WebhookView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return WebhookView{}, err
	}
	existing, err := s.store.GetWebhookByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return WebhookView{}, auth.ErrNotFound
		}
		return WebhookView{}, err
	}
	name, targetURL, events, err := validateWebhookInput(in)
	if err != nil {
		return WebhookView{}, err
	}

	secretEnc := existing.SecretEnc
	if newSecret := strings.TrimSpace(in.Secret); newSecret != "" {
		secretEnc, err = s.encryptSecret(newSecret)
		if err != nil {
			return WebhookView{}, fmt.Errorf("encrypting webhook secret: %w", err)
		}
	}

	eventsJSON, _ := json.Marshal(events)
	existing.Name = name
	existing.URL = targetURL
	existing.EventsJSON = string(eventsJSON)
	existing.SecretEnc = secretEnc
	existing.Enabled = in.Enabled
	existing.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateWebhook(ctx, existing); err != nil {
		return WebhookView{}, err
	}
	s.audit(ctx, actor.User.ID, "webhook.updated", "webhook", existing.ID, map[string]any{
		"name":    existing.Name,
		"enabled": existing.Enabled,
	}, ip)

	return toWebhookView(existing), nil
}

// DeleteWebhook deletes a webhook and its delivery logs (Admin only).
func (s *Service) DeleteWebhook(ctx context.Context, actor *auth.Principal, id, ip string) error {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return err
	}
	if err := s.store.DeleteWebhook(ctx, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return auth.ErrNotFound
		}
		return err
	}
	s.audit(ctx, actor.User.ID, "webhook.deleted", "webhook", id, nil, ip)
	return nil
}

// ListWebhookDeliveries returns delivery logs for a specific webhook or all webhooks (Admin only).
func (s *Service) ListWebhookDeliveries(ctx context.Context, actor *auth.Principal, webhookID string, limit int) ([]WebhookDeliveryView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return nil, err
	}
	rows, err := s.store.ListWebhookDeliveries(ctx, webhookID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]WebhookDeliveryView, 0, len(rows))
	for _, r := range rows {
		out = append(out, toDeliveryView(r))
	}
	return out, nil
}

// TestWebhook sends a signed webhook.test delivery synchronously and returns the logged delivery result (Admin only).
func (s *Service) TestWebhook(ctx context.Context, actor *auth.Principal, id string) (WebhookDeliveryView, error) {
	if err := auth.RequireMinRole(actor, auth.RoleAdmin); err != nil {
		return WebhookDeliveryView{}, err
	}
	w, err := s.store.GetWebhookByID(ctx, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return WebhookDeliveryView{}, auth.ErrNotFound
		}
		return WebhookDeliveryView{}, err
	}
	delivery := s.deliverWebhook(ctx, w, "webhook.test", map[string]any{
		"message": "ZeroBlocks test webhook delivery",
		"sent_at": time.Now().UTC().Format(time.RFC3339),
	})
	return toDeliveryView(delivery), nil
}

// DispatchWebhookEvent delivers an event to all enabled webhooks subscribed to eventName.
func (s *Service) DispatchWebhookEvent(ctx context.Context, eventName string, data any) {
	if s == nil {
		return
	}
	hooks, err := s.store.ListEnabledWebhooks(ctx)
	if err != nil {
		s.logger.Error("listing enabled webhooks", "event", eventName, "error", err)
		return
	}
	for _, w := range hooks {
		if !webhookSubscribes(w, eventName) {
			continue
		}
		s.deliverWebhook(ctx, w, eventName, data)
	}
}

func (s *Service) deliverWebhook(ctx context.Context, w db.Webhook, eventName string, data any) db.WebhookDelivery {
	deliveryID := db.NewID()
	now := time.Now().UTC()
	envelope := map[string]any{
		"id":        deliveryID,
		"event":     eventName,
		"timestamp": now.Format(time.RFC3339),
		"data":      data,
	}
	body, _ := json.Marshal(envelope)

	secret, err := s.decryptSecret(w.SecretEnc)
	if err != nil {
		rec := db.WebhookDelivery{
			ID:           deliveryID,
			WebhookID:    w.ID,
			Event:        eventName,
			RequestURL:   w.URL,
			Attempts:     0,
			Success:      false,
			ErrorMessage: "failed to decrypt webhook secret",
			CreatedAt:    now,
		}
		_ = s.store.CreateWebhookDelivery(ctx, rec)
		return rec
	}

	signature := SignPayload(secret, body)
	timestampStr := strconv.FormatInt(now.Unix(), 10)

	start := time.Now()
	var (
		statusCode      int
		attempts        int
		success         bool
		lastErrMsg      string
		responseSnippet string
	)

	for attempt := 1; attempt <= defaultWebhookMaxAttempts; attempt++ {
		attempts = attempt
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
		if reqErr != nil {
			lastErrMsg = reqErr.Error()
			break
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "ZeroBlocks-Webhook/1.0")
		req.Header.Set(SignatureHeader, signature)
		req.Header.Set(EventHeader, eventName)
		req.Header.Set(DeliveryHeader, deliveryID)
		req.Header.Set(TimestampHeader, timestampStr)

		resp, doErr := s.httpClient.Do(req)
		if doErr != nil {
			lastErrMsg = doErr.Error()
			// Never retry SSRF-blocked destinations.
			if errors.Is(doErr, netutil.ErrSSRFBlocked) {
				break
			}
		} else {
			statusCode = resp.StatusCode
			snippetBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			responseSnippet = strings.TrimSpace(string(snippetBytes))

			if statusCode >= 200 && statusCode < 300 {
				success = true
				lastErrMsg = ""
				break
			}
			lastErrMsg = fmt.Sprintf("HTTP %d", statusCode)
			// Only retry 5xx or 429; 4xx client errors are terminal.
			if statusCode >= 400 && statusCode < 500 && statusCode != http.StatusTooManyRequests {
				break
			}
		}

		if attempt < defaultWebhookMaxAttempts {
			delay := s.webhookBaseDelay << (attempt - 1) // exponential backoff: 1x, 2x, ...
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				lastErrMsg = ctx.Err().Error()
				attempt = defaultWebhookMaxAttempts // break outer loop
			case <-timer.C:
			}
		}
	}

	rec := db.WebhookDelivery{
		ID:              deliveryID,
		WebhookID:       w.ID,
		Event:           eventName,
		RequestURL:      w.URL,
		StatusCode:      statusCode,
		Attempts:        attempts,
		Success:         success,
		ErrorMessage:    lastErrMsg,
		ResponseSnippet: responseSnippet,
		DurationMs:      time.Since(start).Milliseconds(),
		CreatedAt:       now,
	}
	_ = s.store.CreateWebhookDelivery(ctx, rec)
	return rec
}

func (s *Service) encryptSecret(plain string) (string, error) {
	if s.secretBox == nil {
		return plain, nil
	}
	return s.secretBox.Encrypt(plain)
}

func (s *Service) decryptSecret(enc string) (string, error) {
	if s.secretBox == nil {
		return enc, nil
	}
	return s.secretBox.Decrypt(enc)
}

func validateWebhookInput(in WebhookInput) (string, string, []string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return "", "", nil, fmt.Errorf("webhook name is required (max 100 chars): %w", auth.ErrValidation)
	}
	targetURL := strings.TrimSpace(in.URL)
	if targetURL == "" {
		return "", "", nil, fmt.Errorf("webhook url is required: %w", auth.ErrValidation)
	}
	if _, err := netutil.ValidateURL(targetURL); err != nil {
		return "", "", nil, fmt.Errorf("invalid or disallowed webhook url: %w: %w", err, auth.ErrValidation)
	}

	seen := make(map[string]bool)
	events := make([]string, 0, len(in.Events))
	for _, ev := range in.Events {
		ev = strings.TrimSpace(ev)
		if ev == "" || seen[ev] {
			continue
		}
		if !ValidWebhookEvents[ev] {
			return "", "", nil, fmt.Errorf("unsupported webhook event %q: %w", ev, auth.ErrValidation)
		}
		seen[ev] = true
		events = append(events, ev)
	}
	if len(events) == 0 {
		return "", "", nil, fmt.Errorf("at least one webhook event is required: %w", auth.ErrValidation)
	}
	return name, targetURL, events, nil
}

func generateWebhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "whsec_" + hex.EncodeToString(buf), nil
}

func webhookSubscribes(w db.Webhook, eventName string) bool {
	var events []string
	_ = json.Unmarshal([]byte(w.EventsJSON), &events)
	for _, ev := range events {
		if ev == eventName {
			return true
		}
	}
	return false
}

func toWebhookView(w db.Webhook) WebhookView {
	var events []string
	_ = json.Unmarshal([]byte(w.EventsJSON), &events)
	if events == nil {
		events = []string{}
	}
	return WebhookView{
		ID:        w.ID,
		Name:      w.Name,
		URL:       w.URL,
		Events:    events,
		Enabled:   w.Enabled,
		CreatedAt: w.CreatedAt,
		UpdatedAt: w.UpdatedAt,
	}
}

func toDeliveryView(d db.WebhookDelivery) WebhookDeliveryView {
	return WebhookDeliveryView{
		ID:              d.ID,
		WebhookID:       d.WebhookID,
		Event:           d.Event,
		RequestURL:      d.RequestURL,
		StatusCode:      d.StatusCode,
		Attempts:        d.Attempts,
		Success:         d.Success,
		ErrorMessage:    d.ErrorMessage,
		ResponseSnippet: d.ResponseSnippet,
		DurationMs:      d.DurationMs,
		CreatedAt:       d.CreatedAt,
	}
}
