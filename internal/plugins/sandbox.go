package plugins

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/ahmadmirzamasood/zeroblocks/internal/netutil"
)

const (
	// DefaultMemoryLimitPages caps WASM linear memory at 64 pages (4 MiB) by default.
	DefaultMemoryLimitPages uint32 = 64
	// MaxMemoryLimitPages caps WASM linear memory at 256 pages (16 MiB) maximum.
	MaxMemoryLimitPages uint32 = 256
	// DefaultExecutionTimeout caps single hook invocations at 500ms.
	DefaultExecutionTimeout = 500 * time.Millisecond
	// MaxExecutionTimeout caps configurable hook timeouts at 2s.
	MaxExecutionTimeout = 2 * time.Second
	// MaxHookOutputBytes caps string output returned by a WASM hook (64 KiB).
	MaxHookOutputBytes = 64 << 10
	// MaxPluginLogBytes caps a single log line emitted by a plugin.
	MaxPluginLogBytes = 2048
	// MaxPluginHTTPBodyBytes caps outbound POST bodies from plugins (256 KiB).
	MaxPluginHTTPBodyBytes = 256 << 10
)

var (
	// ErrExecutionTimeout is returned when a WASM plugin exceeds its execution timeout.
	ErrExecutionTimeout = errors.New("plugin execution timed out")
	// ErrMemoryLimitExceeded is returned when a WASM plugin exceeds its configured memory limit.
	ErrMemoryLimitExceeded = errors.New("plugin exceeded memory limit")
	// ErrCapabilityDenied is returned when a WASM plugin invokes a host function without an admin-granted capability.
	ErrCapabilityDenied = errors.New("plugin capability not granted")
)

// SettingLookupFunc retrieves a non-secret site setting value for capability-gated plugins.
type SettingLookupFunc func(ctx context.Context, key string) (string, bool)

// SandboxOptions configures a single sandboxed WASM execution.
type SandboxOptions struct {
	PluginID            string
	WASMBytes           []byte
	HookName            string
	PayloadJSON         []byte
	DeclaredPermissions []string
	GrantedPermissions  []string
	MemoryLimitPages    uint32
	Timeout             time.Duration
	Logger              *slog.Logger
	SettingLookup       SettingLookupFunc
	HTTPClient          *http.Client
}

// ExecutionResult captures the outcome of a single sandboxed WASM hook call.
type ExecutionResult struct {
	Output string
	Logs   []string
}

// ExecuteWASMHook compiles and runs a single WASM hook invocation inside an isolated pure-Go
// wazero interpreter sandbox with zero default host FS/env/net access, strict memory caps,
// deterministic timeout cancellation, and capability-gated host functions.
func ExecuteWASMHook(ctx context.Context, opts SandboxOptions) (ExecutionResult, error) {
	if len(opts.WASMBytes) < 8 || string(opts.WASMBytes[:4]) != "\x00asm" {
		return ExecutionResult{}, errors.New("invalid WebAssembly binary")
	}
	if strings.TrimSpace(opts.HookName) == "" {
		return ExecutionResult{}, errors.New("hook name is required")
	}

	memPages := opts.MemoryLimitPages
	if memPages == 0 {
		memPages = DefaultMemoryLimitPages
	}
	if memPages > MaxMemoryLimitPages {
		memPages = MaxMemoryLimitPages
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultExecutionTimeout
	}
	if timeout > MaxExecutionTimeout {
		timeout = MaxExecutionTimeout
	}

	effectiveCaps := intersectCapabilities(opts.DeclaredPermissions, opts.GrantedPermissions)

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = netutil.NewSafeHTTPClient(netutil.SafeClientOptions{
			Timeout: timeout,
		})
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pure-Go interpreter with deterministic context cancellation and hard linear memory cap.
	// Zero WASI/FS/env/args/stdout/stderr modules are mounted.
	rtCfg := wazero.NewRuntimeConfigInterpreter().
		WithCloseOnContextDone(true).
		WithMemoryLimitPages(memPages)

	rt := wazero.NewRuntimeWithConfig(execCtx, rtCfg)
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	state := &invocationState{
		pluginID:      opts.PluginID,
		caps:          effectiveCaps,
		logger:        logger,
		settingLookup: opts.SettingLookup,
		httpClient:    httpClient,
	}

	if err := registerHostModule(execCtx, rt, state); err != nil {
		return ExecutionResult{}, fmt.Errorf("registering plugin host module: %w", err)
	}

	compiled, err := rt.CompileModule(execCtx, opts.WASMBytes)
	if err != nil {
		return ExecutionResult{}, classifyWASMError(execCtx, err, state)
	}

	modCfg := wazero.NewModuleConfig().WithName(opts.PluginID)
	mod, err := rt.InstantiateModule(execCtx, compiled, modCfg)
	if err != nil {
		return ExecutionResult{}, classifyWASMError(execCtx, err, state)
	}

	fn := mod.ExportedFunction(opts.HookName)
	if fn == nil {
		// Plugin does not export this hook; succeed with empty output.
		return ExecutionResult{Logs: state.getLogs()}, nil
	}

	paramTypes := fn.Definition().ParamTypes()
	resultTypes := fn.Definition().ResultTypes()

	var callArgs []uint64
	if len(paramTypes) == 2 && paramTypes[0] == api.ValueTypeI32 && paramTypes[1] == api.ValueTypeI32 {
		ptr, length, allocErr := writePayloadToGuest(execCtx, mod, opts.PayloadJSON)
		if allocErr != nil {
			return ExecutionResult{}, classifyWASMError(execCtx, allocErr, state)
		}
		callArgs = []uint64{uint64(ptr), uint64(length)}
	} else if len(paramTypes) != 0 {
		return ExecutionResult{}, fmt.Errorf("unsupported hook signature for %s: expected () or (i32, i32)", opts.HookName)
	}

	results, err := fn.Call(execCtx, callArgs...)
	if err != nil {
		return ExecutionResult{Logs: state.getLogs()}, classifyWASMError(execCtx, err, state)
	}

	if denied := state.getDeniedCap(); denied != "" {
		return ExecutionResult{Logs: state.getLogs()}, fmt.Errorf("%w: capability %q is not granted to plugin %q", ErrCapabilityDenied, denied, opts.PluginID)
	}

	var output string
	if len(results) == 1 && len(resultTypes) == 1 && resultTypes[0] == api.ValueTypeI64 {
		packed := results[0]
		outPtr := uint32(packed >> 32)
		outLen := uint32(packed & 0xffffffff)
		if outLen > 0 {
			if outLen > MaxHookOutputBytes {
				outLen = MaxHookOutputBytes
			}
			mem := mod.Memory()
			if mem != nil {
				if raw, ok := mem.Read(outPtr, outLen); ok {
					output = string(raw)
				}
			}
		}
	}

	return ExecutionResult{
		Output: output,
		Logs:   state.getLogs(),
	}, nil
}

type invocationState struct {
	mu            sync.Mutex
	pluginID      string
	caps          map[string]bool
	logger        *slog.Logger
	settingLookup SettingLookupFunc
	httpClient    *http.Client
	logs          []string
	deniedCap     string
}

func (s *invocationState) hasCap(capName string) bool {
	if s.caps[capName] {
		return true
	}
	s.mu.Lock()
	if s.deniedCap == "" {
		s.deniedCap = capName
	}
	s.mu.Unlock()
	return false
}

func (s *invocationState) getDeniedCap() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deniedCap
}

func (s *invocationState) appendLog(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.logs) < 32 {
		s.logs = append(s.logs, msg)
	}
}

func (s *invocationState) getLogs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.logs))
	copy(out, s.logs)
	return out
}

func registerHostModule(ctx context.Context, rt wazero.Runtime, state *invocationState) error {
	_, err := rt.NewHostModuleBuilder("zeroblocks").
		NewFunctionBuilder().
		WithFunc(func(_ context.Context, m api.Module, ptr, length uint32) int32 {
			if !state.hasCap(CapLog) {
				return -1
			}
			if length == 0 || m.Memory() == nil {
				return 0
			}
			if length > MaxPluginLogBytes {
				length = MaxPluginLogBytes
			}
			raw, ok := m.Memory().Read(ptr, length)
			if !ok {
				return -2
			}
			msg := string(raw)
			state.appendLog(msg)
			state.logger.Info("plugin log", "plugin_id", state.pluginID, "message", msg)
			return 0
		}).
		Export("zb_log").
		NewFunctionBuilder().
		WithFunc(func(callCtx context.Context, m api.Module, keyPtr, keyLen, outPtr, outMax uint32) int32 {
			if !state.hasCap(CapSettingsRead) {
				return -1
			}
			if m.Memory() == nil || keyLen == 0 || keyLen > 128 {
				return -2
			}
			keyBytes, ok := m.Memory().Read(keyPtr, keyLen)
			if !ok {
				return -2
			}
			key := strings.TrimSpace(string(keyBytes))
			if isSensitiveSettingKey(key) || state.settingLookup == nil {
				return -3
			}
			val, found := state.settingLookup(callCtx, key)
			if !found {
				return -4
			}
			data := []byte(val)
			if int64(len(data)) > int64(outMax) {
				data = data[:outMax]
			}
			if !m.Memory().Write(outPtr, data) {
				return -2
			}
			return int32(len(data)) // #nosec G115 -- bounded by outMax/setting length
		}).
		Export("zb_get_setting").
		NewFunctionBuilder().
		WithFunc(func(callCtx context.Context, m api.Module, urlPtr, urlLen, bodyPtr, bodyLen uint32) int32 {
			if !state.hasCap(CapHTTPOutbound) {
				return -1
			}
			if m.Memory() == nil || urlLen == 0 || urlLen > 2048 || bodyLen > MaxPluginHTTPBodyBytes {
				return -2
			}
			urlBytes, ok := m.Memory().Read(urlPtr, urlLen)
			if !ok {
				return -2
			}
			var bodyBytes []byte
			if bodyLen > 0 {
				bodyBytes, ok = m.Memory().Read(bodyPtr, bodyLen)
				if !ok {
					return -2
				}
			}
			targetURL := strings.TrimSpace(string(urlBytes))
			if _, err := netutil.ValidateURL(targetURL); err != nil {
				return -3
			}
			req, err := http.NewRequestWithContext(callCtx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
			if err != nil {
				return -3
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "ZeroBlocks-Plugin/1.0")
			resp, err := state.httpClient.Do(req)
			if err != nil {
				return -4
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return int32(resp.StatusCode) // #nosec G115 -- HTTP status code is 100..599
		}).
		Export("zb_http_post").
		Instantiate(ctx)
	return err
}

func writePayloadToGuest(ctx context.Context, mod api.Module, payload []byte) (uint32, uint32, error) {
	if len(payload) == 0 {
		return 0, 0, nil
	}
	allocFn := mod.ExportedFunction("zb_alloc")
	mem := mod.Memory()
	if allocFn == nil || mem == nil {
		return 0, 0, nil
	}
	res, err := allocFn.Call(ctx, uint64(len(payload)))
	if err != nil || len(res) == 0 {
		return 0, 0, err
	}
	ptr := api.DecodeU32(res[0])
	if !mem.Write(ptr, payload) {
		return 0, 0, ErrMemoryLimitExceeded
	}
	return ptr, uint32(len(payload)), nil // #nosec G115 -- payload is JSON metadata
}

func intersectCapabilities(declared, granted []string) map[string]bool {
	declSet := make(map[string]bool, len(declared))
	for _, p := range declared {
		declSet[p] = true
	}
	out := make(map[string]bool)
	for _, g := range granted {
		if declSet[g] && ValidCapabilities[g] {
			out[g] = true
		}
	}
	return out
}

func isSensitiveSettingKey(key string) bool {
	lower := strings.ToLower(key)
	for _, tok := range []string{"secret", "token", "password", "passphrase", "key", "enc"} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func classifyWASMError(execCtx context.Context, err error, state *invocationState) error {
	if err == nil {
		return nil
	}
	if errors.Is(execCtx.Err(), context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded") {
		return fmt.Errorf("%w: %w", ErrExecutionTimeout, err)
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "memory") && (strings.Contains(lower, "limit") || strings.Contains(lower, "maximum") || strings.Contains(lower, "pages") || strings.Contains(lower, "out of bounds")) {
		return fmt.Errorf("%w: %w", ErrMemoryLimitExceeded, err)
	}
	if denied := state.getDeniedCap(); denied != "" {
		return fmt.Errorf("%w: capability %q denied", ErrCapabilityDenied, denied)
	}
	return err
}
