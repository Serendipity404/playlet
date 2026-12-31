package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"playlet/netx"
	"playlet/source"
	"playlet/store"
)

type customSource struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
}

type preferences struct {
	AdultPIN string         `json:"adultPin,omitempty"`
	Custom   []customSource `json:"customSources,omitempty"`
}

func (a *application) loadPreferences() error {
	if a.channel == "family" {
		return nil
	}
	var prefs preferences
	data, err := os.ReadFile(a.statePath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if err := json.Unmarshal(data, &prefs); err != nil {
			return errors.New("本地设置损坏")
		}
	}
	a.adultPIN = prefs.AdultPIN
	a.custom = append([]customSource{}, prefs.Custom...)
	for _, src := range a.custom {
		if !strings.HasPrefix(src.ID, "mac-") {
			return errors.New("自定义站源标识无效")
		}
		if err := a.eng.RegisterMacCMS(src.ID, src.Name, src.Endpoint); err != nil {
			return err
		}
	}
	return nil
}

func (a *application) savePreferences(pin string, custom []customSource) error {
	data, err := json.MarshalIndent(preferences{AdultPIN: pin, Custom: custom}, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return errors.New("无法保存设置")
	}
	if err := os.Rename(tmp, a.statePath()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	a.adultPIN, a.custom = pin, custom
	return nil
}

func (a *application) customSources(action string, p Params) (any, error) {
	switch action {
	case "customSources":
		return a.custom, nil
	case "addSource":
		name, endpoint := strings.TrimSpace(text(p, "name")), strings.TrimSpace(text(p, "endpoint"))
		if endpoint == "" {
			endpoint = strings.TrimSpace(text(p, "url"))
		}
		if name == "" || endpoint == "" {
			return nil, errors.New("请输入站源名称和地址")
		}
		sum := sha256.Sum256([]byte(endpoint))
		id := "mac-" + hex.EncodeToString(sum[:8])
		for _, src := range a.custom {
			if src.ID == id || src.Endpoint == endpoint {
				return nil, errors.New("站源已存在")
			}
		}
		if _, ok := a.eng.Source(id); ok {
			return nil, errors.New("站源标识冲突")
		}
		if err := a.eng.ValidateMacCMS(context.Background(), id, endpoint); err != nil {
			return nil, err
		}
		if err := a.eng.RegisterMacCMS(id, name, endpoint); err != nil {
			return nil, err
		}
		src := customSource{ID: id, Name: name, Endpoint: endpoint}
		if err := a.savePreferences(a.adultPIN, append(a.custom, src)); err != nil {
			a.eng.RemoveMacCMS(id)
			return nil, err
		}
		return src, nil
	case "removeSource":
		id := text(p, "id")
		if id == "" {
			id = text(p, "source")
		}
		for i, src := range a.custom {
			if src.ID != id {
				continue
			}
			next := append(a.custom[:i:i], a.custom[i+1:]...)
			if err := a.savePreferences(a.adultPIN, next); err != nil {
				return nil, err
			}
			a.eng.RemoveMacCMS(id)
			return true, nil
		}
	}
	return nil, errors.New("自定义站源不存在")
}

func hashPIN(pin string) (string, error) {
	if len(pin) < 4 || len(pin) > 12 {
		return "", errors.New("PIN 需为 4 至 12 位数字")
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return "", errors.New("PIN 需为 4 至 12 位数字")
		}
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", errors.New("无法生成 PIN")
	}
	sum := argon2.IDKey([]byte(pin), salt, 2, 32*1024, 2, 32)
	return "v1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(sum), nil
}

func checkPIN(encoded, pin string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[1])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(salt) != 16 || len(want) != 32 {
		return false
	}
	got := argon2.IDKey([]byte(pin), salt, 2, 32*1024, 2, 32)
	return subtle.ConstantTimeCompare(got, want) == 1
}

func (a *application) adultStatus(unlocked bool) Params {
	return Params{"channel": a.channel, "family": a.channel == "family", "configured": a.adultPIN != "", "unlocked": unlocked}
}

func (a *application) adultRequest(action string, p Params, user store.User) string {
	if action == "adultStatus" {
		return result(a.adultStatus(user.Adult), nil)
	}
	if a.channel == "family" || !user.Admin {
		return result(nil, denied)
	}
	session := text(p, "session")
	switch action {
	case "adultSetup":
		if a.adultPIN != "" {
			return fail("已设置限制级 PIN，请直接解锁")
		}
		hash, err := hashPIN(text(p, "pin"))
		if err != nil {
			return result(nil, err)
		}
		if err := a.savePreferences(hash, a.custom); err != nil {
			return result(nil, err)
		}
		if p["confirm18"] != true {
			return result(a.adultStatus(false), nil)
		}
	case "adultUnlock":
		if a.adultPIN == "" {
			return fail("请先设置限制级 PIN")
		}
		if p["confirm18"] != true {
			return fail("请先确认已满 18 周岁")
		}
		if !checkPIN(a.adultPIN, text(p, "pin")) {
			return fail("PIN 错误")
		}
	case "adultLock":
		a.lockSession(user.ID, session)
		return result(a.adultStatus(false), nil)
	default:
		return result(nil, denied)
	}
	active, err := a.db.SetAdultAccess(session, true)
	if err != nil {
		return result(nil, err)
	}
	a.eng.SetAdultUnlocked(active)
	return result(a.adultStatus(active), nil)
}

func (a *application) visible(user store.User) (Params, error) {
	list := []any{}
	for _, row := range a.eng.SourceViews() {
		id, _ := row["id"].(string)
		if !a.canUseSource(user, id) {
			continue
		}
		row["offline"] = user.Download && row["offline"] == true
		row["available"] = true
		list = append(list, row)
	}
	return Params{"items": list}, nil
}

func (a *application) proxyState(user store.User) netx.State {
	view := a.net.State()
	if view.Profiles == nil {
		view.Profiles = []netx.View{}
	}
	for id := range view.Routes {
		if !a.sourceVisible(user, id) {
			delete(view.Routes, id)
		}
	}
	return view
}

func (a *application) proxyRequest(action string, p Params, user store.User) string {
	switch action {
	case "proxyState":
		return result(a.proxyState(user), nil)
	case "saveProxy":
		port, _ := p["port"].(float64)
		if port == 0 {
			port = numberValue(p["port"])
		}
		profile := netx.Profile{
			ID: text(p, "id"), Name: strings.TrimSpace(text(p, "name")),
			Protocol: strings.ToLower(strings.TrimSpace(text(p, "protocol"))),
			Host:     strings.TrimSpace(text(p, "host")), Port: int(port),
			Username: text(p, "username"),
		}
		if profile.Name == "" {
			profile.Name = profile.Host
		}
		var password *string
		if raw, ok := p["password"]; ok {
			v := text(Params{"v": raw}, "v")
			password = &v
		}
		view, err := a.net.Save(profile, password)
		return result(Params{"profile": view, "state": a.proxyState(user)}, err)
	case "deleteProxy":
		err := a.net.Delete(text(p, "id"))
		return result(a.proxyState(user), err)
	case "setDefaultProxy":
		err := a.net.SetDefault(text(p, "id"))
		return result(a.proxyState(user), err)
	case "setSourceProxy":
		if !a.sourceVisible(user, text(p, "source")) {
			return result(nil, denied)
		}
		err := a.net.SetRoute(text(p, "source"), text(p, "route"))
		return result(a.proxyState(user), err)
	case "testProxy":
		timeout := time.Duration(numberValue(p["timeoutMs"])) * time.Millisecond
		if timeout <= 0 || timeout > 30*time.Second {
			timeout = 10 * time.Second
		}
		result := a.net.TestProxy(context.Background(), text(p, "id"), text(p, "url"), timeout)
		return serviceResult(Params{"result": result}, nil)
	}
	return fail("不支持此操作")
}

func numberValue(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case string:
		var f float64
		_, _ = fmt.Sscan(n, &f)
		return f
	}
	return 0
}

// serviceResult exists because proxyRequest shadows the package helper name.
func serviceResult(data any, err error) string { return result(data, err) }

func moduleOrigin(repo string) string {
	switch repo {
	case source.OfficialRepoID, source.OfficialAdultRepoID:
		return "official"
	case "zip", "bundled":
		return repo
	default:
		return "custom"
	}
}

func moduleInfo(v source.InstalledView) Params {
	origin := moduleOrigin(v.Origin)
	m := Params{
		"id": v.ID, "name": v.Name, "version": v.Version, "description": v.Description,
		"adult": v.Adult, "installed": true, "installedVersion": v.Version, "disabled": !v.Enabled, "enabled": v.Enabled, "continuousFeed": v.ContinuousFeed,
		"capabilities": v.Capabilities, "origin": origin, "repositoryName": v.RepositoryName,
		"repositoryId": v.Origin, "updateAvailable": v.UpdateAvailable,
	}
	if v.LoadError != "" {
		m["error"] = v.LoadError
	}
	return m
}

func (a *application) modulesList(user store.User) []any {
	list := []any{}
	for _, v := range a.eng.Sources().InstalledList() {
		if v.Adult && !user.Adult {
			continue
		}
		list = append(list, moduleInfo(v))
	}
	return list
}

func (a *application) catalogPayload(ctx context.Context, user store.User, force bool) Params {
	view := a.eng.Sources().Catalog(ctx, force)
	list := []any{}
	seen := map[string]bool{}
	for _, ev := range view.Entries {
		if ev.Adult && !user.Adult {
			continue
		}
		origin := moduleOrigin(ev.RepositoryID)
		seen[ev.ID] = true
		row := Params{
			"id": ev.ID, "name": ev.Name, "version": ev.Version, "description": ev.Description,
			"adult": ev.Adult, "repo": ev.RepositoryID, "repositoryId": ev.RepositoryID,
			"repositoryName": ev.RepositoryName, "origin": origin, "path": ev.Path,
			"sha256": ev.SHA256, "manifestSha256": ev.ManifestSHA256, "changelog": ev.Changelog, "updatedAt": ev.UpdatedAt,
			"minAppVersion": ev.MinAppVersion, "apiVersion": ev.APIVersion,
			"continuousFeed": ev.ContinuousFeed, "capabilities": ev.Capabilities,
			"hosts": ev.Hosts, "installed": ev.Installed, "installedVersion": ev.InstalledVersion,
			"updateAvailable": ev.UpdateAvailable, "disabled": ev.Disabled,
		}
		list = append(list, row)
	}
	for _, v := range a.eng.Sources().InstalledList() {
		if !seen[v.ID] && (!v.Adult || user.Adult) {
			list = append(list, moduleInfo(v))
		}
	}
	repos := []any{}
	for _, r := range view.Repositories {
		if r.ID == source.OfficialAdultRepoID && !user.Adult {
			continue
		}
		repos = append(repos, Params{
			"id": r.ID, "name": r.Name, "url": r.URL, "enabled": r.Enabled,
			"official": r.Official, "installedCount": r.InstalledCount,
		})
	}
	out := Params{"items": list, "repositories": repos}
	if len(view.Warnings) > 0 && (user.Adult || !a.eng.AdultUnlocked()) {
		out["warnings"] = view.Warnings
	}
	return out
}

func (a *application) repositoryList(user store.User) []any {
	list := []any{}
	for _, r := range a.eng.Sources().Repositories() {
		if r.ID == source.OfficialAdultRepoID && !user.Adult {
			continue
		}
		list = append(list, Params{
			"id": r.ID, "name": r.Name, "url": r.URL, "enabled": r.Enabled,
			"official": r.Official, "installedCount": r.InstalledCount,
		})
	}
	return list
}

func (a *application) manage(action string, p Params, user store.User) string {
	ctx := context.Background()
	src := text(p, "source")
	if action == "sourceSessionSave" || action == "sourceSessionClear" || action == "sourceSessionStatus" {
		return a.sourceSession(action, p, user)
	}
	if action == "modules" {
		return result(Params{"items": a.modulesList(user)}, nil)
	}
	if action == "moduleIndex" || action == "moduleStore" || action == "refreshCatalog" {
		force := p["refresh"] == true || action == "refreshCatalog"
		if repo := text(p, "repositoryId"); action == "refreshCatalog" && repo != "" {
			if repo == source.OfficialAdultRepoID && !user.Adult {
				return result(nil, denied)
			}
			if err := a.eng.Sources().RefreshCatalog(ctx, repo); err != nil {
				return result(nil, err)
			}
			force = false
		}
		return result(a.catalogPayload(ctx, user, force), nil)
	}
	if action == "moduleRepositories" {
		return result(Params{"items": a.repositoryList(user)}, nil)
	}
	if action == "sourceAccount" {
		if src == "" {
			return result(Params{"items": []any{}}, nil)
		}
		if !a.canUseSource(user, src) {
			return fail("站源不可用或已停用")
		}
		account, err := a.eng.Account(ctx, src)
		return result(account, err)
	}
	if action == "sourceLogin" {
		if a.channel == "family" {
			return fail("家庭版不支持站源账号登录")
		}
		if !a.canUseSource(user, src) {
			return fail("站源不可用或已停用")
		}
		params := Params{}
		if form, ok := p["form"].(map[string]any); ok {
			for k, v := range form {
				params[k] = v
			}
		}
		if len(params) == 0 {
			for k, v := range p {
				if k != "action" && k != "source" && k != "session" && k != "root" {
					params[k] = v
				}
			}
		}
		account, err := a.eng.Login(ctx, src, params)
		return result(account, err)
	}
	if action == "sourceLogout" {
		if !a.canUseSource(user, src) {
			return fail("站源不可用或已停用")
		}
		account, err := a.eng.Logout(ctx, src)
		return result(account, err)
	}
	switch action {
	case "enableModule", "disableModule", "uninstallModule", "exportModule":
		if action == "exportModule" && a.channel == "family" {
			return result(nil, denied)
		}
		if _, ok := a.installedModule(src, user); !ok {
			return result(nil, denied)
		}
	case "removeModuleRepository", "setModuleRepositoryEnabled":
		if a.channel == "family" || src == source.OfficialAdultRepoID && !user.Adult {
			return result(nil, denied)
		}
	}
	a.changes.Lock()
	defer a.changes.Unlock()
	switch action {
	case "addModuleRepository":
		if a.channel == "family" {
			return fail("家庭版不支持自定义站源仓库")
		}
		repo, err := a.eng.Sources().AddRepository(ctx, strings.TrimSpace(text(p, "name")), strings.TrimSpace(text(p, "url")))
		if err != nil {
			return result(nil, err)
		}
		return result(Params{"items": a.repositoryList(user), "repository": Params{"id": repo.ID, "name": repo.Name, "url": repo.URL, "enabled": repo.Enabled, "official": repo.Official}}, nil)
	case "removeModuleRepository":
		if err := a.eng.Sources().RemoveRepository(src); err != nil {
			return result(nil, err)
		}
		return result(Params{"items": a.repositoryList(user)}, nil)
	case "setModuleRepositoryEnabled":
		enabled, _ := p["enabled"].(bool)
		if err := a.eng.Sources().SetRepositoryEnabled(src, enabled); err != nil {
			return result(nil, err)
		}
		return result(Params{"items": a.repositoryList(user)}, nil)
	case "prepareModule":
		return result(a.prepareModule(ctx, p, user))
	case "installModule":
		token := text(p, "token")
		preview, ok := a.previews[token]
		now := time.Now()
		if !ok || preview.owner != text(p, "session") || now.After(preview.expires) {
			return fail("请重新预览此安装包")
		}
		delete(a.previews, token)
		if preview.adult && !user.Adult {
			return result(nil, denied)
		}
		if preview.kind == "zip" {
			if a.channel == "family" {
				return result(nil, denied)
			}
			view, err := a.eng.Sources().InstallZip(ctx, preview.data)
			if err != nil {
				return result(nil, err)
			}
			return result(Params{"source": view.ID, "modules": a.modulesList(user), "sources": a.visibleStoreSources(user)}, nil)
		}
		view, err := a.eng.Sources().InstallConfirmed(ctx, preview.repo, preview.id, preview.catalog)
		if err != nil {
			return result(nil, err)
		}
		return result(Params{"source": view.ID, "modules": a.modulesList(user), "sources": a.visibleStoreSources(user)}, nil)
	case "restoreBundledModules":
		if err := a.eng.Sources().RestoreBundled(); err != nil {
			return result(nil, err)
		}
		return result(Params{"modules": a.modulesList(user), "sources": a.visibleStoreSources(user)}, nil)
	case "uninstallModule":
		if err := a.eng.Sources().Uninstall(src); err != nil {
			return result(nil, err)
		}
		return result(true, nil)
	case "exportModule":
		data, filename, err := a.eng.Sources().ExportZip(src)
		if err != nil {
			return result(nil, err)
		}
		info, _ := a.installedModule(src, user)
		return result(Params{"source": src, "name": info.Name, "version": info.Version, "filename": filename, "zip": base64.StdEncoding.EncodeToString(data)}, nil)
	case "enableModule", "disableModule":
		enabled := action == "enableModule"
		if repoID := text(p, "repositoryId"); enabled && repoID != "" {
			if repoID == source.OfficialAdultRepoID && !user.Adult {
				return result(nil, denied)
			}
			current, ok := a.installedModule(src, user)
			if !ok || current.Version != text(p, "version") || current.Adult != (p["adult"] == true) ||
				(current.Origin != repoID && !(current.Origin == "bundled" && repoID == source.OfficialRepoID)) {
				return fail("已安装站源已变化，请重新预览")
			}
			if !slices.ContainsFunc(a.eng.Sources().Repositories(), func(repo source.RepositoryView) bool {
				return repo.ID == repoID && repo.Enabled
			}) {
				return fail("站源仓库已停用或移除")
			}
		}
		if err := a.eng.Sources().SetEnabled(src, enabled); err != nil {
			return result(nil, err)
		}
		return result(Params{"source": src, "enabled": enabled, "modules": a.modulesList(user), "sources": a.visibleStoreSources(user)}, nil)
	}
	return result(nil, denied)
}

func (a *application) installedModule(id string, user store.User) (source.InstalledView, bool) {
	for _, v := range a.eng.Sources().InstalledList() {
		if v.ID == id && (!v.Adult || user.Adult) {
			return v, true
		}
	}
	return source.InstalledView{}, false
}

func (a *application) visibleStoreSources(user store.User) []any {
	view, _ := a.visible(user)
	return items(view)
}

func (a *application) prepareModule(ctx context.Context, p Params, user store.User) (Params, error) {
	now := time.Now()
	for k, v := range a.previews {
		if now.After(v.expires) {
			delete(a.previews, k)
		}
	}
	if raw := text(p, "zip"); raw != "" {
		if a.channel == "family" {
			return nil, errors.New("家庭版不支持导入 ZIP")
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(data) == 0 || len(data) > source.MaxZipBytes {
			return nil, errors.New("请选择不超过 4 MiB 的 ZIP")
		}
		info, err := inspectZip(data)
		if err != nil {
			return nil, err
		}
		if info["adult"] == true && !user.Adult {
			return nil, denied
		}
		if prev, ok := a.installedModule(text(info, "id"), user); ok {
			info["previous"] = prev.Version
		}
		token, err := a.pinPreview(pinnedPreview{owner: text(p, "session"), kind: "zip", data: data, adult: info["adult"] == true, expires: now.Add(15 * time.Minute)})
		if err != nil {
			return nil, err
		}
		info["token"] = token
		return info, nil
	}
	id := text(p, "source")
	if id == "" {
		return nil, errors.New("缺少站源标识")
	}
	repoID := text(p, "repo")
	if repoID == "" {
		repoID = text(p, "repositoryId")
	}
	if repoID == "" {
		// Pick the catalog that lists this module.
		for _, row := range a.catalogPayload(ctx, user, false)["items"].([]any) {
			m := object(row)
			if text(m, "id") == id {
				repoID = text(m, "repositoryId")
				break
			}
		}
	}
	if repoID == "" {
		return nil, errors.New("站源不存在")
	}
	if repoID == source.OfficialAdultRepoID && !user.Adult {
		return nil, errors.New("请先解锁限制级站源")
	}
	info, err := a.eng.Sources().Preview(ctx, repoID, id)
	if err != nil {
		return nil, err
	}
	if info.Manifest.Adult && !user.Adult {
		return nil, denied
	}
	token, err := a.pinPreview(pinnedPreview{owner: text(p, "session"), kind: "catalog", repo: repoID, id: id, adult: info.Manifest.Adult || repoID == source.OfficialAdultRepoID, catalog: info, expires: now.Add(15 * time.Minute)})
	if err != nil {
		return nil, err
	}
	view := Params{
		"id": info.Manifest.ID, "name": info.Manifest.Name, "version": info.Manifest.Version,
		"description": info.Manifest.Description, "adult": info.Manifest.Adult,
		"continuousFeed": info.Manifest.ContinuousFeed, "capabilities": info.Manifest.Capabilities,
		"hosts": info.Manifest.Hosts, "sha256": info.SHA256, "manifestSha256": info.ManifestDigest, "origin": moduleOrigin(info.Origin), "repositoryName": info.RepositoryName,
		"repositoryId": repoID, "changelog": info.Changelog, "token": token,
	}
	if prev, ok := a.installedModule(id, user); ok {
		view["previous"] = prev.Version
	}
	return view, nil
}

func (a *application) pinPreview(p pinnedPreview) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", errors.New("无法创建安装令牌")
	}
	token := hex.EncodeToString(buf)
	a.previews[token] = p
	return token, nil
}

func inspectZip(data []byte) (Params, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("ZIP 安装包无效")
	}
	var manifestBytes, script []byte
	for _, f := range reader.File {
		if f.FileInfo().IsDir() || strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, errors.New("ZIP 安装包无效")
		}
		body, rerr := io.ReadAll(io.LimitReader(rc, 4<<20))
		_ = rc.Close()
		if rerr != nil {
			return nil, errors.New("ZIP 安装包无效")
		}
		switch f.Name {
		case "manifest.json":
			manifestBytes = body
		case "main.js":
			script = body
		}
	}
	if len(manifestBytes) == 0 || len(script) == 0 {
		return nil, errors.New("ZIP 缺少 manifest.json 或 main.js")
	}
	manifest, err := source.ParseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(script)
	return Params{
		"id": manifest.ID, "name": manifest.Name, "version": manifest.Version,
		"description": manifest.Description, "adult": manifest.Adult,
		"continuousFeed": manifest.ContinuousFeed, "capabilities": manifest.Capabilities,
		"hosts": manifest.Hosts, "sha256": hex.EncodeToString(sum[:]), "origin": "zip",
	}, nil
}
