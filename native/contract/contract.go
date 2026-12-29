// Package contract defines Playlet's own client-facing data model and error codes.
// It is intentionally independent from any third-party source module format.
package contract

import "encoding/json"

const (
	AppVersion      = "1.0.3"
	APIVersion      = 1
	ChannelPersonal = "personal"
	ChannelFamily   = "family"
)

// Error codes returned to clients alongside human readable messages.
const (
	CodeInvalid     = "invalid_request"
	CodeDenied      = "permission_denied"
	CodeNotFound    = "not_found"
	CodeAuth        = "auth_required"
	CodeBlocked     = "upstream_blocked"
	CodeRateLimit   = "rate_limited"
	CodeUpstream    = "upstream_changed"
	CodeNetwork     = "network_error"
	CodeFamilyLock  = "family_restricted"
	CodeAdultLock   = "adult_locked"
	CodeUnsupported = "unsupported"
	CodeChallenge   = "challenge_required"
)

type Envelope struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"`
}

// Source is the public descriptor of an installed, enabled source.
type Source struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Available      bool   `json:"available"`
	Search         bool   `json:"search"`
	Description    string `json:"description,omitempty"`
	Offline        bool   `json:"offline,omitempty"`
	Danmaku        bool   `json:"danmaku,omitempty"`
	Account        bool   `json:"account,omitempty"`
	Adult          bool   `json:"adult,omitempty"`
	ContinuousFeed bool   `json:"continuousFeed,omitempty"`
	Version        string `json:"version,omitempty"`
	Bundled        bool   `json:"bundled,omitempty"`
	Enabled        bool   `json:"enabled,omitempty"`
}

type Drama struct {
	ID           string   `json:"id"`
	Source       string   `json:"source"`
	SourceID     string   `json:"sourceId"`
	Title        string   `json:"title"`
	Episodes     int      `json:"episodes"`
	Description  string   `json:"description,omitempty"`
	Desc         string   `json:"desc,omitempty"`
	Category     string   `json:"category,omitempty"`
	CategoryName string   `json:"categoryName,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Badge        string   `json:"badge,omitempty"`
	Cover        any      `json:"cover,omitempty"`
}

type Chapter struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Source         string `json:"source,omitempty"`
	CurrentEpisode any    `json:"currentEpisode,omitempty"`
	PageURL        string `json:"pageUrl,omitempty"`
}

type Detail struct {
	Drama    Drama     `json:"drama"`
	Chapters []Chapter `json:"chapters"`
	Warning  string    `json:"warning,omitempty"`
}

type Media struct {
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers,omitempty"`
	Format   string            `json:"format,omitempty"` // mp4 | hls
	Quality  int               `json:"quality,omitempty"`
	Key      []byte            `json:"-"` // optional CENC key, never serialized
	KeyID    []byte            `json:"-"`
	IV       []byte            `json:"-"`
	Decrypt  bool              `json:"-"`
	Duration int               `json:"duration,omitempty"`
}

type ResolveResult struct {
	Media     Media
	Qualities []int
	Headers   map[string]string
	DanmakuID string
}

type Plan struct {
	URL          string `json:"url"`
	DecryptedURL string `json:"decryptedUrl,omitempty"`
	Session      string `json:"session"`
	RouteIndex   int    `json:"routeIndex"`
	RouteCount   int    `json:"routeCount"`
	Quality      int    `json:"quality"`
	Qualities    []int  `json:"qualities"`
	DanmakuID    string `json:"danmakuId,omitempty"`
	Local        bool   `json:"local,omitempty"`
}

type ProxyProfileView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	HasAuth  bool   `json:"hasAuth"`
}

type ProxyState struct {
	Profiles  []ProxyProfileView `json:"profiles"`
	DefaultID string             `json:"default"`
	Routes    map[string]string  `json:"routes"`
}

// CatalogEntry is an entry in the Playlet signed source catalog.
type CatalogEntry struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	APIVersion     int               `json:"apiVersion"`
	MinAppVersion  string            `json:"minAppVersion"`
	Adult          bool              `json:"adult"`
	ContinuousFeed bool              `json:"continuousFeed,omitempty"`
	Description    string            `json:"description,omitempty"`
	Hosts          []string          `json:"hosts,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
	Path           string            `json:"path"`
	Entry          string            `json:"entry,omitempty"`
	SHA256         map[string]string `json:"sha256"`
	Changelog      []string          `json:"changelog,omitempty"`
}

type Catalog struct {
	SchemaVersion int            `json:"schemaVersion"`
	Catalog       string         `json:"catalog"` // public | adult
	GeneratedAt   string         `json:"generatedAt"`
	Modules       []CatalogEntry `json:"modules"`
}

type LibraryRecord struct {
	Key     string          `json:"key"`
	Kind    string          `json:"kind"`
	Updated int64           `json:"updated"`
	Value   json.RawMessage `json:"value"`
}
