package netutil

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateIPBlocksRestrictedRanges(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"::1",
		"::ffff:127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.1.10",
		"169.254.169.254",
		"::ffff:169.254.169.254",
		"fe80::1",
		"fc00::1",
		"fd12:3456::1",
		"0.0.0.0",
		"::",
		"100.64.0.1",
		"224.0.0.1",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse IP %q", raw)
		}
		if err := ValidateIP(ip); !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("ValidateIP(%s) = %v, want ErrSSRFBlocked", raw, err)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:4700:4700::1111",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if err := ValidateIP(ip); err != nil {
			t.Errorf("ValidateIP(%s) = %v, want nil", raw, err)
		}
	}
}

func TestSafeHTTPClientBlocksLoopbackAndMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secret-internal-data"))
	}))
	defer srv.Close()

	client := NewSafeHTTPClient(SafeClientOptions{
		Timeout:     2 * time.Second,
		DialTimeout: 1 * time.Second,
	})

	targets := []string{
		srv.URL + "/image.png",
		"http://127.0.0.1/secret.jpg",
		"http://[::1]/secret.jpg",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal.png",
		"http://192.168.1.1/admin.png",
		"http://localhost/test.png",
		"file:///etc/passwd",
	}

	for _, target := range targets {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatalf("creating request for %s: %v", target, err)
		}
		resp, err := client.Do(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("GET %s returned err=%v, want ErrSSRFBlocked", target, err)
		}
	}
}

func TestReadBodyLimited(t *testing.T) {
	data, err := ReadBodyLimited(bytes.NewReader([]byte("hello")), 10)
	if err != nil || string(data) != "hello" {
		t.Fatalf("ReadBodyLimited small = (%q, %v), want (hello, nil)", string(data), err)
	}

	_, err = ReadBodyLimited(bytes.NewReader(bytes.Repeat([]byte("a"), 11)), 10)
	if !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("ReadBodyLimited oversize = %v, want ErrResponseTooLarge", err)
	}
}
