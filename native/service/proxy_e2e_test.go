package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"playlet/netx"
	"playlet/store"
)

func TestProxyDiscoveryPlaybackDownloads(t *testing.T) {
	if Channel == "family" {
		t.Skip("custom MacCMS sources require the personal channel")
	}
	resetTestRoot()
	t.Cleanup(resetTestRoot)
	invokeRaw(t, "", Params{"action": "initialize", "root": t.TempDir()})
	owner := text(invokeRaw(t, "", Params{"action": "register", "name": "fixture", "password": "test-user-A"}), "session")
	a := root.Load()
	var mu sync.Mutex
	hits := map[string]int{}
	var cover bytes.Buffer
	if err := jpeg.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	const film = "fixture-mp4-video"
	blocked := make(chan struct{}, 1)
	cancelled := make(chan struct{}, 1)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Recording-Proxy") != "yes" {
			t.Error("direct request to proxied origin")
			http.Error(w, "route", 403)
			return
		}
		q := r.URL.Query()
		key := r.URL.Path
		if key == "/api" {
			key += "/" + q.Get("ac") + "/" + q.Get("wd") + "/" + q.Get("ids")
		}
		mu.Lock()
		hits[key]++
		mu.Unlock()
		switch r.URL.Path {
		case "/api":
			if q.Get("wd") == "block" {
				blocked <- struct{}{}
				select {
				case <-r.Context().Done():
					cancelled <- struct{}{}
				case <-time.After(5 * time.Second):
				}
				return
			}
			if q.Get("ids") == "8" {
				io.WriteString(w, `{"code":1,"list":[{"vod_id":8,"vod_name":"no cover","vod_play_url":"1$/film.mp4"}]}`)
				return
			}
			io.WriteString(w, `{"code":1,"page":1,"pagecount":1,"class":[{"type_id":1,"type_name":"test"}],"list":[{"vod_id":7,"vod_name":"fixture","vod_pic":"/cover.jpg","vod_play_url":"1$/film.mp4#2$/master.m3u8"}]}`)
		case "/expired.jpg":
			http.Error(w, "expired", http.StatusGone)
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(cover.Bytes())
		case "/film.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			http.ServeContent(w, r, "film.mp4", time.Time{}, strings.NewReader(film))
		case "/master.m3u8":
			io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=4000\nvariant\n#EXT-X-STREAM-INF:BANDWIDTH=9000\nunused\n")
		case "/variant":
			http.Redirect(w, r, "/hls/index", 302)
		case "/hls/index":
			io.WriteString(w, "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:1,\na.m4s\n#EXTINF:2,\nb.m4s\n#EXT-X-ENDLIST\n")
		case "/hls/init.mp4":
			io.WriteString(w, "init")
		case "/hls/a.m4s":
			io.WriteString(w, "seg-a")
		case "/hls/b.m4s":
			io.WriteString(w, "seg-b")
		default:
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	u, _ := url.Parse(origin.URL)
	relay := httputil.NewSingleHostReverseProxy(u)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Hostname() != "fixture.example.test" {
			http.Error(w, "wrong route", 403)
			return
		}
		r.Header.Set("X-Recording-Proxy", "yes")
		relay.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	addr := proxy.Listener.Addr().(*net.TCPAddr)
	profile, err := a.net.Save(netx.Profile{Name: "proxy", Protocol: netx.ProtoHTTP, Host: addr.IP.String(), Port: addr.Port}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.net.SetDefault(profile.ID); err != nil {
		t.Fatal(err)
	}
	src := text(invoke(t, owner, Params{"action": "addSource", "name": "test", "endpoint": "http://fixture.example.test/api"}), "id")
	if err := a.net.SetRoute(src, "profile:"+profile.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.net.SetDefault(""); err != nil {
		t.Fatal(err)
	}
	requestHits := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[path]
	}
	countLists := func() int { return requestHits("/api/detail//") }
	invoke(t, owner, Params{"action": "categories", "source": src})
	beforeBrowse := countLists()
	cat := invoke(t, owner, Params{"action": "catalog", "source": src})
	drama := objects(cat["items"])[0]
	if drama["sourceId"] != "7" || drama["id"] != src+":7" {
		t.Fatal(drama)
	}
	for range 3 {
		warm := invoke(t, owner, Params{"action": "catalog", "source": src})
		if objects(warm["items"])[0]["id"] != drama["id"] {
			t.Fatal(warm)
		}
	}
	if listHits := countLists() - beforeBrowse; listHits != 1 {
		t.Fatalf("cold and three warm reads made %d upstream requests", listHits)
	}
	invoke(t, owner, Params{"action": "catalog", "source": src, "force": true})
	invoke(t, owner, Params{"action": "setSourceProxy", "source": src, "route": "profile:" + profile.ID})
	invoke(t, owner, Params{"action": "catalog", "source": src})
	if listHits := countLists() - beforeBrowse; listHits != 3 {
		t.Fatalf("explicit refresh and route change made a total of %d upstream requests", listHits)
	}
	invoke(t, owner, Params{"action": "catalog", "source": src, "query": "find"})
	const detailPath = "/api/detail//7"
	beforeCover := requestHits(detailPath)
	coverReply := invoke(t, owner, Params{"action": "cover", "drama": drama})
	withoutCover := Params{"id": drama["id"], "source": src}
	rejectedWith(t, owner, Params{"action": "cover", "drama": withoutCover})
	cached := invoke(t, owner, Params{"action": "cover", "drama": drama, "refreshHistory": true})
	if cached["bytes"] != coverReply["bytes"] || requestHits(detailPath) != beforeCover || requestHits("/cover.jpg") != 1 {
		t.Fatal("ordinary and cached covers should not re-fetch detail or image")
	}
	oldCover := Params{"id": drama["id"], "source": src, "cover": "http://fixture.example.test/expired.jpg"}
	rejectedWith(t, owner, Params{"action": "cover", "drama": oldCover})
	for _, saved := range []Params{oldCover, withoutCover} {
		fromHistory := invoke(t, owner, Params{"action": "cover", "drama": saved, "refreshHistory": true})
		if fromHistory["bytes"] != coverReply["bytes"] {
			t.Fatal("history cover was not refreshed", saved)
		}
	}
	if requestHits(detailPath)-beforeCover != 2 || requestHits("/cover.jpg") != 1 {
		t.Fatal("only the expired and missing history covers should read detail, then reuse the cached image")
	}
	missingDetail := Params{"id": src + ":8", "source": src}
	rejectedWith(t, owner, Params{"action": "cover", "drama": missingDetail, "refreshHistory": true})
	if requestHits("/api/detail//8") != 1 {
		t.Fatal("missing cover should attempt detail once")
	}
	detail := invoke(t, owner, Params{"action": "detail", "drama": drama})
	chapters := objects(detail["chapters"])
	read := func(target, byteRange string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), "GET", target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode >= 300 || byteRange != "" && resp.StatusCode != 206 {
			t.Fatalf("read: %d %v", resp.StatusCode, err)
		}
		return string(data)
	}
	entries := []any{}
	for i, c := range chapters {
		entries = append(entries, Params{"chapter": c, "index": i + 1})
		plan := invoke(t, owner, Params{"action": "resolve", "drama": drama, "chapter": c, "index": i + 1})
		if i == 0 {
			if read(text(plan, "url"), "bytes=1-3") != film[1:4] {
				t.Fatal("range mismatch")
			}
		} else {
			master := read(text(plan, "url"), "")
			variant := strings.Split(master, "\n")[2]
			playlist := read(variant, "")
			if strings.Contains(playlist, "fixture.example.test") || read(strings.Split(playlist, "\n")[3], "") != "seg-a" {
				t.Fatal(playlist)
			}
		}
		invoke(t, owner, Params{"action": "release", "playbackSession": plan["session"]})
	}
	if len(entries) != 2 {
		t.Fatal(chapters)
	}
	invoke(t, owner, Params{"action": "enqueueDownloads", "drama": drama, "entries": entries})
	deadline := time.Now().Add(5 * time.Second)
	for DownloadsBusy() && time.Now().Before(deadline) {
		invoke(t, owner, Params{"action": "downloads"})
		time.Sleep(time.Millisecond)
	}
	jobs := objects(invoke(t, owner, Params{"action": "downloads"})["jobs"])
	if len(jobs) != 2 {
		t.Fatal(jobs)
	}
	other := store.User{ID: 99, Admin: true, Download: true, Sources: []string{"*"}}
	if len(itemsFromJobs(a.downloadsList(other))) != 0 {
		t.Fatal("another admin can list downloads")
	}
	if strings.Contains(a.controlDownloads(other, Params{"jobId": jobs[0]["id"], "command": "remove"}), `"ok":true`) {
		t.Fatal("another admin removed download")
	}
	for i, j := range jobs {
		if j["state"] != "completed" {
			t.Fatal(j)
		}
		plan := invoke(t, owner, Params{"action": "localPlayback", "drama": drama, "chapter": j["chapter"], "index": j["index"]})
		if got := read(text(plan, "url"), ""); got != []string{film, "initseg-aseg-b"}[i] {
			t.Fatalf("offline %d: %q", i, got)
		}
		invoke(t, owner, Params{"action": "release", "playbackSession": plan["session"]})
	}
	if stats := invoke(t, owner, Params{"action": "storage"}); stats["downloadBytes"] != float64(len(film)+len("initseg-aseg-b")) || stats["cacheBytes"] != float64(cover.Len()) {
		t.Fatal(stats)
	}
	mu.Lock()
	for path, minHits := range map[string]int{"/api/list//": 2, "/api/detail//": 1, "/api/detail/find/": 1, "/api/detail//7": 4, "/cover.jpg": 1, "/film.mp4": 2, "/master.m3u8": 2, "/variant": 2, "/hls/index": 2, "/hls/init.mp4": 1, "/hls/a.m4s": 2, "/hls/b.m4s": 1} {
		if hits[path] < minHits {
			t.Errorf("missing requests %s: %v", path, hits)
		}
	}
	mu.Unlock()
	raw, _ := json.Marshal(Params{"action": "catalog", "source": src, "session": owner, "query": "block", "readId": "r"})
	done := make(chan string, 1)
	go func() { done <- Request(string(raw)) }()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("read never started")
	}
	if invoke(t, "other", Params{"action": "cancelRead", "readId": "r"})["cancelled"] != false {
		t.Fatal("cross-session cancellation")
	}
	if invoke(t, owner, Params{"action": "cancelRead", "readId": "r"})["cancelled"] != true {
		t.Fatal("cancel failed")
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("origin was not cancelled")
	}
	if !strings.Contains(<-done, `"ok":false`) {
		t.Fatal("cancelled call succeeded")
	}
	invokeRaw(t, owner, Params{"action": "removeSource", "id": src})
	beforeRemovalCheck := requestHits(detailPath)
	rejectedWith(t, owner, Params{"action": "cover", "drama": withoutCover, "refreshHistory": true})
	if requestHits(detailPath) != beforeRemovalCheck {
		t.Fatal("removed sources should be rejected before requesting details")
	}
}

func itemsFromJobs(p Params) []Params { return objects(p["jobs"]) }

func TestDownloadResumeRange(t *testing.T) {
	for _, start := range []int{3, 4} {
		t.Run(fmt.Sprint(start), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "bytes=3-" {
					t.Error("wrong resume offset")
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-5/6", start))
				w.WriteHeader(206)
				io.WriteString(w, "def")
			}))
			defer server.Close()
			a := &application{dir: t.TempDir()}
			job := &downloadJob{ID: "resume", State: "downloading"}
			base := a.dir + "/test"
			if err := os.WriteFile(base+".part", []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
			_, size, err := a.downloadFrom(context.Background(), job, base, server.URL)
			if start == 4 {
				if err == nil {
					t.Fatal("accepted mismatched range")
				}
				return
			}
			data, _ := os.ReadFile(base + ".part")
			if err != nil || size != 6 || string(data) != "abcdef" {
				t.Fatalf("resume: %q %d %v", data, size, err)
			}
		})
	}
}
