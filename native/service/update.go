package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const projectURL = "https://github.com/Serendipity404/playlet"
const releasesAPI = "https://api.github.com/repos/Serendipity404/playlet/releases/latest"

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

type releaseCache struct {
	mu      sync.Mutex
	checked time.Time
	value   githubRelease
	err     error
}

var appReleases releaseCache

func (c *releaseCache) latest(manual bool, endpoint string, now time.Time) (githubRelease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	interval := 6 * time.Hour
	if manual {
		interval = 30 * time.Second
	} else if c.err != nil {
		interval = 5 * time.Minute
	}
	if !c.checked.IsZero() && now.Sub(c.checked) < interval {
		return c.value, c.err
	}
	c.value, c.err = fetchRelease(endpoint)
	c.checked = now
	return c.value, c.err
}

func fetchRelease(endpoint string) (githubRelease, error) {
	var release githubRelease
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Playlet-Update-Check")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return release, errors.New("无法连接 GitHub，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return release, nil
	}
	if res.StatusCode != http.StatusOK {
		return release, errors.New("GitHub 暂时无法提供版本信息")
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&release); err != nil {
		return release, errors.New("GitHub 版本信息无法读取")
	}
	return release, nil
}

func releaseVersion(label string) ([]uint64, bool) {
	number, _, _ := strings.Cut(strings.TrimPrefix(label, "v"), "+")
	parts := strings.Split(number, ".")
	if len(parts) != 3 {
		return nil, false
	}
	version := make([]uint64, len(parts))
	for i, field := range parts {
		value, err := strconv.ParseUint(field, 10, 32)
		if err != nil || strconv.FormatUint(value, 10) != field {
			return nil, false
		}
		version[i] = value
	}
	return version, true
}

func installerSuffix(os, arch string) string {
	switch {
	case os == "android" && (arch == "arm64" || arch == "amd64"):
		return "android-arm64-x64.apk"
	case os == "windows" && arch == "amd64":
		return "windows-x64-setup.exe"
	case os == "linux" && arch == "amd64":
		return "linux-amd64.deb"
	}
	return ""
}

func releaseUpdate(release githubRelease, current, channel, os, arch string) (Params, error) {
	installed, ok := releaseVersion(current)
	if !ok {
		return nil, errors.New("无法识别当前安装版本")
	}
	latest, valid := releaseVersion(release.Tag)
	if release.Draft || release.Prerelease || release.Tag == "" {
		return Params{"available": false}, nil
	}
	if !valid || strings.Contains(release.Tag, "+") {
		return nil, errors.New("GitHub 正式版标签无法识别")
	}
	available := slices.Compare(latest, installed) > 0
	out := Params{"available": available, "version": strings.TrimPrefix(release.Tag, "v")}
	if !available {
		return out, nil
	}
	base := projectURL + "/releases/"
	out["releaseUrl"] = base + "tag/" + release.Tag
	suffix := installerSuffix(os, arch)
	if suffix == "" {
		return out, nil
	}
	name := "Playlet-" + strings.TrimPrefix(release.Tag, "v") + "-"
	if channel == "family" {
		name += "family-"
	}
	name += suffix
	for _, asset := range release.Assets {
		url := base + "download/" + release.Tag + "/" + name
		if asset.Name == name && asset.URL == url {
			out["assetUrl"] = url
			break
		}
	}
	return out, nil
}

func (a *application) checkUpdate(p Params) (Params, error) {
	current := text(p, "version")
	if _, ok := releaseVersion(current); !ok {
		return nil, errors.New("无法识别当前安装版本")
	}
	release, err := appReleases.latest(p["manual"] == true, releasesAPI, time.Now())
	if err != nil {
		return nil, err
	}
	return releaseUpdate(release, current, a.channel, runtime.GOOS, runtime.GOARCH)
}
