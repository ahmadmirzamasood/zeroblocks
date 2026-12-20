// Package netutil provides shared network security primitives including an
// SSRF-hardened outbound HTTP client used by the XML media importer and webhooks.
package netutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultTimeout is the default request timeout for outbound HTTP calls.
	DefaultTimeout = 15 * time.Second
	// DefaultDialTimeout is the default TCP dial timeout.
	DefaultDialTimeout = 5 * time.Second
	// DefaultMaxRedirects caps redirect chains for outbound requests.
	DefaultMaxRedirects = 5
	// DefaultMaxResponseBytes caps response body reads at 20 MiB.
	DefaultMaxResponseBytes int64 = 20 << 20
)

var (
	// ErrSSRFBlocked indicates a request targeted a disallowed scheme, host, or IP range.
	ErrSSRFBlocked = errors.New("outbound request blocked by SSRF policy")
	// ErrTooManyRedirects indicates a response exceeded the redirect hop limit.
	ErrTooManyRedirects = errors.New("too many redirects")
	// ErrResponseTooLarge indicates an HTTP response body exceeded the configured size cap.
	ErrResponseTooLarge = errors.New("response body exceeds maximum allowed size")
)

var blockedCIDRs []*net.IPNet

func init() {
	cidrs := []string{
		"0.0.0.0/8",      // "This" network / unspecified
		"10.0.0.0/8",     // RFC1918 private
		"100.64.0.0/10",  // RFC6598 CGNAT / shared address space
		"127.0.0.0/8",    // IPv4 loopback
		"169.254.0.0/16", // Link-local & cloud metadata (169.254.169.254)
		"172.16.0.0/12",  // RFC1918 private
		"192.0.0.0/24",   // IETF protocol assignments
		"192.168.0.0/16", // RFC1918 private
		"198.18.0.0/15",  // Benchmarking
		"224.0.0.0/4",    // Multicast
		"240.0.0.0/4",    // Reserved / broadcast
		"::/128",         // IPv6 unspecified
		"::1/128",        // IPv6 loopback
		"fc00::/7",       // IPv6 unique local (ULA)
		"fe80::/10",      // IPv6 link-local
		"ff00::/8",       // IPv6 multicast
	}
	for _, raw := range cidrs {
		_, ipNet, err := net.ParseCIDR(raw)
		if err != nil {
			panic(fmt.Sprintf("invalid blocked CIDR %q: %v", raw, err))
		}
		blockedCIDRs = append(blockedCIDRs, ipNet)
	}
}

// SafeClientOptions configures the SSRF-hardened HTTP client.
type SafeClientOptions struct {
	Timeout      time.Duration
	DialTimeout  time.Duration
	MaxRedirects int
	Resolver     *net.Resolver
}

// ValidateIP returns ErrSSRFBlocked if ip is nil or belongs to any loopback,
// RFC1918 private, link-local/metadata, unspecified, ULA, CGNAT, or multicast range.
func ValidateIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("%w: empty IP address", ErrSSRFBlocked)
	}
	// Unwrap IPv4-mapped IPv6 addresses (e.g. ::ffff:127.0.0.1 or ::ffff:169.254.169.254).
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return fmt.Errorf("%w: IP %s is in a restricted range", ErrSSRFBlocked, ip.String())
	}
	for _, network := range blockedCIDRs {
		if network.Contains(ip) {
			return fmt.Errorf("%w: IP %s is in blocked CIDR %s", ErrSSRFBlocked, ip.String(), network.String())
		}
	}
	return nil
}

// ValidateURL verifies that rawURL uses http or https, has a non-empty host,
// and does not directly specify a blocked IP literal or localhost hostname.
func ValidateURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid url: %w", ErrSSRFBlocked, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrSSRFBlocked, u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: missing host", ErrSSRFBlocked)
	}
	lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") || lowerHost == "metadata.google.internal" {
		return nil, fmt.Errorf("%w: restricted hostname %q", ErrSSRFBlocked, host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if err := ValidateIP(ip); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// NewSafeHTTPClient constructs an *http.Client hardened against SSRF, DNS rebinding,
// unbounded redirects, and hanging connections.
func NewSafeHTTPClient(opts SafeClientOptions) *http.Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	dialTimeout := opts.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = DefaultDialTimeout
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = DefaultMaxRedirects
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}

	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy:                 nil, // Never inherit untrusted proxy environment variables.
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid dial address %q", ErrSSRFBlocked, addr)
			}

			// Fast-path IP literals.
			if ip := net.ParseIP(host); ip != nil {
				if err := ValidateIP(ip); err != nil {
					return nil, err
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}

			lowerHost := strings.ToLower(strings.TrimSuffix(host, "."))
			if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") || lowerHost == "metadata.google.internal" {
				return nil, fmt.Errorf("%w: restricted hostname %q", ErrSSRFBlocked, host)
			}

			ips, err := resolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("resolving host %q: %w", host, err)
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("%w: no IP addresses resolved for %q", ErrSSRFBlocked, host)
			}

			// Validate ALL resolved IPs before dialing to prevent partial-bypass or rebinding.
			for _, ipAddr := range ips {
				if err := ValidateIP(ipAddr.IP); err != nil {
					return nil, err
				}
			}

			var lastErr error
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: &safeRoundTripper{base: transport},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("%w: exceeded %d hops", ErrTooManyRedirects, maxRedirects)
			}
			if _, err := ValidateURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

type safeRoundTripper struct {
	base http.RoundTripper
}

func (s *safeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("%w: nil request URL", ErrSSRFBlocked)
	}
	if _, err := ValidateURL(req.URL.String()); err != nil {
		return nil, err
	}
	return s.base.RoundTrip(req)
}

// ReadBodyLimited reads up to maxBytes from r, returning ErrResponseTooLarge if exceeded.
func ReadBodyLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrResponseTooLarge
	}
	return data, nil
}
