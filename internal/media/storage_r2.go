package media

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// R2Config configures the pure-Go Cloudflare R2 / S3-compatible StorageProvider.
type R2Config struct {
	AccountID       string
	Endpoint        string // Optional override; defaults to https://<AccountID>.r2.cloudflarestorage.com
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Region          string // Defaults to "auto" for Cloudflare R2
	PublicBaseURL   string // Optional public custom domain / r2.dev base URL
	HTTPClient      *http.Client
}

// R2Storage implements StorageProvider against Cloudflare R2 (or any S3-compatible endpoint)
// using pure-Go AWS Signature Version 4 signing with zero external SDK dependencies.
type R2Storage struct {
	endpoint        string
	bucket          string
	accessKeyID     string
	secretAccessKey string
	region          string
	publicBaseURL   string
	client          *http.Client
	nowFunc         func() time.Time
}

// NewR2Storage validates cfg and returns an R2Storage provider.
func NewR2Storage(cfg R2Config) (*R2Storage, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		if strings.TrimSpace(cfg.AccountID) == "" {
			return nil, errors.New("R2 storage requires either account_id or endpoint")
		}
		endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", strings.TrimSpace(cfg.AccountID))
	}
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("R2 storage requires a bucket name")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, errors.New("R2 storage requires access_key_id and secret_access_key")
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "auto"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &R2Storage{
		endpoint:        endpoint,
		bucket:          strings.TrimSpace(cfg.Bucket),
		accessKeyID:     strings.TrimSpace(cfg.AccessKeyID),
		secretAccessKey: strings.TrimSpace(cfg.SecretAccessKey),
		region:          region,
		publicBaseURL:   strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"),
		client:          client,
		nowFunc:         func() time.Time { return time.Now().UTC() },
	}, nil
}

// Driver returns "r2".
func (s *R2Storage) Driver() string {
	return "r2"
}

// Put uploads an object to Cloudflare R2 via signed HTTP PUT.
func (s *R2Storage) Put(ctx context.Context, key string, r io.Reader, _ int64, contentType string) error {
	cleaned, err := ValidateStorageKey(key)
	if err != nil {
		return err
	}
	payload, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("reading upload payload: %w", err)
	}
	payloadHash := sha256Hex(payload)

	targetURL, err := s.objectURL(cleaned)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("building R2 put request: %w", err)
	}
	req.ContentLength = int64(len(payload))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.signRequest(req, payloadHash)

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("executing R2 put: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("R2 put failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// Get downloads an object from Cloudflare R2 via signed HTTP GET.
func (s *R2Storage) Get(ctx context.Context, key string) (io.ReadCloser, string, error) {
	cleaned, err := ValidateStorageKey(key)
	if err != nil {
		return nil, "", err
	}
	targetURL, err := s.objectURL(cleaned)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("building R2 get request: %w", err)
	}
	s.signRequest(req, sha256Hex(nil))

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("executing R2 get: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		return nil, "", os.ErrNotExist
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		_ = resp.Body.Close()
		return nil, "", fmt.Errorf("R2 get failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return resp.Body, ct, nil
}

// Delete removes an object from Cloudflare R2 via signed HTTP DELETE.
func (s *R2Storage) Delete(ctx context.Context, key string) error {
	cleaned, err := ValidateStorageKey(key)
	if err != nil {
		return err
	}
	targetURL, err := s.objectURL(cleaned)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, targetURL, nil)
	if err != nil {
		return fmt.Errorf("building R2 delete request: %w", err)
	}
	s.signRequest(req, sha256Hex(nil))

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("executing R2 delete: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound || (resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return fmt.Errorf("R2 delete failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
}

// R2Object describes a single object returned by ListObjectsV2.
type R2Object struct {
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
	ETag         string    `json:"etag,omitempty"`
}

// List lists objects in the R2 bucket matching prefix via S3 ListObjectsV2.
func (s *R2Storage) List(ctx context.Context, prefix string) ([]R2Object, error) {
	base, err := url.Parse(s.endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid R2 endpoint: %w", err)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + url.PathEscape(s.bucket)

	// Build canonically sorted query string required by SigV4.
	params := url.Values{}
	params.Set("list-type", "2")
	if p := strings.TrimLeft(strings.TrimSpace(prefix), "/"); p != "" {
		params.Set("prefix", p)
	}
	base.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("building R2 list request: %w", err)
	}
	s.signRequest(req, sha256Hex(nil))

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing R2 list: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("R2 list failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed struct {
		Contents []struct {
			Key          string `xml:"Key"`
			Size         int64  `xml:"Size"`
			LastModified string `xml:"LastModified"`
			ETag         string `xml:"ETag"`
		} `xml:"Contents"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decoding R2 list response: %w", err)
	}

	out := make([]R2Object, 0, len(parsed.Contents))
	for _, c := range parsed.Contents {
		var lm time.Time
		if c.LastModified != "" {
			if t, parseErr := time.Parse(time.RFC3339Nano, c.LastModified); parseErr == nil {
				lm = t.UTC()
			} else if t, parseErr := time.Parse(time.RFC3339, c.LastModified); parseErr == nil {
				lm = t.UTC()
			}
		}
		out = append(out, R2Object{
			Key:          c.Key,
			Size:         c.Size,
			LastModified: lm,
			ETag:         strings.Trim(c.ETag, `"`),
		})
	}
	return out, nil
}

// PublicURL returns the configured public R2 URL or falls back to the app's /media proxy path.
func (s *R2Storage) PublicURL(key string) string {
	cleaned := strings.TrimLeft(key, "/")
	if s.publicBaseURL != "" {
		return s.publicBaseURL + "/" + cleaned
	}
	return "/media/" + cleaned
}

func (s *R2Storage) objectURL(key string) (string, error) {
	base, err := url.Parse(s.endpoint)
	if err != nil {
		return "", fmt.Errorf("invalid R2 endpoint: %w", err)
	}
	escapedBucket := url.PathEscape(s.bucket)
	segments := strings.Split(key, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + escapedBucket + "/" + strings.Join(segments, "/")
	return base.String(), nil
}

func (s *R2Storage) signRequest(req *http.Request, payloadHash string) {
	now := s.nowFunc().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	host := req.URL.Host
	req.Host = host

	headersToSign := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headersToSign["content-type"] = ct
	}

	keys := make([]string, 0, len(headersToSign))
	for k := range headersToSign {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonHeaders strings.Builder
	for _, k := range keys {
		canonHeaders.WriteString(k)
		canonHeaders.WriteByte(':')
		canonHeaders.WriteString(strings.TrimSpace(headersToSign[k]))
		canonHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		req.URL.RawQuery,
		canonHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKeyID, credentialScope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authHeader)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}
