// Package service is Playlet's client-facing application layer. All requests
// from Android and desktop arrive as JSON and are dispatched to the source
// engine, media gateway, library store and LAN sync service.
package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"playlet/engine"
	"playlet/netx"
	"playlet/source"
	"playlet/store"
	lansync "playlet/sync"
)

const Version = "1.0.8"

// Channel is set at link time with -X playlet/service.Channel=family.
var Channel = "personal"

type Params = map[string]any

var root atomic.Pointer[application]
var initMu sync.Mutex
var seq atomic.Int64
var denied = errors.New("没有此操作的权限")

type pinnedPreview struct {
	owner   string
	kind    string // "catalog" or "zip"
	repo    string
	id      string
	data    []byte
	adult   bool
	catalog source.PreviewInfo
	expires time.Time
}

type application struct {
	dir         string
	db          *store.Store
	net         *netx.Manager
	eng         *engine.Engine
	access      sync.RWMutex // Serialize revocation with in-flight authenticated calls.
	changes     sync.Mutex
	previews    map[string]pinnedPreview
	players     sync.Map // playback session -> playback
	catalog     catalogCache
	sessions    sync.Map // login session -> user id
	devices     devices
	syncer      *lansync.Manager
	adultPIN    string
	verifyMu    sync.Mutex
	verify      *netx.WebProxy
	verifyOwner string
	custom      []customSource
	channel     string // "personal" or "family"
}

type playback struct{ owner, source string }

func result(data any, err error) string {
	reply := Params{"ok": true, "data": data}
	if err != nil {
		reply = Params{"ok": false, "error": err.Error()}
		if errors.Is(err, store.ErrSession) {
			reply["code"] = "session_invalid"
		}
		var sourceErr *source.SourceError
		if errors.As(err, &sourceErr) && sourceErr.Code != "" {
			reply["code"] = sourceErr.Code
		}
	}
	out, e := json.Marshal(reply)
	if e != nil {
		return `{"ok":false,"error":"返回格式错误"}`
	}
	return string(out)
}
func fail(msg string) string           { return result(nil, errors.New(msg)) }
func text(p Params, key string) string { s, _ := p[key].(string); return s }
func object(v any) Params              { m, _ := v.(Params); return m }
func items(p Params) []any             { v, _ := p["items"].([]any); return v }

func channelName(family bool) string {
	if family {
		return "family"
	}
	return "personal"
}

func initialize(path string, family bool) (any, error) {
	initMu.Lock()
	defer initMu.Unlock()
	family = family || Channel == "family"
	path = filepath.Clean(path)
	a := root.Load()
	if !filepath.IsAbs(path) || a != nil && a.dir != path {
		return nil, errors.New("应用数据目录无效")
	}
	if a == nil {
		db, err := store.Open(filepath.Join(path, "playlet.sqlite"))
		if err != nil {
			return nil, err
		}
		network, err := netx.Open(filepath.Join(path, "proxy.json"))
		if err != nil {
			db.Close()
			return nil, err
		}
		eng, err := engine.Open(filepath.Join(path, "core"), network, family, Version, source.OfficialPublicKey())
		if err != nil {
			db.Close()
			return nil, err
		}
		a = &application{
			dir: path, db: db, net: network, eng: eng, channel: channelName(family),
			syncer: lansync.New(db), previews: make(map[string]pinnedPreview),
		}
		db.SetSourcePolicy(a.canUseSource)
		if err := a.loadPreferences(); err != nil {
			eng.Close()
			db.Close()
			return nil, err
		}
		root.Store(a)
	}
	a.access.RLock()
	defer a.access.RUnlock()
	has, err := a.db.HasUsers()
	status := a.adultStatus(false)
	return Params{"version": Version, "hasUsers": has, "channel": a.channel, "adult": status}, err
}

func Request(raw string) (reply string) {
	defer func() {
		if recover() != nil {
			reply = fail("请求处理失败")
		}
	}()
	var p Params
	if len(raw) > 12<<20 || json.Unmarshal([]byte(raw), &p) != nil {
		return fail("无效请求")
	}
	action := text(p, "action")
	if action == "initialize" {
		return result(initialize(text(p, "root"), p["family"] == true))
	}
	a := root.Load()
	if a == nil {
		return fail("请先初始化")
	}
	if _, exists := p["root"]; exists || len(raw) > 1<<20 && action != "prepareModule" {
		return fail("无效参数")
	}
	if action == "cancelRead" {
		return a.cancelRead(p)
	}
	if action == "checkUpdate" {
		return result(a.checkUpdate(p))
	}
	session := text(p, "session")
	if action == "sourceVerificationProxyClose" {
		a.closeVerificationProxy(session, int(numberValue(p["port"])))
		return result(true, nil)
	}
	switch action {
	case "logout", "register", "login", "restoreSession", "updateUser", "adultSetup", "adultUnlock", "adultLock", "addSource", "removeSource", "installModule", "uninstallModule", "enableModule", "disableModule", "restoreBundledModules":
		a.access.Lock()
		defer a.access.Unlock()
		defer a.catalog.clear()
	case "sourceLogin", "sourceLogout", "sourceSessionSave", "sourceSessionClear", "saveProxy", "deleteProxy", "setDefaultProxy", "setSourceProxy", "clearCache":
		a.access.RLock()
		defer a.access.RUnlock()
		defer a.catalog.clear()
	default:
		a.access.RLock()
		defer a.access.RUnlock()
	}
	switch action {
	case "logout", "register", "login", "restoreSession", "updateUser":
		return a.accounts(action, p)
	case "library", "save", "forget":
		return result(a.db.Handle(action, p))
	}
	user, err := a.db.User(session)
	if err != nil {
		return result(nil, err)
	}
	switch action {
	case "me":
		return result(a.userView(user, user), nil)
	case "users":
		data, err := a.db.Handle(action, p)
		if err != nil {
			return result(nil, err)
		}
		users := object(data)["items"].([]store.User)
		for i := range users {
			users[i] = a.userView(user, users[i])
		}
		return result(data, nil)
	case "addSource", "removeSource", "customSources":
		if !user.Admin || a.channel == "family" {
			return result(nil, denied)
		}
		return result(a.customSources(action, p))
	case "syncStart", "syncJoin", "syncStatus", "syncConfirm", "syncCancel":
		return result(a.syncer.Handle(action, session, text(p, "code")))
	case "storage", "clearCache":
		return a.storage(user, action)
	case "downloads", "enqueueDownloads", "controlDownloads":
		return a.downloads(user, p)
	case "cast":
		return a.cast(p)
	case "sources":
		return result(a.visible(user))
	case "modules", "moduleIndex", "moduleRepositories", "addModuleRepository", "removeModuleRepository", "setModuleRepositoryEnabled", "exportModule", "prepareModule", "installModule", "uninstallModule", "enableModule", "disableModule", "restoreBundledModules", "sourceAccount", "sourceLogin", "sourceLogout", "sourceSessionSave", "sourceSessionClear", "sourceSessionStatus", "refreshCatalog", "moduleStore":
		if !user.Admin {
			return result(nil, denied)
		}
		return a.manage(action, p, user)
	case "proxyState", "saveProxy", "deleteProxy", "setDefaultProxy", "setSourceProxy", "testProxy":
		if !user.Admin {
			return result(nil, denied)
		}
		return a.proxyRequest(action, p, user)
	case "sourceVerificationProxyOpen":
		return result(a.openVerificationProxy(user, session))
	case "adultStatus", "adultSetup", "adultUnlock", "adultLock":
		return a.adultRequest(action, p, user)
	}
	return a.mediaRequest(user, p)
}

func readKey(p Params) string {
	id := text(p, "readId")
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text(p, "session") + "\x00" + id))
	return hex.EncodeToString(sum[:])
}

func (a *application) releaseAll(owner string) {
	a.players.Range(func(k, v any) bool {
		if v.(playback).owner == owner {
			a.players.Delete(k)
			a.eng.Release(owner, k.(string))
		}
		return true
	})
}

func (a *application) accounts(action string, p Params) string {
	data, err := a.db.Handle(action, p)
	if err != nil {
		return result(nil, err)
	}
	switch action {
	case "register", "login", "restoreSession":
		r := object(data)
		u := r["user"].(store.User)
		a.sessions.Store(text(r, "session"), u.ID)
		if u.Adult {
			a.eng.SetAdultUnlocked(true)
		}
		r["user"] = a.userView(u, u)
	case "logout":
		s := text(p, "session")
		if id, ok := a.sessions.Load(s); ok {
			a.endSession(id.(int64), s)
		}
	case "updateUser":
		id := int64(p["id"].(float64))
		a.sessions.Range(func(k, v any) bool {
			if v == id {
				s := k.(string)
				if p["disabled"] == true {
					a.endSession(id, s)
				} else {
					a.lockSession(id, s)
				}
			}
			return true
		})
	}
	return result(data, nil)
}

func (a *application) endSession(id int64, owner string) {
	a.lockSession(id, owner)
	a.sessions.Delete(owner)
}

func (a *application) lockSession(id int64, owner string) {
	a.closeVerificationProxy(owner, 0)
	a.syncer.Cancel(owner)
	a.releaseAll(owner)
	a.stopDevices(id, owner)
	for token, preview := range a.previews {
		if preview.owner == owner {
			delete(a.previews, token)
		}
	}
	active, _ := a.db.SetAdultAccess(owner, false)
	a.eng.SetAdultUnlocked(active)
	_ = a.eng.Sources().ClearWebSessions()
}

func (a *application) track(owner, source string, data Params) string {
	if token := text(data, "session"); token != "" {
		a.players.Store(token, playback{owner: owner, source: source})
	}
	return result(data, nil)
}

// statePath stores small local settings (adult PIN) next to the SQLite file.
func (a *application) statePath() string { return filepath.Join(a.dir, "preferences.json") }

func (a *application) userView(viewer, u store.User) store.User {
	visible := []string{}
	for _, id := range u.Sources {
		if id == "*" || a.sourceVisible(viewer, id) {
			visible = append(visible, id)
		}
	}
	u.Sources = visible
	return u
}

func (a *application) sourceVisible(u store.User, id string) bool {
	info, ok := a.eng.Source(id)
	return ok && (!info.Adult || a.channel == "personal" && u.Admin && u.Adult)
}

func (a *application) canUseSource(u store.User, id string) bool {
	return u.Can(id) && a.sourceVisible(u, id)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func join(parts ...string) string { return strings.Join(parts, "_") }
