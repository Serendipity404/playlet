package source

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	srcapi "playlet/contract/source"
)

type sessionRoundTrip func(*http.Request) (*http.Response, error)

func (f sessionRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRuntimeSessionInjectionScopeAndManualRedirect(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]http.Header{}
	calls := 0
	transport := sessionRoundTrip(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		calls++
		seen[r.URL.Path] = r.Header.Clone()
		mu.Unlock()
		header := make(http.Header)
		status := http.StatusOK
		body := "ok"
		switch r.URL.Path {
		case "/redirect":
			status = http.StatusFound
			header.Set("Location", "/next")
			body = ""
		case "/next":
			body = "followed"
		}
		return &http.Response{Request: r, StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	manifest := testManifest("session-demo", false)
	manifest.Hosts = []string{"api.test"}
	manifest.Capabilities = append(manifest.Capabilities, "dynamicHosts")
	script := `
defineSource({
  categories: function () {
    var a = http.request({url: "https://api.test/manifest"});
    host.allowHost("other.test");
    var b = http.request({url: "https://other.test/dynamic"});
    var c = http.request({url: "https://api.test/redirect", redirect: "manual"});
    return {status: c.status, location: c.headers.location || c.headers.Location || "", body: c.body, a: a.status, b: b.status};
  },
  list: function () { return {items: []}; },
  search: function () { return {items: []}; },
  detail: function () { return {drama: {dramaId: "x", title: "x"}, chapters: []}; },
  resolve: function () { return {url: "https://cdn.test/x.mp4"}; }
});
`
	rt, err := NewRuntime(manifest, script, newTestNet(t), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	rt.client.Transport = transport
	rt.SetWebSessionProvider(func() WebSession {
		return WebSession{Cookie: "cf_clearance=test-cookie", UserAgent: "WebView-Agent/1.0"}
	})
	raw, err := rt.Call(context.Background(), srcapi.ActionCategories, map[string]any{})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !strings.Contains(string(raw), `"status":302`) || !strings.Contains(string(raw), `"location":"/next"`) {
		t.Fatalf("manual redirect response = %s", raw)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, followed := seen["/next"]; followed || calls != 3 {
		t.Fatalf("manual redirect was followed: calls=%d paths=%v", calls, seen)
	}
	manifestReq := seen["/manifest"]
	if manifestReq.Get("Cookie") != "cf_clearance=test-cookie" || manifestReq.Get("User-Agent") != "WebView-Agent/1.0" {
		t.Fatalf("manifest request did not receive session: %+v", manifestReq)
	}
	dynamicReq := seen["/dynamic"]
	if dynamicReq.Get("Cookie") != "" || dynamicReq.Get("User-Agent") == "WebView-Agent/1.0" {
		t.Fatalf("dynamic host received verification session: %+v", dynamicReq)
	}
}

func TestSessionSaveScopePersistenceAndCleanup(t *testing.T) {
	manifest := testManifest("demo", false)
	entries := []testEntry{{manifest: manifest, script: demoScript}}
	e, _ := testEngine(t, false, entries)
	ctx := context.Background()
	if _, err := e.Install(ctx, OfficialRepoID, "demo"); err != nil {
		t.Fatal(err)
	}
	expires := time.Now().Add(time.Hour).UnixMilli()
	status, err := e.SaveWebSession("demo", "cf_clearance=abc; session=xyz", "WebView/123", expires)
	if err != nil || !status.Verified || status.SavedAt <= 0 || status.ExpiresAt != expires {
		t.Fatalf("save = %+v, %v", status, err)
	}
	if got := e.SessionStatus("demo"); !got.Verified || got.ExpiresAt != expires {
		t.Fatalf("status = %+v", got)
	}
	info, err := os.Stat(sessionFilePath(e.dir))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("session file mode = %v, %v", info, err)
	}
	persisted := e.dir
	netm := e.net
	e.Close()

	reopened, err := OpenWithKey(persisted, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.SessionStatus("demo"); !got.Verified || got.ExpiresAt != expires {
		t.Fatalf("reloaded status = %+v", got)
	}
	if got := reopened.sessionFor("demo"); got.Cookie != "cf_clearance=abc; session=xyz" || got.UserAgent != "WebView/123" {
		t.Fatalf("reloaded session = %+v", got)
	}
	if err := reopened.ClearWebSession("demo"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.SessionStatus("demo"); got.Verified {
		t.Fatalf("cleared status = %+v", got)
	}
	if _, err := reopened.SaveWebSession("demo", "cf_clearance=again", "", time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.ClearWebSessions(); err != nil {
		t.Fatal(err)
	}
	if got := reopened.SessionStatus("demo"); got.Verified {
		t.Fatalf("status after clear all = %+v", got)
	}
	if _, err := reopened.SaveWebSession("demo", "cf_clearance=again", "", time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Uninstall("demo"); err != nil {
		t.Fatal(err)
	}
	if got := reopened.SessionStatus("demo"); got.Verified {
		t.Fatalf("status after uninstall = %+v", got)
	}
	reopened.Close()
}

func TestSessionValidationExpiryAndFamilyDenial(t *testing.T) {
	manifest := testManifest("demo", false)
	entries := []testEntry{{manifest: manifest, script: demoScript}}
	e, _ := testEngine(t, false, entries)
	ctx := context.Background()
	if _, err := e.Install(ctx, OfficialRepoID, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveWebSession("demo", "", "ua", 0); err == nil {
		t.Fatal("empty cookie accepted")
	}
	if _, err := e.SaveWebSession("demo", "cf_clearance=a\nb", "ua", 0); err == nil {
		t.Fatal("newline cookie accepted")
	}
	if _, err := e.SaveWebSession("demo", "cf_clearance=a", "ua\r\n", 0); err == nil {
		t.Fatal("newline user agent accepted")
	}
	if _, err := e.SaveWebSession("demo", "cf_clearance=a", "ua", time.Now().Add(-time.Minute).UnixMilli()); err == nil {
		t.Fatal("already expired session accepted")
	}
	if _, err := e.SaveWebSession("missing", "cf_clearance=a", "ua", 0); err == nil {
		t.Fatal("session saved for missing source")
	}
	expires := time.Now().Add(20 * time.Millisecond).UnixMilli()
	if _, err := e.SaveWebSession("demo", "cf_clearance=a", "ua", expires); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	if got := e.SessionStatus("demo"); got.Verified {
		t.Fatalf("expired session still verified: %+v", got)
	}
	if got := e.sessionFor("demo"); got.Cookie != "" {
		t.Fatalf("expired session returned to runtime: %+v", got)
	}

	family, _ := testEngine(t, true, entries)
	if _, err := family.SaveWebSession("demo", "cf_clearance=a", "ua", 0); err == nil {
		t.Fatal("family engine saved a verification session")
	}
	if _, err := os.Stat(sessionFilePath(family.dir)); !os.IsNotExist(err) {
		t.Fatalf("family session file exists: %v", err)
	}
}
