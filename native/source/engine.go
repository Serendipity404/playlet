package source

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	srcapi "playlet/contract/source"
	"playlet/netx"
)

const (
	catalogTimeout = 15 * time.Second
	fileTimeout    = 20 * time.Second
)

// Repository is one source catalog location.
type Repository struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Enabled  bool   `json:"enabled"`
	Official bool   `json:"official,omitempty"`
}

// RepositoryView adds derived counts for clients.
type RepositoryView struct {
	Repository
	InstalledCount int `json:"installedCount"`
}

// CatalogEntryView is a catalog entry plus local installation state.
type CatalogEntryView struct {
	Entry
	RepositoryID     string `json:"repositoryId"`
	RepositoryName   string `json:"repositoryName"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable,omitempty"`
	Disabled         bool   `json:"disabled,omitempty"`
}

type CatalogView struct {
	Repositories []RepositoryView   `json:"repositories"`
	Entries      []CatalogEntryView `json:"entries"`
	Warnings     []string           `json:"warnings,omitempty"`
}

type originMeta struct {
	Proof          json.RawMessage `json:"proof,omitempty"`
	Repository     string          `json:"repository,omitempty"`
	RepositoryName string          `json:"repositoryName,omitempty"`
	Version        string          `json:"version"`
	SHA256         string          `json:"sha256,omitempty"`
	InstalledAt    string          `json:"installedAt"`
}

// Installed is a locally installed source module.
type Installed struct {
	Manifest       srcapi.Manifest
	Origin         string
	RepositoryName string
	Version        string
	SHA256         string
	InstalledAt    string
	Enabled        bool
	LoadError      string
	dir            string
	runtime        *Runtime
}

// SourceInfo is the client-facing description of an active source.
type SourceInfo struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	Description    string   `json:"description,omitempty"`
	Adult          bool     `json:"adult,omitempty"`
	ContinuousFeed bool     `json:"continuousFeed,omitempty"`
	Rankings       bool     `json:"rankings,omitempty"`
	Capabilities   []string `json:"capabilities,omitempty"`
	Origin         string   `json:"origin,omitempty"`
	RepositoryName string   `json:"repositoryName,omitempty"`
}

// InstalledView is a client-facing installed module description.
type InstalledView struct {
	SourceInfo
	Enabled         bool   `json:"enabled"`
	UpdateAvailable bool   `json:"updateAvailable,omitempty"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	LoadError       string `json:"loadError,omitempty"`
}

// PreviewInfo is returned before installing a module.
type PreviewInfo struct {
	Manifest       srcapi.Manifest `json:"manifest"`
	SHA256         string          `json:"sha256"`
	Origin         string          `json:"origin"`
	RepositoryName string          `json:"repositoryName,omitempty"`
	Changelog      string          `json:"changelog,omitempty"`
	ManifestDigest string          `json:"-"`
}

// Engine owns all source modules, repositories and the hot-update catalog.
type Engine struct {
	mu             sync.Mutex
	sessionMu      sync.RWMutex
	dir            string
	net            *netx.Manager
	family         bool
	appVersion     string
	repos          []Repository
	installed      map[string]*Installed
	disabled       map[string]bool
	removedBundled map[string]bool
	catalog        map[string]Catalog
	warnings       []string
	sessions       map[string]WebSession
	officialKey    ed25519.PublicKey
	adultUnlocked  atomic.Bool
}

// Open loads installed modules and repository configuration from dir.
// family=true is the distribution channel that never loads adult sources.
func Open(dir string, network *netx.Manager, family bool, appVersion string) (*Engine, error) {
	return OpenWithKey(dir, network, family, appVersion, OfficialPublicKey())
}

// OpenWithKey is Open with an explicit official catalog signing key.
func OpenWithKey(dir string, network *netx.Manager, family bool, appVersion string, officialKey ed25519.PublicKey) (*Engine, error) {
	if len(officialKey) != ed25519.PublicKeySize {
		return nil, errors.New("官方站源公钥无效")
	}
	if dir == "" {
		return nil, errors.New("运行目录无效")
	}
	e := &Engine{
		dir: dir, net: network, family: family, appVersion: appVersion,
		installed: map[string]*Installed{}, disabled: map[string]bool{}, removedBundled: map[string]bool{}, catalog: map[string]Catalog{},
		sessions:    map[string]WebSession{},
		officialKey: officialKey,
	}
	if err := os.MkdirAll(filepath.Join(dir, "modules"), 0o700); err != nil {
		return nil, errors.New("无法创建站源目录")
	}
	if err := os.MkdirAll(filepath.Join(dir, "cache"), 0o700); err != nil {
		return nil, errors.New("无法创建站源缓存")
	}
	if err := e.loadRepositories(); err != nil {
		return nil, err
	}
	e.loadDisabled()
	e.recoverModules()
	e.loadSessions()
	e.installBundledLocked()
	e.loadInstalled()
	return e, nil
}

func (e *Engine) loadRepositories() error {
	public := Repository{ID: OfficialRepoID, Name: "Playlet 官方站源", URL: OfficialRepoURL, Enabled: true, Official: true}
	e.repos = []Repository{public}
	if !e.family {
		e.repos = append(e.repos, Repository{ID: OfficialAdultRepoID, Name: "Playlet 限制级站源", URL: OfficialAdultRepoURL, Enabled: true, Official: true})
	}
	data, err := os.ReadFile(filepath.Join(e.dir, "repositories.json"))
	if errors.Is(err, os.ErrNotExist) {
		return e.saveRepositoriesLocked()
	}
	if err != nil {
		return errors.New("无法读取站源仓库配置")
	}
	var stored []Repository
	if json.Unmarshal(data, &stored) != nil {
		return errors.New("站源仓库配置损坏")
	}
	custom := make([]Repository, 0, len(stored))
	for _, r := range stored {
		if r.ID == OfficialRepoID || r.ID == OfficialAdultRepoID || r.Official {
			for i := range e.repos {
				if e.repos[i].ID == r.ID {
					e.repos[i].Enabled = r.Enabled
					if strings.TrimSpace(r.Name) != "" {
						e.repos[i].Name = r.Name
					}
				}
			}
			continue
		}
		if e.family {
			continue
		}
		if _, err := ValidateRepoURL(r.URL); err != nil || r.ID != repoIDForURL(r.URL) {
			e.warnings = append(e.warnings, "忽略无效的站源仓库配置")
			continue
		}
		custom = append(custom, r)
	}
	e.repos = append(e.repos, custom...)
	return nil
}

func (e *Engine) saveRepositoriesLocked() error {
	data, err := json.MarshalIndent(e.repos, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(e.dir, "repositories.json"), data, 0o600)
}

func (e *Engine) loadDisabled() {
	data, err := os.ReadFile(filepath.Join(e.dir, "state.json"))
	if err != nil {
		return
	}
	var state struct {
		Disabled       []string `json:"disabled"`
		RemovedBundled []string `json:"removedBundled"`
	}
	if json.Unmarshal(data, &state) != nil {
		e.warnings = append(e.warnings, "站源启停状态损坏，已恢复默认")
		return
	}
	for _, id := range state.Disabled {
		e.disabled[id] = true
	}
	for _, id := range state.RemovedBundled {
		e.removedBundled[id] = true
	}
}

func (e *Engine) saveDisabledLocked() error {
	disabled, removed := e.stateIDs()
	data, err := json.MarshalIndent(map[string]any{"disabled": disabled, "removedBundled": removed}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(e.dir, "state.json"), data, 0o600)
}

func (e *Engine) loadInstalled() {
	modulesDir := filepath.Join(e.dir, "modules")
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if !ent.IsDir() || !ValidID(ent.Name()) {
			continue
		}
		dir := filepath.Join(modulesDir, ent.Name())
		m, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			e.warnings = append(e.warnings, fmt.Sprintf("站源 %s 缺少清单", ent.Name()))
			continue
		}
		manifest, err := ParseManifest(m)
		if err != nil || manifest.ID != ent.Name() {
			e.warnings = append(e.warnings, fmt.Sprintf("站源 %s 清单无效", ent.Name()))
			continue
		}
		if !e.adultAllowed() && manifest.Adult {
			continue
		}
		script, err := os.ReadFile(filepath.Join(dir, "main.js"))
		if err != nil {
			e.warnings = append(e.warnings, fmt.Sprintf("站源 %s 缺少脚本", ent.Name()))
			continue
		}
		origin := originMeta{}
		if raw, err := os.ReadFile(filepath.Join(dir, ".origin.json")); err == nil {
			_ = json.Unmarshal(raw, &origin)
		}
		if !e.validateInstalled(manifest, m, script, origin) {
			e.warnings = append(e.warnings, "站源来源或文件校验失败，已拒绝加载")
			continue
		}
		inst := &Installed{
			Manifest: manifest, Origin: origin.Repository, RepositoryName: origin.RepositoryName,
			Version: manifest.Version, SHA256: origin.SHA256, InstalledAt: origin.InstalledAt,
			Enabled: !e.disabled[manifest.ID], dir: dir,
		}
		if inst.Origin == "" {
			inst.Origin = "zip"
		}
		if inst.Enabled {
			rt, rerr := NewRuntime(manifest, string(script), e.net, 0)
			if rerr != nil {
				inst.LoadError = rerr.Error()
				inst.Enabled = false
				e.warnings = append(e.warnings, fmt.Sprintf("站源 %s 加载失败: %v", manifest.ID, rerr))
			} else {
				e.setRuntimeSession(rt, manifest.ID)
				rt.SetStatePath(filepath.Join(dir, "state.json"))
				inst.runtime = rt
			}
		}
		e.installed[manifest.ID] = inst
	}
}

func writeFileAtomic(target string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return errors.New("无法写入文件")
	}
	_ = os.Chmod(name, mode)
	if err := os.Rename(name, target); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// Family reports whether adult sources are disabled in this build.
func (e *Engine) Family() bool { return e.family }

// AdultUnlocked reports whether the personal build has unlocked adult sources
// for this session.
func (e *Engine) AdultUnlocked() bool { return e.adultAllowed() }

// SetAdultUnlocked locks or unlocks adult sources. Family builds never unlock.
// Existing runtimes are reloaded so locked modules cannot keep serving.
func (e *Engine) SetAdultUnlocked(unlocked bool) {
	if e.family {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.adultUnlocked.Swap(unlocked) == unlocked {
		return
	}
	if !unlocked {
		delete(e.catalog, OfficialAdultRepoID)
	}
	for _, inst := range e.installed {
		if inst.runtime != nil {
			inst.runtime.Close()
		}
	}
	e.installed = map[string]*Installed{}
	e.warnings = nil
	e.loadInstalled()
}

func (e *Engine) adultAllowed() bool { return !e.family && e.adultUnlocked.Load() }

// SourceList returns active (enabled) sources.
func (e *Engine) SourceList() []SourceInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sourceListLocked()
}

func (e *Engine) sourceListLocked() []SourceInfo {
	out := make([]SourceInfo, 0, len(e.installed))
	for _, inst := range e.installed {
		if !inst.Enabled || inst.runtime == nil {
			continue
		}
		out = append(out, SourceInfo{
			ID: inst.Manifest.ID, Name: inst.Manifest.Name, Version: inst.Manifest.Version,
			Description: inst.Manifest.Description, Adult: inst.Manifest.Adult,
			ContinuousFeed: inst.Manifest.ContinuousFeed, Capabilities: inst.Manifest.Capabilities,
			Rankings: inst.runtime.rankings, Origin: inst.Origin, RepositoryName: inst.RepositoryName,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// InstalledList returns metadata for all installed modules, including disabled.
func (e *Engine) InstalledList() []InstalledView {
	e.mu.Lock()
	defer e.mu.Unlock()
	latest := map[string]string{}
	for _, repo := range e.repos {
		if !repo.Enabled {
			continue
		}
		if c, ok := e.catalog[repo.ID]; ok {
			for _, entry := range c.Entries {
				if !e.adultAllowed() && entry.Adult {
					continue
				}
				if cur, ok := latest[entry.ID]; !ok || CompareVersions(entry.Version, cur) > 0 {
					latest[entry.ID] = entry.Version
				}
			}
		}
	}
	out := make([]InstalledView, 0, len(e.installed))
	for _, inst := range e.installed {
		v := InstalledView{
			SourceInfo: SourceInfo{
				ID: inst.Manifest.ID, Name: inst.Manifest.Name, Version: inst.Manifest.Version,
				Description: inst.Manifest.Description, Adult: inst.Manifest.Adult,
				ContinuousFeed: inst.Manifest.ContinuousFeed, Capabilities: inst.Manifest.Capabilities,
				Origin: inst.Origin, RepositoryName: inst.RepositoryName,
			},
			Enabled: inst.Enabled, LoadError: inst.LoadError,
		}
		if lv, ok := latest[inst.Manifest.ID]; ok && CompareVersions(lv, inst.Manifest.Version) > 0 {
			v.UpdateAvailable, v.LatestVersion = true, lv
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Warnings returns non-fatal load/catalog warnings.
func (e *Engine) Warnings() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.warnings...)
}

func (e *Engine) repoByIDLocked(id string) (Repository, int, bool) {
	for i, r := range e.repos {
		if r.ID == id {
			return r, i, true
		}
	}
	return Repository{}, -1, false
}

// Repositories returns configured repositories with install counts.
func (e *Engine) Repositories() []RepositoryView {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.repositoriesLocked()
}

func (e *Engine) repositoriesLocked() []RepositoryView {
	counts := map[string]int{}
	for _, inst := range e.installed {
		if inst.Origin != "" && inst.Origin != "zip" {
			counts[inst.Origin]++
		}
	}
	out := make([]RepositoryView, 0, len(e.repos))
	for _, r := range e.repos {
		if r.ID == OfficialAdultRepoID && !e.adultAllowed() {
			continue
		}
		out = append(out, RepositoryView{Repository: r, InstalledCount: counts[r.ID]})
	}
	return out
}

func repoIDForURL(rawURL string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawURL)))
	return "repo-" + hex.EncodeToString(sum[:8])
}

func catalogClient(e *Engine, repo Repository) (*http.Client, error) {
	u, err := ValidateRepoURL(repo.URL)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(u.Hostname())
	return e.net.Client("catalog", netx.WithAllowedHost(func(h string) bool {
		return strings.EqualFold(strings.TrimSuffix(h, "."), host)
	})), nil
}

func (e *Engine) fetchCatalog(ctx context.Context, repo Repository) (Catalog, error) {
	client, err := catalogClient(e, repo)
	if err != nil {
		return Catalog{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repo.URL, nil)
	if err != nil {
		return Catalog{}, errors.New("站源仓库地址无效")
	}
	req.Header.Set("User-Agent", "Playlet/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Catalog{}, errors.New("无法连接站源仓库")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Catalog{}, fmt.Errorf("站源仓库返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxCatalogBytes+1))
	if err != nil {
		return Catalog{}, errors.New("读取站源索引失败")
	}
	if len(data) > MaxCatalogBytes {
		return Catalog{}, errors.New("站源索引过大")
	}
	return e.verifyDocument(repo, data)
}

func resolveRepoFile(indexURL, rel string) (string, error) {
	u, err := url.Parse(indexURL)
	if err != nil || u.Host == "" {
		return "", errors.New("站源仓库地址无效")
	}
	base := *u
	dir := path.Dir(base.Path)
	if dir == "." {
		dir = "/"
	}
	base.Path = strings.TrimSuffix(dir, "/") + "/"
	base.RawQuery = ""
	base.Fragment = ""
	ref, err := url.Parse(rel)
	if err != nil {
		return "", errors.New("站源文件路径无效")
	}
	return base.ResolveReference(ref).String(), nil
}

func fetchLimited(ctx context.Context, client *http.Client, rawURL string, limit int, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("站源文件地址无效")
	}
	req.Header.Set("User-Agent", "Playlet/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("下载站源文件失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("站源文件返回 HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, errors.New("读取站源文件失败")
	}
	if len(data) > limit {
		return nil, errors.New("站源文件过大")
	}
	return data, nil
}

func (e *Engine) catalogFor(ctx context.Context, repo Repository, force bool) (Catalog, error) {
	if repo.ID == OfficialAdultRepoID && !e.adultAllowed() {
		return Catalog{}, errors.New("限制级站源未解锁")
	}
	e.mu.Lock()
	if c, ok := e.catalog[repo.ID]; ok && !force {
		e.mu.Unlock()
		return c, nil
	}
	e.mu.Unlock()
	cachePath := filepath.Join(e.dir, "cache", "index-"+repo.ID+".json")
	if !force {
		if data, err := os.ReadFile(cachePath); err == nil {
			if c, perr := e.verifyDocument(repo, data); perr == nil {
				e.mu.Lock()
				e.catalog[repo.ID] = c
				e.mu.Unlock()
				return c, nil
			}
		}
	}
	c, err := e.fetchCatalog(ctx, repo)
	if err != nil {
		return Catalog{}, err
	}
	if err := writeFileAtomic(cachePath, c.Document, 0o600); err != nil {
		return Catalog{}, fmt.Errorf("无法缓存站源目录: %w", err)
	}
	e.mu.Lock()
	e.catalog[repo.ID] = c
	e.mu.Unlock()
	return c, nil
}

// Catalog returns merged repositories and entries. force refreshes from network.
func (e *Engine) Catalog(ctx context.Context, force bool) CatalogView {
	e.mu.Lock()
	repos := append([]Repository(nil), e.repos...)
	e.mu.Unlock()
	view := CatalogView{Repositories: e.Repositories()}
	seen := map[string]bool{}
	for _, repo := range repos {
		if !repo.Enabled || repo.ID == OfficialAdultRepoID && !e.adultAllowed() {
			continue
		}
		c, err := e.catalogFor(ctx, repo, force)
		if err != nil {
			view.Warnings = append(view.Warnings, fmt.Sprintf("%s: %v", repo.Name, err))
			continue
		}
		e.mu.Lock()
		for _, entry := range c.Entries {
			if !e.adultAllowed() && entry.Adult {
				continue
			}
			if seen[entry.ID] {
				view.Warnings = append(view.Warnings, fmt.Sprintf("站源 %s 重复，已使用先出现的仓库版本", entry.ID))
				continue
			}
			seen[entry.ID] = true
			ev := CatalogEntryView{
				Entry: entry, RepositoryID: repo.ID, RepositoryName: repo.Name,
			}
			if inst, ok := e.installed[entry.ID]; ok {
				ev.Installed = true
				ev.InstalledVersion = inst.Manifest.Version
				ev.Disabled = !inst.Enabled
				ev.UpdateAvailable = CompareVersions(entry.Version, inst.Manifest.Version) > 0
			}
			view.Entries = append(view.Entries, ev)
		}
		e.mu.Unlock()
	}
	e.mu.Lock()
	view.Warnings = append(view.Warnings, e.warnings...)
	e.mu.Unlock()
	e.mu.Lock()
	for _, inst := range e.installed {
		// Surface installed modules that are no longer in any enabled catalog.
		found := false
		for _, ev := range view.Entries {
			if ev.ID == inst.Manifest.ID {
				found = true
				break
			}
		}
		if !found && inst.Origin != "zip" {
			ev := CatalogEntryView{
				Entry: Entry{
					ID: inst.Manifest.ID, Name: inst.Manifest.Name, Version: inst.Manifest.Version,
					APIVersion: inst.Manifest.APIVersion, MinAppVersion: inst.Manifest.MinAppVersion,
					Adult: inst.Manifest.Adult, ContinuousFeed: inst.Manifest.ContinuousFeed,
					Description: inst.Manifest.Description, Hosts: inst.Manifest.Hosts,
					Capabilities: inst.Manifest.Capabilities, SHA256: inst.SHA256, Path: "sources/" + inst.Manifest.ID,
				},
				RepositoryID: inst.Origin, RepositoryName: inst.RepositoryName,
				Installed: true, InstalledVersion: inst.Manifest.Version, Disabled: !inst.Enabled,
			}
			view.Entries = append(view.Entries, ev)
		}
	}
	e.mu.Unlock()
	sort.SliceStable(view.Entries, func(i, j int) bool {
		if view.Entries[i].Adult != view.Entries[j].Adult {
			return !view.Entries[i].Adult
		}
		return view.Entries[i].Name < view.Entries[j].Name
	})
	return view
}

// RefreshCatalog forces a refresh for every enabled repository (or one).
func (e *Engine) RefreshCatalog(ctx context.Context, repoID string) error {
	e.mu.Lock()
	repos := append([]Repository(nil), e.repos...)
	e.mu.Unlock()
	var firstErr error
	found := false
	for _, repo := range repos {
		if repoID != "" && repo.ID != repoID {
			continue
		}
		if repo.ID == OfficialAdultRepoID && !e.adultAllowed() {
			if repoID == repo.ID {
				return errors.New("限制级站源未解锁")
			}
			continue
		}
		found = true
		if repo.ID != repoID && !repo.Enabled {
			continue
		}
		if _, err := e.catalogFor(ctx, repo, true); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if repoID != "" && !found {
		return errors.New("站源仓库不存在")
	}
	return firstErr
}

type downloadedModule struct {
	proof          json.RawMessage
	manifestBytes  []byte
	manifest       srcapi.Manifest
	script         []byte
	sha256         string
	origin         string
	repositoryName string
	changelog      string
}

func (e *Engine) downloadModule(ctx context.Context, repo Repository, entry Entry) (downloadedModule, error) {
	if !e.adultAllowed() && entry.Adult {
		return downloadedModule{}, errors.New("当前版本不提供该站源")
	}
	if entry.MinAppVersion != "" && e.appVersion != "" && CompareVersions(e.appVersion, entry.MinAppVersion) < 0 {
		return downloadedModule{}, fmt.Errorf("需要 Playlet %s 或更高版本", entry.MinAppVersion)
	}
	client, err := catalogClient(e, repo)
	if err != nil {
		return downloadedModule{}, err
	}
	baseEntryPath := entry.Path
	if baseEntryPath == "" {
		baseEntryPath = "sources/" + entry.ID
	}
	manifestURL, err := resolveRepoFile(repo.URL, baseEntryPath+"/manifest.json")
	if err != nil {
		return downloadedModule{}, err
	}
	scriptURL, err := resolveRepoFile(repo.URL, baseEntryPath+"/main.js")
	if err != nil {
		return downloadedModule{}, err
	}
	manifestBytes, err := fetchLimited(ctx, client, manifestURL, 64<<10, fileTimeout)
	if err != nil {
		return downloadedModule{}, err
	}
	if entry.ManifestSHA256 != "" && digestOf(manifestBytes) != entry.ManifestSHA256 {
		return downloadedModule{}, errors.New("站源清单摘要校验失败")
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return downloadedModule{}, err
	}
	if manifest.ID != entry.ID || manifest.Version != entry.Version || manifest.APIVersion != entry.APIVersion ||
		manifest.Adult != entry.Adult || manifest.ContinuousFeed != entry.ContinuousFeed {
		return downloadedModule{}, errors.New("站源清单与索引不一致")
	}
	if !e.adultAllowed() && manifest.Adult {
		return downloadedModule{}, errors.New("当前版本不提供该站源")
	}
	script, err := fetchLimited(ctx, client, scriptURL, MaxScriptBytes, fileTimeout)
	if err != nil {
		return downloadedModule{}, err
	}
	sum := sha256.Sum256(script)
	digest := hex.EncodeToString(sum[:])
	if digest != entry.SHA256 {
		return downloadedModule{}, errors.New("站源文件校验失败")
	}
	return downloadedModule{
		manifest: manifest, manifestBytes: manifestBytes, script: script, sha256: digest,
		origin: repo.ID, repositoryName: repo.Name, changelog: entry.Changelog,
	}, nil
}

// Preview validates a catalog module without installing it.
func (e *Engine) Preview(ctx context.Context, repoID, id string) (PreviewInfo, error) {
	e.mu.Lock()
	repo, _, ok := e.repoByIDLocked(repoID)
	e.mu.Unlock()
	if !ok {
		return PreviewInfo{}, errors.New("站源仓库不存在")
	}
	if !repo.Enabled {
		return PreviewInfo{}, errors.New("站源仓库已停用")
	}
	c, err := e.catalogFor(ctx, repo, false)
	if err != nil {
		return PreviewInfo{}, err
	}
	var entry *Entry
	for i := range c.Entries {
		if c.Entries[i].ID == id {
			entry = &c.Entries[i]
			break
		}
	}
	if entry == nil {
		return PreviewInfo{}, errors.New("站源不存在")
	}
	dl, err := e.downloadModule(ctx, repo, *entry)
	if err != nil {
		return PreviewInfo{}, err
	}
	rt, err := NewRuntime(dl.manifest, string(dl.script), e.net, 0)
	if err != nil {
		return PreviewInfo{}, fmt.Errorf("站源脚本无效: %w", err)
	}
	rt.Close()
	return PreviewInfo{
		Manifest: dl.manifest, SHA256: dl.sha256, Origin: dl.origin,
		RepositoryName: dl.repositoryName, Changelog: dl.changelog, ManifestDigest: digestOf(dl.manifestBytes),
	}, nil
}

// Install downloads, verifies and installs (or updates) a catalog module.
func (e *Engine) Install(ctx context.Context, repoID, id string) (InstalledView, error) {
	return e.installCatalog(ctx, repoID, id, nil)
}

func (e *Engine) InstallConfirmed(ctx context.Context, repoID, id string, preview PreviewInfo) (InstalledView, error) {
	return e.installCatalog(ctx, repoID, id, &preview)
}

func (e *Engine) installCatalog(ctx context.Context, repoID, id string, preview *PreviewInfo) (InstalledView, error) {
	e.mu.Lock()
	repo, _, ok := e.repoByIDLocked(repoID)
	e.mu.Unlock()
	if !ok {
		return InstalledView{}, errors.New("站源仓库不存在")
	}
	if !repo.Enabled {
		return InstalledView{}, errors.New("站源仓库已停用")
	}
	c, err := e.catalogFor(ctx, repo, false)
	if err != nil {
		return InstalledView{}, err
	}
	var entry *Entry
	for i := range c.Entries {
		if c.Entries[i].ID == id {
			entry = &c.Entries[i]
			break
		}
	}
	if entry == nil {
		return InstalledView{}, errors.New("站源不存在")
	}
	dl, err := e.downloadModule(ctx, repo, *entry)
	if err != nil {
		return InstalledView{}, err
	}
	if preview != nil && (preview.SHA256 != dl.sha256 || preview.ManifestDigest != digestOf(dl.manifestBytes)) {
		return InstalledView{}, errors.New("安装包已变化，请重新预览")
	}
	if repo.Official {
		dl.proof = c.Document
	}
	return e.installDownloaded(dl)
}

func (e *Engine) installDownloaded(dl downloadedModule) (InstalledView, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.adultAllowed() && dl.manifest.Adult {
		return InstalledView{}, errors.New("当前版本不提供该站源")
	}
	if e.family && dl.origin != OfficialRepoID {
		return InstalledView{}, errors.New("家庭版仅支持官方公开站源")
	}
	if dl.manifest.MinAppVersion != "" && CompareVersions(dl.manifest.MinAppVersion, e.appVersion) > 0 {
		return InstalledView{}, errors.New("应用版本过低")
	}
	existing, exists := e.installed[dl.manifest.ID]
	if exists && CompareVersions(dl.manifest.Version, existing.Version) < 0 {
		return InstalledView{}, errors.New("不能回退到旧版站源")
	}
	enabled := true
	if exists {
		enabled = existing.Enabled
	}
	testRT, err := NewRuntime(dl.manifest, string(dl.script), e.net, 0)
	if err != nil {
		return InstalledView{}, fmt.Errorf("站源脚本无效: %w", err)
	}
	installedAt := time.Now().UTC().Format(time.RFC3339)
	meta := originMeta{
		Repository: dl.origin, RepositoryName: dl.repositoryName, Version: dl.manifest.Version,
		SHA256: dl.sha256, InstalledAt: installedAt, Proof: dl.proof,
	}
	preserveState := exists && (existing.Origin == dl.origin || existing.Origin == "bundled" && dl.origin == OfficialRepoID)
	if err := e.writeModuleFiles(dl.manifest, dl.manifestBytes, dl.script, meta, preserveState); err != nil {
		testRT.Close()
		return InstalledView{}, err
	}
	inst := &Installed{
		Manifest: dl.manifest, Origin: dl.origin, RepositoryName: dl.repositoryName,
		Version: dl.manifest.Version, SHA256: dl.sha256, InstalledAt: installedAt,
		Enabled: enabled, dir: filepath.Join(e.dir, "modules", dl.manifest.ID),
	}
	if enabled {
		e.setRuntimeSession(testRT, dl.manifest.ID)
		testRT.SetStatePath(filepath.Join(inst.dir, "state.json"))
		inst.runtime = testRT
	} else {
		testRT.Close()
	}
	if exists && existing.runtime != nil && existing.runtime != testRT {
		existing.runtime.Close()
	}
	e.installed[dl.manifest.ID] = inst
	delete(e.removedBundled, dl.manifest.ID)
	if !enabled {
		e.disabled[dl.manifest.ID] = true
	} else {
		delete(e.disabled, dl.manifest.ID)
	}
	if err := e.saveDisabledLocked(); err != nil {
		return InstalledView{}, err
	}
	return e.installedViewLocked(inst), nil
}

func (e *Engine) installedViewLocked(inst *Installed) InstalledView {
	return InstalledView{
		SourceInfo: SourceInfo{
			ID: inst.Manifest.ID, Name: inst.Manifest.Name, Version: inst.Manifest.Version,
			Description: inst.Manifest.Description, Adult: inst.Manifest.Adult,
			ContinuousFeed: inst.Manifest.ContinuousFeed, Capabilities: inst.Manifest.Capabilities,
			Origin: inst.Origin, RepositoryName: inst.RepositoryName,
		},
		Enabled: inst.Enabled, LoadError: inst.LoadError,
	}
}

func (e *Engine) writeModuleFiles(manifest srcapi.Manifest, manifestBytes, script []byte, meta originMeta, preserveState bool) error {
	modulesDir := filepath.Join(e.dir, "modules")
	if err := os.MkdirAll(modulesDir, 0o700); err != nil {
		return errors.New("无法创建站源目录")
	}
	tmp, err := os.MkdirTemp(modulesDir, ".install-*")
	if err != nil {
		return errors.New("无法安装站源")
	}
	defer os.RemoveAll(tmp)
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	files := []struct {
		name string
		data []byte
	}{
		{"manifest.json", manifestBytes}, {"main.js", script}, {".origin.json", metaBytes},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(tmp, f.name), f.data, 0o600); err != nil {
			return errors.New("无法安装站源")
		}
	}
	target := filepath.Join(modulesDir, manifest.ID)
	backup := previousDir(modulesDir, manifest.ID)
	if err := os.RemoveAll(backup); err != nil {
		return err
	}
	if preserveState {
		if state, err := os.ReadFile(filepath.Join(target, "state.json")); err == nil && len(state) <= 4<<20 {
			if err := os.WriteFile(filepath.Join(tmp, "state.json"), state, 0o600); err != nil {
				return err
			}
		}
	}
	hadOld := false
	if _, err := os.Stat(target); err == nil {
		if err := os.Rename(target, backup); err != nil {
			return errors.New("无法替换站源")
		}
		hadOld = true
	}
	if err := os.Rename(tmp, target); err != nil {
		if hadOld {
			_ = os.Rename(backup, target)
		}
		return errors.New("无法安装站源")
	}
	return nil
}

// InstallZip imports a local module archive (manifest.json + main.js at root).
func (e *Engine) InstallZip(ctx context.Context, data []byte) (InstalledView, error) {
	if e.family {
		return InstalledView{}, errors.New("家庭版不支持 ZIP 导入")
	}
	if len(data) == 0 || len(data) > MaxZipBytes {
		return InstalledView{}, errors.New("站源压缩包大小无效")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return InstalledView{}, errors.New("站源压缩包无效")
	}
	var manifestBytes, script []byte
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, "./")
		if f.FileInfo().IsDir() {
			continue
		}
		switch name {
		case "manifest.json":
			if manifestBytes != nil {
				return InstalledView{}, errors.New("站源压缩包包含重复清单")
			}
			if f.UncompressedSize64 > 64<<10 {
				return InstalledView{}, errors.New("站源清单过大")
			}
			manifestBytes, err = readZipFile(f, 64<<10)
		case "main.js":
			if script != nil {
				return InstalledView{}, errors.New("站源压缩包包含重复脚本")
			}
			if f.UncompressedSize64 > MaxScriptBytes {
				return InstalledView{}, errors.New("站源脚本过大")
			}
			script, err = readZipFile(f, MaxScriptBytes)
		default:
			return InstalledView{}, errors.New("站源压缩包包含不允许的文件")
		}
		if err != nil {
			return InstalledView{}, errors.New("读取站源压缩包失败")
		}
	}
	if manifestBytes == nil || len(script) == 0 {
		return InstalledView{}, errors.New("站源压缩包缺少 manifest.json 或 main.js")
	}
	manifest, err := ParseManifest(manifestBytes)
	if err != nil {
		return InstalledView{}, err
	}
	if !e.adultAllowed() && manifest.Adult {
		return InstalledView{}, errors.New("当前版本不提供该站源")
	}
	sum := sha256.Sum256(script)
	return e.installDownloaded(downloadedModule{
		manifest: manifest, manifestBytes: manifestBytes, script: script, sha256: hex.EncodeToString(sum[:]), origin: "zip",
	})
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("zip entry too large")
	}
	return data, nil
}

// ExportZip returns a portable module archive.
func (e *Engine) ExportZip(id string) ([]byte, string, error) {
	if e.family {
		return nil, "", errors.New("家庭版不支持 ZIP 导出")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	inst, ok := e.installed[id]
	if !ok {
		return nil, "", errors.New("站源未安装")
	}
	if !e.adultAllowed() && inst.Manifest.Adult {
		return nil, "", errors.New("站源不存在")
	}
	manifestBytes, err := os.ReadFile(filepath.Join(inst.dir, "manifest.json"))
	if err != nil {
		return nil, "", errors.New("无法读取站源清单")
	}
	script, err := os.ReadFile(filepath.Join(inst.dir, "main.js"))
	if err != nil {
		return nil, "", errors.New("无法读取站源脚本")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{"manifest.json", manifestBytes}, {"main.js", script}} {
		w, werr := zw.Create(f.name)
		if werr != nil {
			return nil, "", errors.New("无法导出站源")
		}
		if _, werr = w.Write(f.data); werr != nil {
			return nil, "", errors.New("无法导出站源")
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", errors.New("无法导出站源")
	}
	return buf.Bytes(), id + "-" + inst.Manifest.Version + ".zip", nil
}

// AddRepository validates and registers a custom HTTPS repository.
func (e *Engine) AddRepository(ctx context.Context, name, rawURL string) (RepositoryView, error) {
	if e.family {
		return RepositoryView{}, errors.New("家庭版不支持自定义仓库")
	}
	rawURL = strings.TrimSpace(rawURL)
	u, err := ValidateRepoURL(rawURL)
	if err != nil {
		return RepositoryView{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = u.Hostname()
	}
	if len([]rune(name)) > 60 {
		return RepositoryView{}, errors.New("站源仓库名称过长")
	}
	id := repoIDForURL(rawURL)
	e.mu.Lock()
	if _, _, ok := e.repoByIDLocked(id); ok {
		e.mu.Unlock()
		return RepositoryView{}, errors.New("站源仓库已存在")
	}
	e.mu.Unlock()
	repo := Repository{ID: id, Name: name, URL: rawURL, Enabled: true}
	if _, err := e.fetchCatalog(ctx, repo); err != nil {
		return RepositoryView{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, _, ok := e.repoByIDLocked(id); ok {
		return RepositoryView{}, errors.New("站源仓库已存在")
	}
	e.repos = append(e.repos, repo)
	if err := e.saveRepositoriesLocked(); err != nil {
		e.repos = e.repos[:len(e.repos)-1]
		return RepositoryView{}, err
	}
	return RepositoryView{Repository: repo}, nil
}

// RemoveRepository removes a custom repository; installed modules stay.
func (e *Engine) RemoveRepository(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	repo, idx, ok := e.repoByIDLocked(id)
	if !ok {
		return errors.New("站源仓库不存在")
	}
	if repo.Official {
		return errors.New("官方站源仓库不能删除")
	}
	e.repos = append(e.repos[:idx], e.repos[idx+1:]...)
	delete(e.catalog, id)
	_ = os.Remove(filepath.Join(e.dir, "cache", "index-"+id+".json"))
	return e.saveRepositoriesLocked()
}

// SetRepositoryEnabled toggles a repository (the official one can also be disabled).
func (e *Engine) SetRepositoryEnabled(id string, enabled bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, idx, ok := e.repoByIDLocked(id)
	if !ok {
		return errors.New("站源仓库不存在")
	}
	e.repos[idx].Enabled = enabled
	return e.saveRepositoriesLocked()
}

// Uninstall removes a module and clears its persisted disabled state.
func (e *Engine) Uninstall(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	inst, ok := e.installed[id]
	if !ok {
		return errors.New("站源未安装")
	}
	if !e.adultAllowed() && inst.Manifest.Adult {
		return errors.New("站源不存在")
	}
	if inst.runtime != nil {
		inst.runtime.Close()
	}
	if err := os.RemoveAll(previousDir(filepath.Dir(inst.dir), id)); err != nil {
		return err
	}
	if err := os.RemoveAll(inst.dir); err != nil {
		return errors.New("无法删除站源")
	}
	if _, err := bundledFS.ReadFile("bundled/" + id + "/manifest.json"); err == nil {
		e.removedBundled[id] = true
	}
	delete(e.installed, id)
	delete(e.disabled, id)
	_ = e.clearWebSessionLocked(id)
	return e.saveDisabledLocked()
}

// RestoreBundled reinstalls bundled public modules that were removed,
// re-enables disabled bundled modules, and keeps newer installed versions.
func (e *Engine) RestoreBundled() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	modules, err := loadBundledModules()
	if err != nil || len(modules) == 0 {
		return errors.New("内置站源不可用")
	}
	for id := range modules {
		delete(e.removedBundled, id)
		delete(e.disabled, id)
	}
	e.installBundledLocked()
	for _, inst := range e.installed {
		if inst.runtime != nil {
			inst.runtime.Close()
		}
	}
	e.installed = map[string]*Installed{}
	e.loadInstalled()
	return e.saveDisabledLocked()
}

// SetEnabled enables or disables an installed module.
func (e *Engine) SetEnabled(id string, enabled bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	inst, ok := e.installed[id]
	if !ok {
		return errors.New("站源未安装")
	}
	if !e.adultAllowed() && inst.Manifest.Adult {
		return errors.New("站源不存在")
	}
	if enabled {
		if inst.runtime == nil {
			script, err := os.ReadFile(filepath.Join(inst.dir, "main.js"))
			if err != nil {
				return errors.New("站源脚本缺失")
			}
			if digestOf(script) != inst.SHA256 {
				return errors.New("站源脚本校验失败")
			}
			rt, err := NewRuntime(inst.Manifest, string(script), e.net, 0)
			if err != nil {
				inst.LoadError = err.Error()
				return fmt.Errorf("站源加载失败: %w", err)
			}
			e.setRuntimeSession(rt, id)
			rt.SetStatePath(filepath.Join(inst.dir, "state.json"))
			inst.runtime = rt
			inst.LoadError = ""
		}
		inst.Enabled = true
		delete(e.disabled, id)
	} else {
		if inst.runtime != nil {
			inst.runtime.Close()
			inst.runtime = nil
		}
		inst.Enabled = false
		e.disabled[id] = true
	}
	return e.saveDisabledLocked()
}

// Call invokes an action on an enabled source.
func (e *Engine) Call(ctx context.Context, id, action string, params any) (json.RawMessage, error) {
	e.mu.Lock()
	inst, ok := e.installed[id]
	if !ok || !inst.Enabled || inst.runtime == nil {
		e.mu.Unlock()
		return nil, errors.New("站源不存在或已停用")
	}
	rt := inst.runtime
	e.mu.Unlock()
	return rt.Call(ctx, action, params)
}

// Close releases all loaded source runtimes.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, inst := range e.installed {
		if inst.runtime != nil {
			inst.runtime.Close()
			inst.runtime = nil
		}
	}
}
