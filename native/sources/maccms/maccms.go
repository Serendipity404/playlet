package maccms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"playlet/netx"
	"regexp"
	"strconv"
	"strings"
	"time"

	"playlet/builtin"
)

const macResponseLimit = 8 << 20

var (
	errMacSchema   = errors.New("MacCMS v10 JSON 响应结构无效")
	macSourceID    = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
	errLogin       = errors.New("MacCMS 需要登录")
	errUnavailable = errors.New("MacCMS 站源不可用")
)

type Provider struct {
	id, name string
	routes   *netx.Manager
	endpoint *url.URL
	client   *http.Client
	network  macNetwork
}

var _ builtin.Provider = (*Provider)(nil)

func newMacProvider(id, name, endpoint string, network macNetwork) (*Provider, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || !macValidURL(u) {
		return nil, errMacURL
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return nil, errMacURL
	}
	return &Provider{
		id: id, name: name,
		endpoint: u, network: network, client: network.client(),
	}, nil
}

func New(id, name, endpoint string, routes *netx.Manager) (*Provider, error) {
	if !macSourceID.MatchString(id) || strings.TrimSpace(name) == "" {
		return nil, errors.New("MacCMS 站源标识或名称无效")
	}
	p, err := newMacProvider(id, strings.TrimSpace(name), endpoint, macDefaultNetwork())
	if err != nil {
		return nil, err
	}
	p.routes = routes
	return p, nil
}
func (p *Provider) ID() string           { return p.id }
func (p *Provider) Name() string         { return p.name }
func (p *Provider) Description() string  { return "MacCMS" }
func (p *Provider) Homepage() string     { return "" }
func (p *Provider) Offline() bool        { return true }
func (p *Provider) Searchable() bool     { return true }
func (p *Provider) DanmakuEnabled() bool { return false }
func (p *Provider) Metadata() bool       { return false }
func (p *Provider) ProxyRoute() string   { return p.id }
func (p *Provider) Danmaku(context.Context, string, int) map[string]any {
	return map[string]any{"items": []any{}}
}
func (p *Provider) Resolve(ctx context.Context, task builtin.Task) (builtin.ResolveResult, error) {
	task.DramaID = p.id + ":" + task.DramaID
	m, err := p.ResolveMedia(ctx, task)
	return builtin.ResolveResult{Media: m}, err
}
func (p *Provider) Catalog(ctx context.Context, page int, category string) (builtin.ListResult, error) {
	items, more, err := p.catalog(ctx, page, strings.TrimSpace(category), "")
	return builtin.ListResult{Items: items, HasMore: more}, err
}
func (p *Provider) Search(ctx context.Context, page int, query string) (builtin.ListResult, error) {
	items, more, err := p.catalog(ctx, page, "", strings.TrimSpace(query))
	return builtin.ListResult{Items: items, HasMore: more}, err
}
func (p *Provider) Validate(ctx context.Context) error {
	result, err := p.fetch(ctx, "list", 1, "", "", "")
	if err != nil {
		return err
	}
	if len(result.List) == 0 {
		if len(result.Class) == 0 {
			return errMacSchema
		}
		return nil
	}
	_, err = p.video(ctx, result.List[0].ID.String())
	return err
}

type macResponse struct {
	Code      json.Number `json:"code"`
	Page      json.Number `json:"page"`
	PageCount json.Number `json:"pagecount"`
	Total     json.Number `json:"total"`
	Limit     json.Number `json:"limit"`
	Class     []struct {
		ID   json.Number `json:"type_id"`
		Name string      `json:"type_name"`
	} `json:"class"`
	List []macVideo `json:"list"`
	base *url.URL
	more bool
}

type macVideo struct {
	ID       json.Number `json:"vod_id"`
	Name     string      `json:"vod_name"`
	Category string      `json:"type_name"`
	Picture  string      `json:"vod_pic"`
	Remarks  string      `json:"vod_remarks"`
	Blurb    string      `json:"vod_blurb"`
	Content  string      `json:"vod_content"`
	Total    any         `json:"vod_total"`
	PlayFrom string      `json:"vod_play_from"`
	PlayURL  *string     `json:"vod_play_url"`
}

func macPositiveID(s string) bool {
	v, err := strconv.ParseUint(s, 10, 64)
	return err == nil && v > 0
}

func (r *macResponse) check(page int) error {
	code, err := r.Code.Int64()
	if err != nil {
		return errMacSchema
	}
	if code != 1 {
		return fmt.Errorf("MacCMS 接口返回错误码 %d", code)
	}
	if r.List == nil {
		return errMacSchema
	}
	for _, c := range r.Class {
		if !macPositiveID(c.ID.String()) || strings.TrimSpace(c.Name) == "" {
			return errMacSchema
		}
	}
	for _, item := range r.List {
		if !macPositiveID(item.ID.String()) || strings.TrimSpace(item.Name) == "" {
			return errMacSchema
		}
		switch item.Total.(type) {
		case nil, string, float64:
		default:
			return errMacSchema
		}
	}
	if page == 0 {
		return nil
	} // A detail lookup by ids may omit pagination.
	current, err := r.Page.Int64()
	if err != nil || current != int64(page) {
		return errMacSchema
	}
	pages, err := r.PageCount.Int64()
	if r.PageCount == "" {
		total, e1 := r.Total.Int64()
		limit, e2 := r.Limit.Int64()
		if e1 != nil || e2 != nil || total < 0 || limit <= 0 {
			return errMacSchema
		}
		pages = total / limit
		if total%limit != 0 {
			pages++
		}
	} else if err != nil || pages < 0 {
		return errMacSchema
	}
	r.more = current < pages && len(r.List) > 0
	return nil
}

func (p *Provider) fetch(ctx context.Context, action string, page int, category, query, id string) (*macResponse, error) {
	u := *p.endpoint
	args := u.Query()
	for key, value := range map[string]string{"ac": action, "pg": strconv.Itoa(max(1, page)), "t": category, "wd": query, "ids": id} {
		if value == "" {
			args.Del(key)
		} else {
			args.Set(key, value)
		}
	}
	u.RawQuery = args.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errMacURL
	}
	req.Header.Set("Accept", "application/json")
	client, err := p.Client(req.URL)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := client.Do(req.WithContext(reqCtx))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errMacURL) {
			return nil, errMacURL
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, context.DeadlineExceeded
		}
		return nil, errors.New("MacCMS 接口连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return nil, errLogin
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MacCMS 接口 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, macResponseLimit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("MacCMS 响应读取失败")
	}
	if len(data) > macResponseLimit {
		return nil, errors.New("MacCMS 响应超过 8 MiB")
	}
	var result macResponse
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &result); err != nil {
		return nil, errMacSchema
	}
	if err := result.check(page); err != nil {
		return nil, err
	}
	result.base = resp.Request.URL
	return &result, nil
}

func (p *Provider) Categories(ctx context.Context) ([]builtin.Category, error) {
	result, err := p.fetch(ctx, "list", 1, "", "", "")
	if err != nil {
		return nil, err
	}
	categories := make([]builtin.Category, 0, len(result.Class))
	for _, c := range result.Class {
		categories = append(categories, builtin.Category{ID: c.ID.String(), Name: strings.TrimSpace(c.Name)})
	}
	return categories, nil
}

func (p *Provider) catalog(ctx context.Context, page int, category, query string) ([]builtin.Drama, bool, error) {
	if page < 1 || (category != "" && !macPositiveID(category)) {
		return nil, false, errors.New("MacCMS 页码或分类无效")
	}
	result, err := p.fetch(ctx, "detail", page, category, query, "")
	if err != nil {
		return nil, false, err
	}
	items := make([]builtin.Drama, 0, len(result.List))
	coverCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	public := p.publicHosts(coverCtx)
	for _, v := range result.List {
		items = append(items, p.drama(v, result.base, public))
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return items, result.more, nil
}

var macHTMLTag = regexp.MustCompile(`<[^>]*>`)

func (p *Provider) drama(v macVideo, base *url.URL, public func(*url.URL) bool) builtin.Drama {
	var cover string
	if pic := strings.TrimSpace(v.Picture); pic != "" {
		if u, err := base.Parse(pic); err == nil && macValidURL(u) && public(u) {
			cover = u.String()
		}
	}
	intro := strings.TrimSpace(v.Blurb)
	if intro == "" {
		intro = v.Content
	}
	intro = strings.TrimSpace(html.UnescapeString(macHTMLTag.ReplaceAllString(intro, "")))
	source, id := p.id, v.ID.String()
	total, _ := strconv.Atoi(fmt.Sprint(v.Total))
	return builtin.Drama{ID: id, Source: source, SourceID: id, Title: strings.TrimSpace(v.Name), Cover: cover, Category: v.Category, Description: intro, Badge: v.Remarks, Episodes: total}
}

func (p *Provider) video(ctx context.Context, id string) (*macResponse, error) {
	if !macPositiveID(id) {
		return nil, errors.New("MacCMS 视频标识无效")
	}
	result, err := p.fetch(ctx, "detail", 0, "", "", id)
	if err != nil {
		return nil, err
	}
	if len(result.List) == 0 {
		return nil, errUnavailable
	}
	if len(result.List) != 1 || result.List[0].ID.String() != id || result.List[0].PlayURL == nil {
		return nil, errMacSchema
	}
	v := result.List[0]
	// Bound the number of parsed routes and episodes even for tiny repeated entries.
	if strings.Count(v.PlayFrom, "$$$") >= 128 || strings.Count(*v.PlayURL, "$$$") >= 128 || strings.Count(*v.PlayURL, "#") >= 50000 {
		return nil, errors.New("MacCMS 线路或分集数量过多")
	}
	return result, nil
}
