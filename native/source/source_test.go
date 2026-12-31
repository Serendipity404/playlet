package source

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	srcapi "playlet/contract/source"
	"playlet/netx"
)

func testManifest(id string, adult bool) srcapi.Manifest {
	return srcapi.Manifest{
		ID: id, Name: "测试站源", Version: "1.0.0", APIVersion: 1, Adult: adult,
		Hosts: []string{"127.0.0.1"}, Capabilities: []string{"search", "continuousFeed"}, ContinuousFeed: true,
	}
}

func TestRuntimeHostHTTPAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/cat":
			_, _ = w.Write([]byte(`{"items":[{"id":"a1","name":"测试"}]}`))
		case "/echo":
			_, _ = w.Write([]byte(`{"method":"` + r.Method + `","body":"` + r.Header.Get("X-Test") + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	script := fmt.Sprintf(`
defineSource({
  categories: function () {
    var r = http.request({url: %q});
    if (r.status !== 200) throw new SourceError('http_error', 'status ' + r.status);
    var data = JSON.parse(r.body);
    return {items: data.items.map(function (x) { return {id: x.id, name: x.name}; })};
  },
  search: function (p) {
    var r = http.request({url: "https://example.com/", timeoutMs: 1000});
    return {items: []};
  },
  list: function (p) {
    return {items: [], echo: JSON.parse(http.request({method: "POST", url: %q, headers: {"X-Test": "ok"}, body: "x"}).body)};
  },
  detail: function (p) {
    throw new SourceError("not_found", "没有详情");
  },
  resolve: function (p) { return {url: "https://cdn.example/a.mp4"}; },
  danmaku: function (p) {
    return {items: [], hash: crypto.md5("abc"), b64: crypto.base64Encode("hello"), aes: crypto.aesDecrypt("0123456789abcdef", "abcdef0123456789", crypto.aesEncrypt("0123456789abcdef", "abcdef0123456789", "secret", "cbc"), "cbc")};
  }
});
`, srv.URL+"/cat", srv.URL+"/echo")
	rt, err := NewRuntime(testManifest("demo", false), script, newTestNet(t), 2*time.Second)
	if err != nil {
		t.Fatalf("NewRuntime: %v", err)
	}
	defer rt.Close()
	raw, err := rt.Call(context.Background(), srcapi.ActionCategories, map[string]any{})
	if err != nil || !strings.Contains(string(raw), `"测试"`) {
		t.Fatalf("categories = %s, %v", raw, err)
	}
	raw, err = rt.Call(context.Background(), srcapi.ActionList, map[string]any{"page": 1})
	if err != nil || !strings.Contains(string(raw), `"ok"`) || !strings.Contains(string(raw), `"POST"`) {
		t.Fatalf("list = %s, %v", raw, err)
	}
	_, err = rt.Call(context.Background(), srcapi.ActionSearch, map[string]any{"query": "x"})
	var se *SourceError
	if !errorsAs(err, &se) || se.Code != "forbidden_host" {
		t.Fatalf("forbidden host error = %#v", err)
	}
	_, err = rt.Call(context.Background(), srcapi.ActionDetail, map[string]any{"id": "x"})
	if !errorsAs(err, &se) || se.Code != "not_found" {
		t.Fatalf("detail error = %#v", err)
	}
	raw, err = rt.Call(context.Background(), srcapi.ActionDanmaku, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var dm struct {
		Hash string `json:"hash"`
		B64  string `json:"b64"`
		AES  string `json:"aes"`
	}
	if err := json.Unmarshal(raw, &dm); err != nil || dm.Hash != "900150983cd24fb0d6963f7d28e17f72" || dm.B64 != "aGVsbG8=" || dm.AES != "secret" {
		t.Fatalf("danmaku = %s (%v)", raw, err)
	}
	_, err = rt.Call(context.Background(), "unknown", map[string]any{})
	if err == nil {
		t.Fatal("expected unsupported action error")
	}
}

func errorsAs(err error, target **SourceError) bool {
	if err == nil {
		return false
	}
	if se, ok := err.(*SourceError); ok {
		*target = se
		return true
	}
	return false
}

func TestRuntimeHostCryptoPrimitives(t *testing.T) {
	script := `
var key = "30313233343536373839616263646566";
var iv = "66656463626139383736353433323130";
var plain = "00112233445566778899aabbccddeeff";
var cipher = crypto.aesCbcEncryptRawHex(key, iv, plain);
defineSource({
  categories: function () {
    return {
      md5: crypto.md5Hex("616263"),
      sha512: crypto.sha512Hex("616263"),
      sm3: crypto.sm3Hex("616263"),
      utf8: crypto.utf8ToHex("中文"),
      hexUtf8: crypto.hexToUtf8("e4b8ade69687"),
      b64Hex: crypto.base64ToHex("aGVsbG8="),
      hexB64: crypto.hexToBase64("68656c6c6f"),
      cipher: cipher,
      roundtrip: crypto.aesCbcDecryptRawHex(key, iv, cipher),
      badAes: crypto.aesCbcEncryptRawHex(key, iv, "00")
    };
  }
});`
	rt, err := NewRuntime(testManifest("crypto", false), script, newTestNet(t), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	raw, err := rt.Call(context.Background(), srcapi.ActionCategories, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MD5       string `json:"md5"`
		SHA512    string `json:"sha512"`
		SM3       string `json:"sm3"`
		UTF8      string `json:"utf8"`
		HexUTF8   string `json:"hexUtf8"`
		B64Hex    string `json:"b64Hex"`
		HexB64    string `json:"hexB64"`
		Cipher    string `json:"cipher"`
		Roundtrip string `json:"roundtrip"`
		BadAES    string `json:"badAes"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.MD5 != "900150983cd24fb0d6963f7d28e17f72" ||
		got.SHA512 != "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f" ||
		got.SM3 != "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0" ||
		got.UTF8 != "e4b8ade69687" || got.HexUTF8 != "中文" ||
		got.B64Hex != "68656c6c6f" || got.HexB64 != "aGVsbG8=" ||
		got.Cipher == "" || got.Roundtrip != "00112233445566778899aabbccddeeff" || got.BadAES != "" {
		t.Fatalf("unexpected crypto values: %s", raw)
	}
}

func TestRuntimeTimeout(t *testing.T) {
	script := `defineSource({categories: function () { while (true) {} }});`
	rt, err := NewRuntime(testManifest("slow", false), script, newTestNet(t), 80*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	_, err = rt.Call(context.Background(), srcapi.ActionCategories, map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "超时") {
		t.Fatalf("timeout error = %v", err)
	}
}

func newTestNet(t *testing.T) *netx.Manager {
	t.Helper()
	m, err := netx.Open(filepath.Join(t.TempDir(), "proxy.json"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

var fixtureKey = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
var fixturePublic = fixtureKey.Public().(ed25519.PublicKey)

func signFixture(cat Catalog) []byte {
	payload, _ := json.Marshal(cat)
	data, _ := json.Marshal(map[string][]byte{"payload": payload, "signature": ed25519.Sign(fixtureKey, payload)})
	return data
}

func makeRepoServer(t *testing.T, entries []testEntry) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	files := map[string][]byte{}
	cat := Catalog{SchemaVersion: 1, Channel: "public", APIVersion: 1, Name: "测试仓库"}
	for _, en := range entries {
		en.entry.Version = en.manifest.Version
		en.entry.APIVersion = en.manifest.APIVersion
		en.entry.Adult = en.manifest.Adult
		en.entry.ContinuousFeed = en.manifest.ContinuousFeed
		en.entry.Hosts = en.manifest.Hosts
		en.entry.Capabilities = en.manifest.Capabilities
		en.entry.Name = en.manifest.Name
		en.entry.Path = "sources/" + en.manifest.ID
		manifestBytes, _ := json.Marshal(en.manifest)
		files["/"+en.entry.Path+"/manifest.json"] = manifestBytes
		files["/"+en.entry.Path+"/main.js"] = []byte(en.script)
		sum := sha256.Sum256([]byte(en.script))
		en.entry.SHA256 = hex.EncodeToString(sum[:])
		en.entry.ID = en.manifest.ID
		en.entry.ManifestSHA256 = digestOf(manifestBytes)
		cat.Entries = append(cat.Entries, en.entry)
	}
	catBytes := signFixture(cat)
	mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(catBytes) })
	for name, data := range files {
		data := data
		mux.HandleFunc(name, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) })
	}
	return httptest.NewServer(mux)
}

type testEntry struct {
	entry    Entry
	manifest srcapi.Manifest
	script   string
}

func catalogEntry(view CatalogView, id string) *CatalogEntryView {
	for i := range view.Entries {
		if view.Entries[i].ID == id {
			return &view.Entries[i]
		}
	}
	return nil
}

func sourceInfo(list []SourceInfo, id string) *SourceInfo {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

func installedInfo(list []InstalledView, id string) *InstalledView {
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}

const demoScript = `defineSource({
  categories: function () { return {items: [{id: "all", name: "全部"}]}; },
  search: function (p) { return {items: [{dramaId: "d1", title: p.query}], hasMore: false}; },
  list: function (p) { return {items: [{dramaId: "d1", title: "演示剧"}]}; },
  detail: function (p) { return {drama: {dramaId: p.id, title: "演示剧"}, chapters: [{id: "c1", title: "第1集", number: 1}]}; },
  resolve: function (p) { return {url: "https://example.com/video.mp4", format: "mp4"}; }
});`

func testEngine(t *testing.T, family bool, entries []testEntry) (*Engine, *httptest.Server) {
	t.Helper()
	srv := makeRepoServer(t, entries)
	dir := t.TempDir()
	e, err := OpenWithKey(dir, newTestNet(t), family, "1.0.0", fixturePublic)
	if err != nil {
		srv.Close()
		t.Fatal(err)
	}
	e.repos[0].URL = srv.URL + "/index.json"
	t.Cleanup(func() { e.Close(); srv.Close() })
	return e, srv
}

func TestEngineCatalogInstallUpdateDisableUninstall(t *testing.T) {
	manifest := testManifest("demo", false)
	manifest.Name = "演示站源"
	entries := []testEntry{{manifest: manifest, script: demoScript}}
	e, _ := testEngine(t, false, entries)
	ctx := context.Background()
	view := e.Catalog(ctx, true)
	demo := catalogEntry(view, "demo")
	if demo == nil || demo.Installed || demo.Name != "演示站源" {
		t.Fatalf("catalog view = %+v", view)
	}
	for _, id := range []string{"guipian", "hanxiaoquan", "hongguo", "ikanbot", "sorani", "taiquan"} {
		if bundled := catalogEntry(view, id); bundled == nil || !bundled.Installed || bundled.RepositoryID != "bundled" {
			t.Fatalf("bundled source %s missing from catalog: %+v", id, view)
		}
	}
	preview, err := e.Preview(ctx, OfficialRepoID, "demo")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	changed := preview
	changed.ManifestDigest = digestOf([]byte("another manifest"))
	if _, err := e.InstallConfirmed(ctx, OfficialRepoID, "demo", changed); err == nil {
		t.Fatal("installed a manifest that was not confirmed")
	}
	if err := e.SetRepositoryEnabled(OfficialRepoID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.InstallConfirmed(ctx, OfficialRepoID, "demo", preview); err == nil {
		t.Fatal("installed after the repository was disabled")
	}
	if err := e.SetRepositoryEnabled(OfficialRepoID, true); err != nil {
		t.Fatal(err)
	}
	inst, err := e.InstallConfirmed(ctx, OfficialRepoID, "demo", preview)
	if err != nil || !inst.Enabled || inst.Version != "1.0.0" {
		t.Fatalf("install = %+v, %v", inst, err)
	}
	sources := e.SourceList()
	if src := sourceInfo(sources, "demo"); src == nil || !src.ContinuousFeed {
		t.Fatalf("sources = %+v", sources)
	}
	raw, err := e.Call(ctx, "demo", srcapi.ActionSearch, map[string]any{"query": "hello"})
	if err != nil || !strings.Contains(string(raw), `"hello"`) {
		t.Fatalf("call = %s, %v", raw, err)
	}
	if err := e.SetEnabled("demo", false); err != nil {
		t.Fatal(err)
	}
	if sourceInfo(e.SourceList(), "demo") != nil {
		t.Fatal("disabled source still listed")
	}
	if _, err := e.Call(ctx, "demo", srcapi.ActionList, map[string]any{}); err == nil {
		t.Fatal("disabled source still callable")
	}
	if err := e.SetEnabled("demo", true); err != nil {
		t.Fatal(err)
	}
	zipData, name, err := e.ExportZip("demo")
	if err != nil || name != "demo-1.0.0.zip" {
		t.Fatalf("export = %q, %v", name, err)
	}
	if _, err := e.InstallZip(ctx, zipData); err != nil {
		t.Fatalf("zip reinstall: %v", err)
	}
	// Check removal of an explicitly disabled installation.
	if err := e.SetEnabled("demo", false); err != nil {
		t.Fatal(err)
	}
	if err := e.Uninstall("demo"); err != nil {
		t.Fatal(err)
	}
	if sourceInfo(e.SourceList(), "demo") != nil {
		t.Fatal("source still present after uninstall")
	}
}

func TestSignedHotUpdateReplacesOlderBundledSource(t *testing.T) {
	manifest := testManifest("sorani", false)
	manifest.Version = "9.0.0"
	e, _ := testEngine(t, false, []testEntry{{manifest: manifest, script: demoScript}})
	ctx := context.Background()
	view := catalogEntry(e.Catalog(ctx, true), manifest.ID)
	if view == nil || !view.Installed || !view.UpdateAvailable {
		t.Fatalf("signed update not offered for bundled station: %+v", view)
	}
	inst, err := e.Install(ctx, OfficialRepoID, manifest.ID)
	if err != nil || inst.Version != manifest.Version || inst.Origin != OfficialRepoID {
		t.Fatalf("signed hot update: %+v (%v)", inst, err)
	}
	if err := e.RestoreBundled(); err != nil {
		t.Fatal(err)
	}
	if restored := installedInfo(e.InstalledList(), manifest.ID); restored == nil || restored.Version != manifest.Version {
		t.Fatalf("restore replaced newer signed installation: %+v", restored)
	}
}

func TestRestoreBundledModules(t *testing.T) {
	dir := t.TempDir()
	netm := newTestNet(t)
	e, err := OpenWithKey(dir, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Uninstall("hongguo"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabled("ikanbot", false); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e2, err := OpenWithKey(dir, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	defer e2.Close()
	for _, v := range e2.InstalledList() {
		if v.ID == "hongguo" {
			t.Fatal("removed bundled module reinstalled on restart")
		}
	}
	if err := e2.RestoreBundled(); err != nil {
		t.Fatal(err)
	}
	found := map[string]InstalledView{}
	for _, v := range e2.InstalledList() {
		found[v.ID] = v
	}
	if !found["hongguo"].Enabled || !found["ikanbot"].Enabled {
		t.Fatalf("restored modules not enabled: %+v", found)
	}
	e3, err := OpenWithKey(dir, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	defer e3.Close()
	enabled := map[string]bool{}
	for _, v := range e3.InstalledList() {
		enabled[v.ID] = v.Enabled
	}
	if !enabled["hongguo"] || !enabled["ikanbot"] {
		t.Fatalf("restored state did not persist: %+v", enabled)
	}
}

func TestBundledSnapshotUpgradePreservesDisabledModuleState(t *testing.T) {
	dir := t.TempDir()
	netm := newTestNet(t)
	e, err := Open(dir, netm, false, "1.0.4")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabled("sorani", false); err != nil {
		t.Fatal(err)
	}
	e.Close()

	old := testManifest("sorani", false)
	old.Version = "0.9.0"
	manifest, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	state := []byte(`{"cookies":{},"cache":{}}`)
	origin := originMeta{Repository: "bundled", SHA256: digestOf([]byte(demoScript))}
	if err := e.writeModuleFiles(old, manifest, []byte(demoScript), origin, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "modules", old.ID, "state.json")
	if err := os.WriteFile(path, state, 0o600); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir, netm, false, "1.0.4")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	module := reopened.installed[old.ID]
	if module == nil || CompareVersions(module.Version, old.Version) <= 0 || module.Enabled {
		t.Fatalf("expected updated disabled module, got %+v", module)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, state) {
		t.Fatalf("state was not preserved: %q (%v)", got, err)
	}
}

func TestEngineFamilyFiltersAdult(t *testing.T) {
	adultManifest := testManifest("adult-demo", true)
	adultManifest.Name = "限制级演示"
	normal := testManifest("demo", false)
	normal.Name = "普通演示"
	e, _ := testEngine(t, true, []testEntry{
		{manifest: normal, script: demoScript},
	})
	ctx := context.Background()
	view := e.Catalog(ctx, true)
	if catalogEntry(view, "demo") == nil {
		t.Fatalf("family catalog missing demo: %+v", view.Entries)
	}
	if catalogEntry(view, "adult-demo") != nil {
		t.Fatalf("family catalog exposed adult: %+v", view.Entries)
	}
	if _, err := e.Preview(ctx, OfficialRepoID, "adult-demo"); err == nil {
		t.Fatal("family preview allowed adult")
	}
	if _, err := e.Install(ctx, OfficialRepoID, "adult-demo"); err == nil {
		t.Fatal("family install allowed adult")
	}
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	mb, _ := json.Marshal(adultManifest)
	w, _ := zw.Create("manifest.json")
	_, _ = w.Write(mb)
	w, _ = zw.Create("main.js")
	_, _ = w.Write([]byte(demoScript))
	_ = zw.Close()
	if _, err := e.InstallZip(ctx, buf.Bytes()); err == nil {
		t.Fatal("family zip allowed adult")
	}
	if _, err := e.Install(ctx, OfficialRepoID, "demo"); err != nil {
		t.Fatal(err)
	}
	// Adult module dir dropped by family engine on reload must not be loaded.
	adultDir := filepath.Join(e.dir, "modules", "adult-demo")
	if err := os.MkdirAll(adultDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(adultDir, "manifest.json"), mb, 0o600)
	_ = os.WriteFile(filepath.Join(adultDir, "main.js"), []byte(demoScript), 0o600)
	e.Close()
	e3, err := OpenWithKey(e.dir, e.net, true, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	defer e3.Close()
	for _, s := range e3.InstalledList() {
		if s.ID == "adult-demo" {
			t.Fatal("family engine loaded adult module")
		}
	}
}

func TestEngineDisabledPersistsAndUpdatePreserves(t *testing.T) {
	manifest := testManifest("demo", false)
	manifest.Name = "演示站源"
	dir := t.TempDir()
	netm := newTestNet(t)
	e, err := OpenWithKey(dir, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	srv := makeRepoServer(t, []testEntry{{manifest: manifest, script: demoScript}})
	e.repos[0].URL = srv.URL + "/index.json"
	if _, err := e.Install(context.Background(), OfficialRepoID, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEnabled("demo", false); err != nil {
		t.Fatal(err)
	}
	e.Close()
	e2, err := OpenWithKey(dir, netm, false, "1.0.0", fixturePublic)
	if err != nil {
		t.Fatal(err)
	}
	list := e2.InstalledList()
	if demo := installedInfo(list, "demo"); demo == nil || demo.Enabled {
		t.Fatalf("disabled state not persisted: %+v", list)
	}
	if len(list) != 7 {
		t.Fatalf("expected 6 bundled + demo installed: %d", len(list))
	}
	// New catalog version 1.1.0 updates while keeping disabled state.
	srv2 := makeRepoServer(t, []testEntry{func() testEntry {
		m := manifest
		m.Version = "1.1.0"
		return testEntry{manifest: m, script: demoScript}
	}()})
	defer srv2.Close()
	e2.repos[0].URL = srv2.URL + "/index.json"
	if err := e2.RefreshCatalog(context.Background(), OfficialRepoID); err != nil {
		t.Fatal(err)
	}
	inst, err := e2.Install(context.Background(), OfficialRepoID, "demo")
	if err != nil || inst.Version != "1.1.0" || inst.Enabled {
		t.Fatalf("update = %+v, %v", inst, err)
	}
	// Re-enable works and runtime is fresh.
	if err := e2.SetEnabled("demo", true); err != nil {
		t.Fatal(err)
	}
	if _, err := e2.Call(context.Background(), "demo", srcapi.ActionList, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	e2.Close()
	srv.Close()
}

func TestEngineCustomRepository(t *testing.T) {
	manifest := testManifest("demo", false)
	manifest.Name = "演示站源"
	srv := makeRepoServer(t, []testEntry{{manifest: manifest, script: demoScript}})
	defer srv.Close()
	e, _ := testEngine(t, false, []testEntry{{manifest: manifest, script: demoScript}})
	ctx := context.Background()
	repo, err := e.AddRepository(ctx, "我的仓库", srv.URL+"/index.json")
	if err != nil || repo.ID == "" || !strings.HasPrefix(repo.ID, "repo-") {
		t.Fatalf("add repo = %+v, %v", repo, err)
	}
	if _, err := e.AddRepository(ctx, "重复", srv.URL+"/index.json"); err == nil {
		t.Fatal("duplicate repo accepted")
	}
	if _, err := e.Preview(ctx, repo.ID, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := e.RemoveRepository(repo.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.RemoveRepository(OfficialRepoID); err == nil {
		t.Fatal("official repo removed")
	}
}

func TestCatalogRejectsTraversalAndBadHash(t *testing.T) {
	base := Catalog{APIVersion: 1, Entries: []Entry{{
		ID: "demo", Name: "演示", Version: "1.0.0", APIVersion: 1, Hosts: []string{"127.0.0.1"},
		Path: "../evil", SHA256: strings.Repeat("a", 64),
	}}}
	data, _ := json.Marshal(base)
	if _, err := ParseCatalog(data); err == nil {
		t.Fatal("traversal path accepted")
	}
	base.Entries[0].Path = "sources/demo"
	base.Entries[0].SHA256 = "zz"
	data, _ = json.Marshal(base)
	if _, err := ParseCatalog(data); err == nil {
		t.Fatal("invalid sha accepted")
	}
}

func TestSignedCatalogEnvelope(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := Catalog{APIVersion: 1, Name: "签名仓库", Entries: []Entry{{
		ID: "demo", Name: "演示", Version: "1.0.0", APIVersion: 1, Hosts: []string{"127.0.0.1"},
		Path: "sources/demo", SHA256: strings.Repeat("a", 64),
	}}}
	payload, _ := json.Marshal(c)
	env := map[string]string{
		"payload":   base64.StdEncoding.EncodeToString(payload),
		"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload)),
	}
	data, _ := json.Marshal(env)
	parsed, err := ParseCatalog(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := parsed.VerifySignature(pub); err != nil {
		t.Fatal(err)
	}
	if err := parsed.VerifySignature([]byte(strings.Repeat("x", 32))); err == nil {
		t.Fatal("wrong key accepted")
	}
	env["signature"] = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	data, _ = json.Marshal(env)
	parsed, _ = ParseCatalog(data)
	if err := parsed.VerifySignature(pub); err == nil {
		t.Fatal("bad signature accepted")
	}
	// Unsigned catalogs must fail verification.
	raw, _ := json.Marshal(c)
	parsed, _ = ParseCatalog(raw)
	if err := parsed.VerifySignature(pub); err == nil {
		t.Fatal("unsigned catalog accepted")
	}
}
