// Package engine routes client actions to Playlet's own hot-updatable source
// modules and connects them to the loopback media gateway and cover cache.
package engine

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"playlet/sources/maccms"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"playlet/builtin"
	srcapi "playlet/contract/source"
	"playlet/covers"
	"playlet/media"
	"playlet/netx"
	srce "playlet/source"
)

type Engine struct {
	dir      string
	net      *netx.Manager
	sources  *srce.Engine
	media    *media.Gateway
	covers   *covers.Service
	family   bool
	appVer   string
	builtin  map[string]builtin.Provider
	mu       sync.Mutex
	sessions map[string]moduleSession
}

type moduleSession struct {
	drama   map[string]any
	chapter map[string]any
}

func Open(dir string, network *netx.Manager, family bool, appVersion string, officialKey []byte) (*Engine, error) {
	se, err := srce.OpenWithKey(dir, network, family, appVersion, ed25519.PublicKey(officialKey))
	if err != nil {
		return nil, err
	}
	gw, err := media.NewGateway(network)
	if err != nil {
		se.Close()
		return nil, err
	}
	return &Engine{dir: dir, net: network, sources: se, media: gw, covers: covers.New(dir, network), family: family, appVer: appVersion, builtin: map[string]builtin.Provider{"playlet": builtin.NewShorts()}, sessions: map[string]moduleSession{}}, nil
}

func (e *Engine) Close() {
	if e.media != nil {
		e.media.Close()
	}
	if e.sources != nil {
		e.sources.Close()
	}
}
func (e *Engine) Sources() *srce.Engine   { return e.sources }
func (e *Engine) Media() *media.Gateway   { return e.media }
func (e *Engine) Covers() *covers.Service { return e.covers }
func (e *Engine) Family() bool            { return e.family }

// SetAdultUnlocked toggles adult sources on the personal channel. Family
// builds ignore this call and keep adult sources unavailable.
func (e *Engine) SetAdultUnlocked(unlocked bool) {
	e.sources.SetAdultUnlocked(unlocked)
}

// AdultUnlocked reports whether adult sources are available this session.
func (e *Engine) AdultUnlocked() bool { return e.sources.AdultUnlocked() }

// SourceViews returns enabled module sources in the client's source shape.
func (e *Engine) SourceViews() []map[string]any {
	list := e.sources.SourceList()
	e.mu.Lock()
	ids := make([]string, 0, len(e.builtin))
	for id := range e.builtin {
		if id != "playlet" {
			ids = append(ids, id)
		}
	}
	e.mu.Unlock()
	sort.Strings(ids)
	out := make([]map[string]any, 0, len(list)+len(ids)+1)
	for _, id := range append([]string{"playlet"}, ids...) {
		b, _ := e.builtinByID(id)
		if b == nil {
			continue
		}
		out = append(out, map[string]any{
			"id": b.ID(), "name": b.Name(), "description": b.Description(), "version": e.appVer,
			"adult": false, "available": true, "continuousFeed": false, "capabilities": builtinCaps(b),
			"search": b.Searchable(), "danmaku": b.DanmakuEnabled(), "metadata": b.Metadata(), "offline": b.Offline(),
		})
	}
	for _, s := range list {
		m := map[string]any{
			"id": s.ID, "name": s.Name, "description": s.Description, "version": s.Version,
			"adult": s.Adult, "available": true, "account": hasCap(s.Capabilities, "account"), "continuousFeed": s.ContinuousFeed, "capabilities": s.Capabilities,
			"search": true, "danmaku": hasCap(s.Capabilities, "danmaku"), "metadata": hasCap(s.Capabilities, "metadata"),
			"offline": true,
		}
		out = append(out, m)
	}
	return out
}

func hasCap(caps []string, want string) bool {
	for _, c := range caps {
		if c == want {
			return true
		}
	}
	return false
}

func (e *Engine) Source(id string) (srce.SourceInfo, bool) {
	if b, ok := e.builtinByID(id); ok {
		return srce.SourceInfo{ID: b.ID(), Name: b.Name(), Description: b.Description(), Version: e.appVer, Capabilities: builtinCaps(b)}, true
	}
	for _, s := range e.sources.SourceList() {
		if s.ID == id {
			return s, true
		}
	}
	return srce.SourceInfo{}, false
}

func (e *Engine) call(ctx context.Context, id, action string, params any) (json.RawMessage, error) {
	if _, ok := e.Source(id); !ok {
		return nil, errors.New("站源不可用或已停用")
	}
	return e.sources.Call(ctx, id, action, params)
}

func builtinDrama(id string, d builtin.Drama) map[string]any {
	m := map[string]any{
		"id": id + ":" + d.ID, "source": id, "dramaId": d.ID, "sourceId": d.ID, "title": d.Title,
		"episodes": d.Episodes, "description": d.Description, "category": d.Category,
		"categoryName": d.CategoryName, "badge": d.Badge, "cover": d.Cover,
	}
	if len(d.Tags) > 0 {
		m["tags"] = d.Tags
	}
	return m
}

func (e *Engine) builtinByID(id string) (builtin.Provider, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	b, ok := e.builtin[id]
	return b, ok
}

func normalizeDrama(id string, d srcapi.Drama) map[string]any {
	local := d.DramaID
	m := map[string]any{
		"id": id + ":" + local, "source": id, "dramaId": local, "sourceId": local, "title": d.Title,
		"episodes": d.Episodes, "description": d.Description, "category": d.Category,
		"categoryName": d.CategoryName, "badge": d.Badge, "cover": d.Cover,
	}
	if len(d.Tags) > 0 {
		m["tags"] = d.Tags
	}
	return m
}

func localDramaID(id, dramaID string) (string, error) {
	prefix := id + ":"
	if !strings.HasPrefix(dramaID, prefix) || len(dramaID) <= len(prefix) {
		return "", errors.New("剧目标识无效")
	}
	return strings.TrimPrefix(dramaID, prefix), nil
}

// Catalog lists or searches a source. It returns rows in the shape expected by
// existing Playlet clients (flat Drama for catalog/search).
func (e *Engine) Catalog(ctx context.Context, id, query, category string, page int) (map[string]any, error) {
	if page < 1 {
		page = 1
	}
	if b, ok := e.builtinByID(id); ok {
		var (
			res builtin.ListResult
			err error
		)
		if strings.TrimSpace(query) != "" {
			res, err = b.Search(ctx, page, query)
		} else {
			res, err = b.Catalog(ctx, page, category)
		}
		if err != nil {
			return nil, err
		}
		items := make([]any, 0, len(res.Items))
		for _, d := range res.Items {
			items = append(items, builtinDrama(id, d))
		}
		return map[string]any{"items": items, "page": page, "hasMore": res.HasMore}, nil
	}
	var (
		raw json.RawMessage
		err error
	)
	if strings.TrimSpace(query) != "" {
		raw, err = e.call(ctx, id, srcapi.ActionSearch, srcapi.SearchRequest{Query: strings.TrimSpace(query), Page: page})
	} else {
		raw, err = e.call(ctx, id, srcapi.ActionList, srcapi.ListRequest{Category: category, Page: page})
	}
	if err != nil {
		return nil, err
	}
	var res srcapi.ListResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, errors.New("站源返回的列表格式无效")
	}
	items := make([]any, 0, len(res.Items))
	for _, d := range res.Items {
		if strings.TrimSpace(d.DramaID) == "" || strings.TrimSpace(d.Title) == "" {
			continue
		}
		items = append(items, normalizeDrama(id, d))
	}
	out := map[string]any{"items": items, "page": page, "hasMore": res.HasMore || (res.TotalPages > page)}
	if res.TotalPages > 0 {
		out["totalPages"] = res.TotalPages
	}
	return out, nil
}

func (e *Engine) rankingData(ctx context.Context, id string, request srcapi.RankingRequest) (srcapi.RankingResult, error) {
	var rankings srcapi.RankingResult
	source, ok := e.Source(id)
	if !ok || !source.Rankings {
		return rankings, errors.New("本站源没有可用榜单")
	}
	raw, err := e.call(ctx, id, srcapi.ActionRankings, request)
	if err != nil {
		return rankings, err
	}
	if err := json.Unmarshal(raw, &rankings); err != nil {
		return rankings, errors.New("站源返回的榜单格式无效")
	}
	return rankings, nil
}

func (e *Engine) RankingBoards(ctx context.Context, id string) ([]srcapi.Category, error) {
	rankings, err := e.rankingData(ctx, id, srcapi.RankingRequest{})
	return rankings.Boards, err
}

func (e *Engine) Rankings(ctx context.Context, id, board string, page int) (map[string]any, error) {
	if strings.TrimSpace(board) == "" {
		return nil, errors.New("缺少榜单标识")
	}
	page = max(1, page)
	rankings, err := e.rankingData(ctx, id, srcapi.RankingRequest{Board: board, Page: page})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(rankings.Items))
	for _, item := range rankings.Items {
		if item.Rank <= 0 || strings.TrimSpace(item.Drama.DramaID) == "" || strings.TrimSpace(item.Drama.Title) == "" {
			continue
		}
		items = append(items, map[string]any{"rank": item.Rank, "drama": normalizeDrama(id, item.Drama), "metric": item.Metric})
	}
	return map[string]any{
		"items": items, "page": page, "totalPages": rankings.TotalPages,
		"hasMore": rankings.HasMore || rankings.TotalPages > page, "warning": rankings.Warning,
	}, nil
}

func (e *Engine) Categories(ctx context.Context, id string) (map[string]any, error) {
	if b, ok := e.builtinByID(id); ok {
		cats, err := b.Categories(ctx)
		if err != nil {
			return nil, err
		}
		items := make([]any, 0, len(cats))
		for _, c := range cats {
			items = append(items, map[string]any{"id": c.ID, "name": c.Name})
		}
		return map[string]any{"items": items}, nil
	}
	raw, err := e.call(ctx, id, srcapi.ActionCategories, srcapi.CategoriesRequest{})
	if err != nil {
		return nil, err
	}
	var cats []srcapi.Category
	if err := json.Unmarshal(raw, &cats); err != nil {
		// Some scripts return {categories:[...]} or {items:[...]}; accept both.
		var wrapped struct {
			Categories []srcapi.Category `json:"categories"`
			Items      []srcapi.Category `json:"items"`
		}
		if json.Unmarshal(raw, &wrapped) != nil {
			return nil, errors.New("站源返回的分类格式无效")
		}
		if len(wrapped.Categories) > 0 {
			cats = wrapped.Categories
		} else {
			cats = wrapped.Items
		}
	}
	items := make([]any, 0, len(cats))
	for _, c := range cats {
		items = append(items, map[string]any{"id": c.ID, "name": c.Name})
	}
	return map[string]any{"items": items}, nil
}

// Detail loads a drama's chapters. It returns normalized drama and chapters.
func (e *Engine) Detail(ctx context.Context, id string, drama map[string]any) (map[string]any, error) {
	local, err := localDramaID(id, textOf(drama["id"]))
	if err != nil {
		return nil, err
	}
	if b, ok := e.builtinByID(id); ok {
		d, chapters, err := b.Detail(ctx, local)
		if err != nil {
			return nil, err
		}
		if d.ID == "" {
			d.ID = local
		}
		outDrama := builtinDrama(id, d)
		for k, v := range drama {
			if _, exists := outDrama[k]; !exists {
				outDrama[k] = v
			}
		}
		items := make([]any, 0, len(chapters))
		for i, c := range chapters {
			if c.Number == 0 {
				c.Number = i + 1
			}
			if c.Title == "" {
				c.Title = fmt.Sprintf("第 %d 集", c.Number)
			}
			items = append(items, map[string]any{"id": c.ID, "title": c.Title, "number": c.Number, "source": id, "currentEpisode": c.Number, "index": i + 1, "pageUrl": c.PageURL})
		}
		return map[string]any{"drama": outDrama, "chapters": items}, nil
	}
	raw, err := e.call(ctx, id, srcapi.ActionDetail, srcapi.DetailRequest{ID: local})
	if err != nil {
		return nil, err
	}
	var res srcapi.DetailResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, errors.New("站源返回的详情格式无效")
	}
	if res.Drama.DramaID == "" {
		res.Drama.DramaID = local
	}
	if res.Drama.Title == "" {
		res.Drama.Title = textOf(drama["title"])
	}
	if res.Drama.Cover == "" {
		res.Drama.Cover = textOf(drama["cover"])
	}
	outDrama := normalizeDrama(id, res.Drama)
	for k, v := range drama {
		if _, exists := outDrama[k]; !exists {
			outDrama[k] = v
		}
	}
	if res.Drama.Cover == "" && textOf(outDrama["cover"]) != "" {
		outDrama["cover"] = textOf(outDrama["cover"])
	}
	chapters := make([]any, 0, len(res.Chapters))
	for i, c := range res.Chapters {
		if c.ID == "" {
			continue
		}
		if c.Number == 0 {
			c.Number = i + 1
		}
		if c.Title == "" {
			c.Title = fmt.Sprintf("第 %d 集", c.Number)
		}
		canonical := moduleChapterID(id, local, c.ID)
		chapters = append(chapters, map[string]any{"id": canonical, "title": c.Title, "number": c.Number, "source": id, "currentEpisode": c.Number, "index": i + 1, "pageUrl": c.PageURL})
	}
	out := map[string]any{"drama": outDrama, "chapters": chapters}
	if res.Warning != "" {
		out["warning"] = res.Warning
	}
	return out, nil
}

var cleanChapterPart = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,255}$`)

// moduleChapterID returns the stable progress key for a module chapter:
// "<source>:<localDramaID>:<rawChapterID>". Raw IDs that already fit the store
// format are kept as-is; IDs with ':' or other unsafe characters are encoded
// reversibly with URL-safe base64 so progress validation and restore still work.
func moduleChapterID(source, local, raw string) string {
	part := raw
	if !cleanChapterPart.MatchString(raw) || strings.HasPrefix(raw, "_b64_") {
		part = "_b64_" + base64.RawURLEncoding.EncodeToString([]byte(raw))
	}
	return source + ":" + local + ":" + part
}

func moduleChapterRaw(source, local, id string) string {
	prefix := source + ":" + local + ":"
	if !strings.HasPrefix(id, prefix) {
		return id
	}
	part := strings.TrimPrefix(id, prefix)
	if strings.HasPrefix(part, "_b64_") {
		if raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(part, "_b64_")); err == nil {
			return string(raw)
		}
	}
	return part
}

type resolveReply struct {
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers"`
	Format    string            `json:"format"`
	Quality   int               `json:"quality"`
	Qualities []int             `json:"qualities"`
	Routes    []srcapi.Media    `json:"routes"`
	Key       json.RawMessage   `json:"cencKey"`
	DanmakuID string            `json:"danmakuId"`
	Warning   string            `json:"warning"`
}

func decodeKey(raw json.RawMessage) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var arr []int
	if json.Unmarshal(raw, &arr) == nil {
		if len(arr) == 0 || len(arr) > 64 {
			return nil
		}
		out := make([]byte, len(arr))
		for i, v := range arr {
			if v < 0 || v > 255 {
				return nil
			}
			out[i] = byte(v)
		}
		return out
	}
	var b64 string
	if json.Unmarshal(raw, &b64) == nil {
		if b, err := base64.StdEncoding.DecodeString(b64); err == nil && len(b) <= 64 {
			return b
		}
	}
	return nil
}

func (e *Engine) Resolve(ctx context.Context, owner, id string, drama, chapter map[string]any, index, quality int) (map[string]any, error) {
	local, err := localDramaID(id, textOf(drama["id"]))
	if err != nil {
		return nil, err
	}
	if textOf(chapter["id"]) == "" {
		return nil, errors.New("剧集标识无效")
	}
	if b, ok := e.builtinByID(id); ok {
		resolved, err := b.Resolve(ctx, builtin.Task{DramaID: local, DramaTitle: textOf(drama["title"]), Chapter: builtin.Chapter{ID: textOf(chapter["id"]), Title: textOf(chapter["title"]), PageURL: textOf(chapter["pageUrl"])}, Index: index, DownloadQuality: quality})
		if err != nil {
			return nil, err
		}
		routes := []media.Route{{URL: resolved.Media.URL, Headers: resolved.Media.Headers, Format: resolved.Media.Format, Quality: resolved.Media.Quality}}
		for _, v := range resolved.Media.Variants {
			if v.URL != "" {
				routes = append(routes, media.Route{URL: v.URL, Headers: v.Headers, Format: v.Format, Quality: v.Quality})
			}
		}
		q := quality
		if q == 0 {
			q = resolved.Media.Quality
		}
		var client media.ClientForURL
		if mac, ok := b.(*maccms.Provider); ok {
			client = mac.Client
		}
		plan, err := e.media.ResolveWithClient(owner, id, routes, q, resolved.Qualities, resolved.DanmakuID, textOf(drama["title"]), client)
		if err != nil {
			return nil, err
		}
		plan["local"] = false
		return plan, nil
	}
	modDrama := cloneMap(drama)
	modDrama["id"] = local
	modDrama["dramaId"] = local
	modChapter := cloneMap(chapter)
	modChapter["id"] = moduleChapterRaw(id, local, textOf(chapter["id"]))
	raw, err := e.call(ctx, id, srcapi.ActionResolve, srcapi.ResolveRequest{Drama: modDrama, Chapter: modChapter, Quality: quality})
	if err != nil {
		return nil, err
	}
	var rr resolveReply
	if err := json.Unmarshal(raw, &rr); err != nil {
		return nil, errors.New("站源返回的播放信息格式无效")
	}
	key := decodeKey(rr.Key)
	var routes []media.Route
	if len(rr.Routes) > 0 {
		for _, m := range rr.Routes {
			routeKey := key
			if len(m.CENCKey) > 0 {
				if k := decodeKey(m.CENCKey); len(k) > 0 {
					routeKey = k
				}
			}
			routes = append(routes, media.Route{URL: m.URL, Headers: m.Headers, Format: m.Format, Quality: m.Quality, CENCKey: routeKey})
		}
	} else if rr.URL != "" {
		routes = append(routes, media.Route{URL: rr.URL, Headers: rr.Headers, Format: rr.Format, Quality: rr.Quality, CENCKey: key})
	}
	if len(routes) == 0 {
		return nil, errors.New("站源未返回播放地址")
	}
	qualityOut := quality
	if qualityOut == 0 {
		qualityOut = rr.Quality
	}
	qualities := rr.Qualities
	if len(qualities) == 0 && qualityOut > 0 {
		qualities = []int{qualityOut}
	}
	qualities = append([]int(nil), qualities...)
	plan, err := e.media.Resolve(owner, id, routes, qualityOut, qualities, rr.DanmakuID, textOf(drama["title"]))
	if err != nil {
		return nil, err
	}
	plan["local"] = false
	if rr.Warning != "" {
		plan["warning"] = rr.Warning
	}
	if session, ok := plan["session"].(string); ok && session != "" {
		e.mu.Lock()
		e.sessions[session] = moduleSession{drama: modDrama, chapter: cloneMap(modChapter)}
		e.mu.Unlock()
	}
	return plan, nil
}

// Account returns the optional account/login form state of a module source.
func (e *Engine) Account(ctx context.Context, id string) (map[string]any, error) {
	if _, ok := e.builtinByID(id); ok {
		return map[string]any{"loggedIn": true, "label": "本地"}, nil
	}
	raw, err := e.call(ctx, id, srcapi.ActionAccount, map[string]any{})
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil, errors.New("站源返回的账号状态格式无效")
	}
	return out, nil
}

// Login forwards credentials to a module source and returns the refreshed state.
func (e *Engine) Login(ctx context.Context, id string, params map[string]any) (map[string]any, error) {
	if _, ok := e.builtinByID(id); ok {
		return nil, errors.New("本地站源无需登录")
	}
	raw, err := e.call(ctx, id, srcapi.ActionLogin, params)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if len(raw) > 0 && json.Unmarshal(raw, &out) != nil {
		return nil, errors.New("站源返回的登录结果格式无效")
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// Logout clears a module's stored account session.
func (e *Engine) Logout(ctx context.Context, id string) (map[string]any, error) {
	if _, ok := e.builtinByID(id); ok {
		return map[string]any{"loggedIn": true}, nil
	}
	raw, err := e.call(ctx, id, srcapi.ActionLogout, map[string]any{})
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if len(raw) > 0 && json.Unmarshal(raw, &out) != nil {
		return nil, errors.New("站源返回的登出结果格式无效")
	}
	if out == nil {
		out = map[string]any{"loggedIn": false}
	}
	return out, nil
}

func (e *Engine) Fallback(owner, session string) (map[string]any, error) {
	return e.media.Fallback(session, owner)
}

func (e *Engine) Release(owner, session string) bool {
	_, _, sessionOwner, ok := e.media.SessionInfo(session)
	if !ok || sessionOwner != owner {
		return false
	}
	e.mu.Lock()
	delete(e.sessions, session)
	e.mu.Unlock()
	return e.media.Release(session)
}

func (e *Engine) Cover(ctx context.Context, id, address string, force bool) ([]byte, error) {
	if _, ok := e.Source(id); !ok {
		return nil, errors.New("站源不可用或已停用")
	}
	if b, ok := e.builtinByID(id); ok {
		if mac, ok := b.(*maccms.Provider); ok {
			return e.covers.GetWithClient(ctx, id, address, force, mac.Client)
		}
	}
	return e.covers.Get(ctx, id, address, force)
}

func (e *Engine) Danmaku(ctx context.Context, owner, session string, durationMs int) (map[string]any, error) {
	src, danmakuID, sessionOwner, ok := e.media.SessionInfo(session)
	if !ok || sessionOwner != owner {
		return nil, errors.New("播放会话不存在或已过期")
	}
	if danmakuID == "" {
		return map[string]any{"items": []any{}}, nil
	}
	if b, ok := e.builtinByID(src); ok {
		return b.Danmaku(ctx, session, durationMs), nil
	}
	e.mu.Lock()
	ms, ok := e.sessions[session]
	e.mu.Unlock()
	if !ok {
		return map[string]any{"items": []any{}}, nil
	}
	params := map[string]any{"drama": ms.drama, "chapter": ms.chapter}
	if durationMs > 0 {
		params["durationMs"] = durationMs
	}
	raw, err := e.call(ctx, src, srcapi.ActionDanmaku, params)
	if err != nil {
		return nil, err
	}
	var res srcapi.DanmakuResult
	if json.Unmarshal(raw, &res) != nil || res.Items == nil {
		return map[string]any{"items": []any{}}, nil
	}
	return map[string]any{"items": res.Items}, nil
}

func textOf(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case float64:
		return int(n)
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}

func builtinCaps(b builtin.Provider) []string {
	caps := []string{"search"}
	if b.DanmakuEnabled() {
		caps = append(caps, "danmaku")
	}
	return caps
}

func (e *Engine) RegisterMacCMS(id, name, endpoint string) error {
	if e.family {
		return errors.New("家庭版不支持自定义站源")
	}
	p, err := maccms.New(id, name, endpoint, e.net)
	if err != nil {
		return err
	}
	if _, exists := e.Source(id); exists {
		return errors.New("站源标识已注册")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, exists := e.builtin[id]; exists {
		return errors.New("站源标识已注册")
	}
	e.builtin[id] = p
	return nil
}
func (e *Engine) RemoveMacCMS(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.builtin[id].(*maccms.Provider); ok {
		delete(e.builtin, id)
	}
}
func (e *Engine) ValidateMacCMS(ctx context.Context, id, endpoint string) error {
	if e.family {
		return errors.New("家庭版不支持自定义站源")
	}
	p, err := maccms.New(id, id, endpoint, e.net)
	if err != nil {
		return err
	}
	return p.Validate(ctx)
}
