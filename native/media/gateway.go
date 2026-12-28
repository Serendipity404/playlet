// Package media implements Playlet's loopback playback gateway. Upstream
// requests are performed by the Go core (through each source's proxy route);
// clients only ever receive a 127.0.0.1 URL bound to a revocable session.
package media

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"playlet/netx"
)

type Route struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Format  string            `json:"format,omitempty"`
	Quality int               `json:"quality,omitempty"`
	CENCKey []byte            `json:"cencKey,omitempty"`
}

// Session describes one resolved playback resource.
type Session struct {
	clientFor  ClientForURL
	ID         string
	Source     string
	Owner      string
	Routes     []Route
	Index      int
	Quality    int
	Qualities  []int
	DanmakuID  string
	Title      string
	ctx        context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	refs       map[string]ref
	seq        int
	cencMu     sync.Mutex
	cencPath   string
	cencRoute  int
	cencFiles  []string
	cencStream *cencStreamState
	localPath  string
	localMime  string
}

type ref struct {
	URL      string
	Headers  map[string]string
	Playlist bool
}

type Gateway struct {
	net      *netx.Manager
	ln       net.Listener
	srv      *http.Server
	base     string
	mu       sync.RWMutex
	sessions map[string]*Session
	closed   bool
}

func NewGateway(network *netx.Manager) (*Gateway, error) {
	if network == nil {
		return nil, errors.New("缺少网络管理器")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法启动本地媒体服务")
	}
	g := &Gateway{net: network, ln: ln, base: "http://" + ln.Addr().String(), sessions: map[string]*Session{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/media/", g.handle)
	g.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	go func() { _ = g.srv.Serve(ln) }()
	return g, nil
}

func (g *Gateway) Close() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	for _, s := range g.sessions {
		s.cancel()
		removeSessionFiles(s)
	}
	g.sessions = map[string]*Session{}
	g.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = g.srv.Shutdown(ctx)
}

// Resolve registers a session and returns a client-safe plan.
func (g *Gateway) Resolve(owner, source string, routes []Route, quality int, qualities []int, danmakuID, title string) (map[string]any, error) {
	return g.ResolveWithClient(owner, source, routes, quality, qualities, danmakuID, title, nil)
}

type ClientForURL func(*url.URL) (*http.Client, error)

func (g *Gateway) ResolveWithClient(owner, source string, routes []Route, quality int, qualities []int, danmakuID, title string, clientFor ClientForURL) (map[string]any, error) {
	if len(routes) == 0 {
		return nil, errors.New("该站源未返回播放地址")
	}
	clean := make([]Route, 0, len(routes))
	for _, r := range routes {
		parsed, err := url.Parse(strings.TrimSpace(r.URL))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			continue
		}
		r.Format = strings.ToLower(strings.TrimSpace(r.Format))
		if r.Format == "" {
			if strings.Contains(strings.ToLower(parsed.Path), ".m3u8") {
				r.Format = "hls"
			} else {
				r.Format = "mp4"
			}
		}
		if r.Format != "mp4" && r.Format != "hls" {
			continue
		}
		clean = append(clean, r)
	}
	if len(clean) == 0 {
		return nil, errors.New("播放地址无效")
	}
	available := routeQualities(clean, qualities)
	selectedIndex, actualQuality := selectRoute(clean, available, quality)
	selectedRoute := clean[selectedIndex]
	id := randomToken(24)
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{ID: id, Source: source, Owner: owner, Routes: clean, clientFor: clientFor, Index: selectedIndex, Quality: actualQuality, Qualities: available, DanmakuID: danmakuID, Title: title, ctx: ctx, cancel: cancel, refs: map[string]ref{}, cencRoute: -1}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		cancel()
		return nil, errors.New("媒体服务已关闭")
	}
	g.sessions[id] = s
	g.mu.Unlock()

	base := g.base + "/media/" + id + "/video"
	plan := map[string]any{
		"session": id, "url": base, "headers": map[string]string{}, "routeIndex": selectedIndex, "routeCount": len(clean),
		"quality": actualQuality, "qualities": available, "danmakuId": danmakuID,
	}
	if len(selectedRoute.CENCKey) > 0 {
		plan["decryptedUrl"] = base + "?decrypt=1"
	}
	return plan, nil
}

// routeQualities returns the descending, de-duplicated list of playable
// qualities advertised by the actual routes. Supplied qualities are only used
// when the routes carry no quality metadata.
func routeQualities(routes []Route, supplied []int) []int {
	seen := map[int]bool{}
	values := make([]int, 0, len(routes))
	add := func(q int) {
		if q > 0 && !seen[q] {
			seen[q] = true
			values = append(values, q)
		}
	}
	for _, r := range routes {
		add(r.Quality)
	}
	if len(values) == 0 {
		for _, q := range supplied {
			add(q)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(values)))
	return values
}

// selectRoute applies the playback quality policy: 0/negative selects the
// highest available, a positive value prefers an exact match, then the highest
// quality below it, and finally the lowest available quality.
func selectRoute(routes []Route, available []int, requested int) (int, int) {
	if len(available) == 0 {
		q := requested
		if q < 0 {
			q = 0
		}
		return 0, q
	}
	target := available[0]
	if requested > 0 {
		matched := false
		for _, q := range available {
			if q == requested {
				target = q
				matched = true
				break
			}
		}
		if !matched {
			for _, q := range available {
				if q < requested {
					target = q
					matched = true
					break
				}
			}
		}
		if !matched {
			target = available[len(available)-1]
		}
	}
	for i, r := range routes {
		if r.Quality == target {
			return i, target
		}
	}
	actual := routes[0].Quality
	if actual <= 0 {
		actual = target
	}
	return 0, actual
}

// ResolveLocal registers a completed offline file for loopback playback.
// The returned URL supports Range requests through http.ServeContent.
func (g *Gateway) ResolveLocal(owner, source, filePath, mime, title string) (map[string]any, error) {
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() {
		return nil, errors.New("离线文件不存在")
	}
	if mime == "" {
		mime = "video/mp4"
	}
	id := randomToken(24)
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{ID: id, Source: source, Owner: owner, Title: title, ctx: ctx, cancel: cancel, refs: map[string]ref{}, cencRoute: -1, localPath: filePath, localMime: mime}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		cancel()
		return nil, errors.New("媒体服务已关闭")
	}
	g.sessions[id] = s
	g.mu.Unlock()
	base := g.base + "/media/" + id + "/video"
	return map[string]any{
		"session": id, "url": base, "headers": map[string]string{}, "routeIndex": 0, "routeCount": 1,
		"quality": 0, "qualities": []int{}, "local": true,
	}, nil
}

func randomToken(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func (g *Gateway) session(id string) *Session {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.sessions[id]
}

// Release ends a session; its URL starts returning 410.
func (g *Gateway) Release(id string) bool {
	g.mu.Lock()
	s, ok := g.sessions[id]
	if ok {
		delete(g.sessions, id)
	}
	g.mu.Unlock()
	if ok {
		s.cancel()
		removeSessionFiles(s)
	}
	return ok
}

// ReleaseOwner removes all sessions of one user session.
func (g *Gateway) ReleaseOwner(owner string) {
	g.mu.Lock()
	var sessions []*Session
	for id, s := range g.sessions {
		if s.Owner == owner {
			sessions = append(sessions, s)
			delete(g.sessions, id)
		}
	}
	g.mu.Unlock()
	for _, s := range sessions {
		s.cancel()
		removeSessionFiles(s)
	}
}

// Fallback switches a session to its next route and returns the updated plan.
func (g *Gateway) Fallback(id, owner string) (map[string]any, error) {
	g.mu.RLock()
	s := g.sessions[id]
	g.mu.RUnlock()
	if s == nil || s.Owner != owner {
		return nil, errors.New("播放会话不存在或已过期")
	}
	s.mu.Lock()
	if s.Index+1 >= len(s.Routes) {
		s.mu.Unlock()
		return nil, errors.New("没有其他可用播放线路")
	}
	s.Index++
	index := s.Index
	s.refs = map[string]ref{}
	s.mu.Unlock()
	removeSessionFiles(s)
	base := g.base + "/media/" + id + "/video"
	route := s.Routes[index]
	routeQuality := route.Quality
	if routeQuality <= 0 {
		routeQuality = s.Quality
	}
	s.Quality = routeQuality
	plan := map[string]any{
		"session": id, "url": base, "headers": map[string]string{}, "routeIndex": index, "routeCount": len(s.Routes),
		"quality": routeQuality, "qualities": s.Qualities, "danmakuId": s.DanmakuID,
	}
	if len(route.CENCKey) > 0 {
		plan["decryptedUrl"] = base + "?decrypt=1"
	}
	return plan, nil
}

func (g *Gateway) SessionInfo(id string) (source, danmakuID, owner string, ok bool) {
	g.mu.RLock()
	s := g.sessions[id]
	g.mu.RUnlock()
	if s == nil {
		return "", "", "", false
	}
	return s.Source, s.DanmakuID, s.Owner, true
}

var allowedOrigins = map[string]bool{
	"tauri://localhost":      true,
	"http://tauri.localhost": true,
	"http://127.0.0.1:1420":  true,
	"http://localhost:1420":  true,
}

func (g *Gateway) handle(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if origin != "" {
		if !allowedOrigins[origin] {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/media/")
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 2 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	s := g.session(parts[0])
	if s == nil {
		http.Error(w, "session expired", http.StatusGone)
		return
	}
	switch {
	case parts[1] == "video" && len(parts) == 2:
		s.mu.Lock()
		localPath, localMime := s.localPath, s.localMime
		route := Route{}
		if localPath == "" && s.Index < len(s.Routes) {
			route = s.Routes[s.Index]
		}
		s.mu.Unlock()
		if localPath != "" {
			f, err := os.Open(localPath)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil {
				http.Error(w, "local file unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", localMime)
			w.Header().Set("Accept-Ranges", "bytes")
			http.ServeContent(w, r, info.Name(), info.ModTime(), f)
			return
		}
		if route.Format == "hls" || strings.Contains(strings.ToLower(route.URL), ".m3u8") {
			g.servePlaylist(w, r, s, route.URL, route.Headers)
			return
		}
		if len(route.CENCKey) > 0 {
			g.serveCENC(w, r, s, route)
			return
		}
		g.serveRemote(w, r, s, route.URL, route.Headers, false)
	case parts[1] == "r" && len(parts) == 3:
		s.mu.Lock()
		rf, ok := s.refs[parts[2]]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if rf.Playlist {
			g.servePlaylist(w, r, s, rf.URL, rf.Headers)
			return
		}
		g.serveRemote(w, r, s, rf.URL, rf.Headers, false)
	default:
		http.NotFound(w, r)
	}
}

func (g *Gateway) fetch(r *http.Request, s *Session, target string, headers map[string]string, rangeHeader string) (*http.Response, error) {
	ctx, cancelRequest := context.WithCancel(r.Context())
	stop := context.AfterFunc(s.ctx, cancelRequest)
	cancel := func() { stop(); cancelRequest() }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for k, v := range headers {
		if strings.EqualFold(k, "range") || strings.EqualFold(k, "host") || strings.EqualFold(k, "connection") {
			continue
		}
		req.Header.Set(k, v)
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/124.0 Mobile Safari/537.36")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "*/*")
	}
	var client *http.Client
	if s.clientFor != nil {
		client, err = s.clientFor(req.URL)
		if err != nil {
			cancel()
			return nil, err
		}
	} else {
		client = g.net.Client(s.Source)
	}
	if transport, ok := client.Transport.(*http.Transport); ok && s.clientFor == nil {
		transport.ResponseHeaderTimeout = 45 * time.Second
	}
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (g *Gateway) servePlaylist(w http.ResponseWriter, r *http.Request, s *Session, target string, headers map[string]string) {
	resp, err := g.fetch(r, s, target, headers, "")
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20+1))
	if err != nil || len(data) > 8<<20 {
		http.Error(w, "playlist too large", http.StatusBadGateway)
		return
	}
	base := resp.Request.URL
	rewritten := rewritePlaylist(string(data), func(raw string, variant bool) (string, error) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil {
			return "", err
		}
		abs := base.ResolveReference(u).String()
		isList := variant || strings.Contains(strings.ToLower(u.Path), ".m3u8") || strings.Contains(strings.ToLower(strings.SplitN(abs, "?", 2)[0]), ".m3u8")
		if !isList && strings.Contains(strings.ToLower(u.Path), "m3u8") {
			isList = true
		}
		if isPlaylistURL(abs) {
			isList = true
		}
		s.mu.Lock()
		s.seq++
		id := fmt.Sprintf("%d", s.seq)
		s.refs[id] = ref{URL: abs, Headers: headers, Playlist: isList}
		s.mu.Unlock()
		return g.base + "/media/" + s.ID + "/r/" + id, nil
	})
	if rewritten == "" {
		http.Error(w, "invalid playlist", http.StatusBadGateway)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, rewritten)
}

func isPlaylistURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") || strings.Contains(strings.ToLower(u.Path), "playlist") || strings.Contains(strings.ToLower(u.Path), "/m3u8")
}

// rewritePlaylist rewrites URI lines and URI="..." attributes of an HLS
// playlist. It returns "" on malformed input.
func rewritePlaylist(body string, mapURI func(string, bool) (string, error)) string {
	variant := false
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trim := strings.TrimRight(line, "\r")
		if strings.HasPrefix(trim, "#") {
			if strings.HasPrefix(trim, "#EXT-X-STREAM-INF:") {
				variant = true
			}
			replaced := replaceURIAttr(trim, func(raw string) (string, error) {
				return mapURI(raw, strings.HasPrefix(trim, "#EXT-X-MEDIA:") || strings.HasPrefix(trim, "#EXT-X-I-FRAME-STREAM-INF:"))
			})
			if replaced == "" {
				return ""
			}
			out = append(out, replaced)
			continue
		}
		if strings.TrimSpace(trim) == "" {
			out = append(out, trim)
			continue
		}
		id, err := mapURI(strings.TrimSpace(trim), variant)
		variant = false
		if err != nil {
			return ""
		}
		out = append(out, id)
	}
	return strings.Join(out, "\n")
}

func replaceURIAttr(line string, mapURI func(string) (string, error)) string {
	const marker = `URI="`
	start := 0
	var b strings.Builder
	for {
		i := strings.Index(line[start:], marker)
		if i < 0 {
			b.WriteString(line[start:])
			break
		}
		i += start
		b.WriteString(line[start : i+len(marker)])
		j := strings.IndexByte(line[i+len(marker):], '"')
		if j < 0 {
			return ""
		}
		raw := line[i+len(marker) : i+len(marker)+j]
		id, err := mapURI(raw)
		if err != nil {
			return ""
		} else {
			b.WriteString(id)
		}
		b.WriteByte('"')
		start = i + len(marker) + j + 1
	}
	return b.String()
}

func (g *Gateway) serveRemote(w http.ResponseWriter, r *http.Request, s *Session, target string, headers map[string]string, _ bool) {
	resp, err := g.fetch(r, s, target, headers, r.Header.Get("Range"))
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	for _, k := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	if w.Header().Get("Accept-Ranges") == "" {
		w.Header().Set("Accept-Ranges", "bytes")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	buf := make([]byte, 64<<10)
	_, _ = io.CopyBuffer(w, resp.Body, buf)
}

// VerifyToken is a helper used by tests to derive an unguessable playback key.
func VerifyToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
