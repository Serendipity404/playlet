package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestReleaseUpdate(t *testing.T) {
	const base = projectURL + "/releases/download/v1.10.0/"
	var release githubRelease
	if err := json.Unmarshal([]byte(`{"tag_name":"v1.10.0","assets":[
		{"name":"Playlet-1.10.0-android-arm64-x64.apk","browser_download_url":"`+base+`Playlet-1.10.0-android-arm64-x64.apk"},
		{"name":"Playlet-1.10.0-family-windows-x64-setup.exe","browser_download_url":"`+base+`Playlet-1.10.0-family-windows-x64-setup.exe"},
		{"name":"Playlet-1.10.0-linux-amd64.deb","browser_download_url":"https://example.test/untrusted.deb"}]}`), &release); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		current, channel, os, arch string
		available                  bool
		asset                      string
	}{
		{"1.9.9+42", "personal", "android", "arm64", true, base + "Playlet-1.10.0-android-arm64-x64.apk"},
		{"1.9.9", "family", "windows", "amd64", true, base + "Playlet-1.10.0-family-windows-x64-setup.exe"},
		{"1.9.9", "personal", "windows", "amd64", true, ""},
		{"1.9.9", "personal", "linux", "amd64", true, ""},
		{"1.9.9", "personal", "android", "386", true, ""},
		{"1.10.0", "personal", "android", "arm64", false, ""},
		{"2.0.0", "personal", "android", "arm64", false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.current+"/"+tc.channel+"/"+tc.os+"/"+tc.arch, func(t *testing.T) {
			got, err := releaseUpdate(release, tc.current, tc.channel, tc.os, tc.arch)
			if err != nil || got["available"] != tc.available || text(got, "assetUrl") != tc.asset {
				t.Fatalf("unexpected release data %v, err %v", got, err)
			}
			if tc.available && text(got, "releaseUrl") != projectURL+"/releases/tag/v1.10.0" {
				t.Fatalf("missing release link: %v", got)
			}
		})
	}
	for _, omitted := range []githubRelease{{}, {Tag: "v2.0.0", Draft: true}, {Tag: "v2.0.0-rc.1", Prerelease: true}} {
		got, err := releaseUpdate(omitted, "1.0.0", "personal", "android", "arm64")
		if err != nil || got["available"] != false {
			t.Fatalf("non-stable publication was offered: %v, %v", got, err)
		}
	}
}

func TestReleaseCacheBacksOffFailuresAndAllowsManualRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.6"}`))
	}))
	defer server.Close()
	var cache releaseCache
	now := time.Now()
	if _, err := cache.latest(false, server.URL, now); err == nil {
		t.Fatal("network failure was not reported")
	}
	if _, err := cache.latest(false, server.URL, now.Add(time.Minute)); err == nil || calls.Load() != 1 {
		t.Fatal("automatic check bypassed the failure backoff")
	}
	got, err := cache.latest(true, server.URL, now.Add(time.Minute))
	if err != nil || got.Tag != "v1.0.6" || calls.Load() != 2 {
		t.Fatalf("manual retry did not read the release: %v, %v", got, err)
	}
	if _, err := cache.latest(true, server.URL, now.Add(70*time.Second)); err != nil || calls.Load() != 2 {
		t.Fatal("consecutive manual checks bypassed the cache")
	}
}
