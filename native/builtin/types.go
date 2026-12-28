// Package builtin contains Playlet's own Go-native sources. They use the same
// netx proxy routes as hot-updatable modules but need no script runtime.
package builtin

import (
	"context"
	"encoding/json"
)

type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Drama struct {
	ID           string   `json:"id,omitempty"`
	Source       string   `json:"source,omitempty"`
	SourceID     string   `json:"sourceId,omitempty"`
	Title        string   `json:"title"`
	Name         string   `json:"name,omitempty"`
	Desc         string   `json:"desc,omitempty"`
	Description  string   `json:"description,omitempty"`
	Cover        string   `json:"cover,omitempty"`
	Category     string   `json:"category,omitempty"`
	CategoryName string   `json:"categoryName,omitempty"`
	Badge        string   `json:"badge,omitempty"`
	Episodes     int      `json:"episodes"`
	Tags         []string `json:"tags,omitempty"`
	Year         string   `json:"year,omitempty"`
	Region       string   `json:"region,omitempty"`
	Director     string   `json:"director,omitempty"`
	Actors       string   `json:"actors,omitempty"`
	Score        string   `json:"score,omitempty"`
	Remark       string   `json:"remark,omitempty"`
}

type Chapter struct {
	ID             string          `json:"id"`
	Title          string          `json:"title"`
	Source         string          `json:"source,omitempty"`
	Number         int             `json:"number,omitempty"`
	CurrentEpisode json.RawMessage `json:"currentEpisode,omitempty"`
	PageURL        string          `json:"pageUrl,omitempty"`
	Referer        string          `json:"referer,omitempty"`
	MediaType      string          `json:"mediaType,omitempty"`
}

type Media struct {
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers,omitempty"`
	Format   string            `json:"format,omitempty"`
	Quality  int               `json:"quality,omitempty"`
	Duration int               `json:"duration,omitempty"`
	CENCKey  []byte            `json:"cencKey,omitempty"`
	Variants []Media           `json:"variants,omitempty"`
}

type Task struct {
	DramaTitle      string
	DramaID         string
	Chapter         Chapter
	Index           int
	Total           int
	DownloadQuality int
}

type ListResult struct {
	Items      []Drama `json:"items"`
	HasMore    bool    `json:"hasMore"`
	TotalPages int     `json:"totalPages,omitempty"`
}

type ResolveResult struct {
	Media     Media
	Qualities []int
	DanmakuID string
}

type Provider interface {
	ID() string
	Name() string
	Description() string
	Homepage() string
	Offline() bool
	Searchable() bool
	DanmakuEnabled() bool
	Metadata() bool
	ProxyRoute() string
	Categories(ctx context.Context) ([]Category, error)
	Catalog(ctx context.Context, page int, category string) (ListResult, error)
	Search(ctx context.Context, page int, query string) (ListResult, error)
	Detail(ctx context.Context, id string) (Drama, []Chapter, error)
	Resolve(ctx context.Context, task Task) (ResolveResult, error)
	Danmaku(ctx context.Context, session string, durationMs int) map[string]any
}
