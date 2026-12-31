// Package netx is Playlet's single outbound network layer. Every external
// request made by sources, covers, media, downloads and catalog updates goes
// through a Manager so per-source proxy routing cannot be bypassed.
package netx

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	ProtoHTTP   = "http"
	ProtoHTTPS  = "https"
	ProtoSOCKS5 = "socks5"
	ProtoSOCKS4 = "socks4"

	RouteInherit = "inherit"
	RouteDirect  = "direct"
)

type Profile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// View is the redacted profile returned to clients.
type View struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	HasAuth  bool   `json:"hasAuth"`
}

type State struct {
	Profiles  []View            `json:"profiles"`
	DefaultID string            `json:"default"`
	Routes    map[string]string `json:"routes"`
}

type diskState struct {
	Profiles  []Profile         `json:"profiles"`
	DefaultID string            `json:"default"`
	Routes    map[string]string `json:"routes"`
}

type Manager struct {
	mu        sync.RWMutex
	path      string
	profiles  map[string]Profile
	defaultID string
	routes    map[string]string
}

func Open(path string) (*Manager, error) {
	m := &Manager{path: path, profiles: map[string]Profile{}, routes: map[string]string{}}
	if path == "" {
		return m, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var state diskState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("代理配置损坏: %w", err)
	}
	for _, p := range state.Profiles {
		if err := validateProfile(&p); err != nil {
			return nil, err
		}
		m.profiles[p.ID] = p
	}
	m.defaultID = state.DefaultID
	if _, ok := m.profiles[m.defaultID]; !ok {
		m.defaultID = ""
	}
	for source, route := range state.Routes {
		if validRoute(route, m.profiles) {
			m.routes[source] = route
		}
	}
	return m, nil
}

func normalizeProtocol(proto string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "http":
		return ProtoHTTP, nil
	case "https", "http-connect", "connect":
		return ProtoHTTPS, nil
	case "socks5", "socks5h":
		return ProtoSOCKS5, nil
	case "socks4", "socks4a":
		return ProtoSOCKS4, nil
	default:
		return "", errors.New("不支持的代理协议")
	}
}

func validateProfile(p *Profile) error {
	proto, err := normalizeProtocol(p.Protocol)
	if err != nil {
		return err
	}
	p.Protocol = proto
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.Host = strings.TrimSpace(p.Host)
	if p.Name == "" {
		return errors.New("代理名称不能为空")
	}
	if p.Host == "" || strings.ContainsAny(p.Host, "/\\ \t\r\n") {
		return errors.New("代理主机无效")
	}
	if p.Port < 1 || p.Port > 65535 {
		return errors.New("代理端口无效")
	}
	if p.Protocol == ProtoSOCKS4 && p.Password != "" {
		return errors.New("SOCKS4 不支持密码认证")
	}
	if p.ID == "" {
		return errors.New("代理标识不能为空")
	}
	return nil
}

func (m *Manager) saveLocked() error {
	if m.path == "" {
		return nil
	}
	state := diskState{DefaultID: m.defaultID, Routes: map[string]string{}}
	for _, p := range m.profiles {
		state.Profiles = append(state.Profiles, p)
	}
	sort.Slice(state.Profiles, func(i, j int) bool { return state.Profiles[i].ID < state.Profiles[j].ID })
	for k, v := range m.routes {
		state.Routes[k] = v
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".proxy-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return errors.New("无法保存代理配置")
	}
	_ = os.Chmod(name, 0600)
	if err := os.Rename(name, m.path); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// Save creates or updates a profile. When password is nil the existing
// password is preserved; when it points to an empty string auth is cleared.
func (m *Manager) Save(p Profile, password *string) (View, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, exists := m.profiles[p.ID]
	if p.ID == "" {
		p.ID = newProfileID(p.Name, m.profiles)
	}
	if exists && password == nil {
		p.Password = old.Password
	} else if password != nil {
		p.Password = *password
	}
	if err := validateProfile(&p); err != nil {
		return View{}, err
	}
	if p.Protocol == ProtoSOCKS4 && p.Password != "" {
		return View{}, errors.New("SOCKS4 不支持密码认证")
	}
	m.profiles[p.ID] = p
	if err := m.saveLocked(); err != nil {
		if exists {
			m.profiles[p.ID] = old
		} else {
			delete(m.profiles, p.ID)
		}
		return View{}, err
	}
	return viewOf(p), nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.profiles[id]; !ok {
		return errors.New("代理配置不存在")
	}
	delete(m.profiles, id)
	if m.defaultID == id {
		m.defaultID = ""
	}
	for source, route := range m.routes {
		if route == "profile:"+id {
			m.routes[source] = RouteInherit
		}
	}
	return m.saveLocked()
}

func (m *Manager) SetDefault(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id != "" {
		if _, ok := m.profiles[id]; !ok {
			return errors.New("代理配置不存在")
		}
	}
	m.defaultID = id
	return m.saveLocked()
}

func validRoute(route string, profiles map[string]Profile) bool {
	if route == RouteInherit || route == RouteDirect {
		return true
	}
	if strings.HasPrefix(route, "profile:") {
		_, ok := profiles[strings.TrimPrefix(route, "profile:")]
		return ok
	}
	return false
}

// SetRoute sets per-source routing: inherit, direct, or profile:<id>.
func (m *Manager) SetRoute(source, route string) error {
	if strings.TrimSpace(source) == "" {
		return errors.New("站源标识不能为空")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !validRoute(route, m.profiles) {
		return errors.New("代理路由无效")
	}
	if route == RouteInherit {
		delete(m.routes, source)
	} else {
		m.routes[source] = route
	}
	return m.saveLocked()
}

func (m *Manager) State() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := State{DefaultID: m.defaultID, Routes: map[string]string{}}
	for _, p := range m.profiles {
		out.Profiles = append(out.Profiles, viewOf(p))
	}
	sort.Slice(out.Profiles, func(i, j int) bool { return out.Profiles[i].Name < out.Profiles[j].Name })
	for k, v := range m.routes {
		out.Routes[k] = v
	}
	return out
}

func (m *Manager) Profile(id string) (Profile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p, ok := m.profiles[id]
	return p, ok
}

func viewOf(p Profile) View {
	return View{ID: p.ID, Name: p.Name, Protocol: p.Protocol, Host: p.Host, Port: p.Port,
		Username: p.Username, HasAuth: p.Username != "" || p.Password != ""}
}

// Resolve returns the proxy profile selected for source and whether a proxy
// should be used. A nil profile with proxy=false means direct.
func (m *Manager) Resolve(source string) (Profile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	route := m.routes[source]
	switch {
	case route == RouteDirect:
		return Profile{}, false
	case strings.HasPrefix(route, "profile:"):
		if p, ok := m.profiles[strings.TrimPrefix(route, "profile:")]; ok {
			return p, true
		}
		return Profile{}, false
	default:
		if m.defaultID != "" {
			if p, ok := m.profiles[m.defaultID]; ok {
				return p, true
			}
		}
		return Profile{}, false
	}
}

type Option func(*clientOptions)

type clientOptions struct {
	allowedHost  func(string) bool
	tlsConfig    *tls.Config
	disableReuse bool
}

// WithAllowedHost validates every redirect target host.
func WithAllowedHost(fn func(string) bool) Option {
	return func(o *clientOptions) { o.allowedHost = fn }
}

// WithTLSConfig is used by tests and local development.
func WithTLSConfig(cfg *tls.Config) Option {
	return func(o *clientOptions) { o.tlsConfig = cfg }
}

// Client returns an HTTP client for the given source using its resolved route.
func (m *Manager) Client(source string, opts ...Option) *http.Client {
	profile, proxied := m.Resolve(source)
	return m.clientFor(profile, proxied, opts...)
}

// RoutedClient follows proxy changes without recreating the source runtime.
// Each request keeps the transport that was selected when it started.
func (m *Manager) RoutedClient(source string, opts ...Option) *http.Client {
	client := m.Client(source, opts...)
	client.Transport = &routedTransport{manager: m, source: source, options: opts}
	return client
}

type routedTransport struct {
	manager *Manager
	source  string
	options []Option

	mu        sync.Mutex
	profile   Profile
	proxied   bool
	transport *http.Transport
}

func (t *routedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	profile, proxied := t.manager.Resolve(t.source)
	if t.transport == nil || t.profile != profile || t.proxied != proxied {
		if t.transport != nil {
			t.transport.CloseIdleConnections()
		}
		t.profile, t.proxied = profile, proxied
		t.transport = t.manager.clientFor(profile, proxied, t.options...).Transport.(*http.Transport)
	}
	transport := t.transport
	t.mu.Unlock()
	return transport.RoundTrip(req)
}

// ClientForProfile builds a client for an explicit profile (or direct when id
// is empty). Used by the proxy test action.
func (m *Manager) ClientForProfile(id string, opts ...Option) (*http.Client, error) {
	if id == "" {
		return m.clientFor(Profile{}, false, opts...), nil
	}
	p, ok := m.Profile(id)
	if !ok {
		return nil, errors.New("代理配置不存在")
	}
	return m.clientFor(p, true, opts...), nil
}

func isLocalHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return false
}

func splitHostPort(addr string) string {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return h
}

// ProxyURL exposes the proxy URL for a profile without leaking it in errors.
func proxyURL(p Profile) (*url.URL, error) {
	scheme := "http"
	if p.Protocol == ProtoHTTPS {
		scheme = "https"
	}
	u := &url.URL{Scheme: scheme, Host: net.JoinHostPort(p.Host, fmt.Sprint(p.Port))}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u, nil
}

const (
	maxRedirects = 5
	userAgent    = "Playlet/1.0"
)

// ProxyTestResult is returned by TestProxy and surfaced in the UI.
type ProxyTestResult struct {
	OK        bool   `json:"ok"`
	Status    int    `json:"status,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
	IP        string `json:"ip,omitempty"`
	Error     string `json:"error,omitempty"`
}

// TestProxy requests testURL through the selected profile and reports timing.
func (m *Manager) TestProxy(ctx context.Context, id, testURL string, timeout time.Duration) ProxyTestResult {
	start := time.Now()
	if testURL == "" {
		testURL = "https://api.ipify.org?format=text"
	}
	u, err := url.Parse(testURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ProxyTestResult{Error: "代理测试地址无效", LatencyMs: time.Since(start).Milliseconds()}
	}
	client, err := m.ClientForProfile(id)
	if err != nil {
		return ProxyTestResult{Error: err.Error(), LatencyMs: time.Since(start).Milliseconds()}
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		return ProxyTestResult{Error: "代理测试地址无效", LatencyMs: time.Since(start).Milliseconds()}
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ProxyTestResult{Error: cleanError(err, "代理连接失败"), LatencyMs: latency}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	result := ProxyTestResult{OK: resp.StatusCode >= 200 && resp.StatusCode < 400, Status: resp.StatusCode, LatencyMs: latency}
	if !result.OK {
		result.Error = fmt.Sprintf("代理返回 HTTP %d", resp.StatusCode)
	}
	if ip := parseIPText(string(body)); ip != "" {
		result.IP = ip
	}
	return result
}

func parseIPText(body string) string {
	s := strings.TrimSpace(body)
	if net.ParseIP(s) != nil {
		return s
	}
	// ipify JSON or {"ip":"..."} style responses.
	var payload map[string]any
	if json.Unmarshal([]byte(s), &payload) == nil {
		if ip, ok := payload["ip"].(string); ok && net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}

func cleanError(err error, fallback string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if strings.Contains(msg, "context deadline exceeded") || strings.Contains(msg, "Client.Timeout") {
		return "代理请求超时"
	}
	if strings.Contains(msg, "connection refused") {
		return "代理连接被拒绝"
	}
	if strings.Contains(msg, "certificate") || strings.Contains(msg, "tls:") {
		return "代理 TLS 握手失败"
	}
	// Never leak credentials that might be embedded in URL errors.
	if strings.Contains(msg, "@") {
		return fallback
	}
	return msg
}
