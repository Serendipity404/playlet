package maccms

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"playlet/builtin"
)

type macEpisode struct {
	chapter builtin.Chapter
	routes  []builtin.Media
}

var macEpisodeNumber = regexp.MustCompile(`^(?:第\s*)?0*([0-9]+)\s*(?:集|话|期)?$`)

func macEpisodeKey(title string) string {
	if m := macEpisodeNumber.FindStringSubmatch(title); m != nil {
		return m[1]
	}
	hash := sha256.Sum256([]byte(title))
	return fmt.Sprintf("label-%x", hash[:12])
}

func macDirectURL(base *url.URL, raw string) *url.URL {
	u, err := base.Parse(strings.TrimSpace(raw))
	if err != nil || !macValidURL(u) {
		return nil
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".mp4", ".m3u8":
		return u
	}
	return nil
}

func (p *Provider) episodes(result *macResponse, public func(*url.URL) bool) []macEpisode {
	v := result.List[0]
	var episodes []macEpisode
	index := make(map[string]int)
	seen := make(map[[2]string]bool)
	// Each $$$ group in vod_play_url is one route in vod_play_from order.
	// Match by episode label so that gaps and reordered routes do not change episodes.
	for group := range strings.SplitSeq(*v.PlayURL, "$$$") {
		counts := make(map[string]int)
		position := 0
		for entry := range strings.SplitSeq(group, "#") {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			position++
			title, raw, named := strings.Cut(entry, "$")
			if !named || strings.HasPrefix(entry, "https://") || strings.HasPrefix(entry, "http://") {
				title, raw = "", entry
			}
			title = strings.TrimSpace(title)
			if title == "" {
				title = fmt.Sprintf("第%d集", position)
			}
			key := macEpisodeKey(title)
			counts[key]++
			if counts[key] > 1 {
				key += "-" + strconv.Itoa(counts[key])
			}
			u := macDirectURL(result.base, raw)
			if u == nil || !public(u) {
				continue
			}
			address := u.String()
			identity := [2]string{key, address}
			if seen[identity] {
				continue
			}
			seen[identity] = true
			i, exists := index[key]
			if !exists {
				i = len(episodes)
				index[key] = i
				chapter := builtin.Chapter{Source: p.id, ID: p.id + ":" + v.ID.String() + ":" + key, Title: title, CurrentEpisode: json.RawMessage(strconv.Itoa(i + 1))}
				episodes = append(episodes, macEpisode{chapter: chapter})
			}
			episodes[i].routes = append(episodes[i].routes, builtin.Media{URL: address})
		}
	}
	return episodes
}

func (p *Provider) playable(ctx context.Context, id string) (builtin.Drama, []macEpisode, error) {
	result, err := p.video(ctx, id)
	if err != nil {
		return builtin.Drama{}, nil, err
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	public := p.publicHosts(lookupCtx)
	episodes := p.episodes(result, public)
	drama := p.drama(result.List[0], result.base, public)
	if err := ctx.Err(); err != nil {
		return builtin.Drama{}, nil, err
	}
	if len(episodes) == 0 {
		return builtin.Drama{}, nil, fmt.Errorf("%w：MacCMS 未返回可用的公网 MP4 或 HLS 直链", errUnavailable)
	}
	drama.Episodes = len(episodes)
	return drama, episodes, nil
}

func (p *Provider) Detail(ctx context.Context, sourceID string) (builtin.Drama, []builtin.Chapter, error) {
	drama, episodes, err := p.playable(ctx, sourceID)
	if err != nil {
		return builtin.Drama{}, nil, err
	}
	chapters := make([]builtin.Chapter, len(episodes))
	for i, episode := range episodes {
		chapters[i] = episode.chapter
	}
	return drama, chapters, nil
}

func (p *Provider) ResolveMedia(ctx context.Context, task builtin.Task) (builtin.Media, error) {
	source, id, ok := strings.Cut(task.DramaID, ":")
	if !ok || source != p.id || (task.Chapter.Source != "" && task.Chapter.Source != source) || !strings.HasPrefix(task.Chapter.ID, task.DramaID+":") {
		return builtin.Media{}, errUnavailable
	}
	// Re-fetch signed links and never trust a URL supplied in the playback task.
	_, episodes, err := p.playable(ctx, id)
	if err != nil {
		return builtin.Media{}, err
	}
	for _, episode := range episodes {
		if episode.chapter.ID == task.Chapter.ID {
			media := episode.routes[0]
			media.Variants = episode.routes[1:]
			return media, nil
		}
	}
	return builtin.Media{}, errUnavailable
}
