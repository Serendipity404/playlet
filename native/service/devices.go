package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"playlet/store"
)

type downloadJob struct {
	ID      string         `json:"id"`
	Owner   int64          `json:"owner"`
	Source  string         `json:"source"`
	Drama   map[string]any `json:"drama"`
	Chapter map[string]any `json:"chapter"`
	Index   int            `json:"index"`
	Quality int            `json:"quality"`
	State   string         `json:"state"`
	Bytes   int64          `json:"bytes"`
	Total   int64          `json:"total"`
	Error   string         `json:"error,omitempty"`
	File    string         `json:"file,omitempty"`
	Order   int64          `json:"order"`
	session string
	cancel  context.CancelFunc
}

type devices struct {
	mu      sync.Mutex
	loaded  bool
	jobs    map[string]*downloadJob
	running bool
	reads   sync.Map
}

func (a *application) ensureDownloads() {
	d := &a.devices
	d.mu.Lock()
	if d.loaded {
		d.mu.Unlock()
		return
	}
	d.jobs = map[string]*downloadJob{}

	data, err := os.ReadFile(filepath.Join(a.dir, "downloads.json"))
	if err == nil {
		var list []*downloadJob
		if json.Unmarshal(data, &list) == nil {
			for _, j := range list {
				if j == nil || j.Owner <= 0 || j.ID != newJobID(j.Owner, j.Source, j.Drama, j.Chapter, j.Index) {
					continue
				}
				if j.State == "removing" {
					continue
				}
				if j.State == "downloading" || j.State == "queued" {
					j.State = "paused"
				}
				if j.Order == 0 {
					j.Order = time.Now().UnixNano()
				}
				if j.State == "completed" {
					file := filepath.Join(a.dir, j.File)
					if (file != a.downloadBase(j)+".mp4" && file != a.downloadBase(j)+".ts") || !fileExists(file) {
						j.State = "failed"
						j.File = ""
						j.Error = "离线文件不存在"
					}
				} else {
					j.File = ""
				}
				d.jobs[j.ID] = j
			}
		}
	}
	d.loaded = true
	d.mu.Unlock()
}

func (a *application) signalDownloads() {
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		d.running = true
		go a.downloadLoop()
	}
}

func (a *application) saveDownloadsLocked() {
	d := &a.devices
	list := make([]*downloadJob, 0, len(d.jobs))
	for _, j := range d.jobs {
		copyJob := *j
		copyJob.cancel = nil
		list = append(list, &copyJob)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	path := filepath.Join(a.dir, "downloads.json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func jobView(j *downloadJob) Params {
	progress := 0.0
	if j.Total > 0 {
		progress = float64(j.Bytes) / float64(j.Total)
		if progress > 1 {
			progress = 1
		}
	} else if j.State == "completed" {
		progress = 1
	}
	if j.State == "completed" && j.Bytes > 0 {
		progress = 1
	}
	view := Params{
		"id": j.ID, "drama": j.Drama, "chapter": j.Chapter, "index": j.Index,
		"state": j.State, "bytes": j.Bytes, "total": j.Total, "progress": progress,
	}
	if j.Error != "" {
		view["error"] = j.Error
	}
	return view
}

func newJobID(owner int64, src string, drama, chapter map[string]any, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%d", owner, src, text(drama, "id"), text(chapter, "id"), index)))
	return "dl-" + hex.EncodeToString(sum[:10])
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (a *application) downloads(u store.User, p Params) string {
	a.ensureDownloads()
	action := text(p, "action")
	switch action {
	case "downloads":
		return result(a.downloadsList(u), nil)
	case "enqueueDownloads":
		return a.enqueueDownloads(u, p)
	case "controlDownloads":
		return a.controlDownloads(u, p)
	}
	return fail("不支持此操作")
}

func (a *application) downloadsList(u store.User) Params {
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	jobs := []*downloadJob{}
	for _, j := range d.jobs {
		if j.Owner != u.ID || !a.canUseSource(u, j.Source) {
			continue
		}
		jobs = append(jobs, j)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Order < jobs[j].Order })
	list := make([]any, 0, len(jobs))
	for _, j := range jobs {
		list = append(list, jobView(j))
	}
	return Params{"jobs": list}
}

func (a *application) enqueueDownloads(u store.User, p Params) string {
	if !u.Download || u.Disabled {
		return result(nil, denied)
	}
	drama := object(p["drama"])
	src := dramaSource(drama)
	if err := validDrama(u, src, drama); err != nil {
		return result(nil, err)
	}
	if !a.canUseSource(u, src) {
		return result(nil, denied)
	}
	entries, _ := p["entries"].([]any)
	if len(entries) == 0 {
		return fail("请选择要下载的剧集")
	}
	if len(entries) > 500 {
		return fail("单次下载剧集过多")
	}
	quality := int(numberValue(p["quality"]))
	a.ensureDownloads()
	d := &a.devices
	d.mu.Lock()
	added := 0
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		chapter := object(entry["chapter"])
		if chapter == nil {
			chapter = entry
		}
		if text(chapter, "id") == "" {
			continue
		}
		index := int(numberValue(entry["index"]))
		if index <= 0 {
			index = 1
		}
		id := newJobID(u.ID, src, drama, chapter, index)
		if existing, ok := d.jobs[id]; ok {
			if existing.State == "failed" || existing.State == "paused" {
				added++
				existing.session = text(p, "session")
				existing.State = "queued"
				existing.Error = ""
			}
			continue
		}
		job := &downloadJob{
			ID: id, session: text(p, "session"), Owner: u.ID, Source: src, Drama: cloneMap(drama), Chapter: cloneMap(chapter),
			Index: index, Quality: quality, State: "queued", Order: time.Now().UnixNano() + int64(added),
		}
		d.jobs[id] = job
		added++
	}
	a.saveDownloadsLocked()
	d.mu.Unlock()
	if added > 0 {
		a.signalDownloads()
	}
	return result(Params{"queued": added, "jobs": a.downloadsList(u)["jobs"]}, nil)
}

func (a *application) controlDownloads(u store.User, p Params) string {
	a.ensureDownloads()
	id, command := text(p, "jobId"), text(p, "command")
	d := &a.devices
	d.mu.Lock()
	job, ok := d.jobs[id]
	if !ok || job.Owner != u.ID || !a.canUseSource(u, job.Source) {
		d.mu.Unlock()
		return result(nil, errors.New("下载任务不存在"))
	}
	switch command {
	case "pause":
		if job.State == "queued" || job.State == "downloading" {
			job.State = "paused"
			if job.cancel != nil {
				job.cancel()
			}
			a.saveDownloadsLocked()
		}
	case "resume", "retry":
		if !u.Download || u.Disabled {
			d.mu.Unlock()
			return result(nil, denied)
		}
		if job.State == "paused" || job.State == "failed" {
			job.session = text(p, "session")
			job.State = "queued"
			job.Error = ""
			a.saveDownloadsLocked()
		}
	case "remove":
		if job.cancel != nil {
			job.cancel()
		}
		delete(d.jobs, id)
		a.removeDownloadFilesLocked(job)
		a.saveDownloadsLocked()
	default:
		d.mu.Unlock()
		return fail("不支持的下载操作")
	}
	d.mu.Unlock()
	if command == "resume" || command == "retry" || command == "remove" {
		a.signalDownloads()
	}
	return result(Params{"jobs": a.downloadsList(u)["jobs"]}, nil)
}

func (a *application) removeDownloadFilesLocked(job *downloadJob) {
	if job.File != "" {
		_ = os.Remove(filepath.Join(a.dir, job.File))
	}
	base := a.downloadBase(job)
	_ = os.Remove(base + ".part")
}

func (a *application) downloadBase(job *downloadJob) string {
	return filepath.Join(a.dir, "downloads", fmt.Sprintf("%d", job.Owner), job.ID)
}

func (a *application) downloadLoop() {
	for {
		job, ctx, cancel := a.nextDownload()
		if job == nil {
			return
		}
		a.runDownload(ctx, cancel, job)
	}
}

func (a *application) nextDownload() (*downloadJob, context.Context, context.CancelFunc) {
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	var next *downloadJob
	for _, j := range d.jobs {
		if j.State != "queued" {
			continue
		}
		if next == nil || j.Order < next.Order {
			next = j
		}
	}
	if next == nil {
		d.running = false
		return nil, nil, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	next.State = "downloading"
	next.Error = ""
	next.cancel = cancel
	a.saveDownloadsLocked()
	return next, ctx, cancel
}

func (a *application) downloadProgress(job *downloadJob, written, total int64) {
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs[job.ID] == job && job.State == "downloading" {
		job.Bytes = written
		job.Total = total
	}
}

func (a *application) runDownload(ctx context.Context, cancel context.CancelFunc, job *downloadJob) {
	defer cancel()
	base := a.downloadBase(job)
	ext, size, err := a.fetchDownload(ctx, job, base)
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs[job.ID] != job {
		_ = os.Remove(base + ".part")
		return
	}
	job.cancel = nil
	if ctx.Err() != nil || job.State != "downloading" {
		return
	}
	if err == nil {
		if os.Rename(base+".part", base+ext) != nil {
			err = errors.New("无法保存下载文件")
		}
	}
	if err != nil {
		job.State = "failed"
		job.Error = err.Error()
	} else {
		job.State = "completed"
		job.Error = ""
		job.Bytes = size
		job.Total = size
		job.File, _ = filepath.Rel(a.dir, base+ext)
	}
	a.saveDownloadsLocked()
}

func (a *application) fetchDownload(ctx context.Context, job *downloadJob, base string) (string, int64, error) {
	if err := os.MkdirAll(filepath.Dir(base), 0700); err != nil {
		return "", 0, errors.New("无法创建下载目录")
	}
	owner := "download:" + job.ID
	plan, err := a.eng.Resolve(ctx, owner, job.Source, cloneMap(job.Drama), cloneMap(job.Chapter), job.Index, job.Quality)
	if err != nil {
		return "", 0, err
	}
	defer a.eng.Release(owner, text(plan, "session"))
	return a.downloadFrom(ctx, job, base, text(plan, "url"))
}

func mimeForFile(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".ts") {
		return "video/mp2t"
	}
	return "video/mp4"
}

func (a *application) localPlayback(u store.User, p Params) string {
	a.ensureDownloads()
	drama, chapter := object(p["drama"]), object(p["chapter"])
	index := int(numberValue(p["index"]))
	if index <= 0 {
		index = 1
	}
	src := dramaSource(drama)
	if err := validDrama(u, src, drama); err != nil {
		return result(nil, err)
	}
	id := newJobID(u.ID, src, drama, chapter, index)
	d := &a.devices
	d.mu.Lock()
	job, ok := d.jobs[id]
	if !ok || job.Owner != u.ID || !a.canUseSource(u, src) || job.State != "completed" || job.File == "" {
		d.mu.Unlock()
		return fail("该剧集尚未下载完成")
	}
	file := filepath.Join(a.dir, job.File)
	if _, err := os.Stat(file); err != nil {
		d.mu.Unlock()
		return fail("离线文件不存在")
	}
	fileCopy := file
	d.mu.Unlock()
	owner := text(p, "session")
	plan, err := a.eng.Media().ResolveLocal(owner, src, fileCopy, mimeForFile(fileCopy), text(drama, "title"))
	if err != nil {
		return result(nil, err)
	}
	plan["local"] = true
	return a.track(owner, src, plan)
}

// DownloadsBusy reports whether any background download is active. The
// Android foreground service calls this through JNI; no user details leave
// the process.
func DownloadsBusy() bool {
	a := root.Load()
	if a == nil {
		return false
	}
	a.ensureDownloads()
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, j := range d.jobs {
		if j.State == "downloading" || j.State == "queued" {
			return true
		}
	}
	return false
}

func (a *application) storage(u store.User, action string) string {
	if !u.Admin {
		return result(nil, denied)
	}
	if action == "clearCache" {
		a.clearCaches()
		return result(a.storageStats(), nil)
	}
	return result(a.storageStats(), nil)
}

func (a *application) cast(p Params) string {
	return fail("投屏暂不可用")
}

func (a *application) stopDevices(id int64, owner string) {
	d := &a.devices
	d.mu.Lock()
	defer d.mu.Unlock()
	changed := false
	for _, job := range d.jobs {
		if job.Owner == id && job.session == owner && (job.State == "queued" || job.State == "downloading") {
			job.State = "paused"
			changed = true
			if job.cancel != nil {
				job.cancel()
			}
		}
	}
	if changed {
		a.saveDownloadsLocked()
	}
}
