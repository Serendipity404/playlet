package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	srcapi "playlet/contract/source"
	"playlet/netx"
)

const (
	defaultCallTimeout = 20 * time.Second
	defaultHTTPTimeout = 15 * time.Second
	maxResponseBytes   = 8 << 20
	maxRequestBody     = 1 << 20
	maxCacheBytes      = 2 << 20
)

type cacheEntry struct {
	value   string
	expires time.Time
}

// Runtime is one loaded source module. It is not safe for concurrent calls;
// Call serializes access.
type Runtime struct {
	manifest srcapi.Manifest
	js       string
	net      *netx.Manager
	client   *http.Client
	rankings bool

	mu          sync.Mutex
	vm          *goja.Runtime
	allowed     []string
	callCtx     context.Context
	cookies     map[string]string
	cache       map[string]cacheEntry
	timeout     time.Duration
	statePath   string
	closed      bool
	sessionFunc func() WebSession
}

func NewRuntime(manifest srcapi.Manifest, script string, network *netx.Manager, timeout time.Duration) (*Runtime, error) {
	if err := ValidateManifest(manifest); err != nil {
		return nil, err
	}
	if len(script) == 0 || len(script) > 2<<20 {
		return nil, errors.New("站源脚本为空或过大")
	}
	if timeout <= 0 {
		timeout = defaultCallTimeout
	}
	rt := &Runtime{
		manifest: manifest, js: script, net: network,
		allowed: append([]string(nil), manifest.Hosts...),
		cookies: map[string]string{}, cache: map[string]cacheEntry{}, timeout: timeout,
	}
	rt.client = network.RoutedClient(manifest.ID, netx.WithAllowedHost(rt.hostAllowed))
	if err := rt.initVM(); err != nil {
		return nil, err
	}
	return rt, nil
}

// SetStatePath makes cookies and cache persist between runtime restarts.
func (rt *Runtime) SetStatePath(path string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.statePath = path
	rt.loadState()
}

// SetWebSessionProvider supplies the locally saved browser-verification
// session. The runtime only attaches it to manifest-host requests.
func (rt *Runtime) SetWebSessionProvider(provider func() WebSession) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.sessionFunc = provider
}

type persistedCache struct {
	Value   string `json:"value"`
	Expires int64  `json:"expires,omitempty"`
}

type persistedState struct {
	Cookies map[string]string         `json:"cookies,omitempty"`
	Cache   map[string]persistedCache `json:"cache,omitempty"`
}

func (rt *Runtime) loadState() {
	if rt.statePath == "" {
		return
	}
	data, err := os.ReadFile(rt.statePath)
	if err != nil || len(data) > 4<<20 {
		return
	}
	var state persistedState
	if json.Unmarshal(data, &state) != nil {
		return
	}
	for k, v := range state.Cookies {
		if len(k) <= 253 && len(v) <= 64<<10 {
			rt.cookies[k] = v
		}
	}
	for k, v := range state.Cache {
		if len(k) > 256 || len(v.Value) > maxCacheBytes {
			continue
		}
		var expires time.Time
		if v.Expires > 0 {
			expires = time.UnixMilli(v.Expires)
		}
		rt.cache[k] = cacheEntry{value: v.Value, expires: expires}
	}
}

func (rt *Runtime) saveState() {
	if rt.statePath == "" {
		return
	}
	state := persistedState{Cookies: map[string]string{}, Cache: map[string]persistedCache{}}
	now := time.Now()
	n := 0
	for k, v := range rt.cookies {
		if n >= 128 {
			break
		}
		state.Cookies[k] = v
		n++
	}
	n = 0
	for k, v := range rt.cache {
		if n >= 128 {
			break
		}
		if !v.expires.IsZero() && now.After(v.expires) {
			continue
		}
		entry := persistedCache{Value: v.value}
		if !v.expires.IsZero() {
			entry.Expires = v.expires.UnixMilli()
		}
		state.Cache[k] = entry
		n++
	}
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(rt.statePath), 0o700); err != nil {
		return
	}
	tmp := rt.statePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, rt.statePath)
}

// hostAllowed is invoked synchronously from inside an HTTP request while
// Call already holds rt.mu, so it must not lock again.
func (rt *Runtime) hostAllowed(host string) bool {
	return HostAllowed(host, rt.allowed)
}

// The watchdog must finish before another invocation can reuse this VM.
func (rt *Runtime) watch(parent context.Context) func() {
	ctx, cancel := context.WithTimeout(parent, rt.timeout)
	rt.callCtx = ctx
	vm := rt.vm
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		vm.Interrupt(ctx.Err())
		close(finished)
	})
	return func() {
		if !stop() {
			<-finished
		}
		cancel()
		vm.ClearInterrupt()
		rt.callCtx = nil
	}
}

func (rt *Runtime) initVM() error {
	vm := goja.New()
	rt.vm = vm
	defer rt.watch(context.Background())()
	vm.SetMaxCallStackSize(1024)
	_ = vm.Set("console", map[string]any{
		"log":   func(call goja.FunctionCall) goja.Value { return goja.Undefined() },
		"warn":  func(call goja.FunctionCall) goja.Value { return goja.Undefined() },
		"error": func(call goja.FunctionCall) goja.Value { return goja.Undefined() },
	})
	_ = vm.Set("http", map[string]any{"request": rt.httpRequest})
	_ = vm.Set("crypto", cryptoAPI(vm))
	_ = vm.Set("cookie", map[string]any{
		"get": func(call goja.FunctionCall) goja.Value {
			host := strings.ToLower(call.Argument(0).String())
			return vm.ToValue(rt.cookies[host])
		},
		"set": func(call goja.FunctionCall) goja.Value {
			host := strings.ToLower(call.Argument(0).String())
			value := call.Argument(1).String()
			if len(value) > 64<<10 {
				value = value[:64<<10]
			}
			rt.cookies[host] = value
			return goja.Undefined()
		},
		"clear": func(call goja.FunctionCall) goja.Value {
			delete(rt.cookies, strings.ToLower(call.Argument(0).String()))
			return goja.Undefined()
		},
	})
	_ = vm.Set("cache", map[string]any{
		"get": func(call goja.FunctionCall) goja.Value {
			key := call.Argument(0).String()
			entry, ok := rt.cache[key]
			if !ok || !entry.expires.IsZero() && time.Now().After(entry.expires) {
				return goja.Null()
			}
			return vm.ToValue(entry.value)
		},
		"set": func(call goja.FunctionCall) goja.Value {
			key := call.Argument(0).String()
			value := call.Argument(1).String()
			if len(value) > maxCacheBytes {
				value = value[:maxCacheBytes]
			}
			var expires time.Time
			if ttl := call.Argument(2); !goja.IsUndefined(ttl) && !goja.IsNull(ttl) {
				if secs := ttl.ToFloat(); secs > 0 {
					expires = time.Now().Add(time.Duration(secs * float64(time.Second)))
				}
			}
			if len(rt.cache) > 256 {
				rt.cache = map[string]cacheEntry{}
			}
			rt.cache[key] = cacheEntry{value: value, expires: expires}
			return goja.Undefined()
		},
		"delete": func(call goja.FunctionCall) goja.Value {
			delete(rt.cache, call.Argument(0).String())
			return goja.Undefined()
		},
	})
	_ = vm.Set("text", map[string]any{
		"decode":     func(call goja.FunctionCall) goja.Value { return vm.ToValue(call.Argument(0).String()) },
		"encodeUTF8": func(call goja.FunctionCall) goja.Value { return vm.ToValue(call.Argument(0).String()) },
	})
	_ = vm.Set("host", map[string]any{
		"allowHost": func(call goja.FunctionCall) goja.Value {
			if !hasCap(rt.manifest, "dynamicHosts") {
				return vm.ToValue("站源未声明 dynamicHosts 能力")
			}
			h := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
			if strings.HasPrefix(h, "*.") {
				h = strings.TrimPrefix(h, "*.")
			}
			if err := validateHostPattern(h); err != nil {
				return vm.ToValue(err.Error())
			}
			if !rt.hostAllowed(h) {
				if len(rt.allowed) >= 128 {
					return vm.ToValue("站源动态主机过多")
				}
				rt.allowed = append(rt.allowed, h)
			}
			return goja.Null()
		},
		"now": func(call goja.FunctionCall) goja.Value { return vm.ToValue(time.Now().UnixMilli()) },
		"log": func(call goja.FunctionCall) goja.Value { return goja.Undefined() },
	})
	sdk := sdkPrelude + "\n" + rt.js + "\n" + sdkEpilogue
	if _, err := vm.RunString(sdk); err != nil {
		return fmt.Errorf("站源脚本加载失败: %w", err)
	}
	if ctxErr := rt.callCtx.Err(); ctxErr != nil {
		return errors.New("站源脚本初始化超时")
	}
	val := vm.Get("__playlet_loaded")
	if val == nil || val.ToBoolean() != true {
		return errors.New("站源脚本必须调用 defineSource")
	}
	rt.rankings = vm.Get("__playlet_rankings").ToBoolean()
	return nil
}

func hasCap(m srcapi.Manifest, c string) bool {
	for _, v := range m.Capabilities {
		if v == c {
			return true
		}
	}
	return false
}

// Call invokes a module callback and returns its decoded JSON result.
func (rt *Runtime) Call(ctx context.Context, action string, params any) (json.RawMessage, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.closed {
		return nil, errors.New("站源已停用")
	}
	switch action {
	case srcapi.ActionCategories, srcapi.ActionList, srcapi.ActionRankings, srcapi.ActionSearch, srcapi.ActionDetail, srcapi.ActionResolve, srcapi.ActionDanmaku, srcapi.ActionAccount, srcapi.ActionLogin, srcapi.ActionLogout:
	default:
		return nil, fmt.Errorf("不支持的站源操作: %s", action)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer rt.saveState()
	defer rt.watch(ctx)()
	fn, ok := goja.AssertFunction(rt.vm.Get("__playlet_invoke"))
	if !ok {
		return nil, errors.New("站源运行时损坏")
	}
	value, err := fn(goja.Undefined(), rt.vm.ToValue(action), rt.vm.ToValue(string(raw)))
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if rt.callCtx.Err() != nil {
		return nil, errors.New("站源执行超时")
	}
	if err != nil {
		return nil, fmt.Errorf("站源执行失败: %w", err)
	}
	if value.ExportType() == nil || value.ExportType().Kind() != reflect.String {
		return nil, errors.New("站源返回格式错误")
	}
	if len(value.String()) > maxResponseBytes {
		return nil, errors.New("站源返回内容过大")
	}
	var reply struct {
		OK    bool            `json:"ok"`
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
		Code  string          `json:"code"`
	}
	if err := json.Unmarshal([]byte(value.String()), &reply); err != nil {
		return nil, errors.New("站源返回格式错误")
	}
	if !reply.OK {
		if reply.Error == "" {
			reply.Error = "站源执行失败"
		}
		if reply.Code == "" {
			reply.Code = "upstream_changed"
		}
		return nil, &SourceError{Code: reply.Code, Message: reply.Error}
	}
	return reply.Data, nil
}

type SourceError struct {
	Code    string
	Message string
}

func (e *SourceError) Error() string { return e.Message }

// Close releases the VM; subsequent calls fail.
func (rt *Runtime) Close() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.closed {
		rt.closed = true
		if rt.vm != nil {
			rt.vm.Interrupt("closed")
		}
		rt.vm = nil
	}
}

func (rt *Runtime) Manifest() srcapi.Manifest { return rt.manifest }
