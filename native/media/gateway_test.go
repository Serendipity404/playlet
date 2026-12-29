package media

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"playlet/netx"
)

func testGateway(t *testing.T) *Gateway {
	t.Helper()
	netm, err := netx.Open(filepath.Join(t.TempDir(), "proxy.json"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewGateway(netm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return g
}

func TestMediaDirectRangeCORSAndRelease(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "abc" {
			http.Error(w, "missing header", 403)
			return
		}
		data := []byte("0123456789abcdef")
		if rng := r.Header.Get("Range"); rng == "bytes=4-7" {
			w.Header().Set("Content-Range", "bytes 4-7/16")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(206)
			_, _ = w.Write(data[4:8])
			return
		}
		_, _ = w.Write(data)
	}))
	defer upstream.Close()
	g := testGateway(t)
	plan, err := g.Resolve("owner", "demo", []Route{{URL: upstream.URL + "/v.mp4", Headers: map[string]string{"X-Token": "abc"}}}, 0, []int{720}, "", "测试")
	if err != nil {
		t.Fatal(err)
	}
	if plan["format"] != "mp4" {
		t.Fatalf("progressive plan = %v", plan)
	}
	local := plan["url"].(string)
	if !strings.HasPrefix(local, "http://127.0.0.1:") || !strings.Contains(local, "/media/") {
		t.Fatalf("url = %s", local)
	}
	req, _ := http.NewRequest("GET", local, nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("bad origin = %d", resp.StatusCode)
	}
	resp.Body.Close()
	req, _ = http.NewRequest("GET", local, nil)
	req.Header.Set("Origin", "tauri://localhost")
	req.Header.Set("Range", "bytes=4-7")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 206 || string(body) != "4567" || resp.Header.Get("Access-Control-Allow-Origin") != "tauri://localhost" {
		t.Fatalf("range = %d %q cors=%q", resp.StatusCode, body, resp.Header.Get("Access-Control-Allow-Origin"))
	}
	sid := plan["session"].(string)
	if _, err := g.Resolve("other", "demo", []Route{{URL: upstream.URL + "/v.mp4"}}, 0, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Fallback(sid, "other"); err == nil {
		t.Fatal("fallback allowed for other owner")
	}
	g.Release(sid)
	resp, _ = http.Get(local)
	if resp.StatusCode != 410 {
		t.Fatalf("released status = %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestMediaQualitySelectionAndRouteCENCKey(t *testing.T) {
	g := testGateway(t)
	key1080 := []byte("0123456789abcdef")
	key720 := []byte("fedcba9876543210")
	routes := []Route{
		{URL: "https://cdn.example/1080.mp4", Quality: 1080, CENCKey: key1080},
		{URL: "https://cdn.example/720.mp4", Quality: 720, CENCKey: key720},
		{URL: "https://cdn.example/360.mp4", Quality: 360},
	}
	plan, err := g.Resolve("o", "demo", routes, 0, nil, "dm", "标题")
	if err != nil {
		t.Fatal(err)
	}
	if plan["quality"] != 1080 || plan["routeIndex"] != 0 || plan["decryptedUrl"] == nil {
		t.Fatalf("auto plan = %v", plan)
	}
	if got := plan["qualities"].([]int); fmt.Sprint(got) != "[1080 720 360]" {
		t.Fatalf("qualities = %v", got)
	}
	g.Release(plan["session"].(string))

	plan, err = g.Resolve("o", "demo", routes, 720, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if plan["quality"] != 720 || plan["routeIndex"] != 1 || plan["decryptedUrl"] == nil {
		t.Fatalf("720 plan = %v", plan)
	}
	next, err := g.Fallback(plan["session"].(string), "o")
	if err != nil {
		t.Fatal(err)
	}
	if next["quality"] != 360 || next["routeIndex"] != 2 || next["decryptedUrl"] != nil {
		t.Fatalf("fallback plan = %v", next)
	}

	for _, tc := range []struct {
		requested int
		want      int
	}{
		{900, 720}, {240, 360}, {1440, 1080}, {360, 360},
	} {
		plan, err = g.Resolve("o", "demo", routes, tc.requested, nil, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if plan["quality"] != tc.want {
			t.Fatalf("requested %d: quality = %v, want %d", tc.requested, plan["quality"], tc.want)
		}
		g.Release(plan["session"].(string))
	}
}

func TestMediaHLSRewriteAndFallback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://authorized.example/player" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/playlist/master", http.StatusFound)
		case "/playlist/master":
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow/index\n")
		case "/playlist/low/index":
			fmt.Fprintf(w, "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n#EXTINF:4,\nseg0.ts\n#EXTINF:4,\nseg1.ts\n#EXT-X-ENDLIST\n")
		case "/playlist/low/key.bin":
			_, _ = w.Write([]byte("0123456789abcdef"))
		case "/playlist/low/seg0.ts", "/playlist/low/seg1.ts":
			_, _ = w.Write([]byte("segment-" + strings.TrimPrefix(r.URL.Path, "/playlist/low/")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	g := testGateway(t)
	headers := map[string]string{"Referer": "https://authorized.example/player"}
	routes := []Route{
		{URL: upstream.URL + "/bad.mp4", Format: "mp4", Headers: headers},
		{URL: upstream.URL + "/start", Format: "hls", Headers: headers},
	}
	plan, err := g.Resolve("o", "demo", routes, 0, nil, "", "")
	if err != nil {
		t.Fatal(err)
	}
	// First route fails then fallback serves the real playlist.
	badResp, _ := http.Get(plan["url"].(string))
	if badResp.StatusCode != 502 {
		t.Fatalf("bad route = %d", badResp.StatusCode)
	}
	badResp.Body.Close()
	next, err := g.Fallback(plan["session"].(string), "o")
	if err != nil {
		t.Fatal(err)
	}
	if plan["format"] != "mp4" || next["format"] != "hls" || next["url"] != plan["url"] {
		t.Fatalf("same loopback URL must switch format on fallback: before %v, after %v", plan, next)
	}
	master, err := http.Get(next["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if master.StatusCode != http.StatusOK || master.Header.Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("master response = %d %s", master.StatusCode, master.Header.Get("Content-Type"))
	}
	masterBody, _ := io.ReadAll(master.Body)
	master.Body.Close()
	if !strings.Contains(string(masterBody), "http://127.0.0.1:") || strings.Contains(string(masterBody), "low/index") {
		t.Fatalf("master not rewritten: %s", masterBody)
	}
	// Fetch the rewritten variant URL.
	var variant string
	for _, line := range strings.Split(string(masterBody), "\n") {
		if strings.HasPrefix(line, "http://127.0.0.1:") {
			variant = strings.TrimSpace(line)
		}
	}
	resp, _ := http.Get(variant)
	vbody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(vbody), "http://127.0.0.1:") || strings.Contains(string(vbody), "seg0.ts") || !strings.Contains(string(vbody), "URI=\"http://127.0.0.1:") {
		t.Fatalf("variant not rewritten: %s", vbody)
	}
	// Extract key and segment URLs and verify contents.
	var seg, key string
	for _, line := range strings.Split(string(vbody), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			if i := strings.Index(line, "URI=\""); i >= 0 {
				key = strings.Trim(strings.SplitN(line[i+5:], "\"", 2)[0], " ")
			}
			continue
		}
		if seg == "" {
			seg = line
		}
	}
	if key == "" || seg == "" {
		t.Fatalf("missing rewritten key/segment: %s", vbody)
	}
	kr, _ := http.Get(key)
	kb, _ := io.ReadAll(kr.Body)
	kr.Body.Close()
	if string(kb) != "0123456789abcdef" {
		t.Fatalf("key = %q", kb)
	}
	sr, _ := http.Get(seg)
	sb, _ := io.ReadAll(sr.Body)
	sr.Body.Close()
	if string(sb) != "segment-seg0.ts" {
		t.Fatalf("segment = %q", sb)
	}
}

func TestRewritePlaylistRejectsHTML(t *testing.T) {
	result := rewritePlaylist("<!DOCTYPE html>\n<html>Service unavailable</html>", func(uri string, _ bool) (string, error) {
		t.Fatalf("tried to rewrite an HTML response as a media URI: %q", uri)
		return "", nil
	})
	if result != "" {
		t.Fatalf("rewrote an HTML response as HLS: %q", result)
	}
}
