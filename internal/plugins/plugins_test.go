package plugins_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
	"github.com/ahmadmirzamasood/zeroblocks/internal/config"
	"github.com/ahmadmirzamasood/zeroblocks/internal/db"
	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
	"github.com/ahmadmirzamasood/zeroblocks/internal/plugins"
)

// --- Minimal spec-compliant WebAssembly binary builders (pure Go, zero external tools) ---

func encodeULEB128(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			break
		}
	}
	return out
}

func encodeSLEB128Int64(v int64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
			out = append(out, b)
			break
		}
		out = append(out, b|0x80)
	}
	return out
}

func wasmSection(id byte, payload []byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte(id)
	buf.Write(encodeULEB128(uint32(len(payload))))
	buf.Write(payload)
	return buf.Bytes()
}

func wasmString(s string) []byte {
	var buf bytes.Buffer
	buf.Write(encodeULEB128(uint32(len(s))))
	buf.WriteString(s)
	return buf.Bytes()
}

// buildInfiniteLoopWASM builds a WASM module exporting hookName() that loops forever.
func buildInfiniteLoopWASM(hookName string) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}) // \0asm v1

	// Type section: 1 func () -> ()
	out.Write(wasmSection(1, []byte{0x01, 0x60, 0x00, 0x00}))
	// Function section: 1 func of type 0
	out.Write(wasmSection(3, []byte{0x01, 0x00}))
	// Export section: export hookName -> func 0
	var exp bytes.Buffer
	exp.WriteByte(0x01)
	exp.Write(wasmString(hookName))
	exp.Write([]byte{0x00, 0x00})
	out.Write(wasmSection(7, exp.Bytes()))
	// Code section: 1 func body: 0 locals, loop (blocktype empty), br 0, end, end
	body := []byte{0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b}
	var code bytes.Buffer
	code.WriteByte(0x01)
	code.Write(encodeULEB128(uint32(len(body))))
	code.Write(body)
	out.Write(wasmSection(10, code.Bytes()))
	return out.Bytes()
}

// buildOversizedMemoryWASM builds a WASM module requesting minPages of linear memory.
func buildOversizedMemoryWASM(hookName string, minPages uint32) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	// Type section: () -> ()
	out.Write(wasmSection(1, []byte{0x01, 0x60, 0x00, 0x00}))
	// Function section: 1 func of type 0
	out.Write(wasmSection(3, []byte{0x01, 0x00}))
	// Memory section: 1 memory with min=minPages
	var mem bytes.Buffer
	mem.WriteByte(0x01)
	mem.WriteByte(0x00) // no max
	mem.Write(encodeULEB128(minPages))
	out.Write(wasmSection(5, mem.Bytes()))
	// Export section
	var exp bytes.Buffer
	exp.WriteByte(0x01)
	exp.Write(wasmString(hookName))
	exp.Write([]byte{0x00, 0x00})
	out.Write(wasmSection(7, exp.Bytes()))
	// Code section: empty body
	out.Write(wasmSection(10, []byte{0x01, 0x02, 0x00, 0x0b}))
	return out.Bytes()
}

// buildLogCallerWASM builds a WASM module that imports zeroblocks.zb_log and calls it with msg.
func buildLogCallerWASM(hookName, msg string) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	// Type section: type 0 = (i32, i32) -> i32, type 1 = () -> ()
	out.Write(wasmSection(1, []byte{
		0x02,
		0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7f,
		0x60, 0x00, 0x00,
	}))
	// Import section: zeroblocks.zb_log (func type 0)
	var imp bytes.Buffer
	imp.WriteByte(0x01)
	imp.Write(wasmString("zeroblocks"))
	imp.Write(wasmString("zb_log"))
	imp.Write([]byte{0x00, 0x00})
	out.Write(wasmSection(2, imp.Bytes()))
	// Function section: 1 defined func (index 1) of type 1
	out.Write(wasmSection(3, []byte{0x01, 0x01}))
	// Memory section: 1 page
	out.Write(wasmSection(5, []byte{0x01, 0x00, 0x01}))
	// Export section: memory (0) + hookName (func 1)
	var exp bytes.Buffer
	exp.WriteByte(0x02)
	exp.Write(wasmString("memory"))
	exp.Write([]byte{0x02, 0x00})
	exp.Write(wasmString(hookName))
	exp.Write([]byte{0x00, 0x01})
	out.Write(wasmSection(7, exp.Bytes()))
	// Code section: i32.const 0, i32.const len(msg), call 0, drop, end
	var body bytes.Buffer
	body.WriteByte(0x00) // 0 locals
	body.WriteByte(0x41)
	body.Write(encodeULEB128(0))
	body.WriteByte(0x41)
	body.Write(encodeULEB128(uint32(len(msg))))
	body.Write([]byte{0x10, 0x00, 0x1a, 0x0b})
	var code bytes.Buffer
	code.WriteByte(0x01)
	code.Write(encodeULEB128(uint32(body.Len())))
	code.Write(body.Bytes())
	out.Write(wasmSection(10, code.Bytes()))
	// Data section: write msg at offset 0
	var data bytes.Buffer
	data.WriteByte(0x01)
	data.Write([]byte{0x00, 0x41, 0x00, 0x0b}) // active mem 0, offset 0
	data.Write(encodeULEB128(uint32(len(msg))))
	data.WriteString(msg)
	out.Write(wasmSection(11, data.Bytes()))
	return out.Bytes()
}

// buildRenderOutputWASM builds a WASM module exporting hookName() -> i64 returning snippet at offset 0.
func buildRenderOutputWASM(hookName, snippet string) []byte {
	var out bytes.Buffer
	out.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	// Type section: () -> i64
	out.Write(wasmSection(1, []byte{0x01, 0x60, 0x00, 0x01, 0x7e}))
	// Function section: 1 func of type 0
	out.Write(wasmSection(3, []byte{0x01, 0x00}))
	// Memory section: 1 page
	out.Write(wasmSection(5, []byte{0x01, 0x00, 0x01}))
	// Export section: memory + hookName
	var exp bytes.Buffer
	exp.WriteByte(0x02)
	exp.Write(wasmString("memory"))
	exp.Write([]byte{0x02, 0x00})
	exp.Write(wasmString(hookName))
	exp.Write([]byte{0x00, 0x00})
	out.Write(wasmSection(7, exp.Bytes()))
	// Code section: i64.const ((0 << 32) | len(snippet)), end
	var body bytes.Buffer
	body.WriteByte(0x00)
	body.WriteByte(0x42) // i64.const
	body.Write(encodeSLEB128Int64(int64(len(snippet))))
	body.WriteByte(0x0b)
	var code bytes.Buffer
	code.WriteByte(0x01)
	code.Write(encodeULEB128(uint32(body.Len())))
	code.Write(body.Bytes())
	out.Write(wasmSection(10, code.Bytes()))
	// Data section: write snippet at offset 0
	var data bytes.Buffer
	data.WriteByte(0x01)
	data.Write([]byte{0x00, 0x41, 0x00, 0x0b})
	data.Write(encodeULEB128(uint32(len(snippet))))
	data.WriteString(snippet)
	out.Write(wasmSection(11, data.Bytes()))
	return out.Bytes()
}

func makeZipBytes(t *testing.T, entries map[string][]byte, symlinks map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	for name, target := range symlinks {
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		hdr.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("create symlink entry %s: %v", name, err)
		}
		_, _ = w.Write([]byte(target))
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func newTestPluginEnv(t *testing.T, httpClient *http.Client) (*plugins.Service, *auth.Principal, string) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), config.Config{DataDir: dir})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	key, err := auth.LoadOrCreateMasterKey("test-master-key-phase5", dir)
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}

	svc, err := plugins.NewService(plugins.ServiceOptions{
		Store:            db.NewStore(database),
		SecretBox:        box,
		PluginsDir:       filepath.Join(dir, "plugins"),
		HTTPClient:       httpClient,
		WebhookBaseDelay: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new plugins service: %v", err)
	}

	admin := &auth.Principal{
		User: auth.UserView{
			ID:       db.NewID(),
			Username: "admin",
			Role:     auth.RoleAdmin,
		},
	}
	return svc, admin, dir
}

func TestWASMTimeoutTermination(t *testing.T) {
	wasmBytes := buildInfiniteLoopWASM(plugins.HookOnPostPublish)
	start := time.Now()
	_, err := plugins.ExecuteWASMHook(context.Background(), plugins.SandboxOptions{
		PluginID:  "infinite-loop",
		WASMBytes: wasmBytes,
		HookName:  plugins.HookOnPostPublish,
		Timeout:   80 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, plugins.ErrExecutionTimeout) {
		t.Fatalf("expected ErrExecutionTimeout, got: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestWASMMemoryLimitTermination(t *testing.T) {
	// Request 32 pages (2 MiB) when sandbox cap is 4 pages (256 KiB).
	wasmBytes := buildOversizedMemoryWASM(plugins.HookOnPostPublish, 32)
	_, err := plugins.ExecuteWASMHook(context.Background(), plugins.SandboxOptions{
		PluginID:         "mem-hog",
		WASMBytes:        wasmBytes,
		HookName:         plugins.HookOnPostPublish,
		MemoryLimitPages: 4,
		Timeout:          500 * time.Millisecond,
	})
	if !errors.Is(err, plugins.ErrMemoryLimitExceeded) {
		t.Fatalf("expected ErrMemoryLimitExceeded, got: %v", err)
	}
}

func TestWASMCapabilityEnforcement(t *testing.T) {
	wasmBytes := buildLogCallerWASM(plugins.HookOnPostPublish, "hello from plugin")

	// Without admin grant, calling zb_log must fail with ErrCapabilityDenied.
	_, err := plugins.ExecuteWASMHook(context.Background(), plugins.SandboxOptions{
		PluginID:            "logger-plugin",
		WASMBytes:           wasmBytes,
		HookName:            plugins.HookOnPostPublish,
		DeclaredPermissions: []string{plugins.CapLog},
		GrantedPermissions:  nil,
	})
	if !errors.Is(err, plugins.ErrCapabilityDenied) {
		t.Fatalf("expected ErrCapabilityDenied when capability not granted, got: %v", err)
	}

	// With both declared AND granted capability, execution succeeds and captures log.
	res, err := plugins.ExecuteWASMHook(context.Background(), plugins.SandboxOptions{
		PluginID:            "logger-plugin",
		WASMBytes:           wasmBytes,
		HookName:            plugins.HookOnPostPublish,
		DeclaredPermissions: []string{plugins.CapLog},
		GrantedPermissions:  []string{plugins.CapLog},
	})
	if err != nil {
		t.Fatalf("expected success with granted capability, got: %v", err)
	}
	if len(res.Logs) != 1 || res.Logs[0] != "hello from plugin" {
		t.Fatalf("unexpected plugin logs: %#v", res.Logs)
	}
}

func TestPluginInstallRenderHooksAndSanitization(t *testing.T) {
	svc, admin, _ := newTestPluginEnv(t, nil)
	ctx := context.Background()

	// Plugin outputs both safe meta tag and an XSS script tag; bluemonday must strip <script>.
	wasmBytes := buildRenderOutputWASM(plugins.HookOnRenderHead, `<meta name="generator" content="ZeroBlocks"><script>alert(1)</script>`)
	manifest := `{"id":"seo-meta","name":"SEO Meta","version":"1.0.0","entrypoint":"plugin.wasm","permissions":["log"],"hooks":["onRenderHead"]}`
	zipBytes := makeZipBytes(t, map[string][]byte{
		"plugin.json": []byte(manifest),
		"plugin.wasm": wasmBytes,
	}, nil)

	installed, err := svc.InstallPluginZip(ctx, admin, bytes.NewReader(zipBytes), int64(len(zipBytes)), "127.0.0.1")
	if err != nil {
		t.Fatalf("install plugin zip: %v", err)
	}
	if installed.Enabled {
		t.Fatal("newly installed plugin must start disabled")
	}
	if len(installed.GrantedPermissions) != 0 {
		t.Fatalf("newly installed plugin must have zero granted permissions, got %v", installed.GrantedPermissions)
	}

	// Enable plugin and run onRenderHead.
	if _, err := svc.SetPluginEnabled(ctx, admin, installed.ID, true, "127.0.0.1"); err != nil {
		t.Fatalf("enable plugin: %v", err)
	}

	headHTML := svc.OnRenderHead(ctx, plugins.RenderHookPayload{
		Path:      "/",
		Title:     "Home",
		ThemeSlug: "journal",
	})
	if !strings.Contains(headHTML, `<meta name="generator" content="ZeroBlocks">`) {
		t.Fatalf("expected sanitized meta tag in head output, got: %q", headHTML)
	}
	if strings.Contains(strings.ToLower(headHTML), "<script") {
		t.Fatalf("expected script tag to be stripped by bluemonday, got: %q", headHTML)
	}
}

func TestPluginZipSlipAndSymlinkRejected(t *testing.T) {
	svc, admin, dir := newTestPluginEnv(t, nil)
	ctx := context.Background()
	pluginsDir := filepath.Join(dir, "plugins")

	// 1. Zip-slip traversal
	evilZip := makeZipBytes(t, map[string][]byte{
		"plugin.json":     []byte(`{"id":"evil","version":"1.0.0","entrypoint":"plugin.wasm"}`),
		"../../evil.wasm": []byte("\x00asm\x01\x00\x00\x00"),
	}, nil)
	_, err := svc.InstallPluginZip(ctx, admin, bytes.NewReader(evilZip), int64(len(evilZip)), "127.0.0.1")
	if !errors.Is(err, plugins.ErrZipSlip) {
		t.Fatalf("expected ErrZipSlip for traversal zip, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "evil.wasm")); !os.IsNotExist(statErr) {
		t.Fatal("zip-slip wrote escaped file")
	}

	// 2. Symlink entry
	symZip := makeZipBytes(t, map[string][]byte{
		"plugin.json": []byte(`{"id":"sym","version":"1.0.0","entrypoint":"plugin.wasm"}`),
	}, map[string]string{
		"plugin.wasm": "/etc/passwd",
	})
	_, err = svc.InstallPluginZip(ctx, admin, bytes.NewReader(symZip), int64(len(symZip)), "127.0.0.1")
	if !errors.Is(err, plugins.ErrZipSlip) {
		t.Fatalf("expected ErrZipSlip for symlink zip, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(pluginsDir, "sym")); !os.IsNotExist(statErr) {
		t.Fatal("symlink zip created plugin directory")
	}
}

func TestWebhookHMACSigningRetriesAndDeliveryLogs(t *testing.T) {
	var attempts atomic.Int32
	var lastSig string
	var lastBody []byte
	var lastEvent string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		body, _ := io.ReadAll(r.Body)
		lastBody = body
		lastSig = r.Header.Get(plugins.SignatureHeader)
		lastEvent = r.Header.Get(plugins.EventHeader)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("temporary failure"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	// Use ts.Client() in this unit test so httptest loopback receiver works; SSRF blocking is tested separately below.
	// Store webhook directly via a public-looking URL? No: validateWebhookInput validates URL.
	// So test SSRF rejection with default client first, and test delivery + retries using a custom transport rewriting host to ts.
	rewriteTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Scheme = "http"
		clone.URL.Host = strings.TrimPrefix(ts.URL, "http://")
		return ts.Client().Do(clone)
	})
	svc, admin, _ := newTestPluginEnv(t, &http.Client{Transport: rewriteTransport, Timeout: 5 * time.Second})
	ctx := context.Background()

	created, err := svc.CreateWebhook(ctx, admin, plugins.WebhookInput{
		Name:    "Deploy Hook",
		URL:     "https://hooks.example.com/zeroblocks",
		Events:  []string{"post.published"},
		Enabled: true,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("create webhook: %v", err)
	}
	if created.Secret == "" {
		t.Fatal("expected generated webhook secret")
	}

	svc.OnPostPublish(ctx, plugins.PostHookPayload{
		ID:     "post-1",
		Type:   "post",
		Slug:   "hello",
		Title:  "Hello World",
		Status: "published",
	})

	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts (1 retry after 500), got %d", attempts.Load())
	}
	if lastEvent != "post.published" {
		t.Fatalf("unexpected event header: %q", lastEvent)
	}
	if !plugins.VerifySignature(created.Secret, lastBody, lastSig) {
		t.Fatalf("HMAC-SHA256 signature verification failed: sig=%q", lastSig)
	}

	deliveries, err := svc.ListWebhookDeliveries(ctx, admin, created.Webhook.ID, 10)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	if len(deliveries) != 1 || !deliveries[0].Success || deliveries[0].Attempts != 2 || deliveries[0].StatusCode != 200 {
		t.Fatalf("unexpected delivery log: %#v", deliveries)
	}
}

func TestWebhookSSRFBlocked(t *testing.T) {
	svc, admin, _ := newTestPluginEnv(t, nil) // default SSRF-safe client
	ctx := context.Background()

	for _, blocked := range []string{
		"http://127.0.0.1:8080/hook",
		"http://[::1]:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://localhost/hook",
	} {
		_, err := svc.CreateWebhook(ctx, admin, plugins.WebhookInput{
			Name:    "Blocked",
			URL:     blocked,
			Events:  []string{"post.published"},
			Enabled: true,
		}, "127.0.0.1")
		if !errors.Is(err, netutil.ErrSSRFBlocked) {
			t.Fatalf("expected ErrSSRFBlocked for %s, got: %v", blocked, err)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

var _ = binary.LittleEndian
