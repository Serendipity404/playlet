package builtin

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

//go:embed media/*
var shortsMedia embed.FS

type Shorts struct {
	once sync.Once
	base string
	err  error
}

func NewShorts() *Shorts { return &Shorts{} }

func (s *Shorts) start() error {
	s.once.Do(func() {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			s.err = errors.New("无法启动本地放映室")
			return
		}
		token := make([]byte, 12)
		_, _ = rand.Read(token)
		prefix := "/" + base64.RawURLEncoding.EncodeToString(token) + "/"
		files, err := fs.Sub(shortsMedia, "media")
		if err != nil {
			s.err = err
			return
		}
		handler := http.FileServerFS(files)
		mux := http.NewServeMux()
		mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
			name := strings.TrimPrefix(r.URL.Path, prefix)
			if name == "" || strings.Contains(name, "/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				http.NotFound(w, r)
				return
			}
			if strings.HasSuffix(name, ".m3u8") {
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			}
			if strings.HasSuffix(name, ".ts") {
				w.Header().Set("Content-Type", "video/mp2t")
			}
			http.StripPrefix(prefix, handler).ServeHTTP(w, r)
		})
		server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
		go func() { _ = server.Serve(ln) }()
		s.base = "http://" + ln.Addr().String() + prefix
	})
	return s.err
}

func (s *Shorts) ID() string           { return "playlet" }
func (s *Shorts) Name() string         { return "Playlet 放映室" }
func (s *Shorts) Description() string  { return "原创无声短片 · 离线可用" }
func (s *Shorts) Homepage() string     { return "" }
func (s *Shorts) Offline() bool        { return true }
func (s *Shorts) Searchable() bool     { return true }
func (s *Shorts) DanmakuEnabled() bool { return true }
func (s *Shorts) Metadata() bool       { return false }
func (s *Shorts) ProxyRoute() string   { return "" }

func (s *Shorts) Categories(context.Context) ([]Category, error) {
	return []Category{{ID: "animation", Name: "动画短片"}}, nil
}

func (s *Shorts) film() Drama {
	if err := s.start(); err != nil {
		return Drama{}
	}
	return Drama{
		ID: "light", Source: "playlet", SourceID: "light", Title: "天光之间",
		Description: "从群山间的一次日出，到海面上的一轮月亮。两段手绘风景，陪你安静地看一会儿天。",
		Desc:        "从群山间的一次日出，到海面上的一轮月亮。两段手绘风景，陪你安静地看一会儿天。",
		Tags:        []string{"原创", "无声", "风景"}, Category: "animation", CategoryName: "动画短片",
		Cover: s.base + "cloud.jpg", Episodes: 2, Badge: "全 2 集",
	}
}

func (s *Shorts) Catalog(_ context.Context, page int, _ string) (ListResult, error) {
	if err := s.start(); err != nil {
		return ListResult{}, err
	}
	if page > 1 {
		return ListResult{}, nil
	}
	return ListResult{Items: []Drama{s.film()}}, nil
}

func (s *Shorts) Search(ctx context.Context, page int, query string) (ListResult, error) {
	allowed := "天光之间 山间 朝霞 海上 月升 原创 动画 短片 无声 风景 playlet"
	if strings.TrimSpace(query) == "" || !strings.Contains(allowed, strings.ToLower(strings.TrimSpace(query))) {
		return ListResult{}, nil
	}
	return s.Catalog(ctx, page, "")
}

func (s *Shorts) Detail(_ context.Context, id string) (Drama, []Chapter, error) {
	if err := s.start(); err != nil {
		return Drama{}, nil, err
	}
	if id != "light" && id != "playlet:light" {
		return Drama{}, nil, errors.New("站源内容不可用")
	}
	return s.film(), []Chapter{
		{ID: "playlet:light:cloud", Source: "playlet", Title: "山间朝霞", Number: 1, CurrentEpisode: json.RawMessage("1"), MediaType: "mp4", PageURL: ""},
		{ID: "playlet:light:sea", Source: "playlet", Title: "海上月升", Number: 2, CurrentEpisode: json.RawMessage("2"), MediaType: "hls", PageURL: ""},
	}, nil
}

func (s *Shorts) Resolve(_ context.Context, task Task) (ResolveResult, error) {
	if err := s.start(); err != nil {
		return ResolveResult{}, err
	}
	media := func(name, ext string, quality int) Media {
		return Media{URL: s.base + name + "-" + formatQuality(ext, quality) + ext, Quality: quality, Duration: 12, Format: formatOf(ext)}
	}
	var high, low Media
	switch task.Chapter.ID {
	case "playlet:light:cloud":
		high, low = media("cloud", ".mp4", 540), media("cloud", ".mp4", 360)
	case "playlet:light:sea":
		high, low = media("sea", ".m3u8", 540), media("sea", ".m3u8", 360)
		high.Format, low.Format = "hls", "hls"
	default:
		return ResolveResult{}, errors.New("未知分集")
	}
	high.Variants = []Media{low}
	high.Duration = 12
	return ResolveResult{Media: high, Qualities: []int{360, 540}, DanmakuID: "light"}, nil
}

func formatQuality(ext string, quality int) string {
	return map[int]string{360: "360", 540: "540"}[quality] + ""
}

func formatOf(ext string) string {
	if ext == ".m3u8" {
		return "hls"
	}
	return "mp4"
}

// Danmaku returns the three locally generated comments for a shorts chapter.
func (s *Shorts) Danmaku(_ context.Context, session string, durationMs int) map[string]any {
	items := []any{
		map[string]any{"id": "playlet-dm-1", "timeMs": 1200, "text": "每天都要来看一会儿天。", "color": "#ffffffff", "mode": 1},
		map[string]any{"id": "playlet-dm-2", "timeMs": 4200, "text": "画面好安静。", "color": "#ff9bd7ff", "mode": 1},
		map[string]any{"id": "playlet-dm-3", "timeMs": 8000, "text": "下一集见。", "color": "#ffffdc8c", "mode": 1},
	}
	return map[string]any{"items": items, "session": session, "durationMs": durationMs}
}
