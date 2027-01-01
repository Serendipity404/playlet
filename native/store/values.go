package store

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

var (
	validSource    = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	validID        = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,255}$`)
	chaoliuDramaID = regexp.MustCompile(`^[A-Za-z0-9-]+_content/[0-9]+/(?:[A-Za-z0-9._-]|%[0-9A-Fa-f]{2})+$`)
)

func validDramaID(source, id string) bool {
	if validID.MatchString(id) {
		return true
	}
	if source != "chaoliu" || len(id) > 256 || !chaoliuDramaID.MatchString(id) {
		return false
	}
	slug, _ := url.PathUnescape(id[strings.LastIndexByte(id, '/')+1:])
	return slug != "." && slug != ".." && !strings.ContainsAny(slug, `/\`) && strings.IndexFunc(slug, unicode.IsControl) == -1
}

// JSON numbers cross the client bridge as doubles, including IDs and times.
const maxSafeInteger = 1<<53 - 1

func number(value any) (float64, bool) {
	switch n := value.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

func integer(value any) (int64, bool) {
	n, ok := number(value)
	return int64(n), ok && n >= 0 && n <= maxSafeInteger && n == float64(int64(n))
}

func stringList(value any) ([]string, bool) {
	switch list := value.(type) {
	case []string:
		return append([]string{}, list...), true
	case []any:
		out := make([]string, len(list))
		for i, item := range list {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			out[i] = text
		}
		return out, true
	default:
		return nil, false
	}
}

// Both client saves and peer imports are untrusted. Rebuild each value from
// portable fields, never persisting chapter URLs, headers or provider accounts.
func cleanValue(r Record) (map[string]any, error) {
	if r.Kind == "preference" {
		return cleanPreference(r)
	}
	source, rest, _ := strings.Cut(r.Key, ":")
	id, chapter, hasChapter := strings.Cut(rest, ":")
	if !validSource.MatchString(source) || !validDramaID(source, id) {
		return nil, errInput
	}
	switch r.Kind {
	case "favorite", "follow":
		if hasChapter {
			return nil, errInput
		}
	case "progress":
		if !validID.MatchString(chapter) {
			return nil, errInput
		}
	default:
		return nil, errInput
	}
	if r.Deleted {
		return nil, nil
	}
	drama, _ := r.Value["drama"].(map[string]any)
	d, err := cleanDrama(drama, source, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"drama": d}
	if r.Kind == "progress" {
		if r.Value["chapterId"] != r.Key {
			return nil, errInput
		}
		out["chapterId"] = r.Key
		for _, field := range []string{"index", "positionMs", "durationMs"} {
			n, ok := integer(r.Value[field])
			if !ok || field == "index" && n == 0 {
				return nil, errInput
			}
			out[field] = n
		}
	}
	return out, nil
}

func cleanDrama(d map[string]any, source, id string) (map[string]any, error) {
	title, _ := d["title"].(string)
	if d["id"] != source+":"+id || d["source"] != source || strings.TrimSpace(title) == "" {
		return nil, errInput
	}
	if supplied, ok := d["sourceId"]; ok && supplied != id {
		return nil, errInput
	}
	out := map[string]any{"id": source + ":" + id, "source": source, "sourceId": id, "title": title}
	for _, field := range []string{"description", "category", "score", "badge"} {
		if text, ok := d[field].(string); ok {
			out[field] = text
		}
	}
	if tags, ok := stringList(d["tags"]); ok {
		out["tags"] = tags
	}
	if n, ok := integer(d["episodes"]); ok {
		out["episodes"] = n
	}
	cover, _ := d["cover"].(string)
	if cleaned := publicCover(cover); cleaned != "" {
		out["cover"] = cleaned
	}
	return out, nil
}

func publicCover(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if addr, err := netip.ParseAddr(host); err == nil {
		if !addr.IsGlobalUnicast() || addr.Unmap().IsPrivate() || addr.Zone() != "" {
			return ""
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return ""
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	return u.String()
}

// DefaultVolumePreference belongs to the current device and account.
const DefaultVolumePreference = "defaultVolume"
const RestrictedVolumePreference = "restrictedDefaultVolume"
const VisualPrivacyPreference = "visualPrivacy"

func cleanPreference(r Record) (map[string]any, error) {
	v := r.Value["value"]
	var valid bool
	switch r.Key {
	case "theme":
		valid = v == "light" || v == "dark" || v == "system"
	case "source":
		source, _ := v.(string)
		valid = validSource.MatchString(source)
	case "danmaku", VisualPrivacyPreference:
		_, valid = v.(bool)
	case "speed":
		n, ok := number(v)
		valid = ok && n > 0 && n <= 4
	case "quality":
		n, ok := integer(v)
		valid = ok && n <= 4320
	case DefaultVolumePreference, RestrictedVolumePreference:
		n, ok := integer(v)
		valid = ok && n <= 100
	case "danmakuOpacity":
		n, ok := number(v)
		valid = ok && n >= 0 && n <= 1
	case "danmakuSize":
		n, ok := number(v)
		valid = ok && n >= 12 && n <= 36
	default:
		return nil, errInput
	}
	if r.Deleted {
		return nil, nil
	}
	if !valid {
		return nil, errInput
	}
	return map[string]any{"value": v}, nil
}
