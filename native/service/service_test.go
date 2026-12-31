package service

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"playlet/source"
)

func resetTestRoot() {
	if a := root.Load(); a != nil {
		a.eng.Close()
		_ = a.db.Close()
		root.Store(nil)
	}
}

func TestSupJavNativePlaybackErrors(t *testing.T) {
	for _, tc := range []struct{ src, code, message, want string }{
		{"supjav", "web_player_required", "SupJav 此条目需使用官网网页播放器", "SupJav 此条目暂无应用内播放线路"},
		{"supjav", "upstream_changed", "SupJav 播放器结构有变化，请打开官网查看", "SupJav 播放器结构有变化"},
		{"supjav", "not_found", "SupJav 未提供可用播放线路，请打开官网确认", "SupJav 未提供可用播放线路"},
		{"supjav", "challenge_required", "需要完成验证", "需要完成验证"},
		{"other", "web_player_required", "使用网页播放器", "使用网页播放器"},
	} {
		err := playbackError(tc.src, &source.SourceError{Code: tc.code, Message: tc.message})
		var reply struct{ Code, Error string }
		if jsonErr := json.Unmarshal([]byte(result(nil, err)), &reply); jsonErr != nil {
			t.Fatal(jsonErr)
		}
		if reply.Code != tc.code || reply.Error != tc.want {
			t.Errorf("%s %s = %+v, want %q", tc.src, tc.code, reply, tc.want)
		}
	}
}

func TestBuiltinPlaybackFlow(t *testing.T) {
	if Channel == "family" {
		t.Skip("personal build only")
	}
	resetTestRoot()
	dir := t.TempDir()
	reply := invokeRaw(t, "", Params{"action": "initialize", "root": dir})
	if reply["hasUsers"] != false || reply["channel"] != "personal" {
		t.Fatalf("initialize: %v", reply)
	}
	var session string
	rego := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A"})
	session = rego["session"].(string)
	guest := invokeRaw(t, "", Params{"action": "register", "name": "guest", "password": "test-user-B"})["session"].(string)
	for _, action := range []string{"modules", "moduleIndex", "adultSetup", "saveProxy", "restoreBundledModules"} {
		rejectedWith(t, guest, Params{"action": action})
	}
	sources := itemsMap(invoke(t, session, Params{"action": "sources"}))
	if len(sources) != 7 {
		t.Fatalf("expected playlet + 6 bundled public sources: %v", sources)
	}
	gotSources := map[string]bool{}
	for _, source := range sources {
		gotSources[source["id"].(string)] = true
	}
	for _, id := range []string{"playlet", "guipian", "hanxiaoquan", "hongguo", "ikanbot", "sorani", "taiquan"} {
		if !gotSources[id] {
			t.Fatalf("source %s missing: %v", id, sources)
		}
	}
	cat := invoke(t, session, Params{"action": "catalog", "source": "playlet", "query": "天光"})
	drama := objects(cat["items"])[0]
	if drama["id"] != "playlet:light" {
		t.Fatalf("drama: %v", drama)
	}
	cover := invoke(t, session, Params{"action": "cover", "drama": drama})
	if len(cover["bytes"].(string)) < 200 {
		t.Fatal("cover missing")
	}
	details := invoke(t, session, Params{"action": "detail", "drama": drama})
	chapters := objects(details["chapters"])
	if len(chapters) != 2 {
		t.Fatalf("chapters: %v", chapters)
	}
	for i, chapter := range chapters {
		plan := invoke(t, session, Params{"action": "resolve", "drama": drama, "chapter": chapter, "index": i + 1, "quality": 360})
		if plan["quality"] != float64(360) || len(plan["qualities"].([]any)) != 2 {
			t.Fatalf("plan: %v", plan)
		}
		url := plan["url"].(string)
		data := invoke(t, session, Params{"action": "danmaku", "playbackSession": plan["session"], "durationMs": 12000})
		if len(objects(data["items"])) != 3 {
			t.Fatalf("danmaku: %v", data)
		}
		rejectedWith(t, guest, Params{"action": "release", "playbackSession": plan["session"]})
		if i == 0 {
			body := fetch(t, url, "tauri://localhost", "bytes=10-109", 206)
			if len(body) != 100 {
				t.Fatalf("range len %d", len(body))
			}
			fetch(t, url, "https://evil.example", "", 403)
		} else {
			body := fetch(t, url, "http://tauri.localhost", "", 200)
			segments := 0
			for _, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(line, "http://127.0.0.1:") {
					if n := len(fetch(t, line, "tauri://localhost", "", 200)); n == 0 {
						t.Fatal("empty segment")
					}
					segments++
				}
			}
			if segments != 6 {
				t.Fatalf("segments %d", segments)
			}
		}
		invoke(t, session, Params{"action": "release", "playbackSession": plan["session"]})
		fetch(t, url, "tauri://localhost", "", 410)
	}
	// Non-admin cannot read modules, but admin can.
	modules := invoke(t, session, Params{"action": "modules"})
	if len(objects(modules["items"])) != 6 {
		t.Fatalf("expected 6 bundled public modules installed: %v", modules)
	}
	state := invoke(t, session, Params{"action": "proxyState"})
	_ = state
	status := invoke(t, session, Params{"action": "adultStatus"})
	if status["family"] != false || status["unlocked"] != false {
		t.Fatalf("adult status: %v", status)
	}
	rejectedWith(t, session, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	setup := invoke(t, session, Params{"action": "adultSetup", "pin": "1234"})
	if setup["unlocked"] != false || setup["configured"] != true {
		t.Fatalf("setup: %v", setup)
	}
	invoke(t, session, Params{"action": "adultLock"})
	rejectedWith(t, session, Params{"action": "adultUnlock", "pin": "0000", "confirm18": true})
	rejectedWith(t, session, Params{"action": "adultUnlock", "pin": "1234"})
	unlocked := invoke(t, session, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	if unlocked["unlocked"] != true {
		t.Fatalf("unlock: %v", unlocked)
	}
}

func TestRestoreBundledModulesAction(t *testing.T) {
	resetTestRoot()
	dir := t.TempDir()
	invokeRaw(t, "", Params{"action": "initialize", "root": dir})
	session := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A"})["session"].(string)
	invoke(t, session, Params{"action": "uninstallModule", "source": "hongguo"})
	hasSource := func() bool {
		for _, row := range itemsMap(invoke(t, session, Params{"action": "sources"})) {
			if row["id"] == "hongguo" {
				return true
			}
		}
		return false
	}
	if hasSource() {
		t.Fatal("uninstalled bundled source still listed")
	}
	result := invoke(t, session, Params{"action": "restoreBundledModules"})
	if len(objects(result["modules"])) != 6 || len(objects(result["sources"])) != 7 || !hasSource() {
		t.Fatalf("restore result does not contain bundled sources: %v", result)
	}
}

func TestFamilyChannelBlocksAdultAndCustomRepos(t *testing.T) {
	resetTestRoot()
	dir := t.TempDir()
	reply := invokeRaw(t, "", Params{"action": "initialize", "root": dir, "family": true})
	if reply["channel"] != "family" {
		t.Fatalf("init: %v", reply)
	}
	session := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A"})["session"].(string)
	rejectedWith(t, session, Params{"action": "adultSetup", "pin": "1234"})
	rejectedWith(t, session, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	rejectedWith(t, session, Params{"action": "addModuleRepository", "name": "x", "url": "https://example.com/index.json"})
	rejectedWith(t, session, Params{"action": "prepareModule", "zip": "UEsDBAoAAAAAAA=="})
	status := invoke(t, session, Params{"action": "adultStatus"})
	if status["family"] != true || status["unlocked"] != false {
		t.Fatalf("status: %v", status)
	}
}

func TestRankingBoardsRespectSourceAccess(t *testing.T) {
	resetTestRoot()
	t.Cleanup(resetTestRoot)
	invokeRaw(t, "", Params{"action": "initialize", "root": t.TempDir(), "family": Channel == "family"})
	admin := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A"})["session"].(string)
	guestData := invokeRaw(t, "", Params{"action": "register", "name": "guest", "password": "test-user-B"})
	guest := guestData["session"].(string)
	boards := itemsMap(invoke(t, admin, Params{"action": "rankingBoards"}))
	if len(boards) != 4 || boards[0]["source"] != "hongguo" || boards[0]["id"] != "hot-drama" {
		t.Fatalf("ranking boards: %v", boards)
	}
	if boards := itemsMap(invoke(t, admin, Params{"action": "rankingBoards", "source": "playlet"})); len(boards) != 0 {
		t.Fatalf("unexpected built-in board: %v", boards)
	}
	rejectedWith(t, admin, Params{"action": "rankings", "source": "hongguo", "board": "missing"})
	guestID := objectMap(guestData["user"])["id"]
	invoke(t, admin, Params{"action": "updateUser", "id": guestID, "admin": false, "download": false, "disabled": false, "sources": []string{"playlet"}})
	if boards := itemsMap(invoke(t, guest, Params{"action": "rankingBoards"})); len(boards) != 0 {
		t.Fatalf("guest sees inaccessible boards: %v", boards)
	}
	rejectedWith(t, guest, Params{"action": "rankingBoards", "source": "hongguo"})
	rejectedWith(t, guest, Params{"action": "rankings", "source": "hongguo", "board": "hot-drama"})
}

func TestProxyConfigValidationAndRoutes(t *testing.T) {
	resetTestRoot()
	dir := t.TempDir()
	invokeRaw(t, "", Params{"action": "initialize", "root": dir})
	session := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A"})["session"].(string)
	saved := invoke(t, session, Params{"action": "saveProxy", "name": "local", "protocol": "socks5", "host": "127.0.0.1", "port": float64(1080), "username": "u", "password": "p"})
	profile := objectMap(saved["profile"])
	id := profile["id"].(string)
	if profile["hasAuth"] != true || profile["password"] != nil {
		t.Fatalf("profile redaction: %v", profile)
	}
	state := invoke(t, session, Params{"action": "setSourceProxy", "source": "hongguo", "route": "profile:" + id})
	routes := objectMap(state["routes"])
	if routes["hongguo"] != "profile:"+id {
		t.Fatalf("routes: %v", routes)
	}
	rejectedWith(t, session, Params{"action": "saveProxy", "name": "bad", "protocol": "ftp", "host": "127.0.0.1", "port": float64(21)})
	invoke(t, session, Params{"action": "deleteProxy", "id": id})
	state = invoke(t, session, Params{"action": "proxyState"})
	if len(objects(state["profiles"])) != 0 {
		t.Fatalf("state: %v", state)
	}
}

func invokeRaw(t *testing.T, session string, p Params) Params {
	t.Helper()
	if session != "" {
		p["session"] = session
	}
	b, _ := json.Marshal(p)
	var envelope Params
	if json.Unmarshal([]byte(Request(string(b))), &envelope) != nil || envelope["ok"] != true {
		t.Fatalf("%v failed: %v", p["action"], envelope["error"])
	}
	data, _ := envelope["data"].(Params)
	return data
}

func invoke(t *testing.T, session string, p Params) Params {
	t.Helper()
	if _, ok := p["session"]; !ok && session != "" {
		p["session"] = session
	}
	b, _ := json.Marshal(p)
	var envelope Params
	if json.Unmarshal([]byte(Request(string(b))), &envelope) != nil || envelope["ok"] != true {
		t.Fatalf("%v failed: %v", p["action"], envelope["error"])
	}
	data, _ := envelope["data"].(Params)
	if data == nil {
		data = Params{}
	}
	return data
}

func rejectedWith(t *testing.T, session string, p Params) {
	t.Helper()
	if session != "" {
		p["session"] = session
	}
	b, _ := json.Marshal(p)
	var reply Params
	if json.Unmarshal([]byte(Request(string(b))), &reply) != nil || reply["ok"] != false {
		t.Fatalf("expected %v to be denied", p["action"])
	}
}

func objects(v any) []Params {
	list, _ := v.([]any)
	out := make([]Params, 0, len(list))
	for _, item := range list {
		out = append(out, objectMap(item))
	}
	return out
}

func objectMap(v any) Params {
	m, _ := v.(map[string]any)
	return m
}

func itemsMap(p Params) []Params { return objects(p["items"]) }

func fetch(t *testing.T, address, origin, rangeHeader string, status int) []byte {
	t.Helper()
	req, _ := http.NewRequest("GET", address, nil)
	req.Header.Set("Origin", origin)
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Fatalf("%s: got %d want %d (%s)", address, resp.StatusCode, status, string(body))
	}
	if status < 300 && resp.Header.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("CORS header missing for %s", origin)
	}
	return body
}

var _ = os.Remove
