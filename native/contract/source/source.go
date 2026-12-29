// Package source defines the Playlet Source API v1 contract shared by the
// runtime and the playlet-sources repository. It is a clean, original format.
package source

import "encoding/json"

// Manifest is stored in manifest.json inside every source module.
type Manifest struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	APIVersion     int      `json:"apiVersion"`
	MinAppVersion  string   `json:"minAppVersion,omitempty"`
	Adult          bool     `json:"adult,omitempty"`
	ContinuousFeed bool     `json:"continuousFeed,omitempty"`
	Description    string   `json:"description,omitempty"`
	Hosts          []string `json:"hosts"`
	Capabilities   []string `json:"capabilities,omitempty"`
}

// Callback names a module may implement. Every callback receives one JSON
// request object and returns one JSON result. Network access is only possible
// through the injected `http` host object.
const (
	ActionCategories = "categories"
	ActionList       = "list"
	ActionRankings   = "rankings"
	ActionSearch     = "search"
	ActionDetail     = "detail"
	ActionResolve    = "resolve"
	ActionDanmaku    = "danmaku"
	ActionAccount    = "account"
	ActionLogin      = "login"
	ActionLogout     = "logout"
)

type CategoriesRequest struct{}

type ListRequest struct {
	Category string `json:"category"`
	Page     int    `json:"page"`
}

type SearchRequest struct {
	Query string `json:"query"`
	Page  int    `json:"page"`
}

type DetailRequest struct {
	ID string `json:"id"`
}

type ResolveRequest struct {
	Drama   map[string]any `json:"drama"`
	Chapter map[string]any `json:"chapter"`
	Quality int            `json:"quality"`
}

type DanmakuRequest struct {
	Drama   map[string]any `json:"drama"`
	Chapter map[string]any `json:"chapter"`
}

// Category describes a catalog category. ID is passed back to list.
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Drama is the module-level drama item. The host adds "source" and the
// globally unique "id" (`<source>:<drama.id>`), so modules return only their
// local id in DramaID.
type Drama struct {
	DramaID      string   `json:"dramaId"`
	Title        string   `json:"title"`
	Episodes     int      `json:"episodes,omitempty"`
	Description  string   `json:"description,omitempty"`
	Category     string   `json:"category,omitempty"`
	CategoryName string   `json:"categoryName,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Badge        string   `json:"badge,omitempty"`
	Cover        string   `json:"cover,omitempty"`
}

type ListResult struct {
	Items      []Drama    `json:"items"`
	Page       int        `json:"page"`
	TotalPages int        `json:"totalPages,omitempty"`
	HasMore    bool       `json:"hasMore,omitempty"`
	Categories []Category `json:"categories,omitempty"`
}

type RankingRequest struct {
	Board string `json:"board,omitempty"`
	Page  int    `json:"page,omitempty"`
}

type RankingResult struct {
	Boards     []Category    `json:"boards,omitempty"`
	Items      []RankedDrama `json:"items,omitempty"`
	TotalPages int           `json:"totalPages,omitempty"`
	HasMore    bool          `json:"hasMore,omitempty"`
	Warning    string        `json:"warning,omitempty"`
}

type RankedDrama struct {
	Rank   int    `json:"rank"`
	Drama  Drama  `json:"drama"`
	Metric string `json:"metric,omitempty"`
}

type Chapter struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Number  int    `json:"number,omitempty"`
	PageURL string `json:"pageUrl,omitempty"`
}

type DetailResult struct {
	Drama    Drama     `json:"drama"`
	Chapters []Chapter `json:"chapters"`
	Warning  string    `json:"warning,omitempty"`
}

// Media describes one playable format returned by resolve.
type Media struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Format  string            `json:"format,omitempty"` // mp4 | hls
	Quality int               `json:"quality,omitempty"`
	CENCKey json.RawMessage   `json:"cencKey,omitempty"` // base64 string or byte array
}

type ResolveResult struct {
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Format    string            `json:"format,omitempty"`
	Quality   int               `json:"quality,omitempty"`
	Qualities []int             `json:"qualities,omitempty"`
	Routes    []Media           `json:"routes,omitempty"`
	Key       []byte            `json:"cencKey,omitempty"` // optional, for encrypted MP4
	DanmakuID string            `json:"danmakuId,omitempty"`
	Warning   string            `json:"warning,omitempty"`
}

type DanmakuResult struct {
	Items []map[string]any `json:"items"`
}

// AccountField describes one input the client should show on the source's
// login sheet. Type is "text", "password" or "captcha".
type AccountField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// AccountResult is returned by the optional account callback.
type AccountResult struct {
	LoggedIn bool           `json:"loggedIn"`
	Label    string         `json:"label,omitempty"`
	Message  string         `json:"message,omitempty"`
	Fields   []AccountField `json:"fields,omitempty"`
	Image    string         `json:"image,omitempty"` // optional captcha image URL
}
