package maccms

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"playlet/builtin"
)

const macFixtureEndpoint = "http://api.example.test/v10/?token=hidden&ac=stale&t=12&pg=8&wd=old&ids=44"

// Keep URL validation and numeric dialing in the request path. Only the final TCP
// connection is redirected to httptest, and DNS never leaves this fixture.
func macFixture(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	network := macNetwork{
		lookup: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			if host == "private.example.test" {
				return []netip.Addr{netip.MustParseAddr("10.0.0.1")}, nil
			}
			if host == "missing.example.test" {
				return nil, errors.New("no DNS records")
			}
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		},
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "8.8.8.8:80" {
				t.Errorf("unexpected dial %s", address)
				return nil, errMacURL
			}
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		},
	}
	p, err := newMacProvider("fixture", "测试站", macFixtureEndpoint, network)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.client.CloseIdleConnections)
	return p
}

func TestNewMacCMS(t *testing.T) {
	if _, err := New("fixture", "test", "https://127.0.0.1/api", nil); err == nil {
		t.Fatal("accepted local endpoint")
	}
	if _, err := New("bad:id", "test", macFixtureEndpoint, nil); err == nil {
		t.Fatal("accepted invalid ID")
	}
	if _, err := New("fixture", "test", macFixtureEndpoint, nil); err != nil {
		t.Fatal(err)
	}
}

const macList = `{"code":"1","page":"1","pagecount":2,"class":[{"type_id":"9","type_name":"电影"}],"list":[{"vod_id":23,"vod_name":"测试"}]}`
const macDetail = `{"code":1,"list":[{"vod_id":"23","vod_name":"测试","vod_pic":"/cover.jpg","vod_content":"<p>测试 &amp; 示例</p>","vod_play_from":"main$$$backup$$$third","vod_play_url":"第1集$https://cdn.example.test/one.MP4?key=z$1#第2集$//cdn.example.test/two.m3u8#无效$http://127.0.0.1/local.mp4#网页$https://cdn.example.test/watch?id=3$$$02$https://backup.example.test/b.mp4#01$https://backup.example.test/a.m3u8#私有$http://private.example.test/video.mp4$$$1$https://backup.example.test/a.m3u8#3$https://cdn.example.test/three.mp4"}]}`

func TestMacCMSProvider(t *testing.T) {
	var details atomic.Int32
	p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.Host != "api.example.test" || q.Get("token") != "hidden" {
			t.Errorf("request %v", r.URL)
		}
		switch {
		case q.Get("ac") == "list" && q.Get("pg") == "1" && len(q) == 3:
			io.WriteString(w, macList)
		case q.Get("ac") == "detail" && q.Get("ids") == "23" && len(q) == 4:
			details.Add(1)
			io.WriteString(w, macDetail)
		case q.Get("ac") == "detail" && q.Get("t") == "9" && q.Get("pg") == "2" && len(q) == 4:
			io.WriteString(w, `{"code":1,"page":2,"limit":"10","total":21,"list":[{"vod_id":"23","vod_name":"测试","vod_total":"8","vod_pic":"http://private.example.test/image.jpg","type_name":"电影"}]}`)
		case q.Get("ac") == "detail" && q.Get("wd") == "A & 测试+" && q.Get("pg") == "3" && len(q) == 4:
			io.WriteString(w, `{"code":1,"page":"3","pagecount":"3","list":[{"vod_id":23,"vod_name":"测试"}]}`)
		default:
			t.Errorf("unexpected parameters %v", q)
			http.Error(w, "bad request", 400)
		}
	})
	ctx := t.Context()
	if err := p.Validate(ctx); err != nil {
		t.Fatal(err)
	}
	categories, err := p.Categories(ctx)
	if err != nil || len(categories) != 1 || categories[0].ID != "9" || categories[0].Name != "电影" {
		t.Fatalf("categories: %+v %v", categories, err)
	}
	items, more, err := p.catalog(ctx, 2, "9", "")
	if err != nil || !more || len(items) != 1 || items[0].ID != "23" || items[0].Cover != "" || items[0].Category != "电影" || items[0].Episodes != 8 {
		t.Fatalf("catalog: %+v %t %v", items, more, err)
	}
	res, err := p.Search(ctx, 3, " A & 测试+ ")
	items, more = res.Items, res.HasMore
	if err != nil || more || len(items) != 1 {
		t.Fatalf("search: %+v %t %v", items, more, err)
	}
	drama, chapters, err := p.Detail(ctx, "23")
	if err != nil || drama.Description != "测试 & 示例" || drama.Cover != "http://api.example.test/cover.jpg" || len(chapters) != 3 || chapters[0].ID != "fixture:23:1" || string(chapters[1].CurrentEpisode) != "2" || chapters[2].Title != "3" {
		t.Fatalf("detail: %+v %+v %v", drama, chapters, err)
	}
	chapters[0].PageURL = "http://127.0.0.1/forged.mp4"
	media, err := p.ResolveMedia(ctx, builtin.Task{DramaID: "fixture:" + drama.ID, Chapter: chapters[0]})
	if err != nil || media.URL != "https://cdn.example.test/one.MP4?key=z$1" || len(media.Variants) != 1 || media.Variants[0].URL != "https://backup.example.test/a.m3u8" || details.Load() != 3 {
		t.Fatalf("media: %+v %v", media, err)
	}
	media, err = p.ResolveMedia(ctx, builtin.Task{DramaID: "fixture:" + drama.ID, Chapter: chapters[1]})
	if err != nil || media.URL != "http://cdn.example.test/two.m3u8" || len(media.Variants) != 1 || !strings.HasSuffix(media.Variants[0].URL, "/b.mp4") {
		t.Fatalf("second episode: %+v %v", media, err)
	}
	if _, err := p.ResolveMedia(ctx, builtin.Task{DramaID: "other:23", Chapter: chapters[0]}); !errors.Is(err, errUnavailable) {
		t.Fatal(err)
	}
}

func TestMacCMSSchema(t *testing.T) {
	for name, body := range map[string]string{
		"html": "<html>login</html>", "trailing": macList + "{}", "missing": `{}`, "wrong type": `{"code":1,"list":{}}`,
		"empty unknown": `{"code":1,"list":[],"page":1,"pagecount":0}`, "bad id": strings.Replace(macList, `"vod_id":23`, `"vod_id":false`, 1),
		"wrong page": strings.Replace(macList, `"page":"1"`, `"page":"2"`, 1), "error code": strings.Replace(macList, `"code":"1"`, `"code":0`, 1),
		"no play field": macList, "wrong detail id": strings.Replace(macDetail, `"23"`, `"25"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if name == "wrong detail id" && r.URL.Query().Get("ac") == "list" {
					io.WriteString(w, macList)
					return
				}
				io.WriteString(w, body)
			})
			if err := p.Validate(t.Context()); err == nil {
				t.Fatal("accepted bad response")
			}
		})
	}
	p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":1,"list":[],"page":1,"pagecount":0}`)
	})
	if res, err := p.Search(t.Context(), 1, "empty"); err != nil || len(res.Items) != 0 || res.HasMore {
		t.Fatalf("empty search: %+v %v", res, err)
	}
}

func TestMacCMSRequestErrors(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		p := macFixture(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "hidden", status) })
		err := p.Validate(t.Context())
		if err == nil || strings.Contains(err.Error(), "hidden") || (status < 500 && !errors.Is(err, errLogin)) {
			t.Fatalf("HTTP %d: %v", status, err)
		}
	}
	p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat(" ", macResponseLimit+1))
	})
	if err := p.Validate(t.Context()); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.Validate(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := p.Catalog(t.Context(), 0, "1"); err == nil {
		t.Fatal("accepted page zero")
	}
	if _, _, err := p.Detail(t.Context(), "1,2"); err == nil {
		t.Fatal("accepted multiple video IDs")
	}
}

func TestMacCMSUnsafeURLs(t *testing.T) {
	for _, raw := range []string{"", "file:///etc/passwd", "javascript:alert(1)", "http://localhost/", "https://x.localhost/", "http://example.local/", "https://user:pass@public.example/", "https://bad.example:65536", "https://bad.example:0", "https://bad.example/?a=%ZZ", "http://127.1/", "http://2130706433/", "http://0x7f000001/", "http://127.0.0.1/", "http://10.0.1.1/", "http://100.64.0.2/", "https://169.254.169.254/", "https://192.168.0.1/", "https://192.0.2.1/", "http://[::ffff:127.0.0.1]/", "https://[::1]/", "https://[fc00::5]/", "http://[fe80::1%25eth0]/", "http://[64:ff9b::a00:1]/", "http://[2002:7f00:1::]/", "http://[2001:db8::1]/"} {
		if _, err := newMacProvider("fixture", "test", raw, macDefaultNetwork()); err == nil {
			t.Errorf("allowed %s", raw)
		}
	}
	for _, target := range []string{"http://127.0.0.1/", "http://private.example.test/", "http://user:pass@example.test/", "file:///tmp/file", "/loop"} {
		t.Run(target, func(t *testing.T) {
			var count atomic.Int32
			p := macFixture(t, func(w http.ResponseWriter, r *http.Request) { count.Add(1); http.Redirect(w, r, target, 302) })
			err := p.Validate(t.Context())
			if !errors.Is(err, errMacURL) || strings.Contains(err.Error(), "hidden") || (target != "/loop" && count.Load() != 1) {
				t.Fatalf("%v after %d requests", err, count.Load())
			}
		})
	}
}

func TestMacCMSRebinding(t *testing.T) {
	var lookups, dials int
	n := macNetwork{
		lookup: func(ctx context.Context, network, host string) ([]netip.Addr, error) {
			lookups++
			ips := []netip.Addr{netip.MustParseAddr("8.8.8.8")}
			if lookups > 1 {
				ips = append(ips, netip.MustParseAddr("::ffff:10.0.0.2"))
			}
			return ips, nil
		},
		dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			dials++
			if address != "8.8.8.8:443" {
				t.Errorf("unvalidated dial %s", address)
			}
			return nil, fmt.Errorf("fixture dial")
		},
	}
	_, _ = n.dialPublic(t.Context(), "tcp", "rebind.example.test:443")
	_, err := n.dialPublic(t.Context(), "tcp", "rebind.example.test:443")
	if !errors.Is(err, errMacURL) || dials != 1 || lookups != 2 {
		t.Fatalf("dials=%d lookups=%d err=%v", dials, lookups, err)
	}
}

func TestMacCMSNoDirectMedia(t *testing.T) {
	p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":1,"list":[{"vod_id":23,"vod_name":"测试","vod_play_url":"页面$https://cdn.example.test/watch?id=1#本地$http://private.example.test/test.mp4#失败$http://missing.example.test/stream.m3u8"}]}`)
	})
	if _, _, err := p.Detail(t.Context(), "23"); !errors.Is(err, errUnavailable) {
		t.Fatal(err)
	}
}

func TestMacCMSRedirectAndRelativeMedia(t *testing.T) {
	p := macFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v10/" {
			http.Redirect(w, r, "http://mirror.example.test/detail/23", http.StatusFound)
			return
		}
		if r.Header.Get("Referer") != "" || r.Host != "mirror.example.test" {
			t.Errorf("redirect leaked referrer or changed host unexpectedly")
		}
		io.WriteString(w, `{"code":1,"list":[{"vod_id":23,"vod_name":"测试","vod_play_url":"../first.mp4#正片$second.m3u8#正片$third.mp4"}]}`)
	})
	drama, chapters, err := p.Detail(t.Context(), "23")
	if err != nil || len(chapters) != 3 || chapters[1].ID == chapters[2].ID {
		t.Fatalf("chapters: %+v %v", chapters, err)
	}
	media, err := p.ResolveMedia(t.Context(), builtin.Task{DramaID: "fixture:" + drama.ID, Chapter: chapters[0]})
	if err != nil || media.URL != "http://mirror.example.test/first.mp4" {
		t.Fatalf("media: %+v %v", media, err)
	}
}
