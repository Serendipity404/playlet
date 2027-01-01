package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleChapterProgressKeyRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlet.sqlite")
	s := openStore(t, path)
	owner, _ := signIn(t, s, "register", "alpha")
	drama := map[string]any{"id": "hongguo:7722809479158320153", "source": "hongguo", "title": "一品布衣5：入蜀篇"}
	key := "hongguo:7722809479158320153:ep-1-7722811541648591934"
	call(t, s, "save", map[string]any{"session": owner, "kind": "progress", "key": key, "value": map[string]any{"drama": drama, "chapterId": key, "index": 1, "durationMs": 12000, "positionMs": 5000}})
	rows, err := s.Snapshot(owner)
	if err != nil || len(rows) != 1 || rows[0].Key != key || rows[0].Value["chapterId"] != key {
		t.Fatalf("module progress = %v, %v", rows, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestChaoliuProgressRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlet.sqlite")
	s := openStore(t, path)
	owner, _ := signIn(t, s, "register", "alpha")
	const id = "chinese_content/342723/DASS-960"
	const key = "chaoliu:" + id + ":main"
	drama := map[string]any{"id": "chaoliu:" + id, "sourceId": id, "source": "chaoliu", "title": "Fixture"}
	value := map[string]any{"drama": drama, "chapterId": key, "index": 1, "durationMs": 12000, "positionMs": 5000}
	params := map[string]any{"session": owner, "kind": "progress", "key": key, "value": value}
	call(t, s, "save", params)
	value["positionMs"] = 9000
	call(t, s, "save", params)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = openStore(t, path)
	owner, _ = signIn(t, s, "login", "alpha")
	rows, err := s.Snapshot(owner)
	if err != nil || len(rows) != 1 || rows[0].Key != key || rows[0].Value["chapterId"] != key || rows[0].Value["positionMs"] != float64(9000) {
		t.Fatalf("progress after restart: %v, %v", rows, err)
	}
	peer := openStore(t, filepath.Join(t.TempDir(), "peer.sqlite"))
	remote, _ := signIn(t, peer, "register", "beta")
	if err := peer.Merge(remote, rows); err != nil {
		t.Fatal(err)
	}
	copied, err := peer.Snapshot(remote)
	if err != nil || len(copied) != 1 || copied[0].Key != key || copied[0].Value["positionMs"] != float64(9000) {
		t.Fatalf("synchronized progress: %v, %v", copied, err)
	}
	params["session"] = owner
	call(t, s, "forget", params)
	deleted, err := s.Snapshot(owner)
	if err != nil || len(deleted) != 1 || !deleted[0].Deleted {
		t.Fatalf("progress tombstone: %v, %v", deleted, err)
	}
	if err := peer.Merge(remote, deleted); err != nil {
		t.Fatal(err)
	}
	remaining := call(t, peer, "library", map[string]any{"session": remote}).(map[string]any)["items"].([]Record)
	if len(remaining) != 0 {
		t.Fatalf("deleted progress is visible: %v", remaining)
	}
}

func TestChaoliuProgressKeyValidation(t *testing.T) {
	const path = "chinese_content/342723/"
	for _, tt := range []struct {
		source, id, chapter string
		valid               bool
	}{
		{"chaoliu", path + "DASS-%E4%B8%AD", "main", true},
		{"chaoliu", path + strings.Repeat("a", 256-len(path)), "main", true},
		{"chaoliu", path + strings.Repeat("a", 257-len(path)), "main", false},
		{"chaoliu", path + "%2e%2e", "main", false},
		{"chaoliu", path + "a%2fb", "main", false},
		{"chaoliu", path + "a%5Cb", "main", false},
		{"chaoliu", path + "a%00b", "main", false},
		{"chaoliu", path + "a%2", "main", false},
		{"chaoliu", path + "a?token=x", "main", false},
		{"chaoliu", "chinese_content/not-a-number/a", "main", false},
		{"chaoliu", path + "slug", "not:main", false},
		{"hongguo", path + "slug", "main", false},
		{"hongguo", "7722809479158320153", "ep-1", true},
	} {
		key := tt.source + ":" + tt.id + ":" + tt.chapter
		if _, err := cleanValue(Record{Kind: "progress", Key: key, Deleted: true}); (err == nil) != tt.valid {
			t.Errorf("key %q valid = %v, want %v", key, err == nil, tt.valid)
		}
	}
}

func TestPlaybackPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlet.sqlite")
	s := openStore(t, path)
	owner, _ := signIn(t, s, "register", "alpha")
	if err := s.Merge(owner, []Record{{Kind: "preference", Key: DefaultVolumePreference, Value: map[string]any{"value": 0}, Updated: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		key   string
		value any
	}{
		{"quality", 540}, {"quality", 0}, {"speed", 1.5},
		{DefaultVolumePreference, 100}, {DefaultVolumePreference, 35},
	} {
		call(t, s, "save", map[string]any{"session": owner, "kind": "preference", "key": item.key, "value": map[string]any{"value": item.value}})
	}
	for _, item := range []struct {
		key   string
		value any
	}{
		{"quality", 9999}, {"quality", 540.5}, {"quality", "720P"}, {"speed", 9},
		{DefaultVolumePreference, -1}, {DefaultVolumePreference, 101}, {DefaultVolumePreference, 35.5}, {DefaultVolumePreference, "35"},
		{RestrictedVolumePreference, -1}, {RestrictedVolumePreference, 101}, {RestrictedVolumePreference, 35.5},
	} {
		if _, err := s.Handle("save", map[string]any{"session": owner, "kind": "preference", "key": item.key, "value": map[string]any{"value": item.value}}); err == nil {
			t.Fatalf("invalid preference %s=%v accepted", item.key, item.value)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	defer s.Close()
	owner, _ = signIn(t, s, "login", "alpha")
	rows, err := s.Snapshot(owner)
	if err != nil || len(rows) != 4 {
		t.Fatalf("preferences = %v, %v", rows, err)
	}
	stored := map[string]any{}
	for _, row := range rows {
		stored[row.Key] = row.Value["value"]
	}
	if stored[DefaultVolumePreference] != float64(35) || stored[RestrictedVolumePreference] != float64(0) {
		t.Fatal("independent volume missing after restart", stored)
	}
}

func TestLibrarySurvivesRestartAndIsolatesUsers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playlet.sqlite")
	s := openStore(t, path)
	owner, _ := signIn(t, s, "register", "alpha")
	other, _ := signIn(t, s, "register", "beta")
	drama := map[string]any{"id": "playlet:light", "source": "playlet", "title": "天光之间", "cover": "https://image.example.com/a?token=private", "account": "private"}
	for _, kind := range []string{"favorite", "follow"} {
		call(t, s, "save", map[string]any{"session": owner, "kind": kind, "key": "playlet:light", "value": map[string]any{"drama": drama}})
	}
	key := "playlet:light:sky"
	call(t, s, "save", map[string]any{"session": owner, "kind": "progress", "key": key, "value": map[string]any{"drama": drama, "chapterId": key, "index": 1, "durationMs": 12000, "positionMs": 6035, "url": "private"}})
	if rows, err := s.Snapshot(other); err != nil || len(rows) != 0 {
		t.Fatal("cross-user data", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore(t, path)
	requireRevoked(t, s, owner)
	owner, _ = signIn(t, s, "login", "alpha")
	rows, err := s.Snapshot(owner)
	if err != nil || len(rows) != 3 || rows[0].Key != key || rows[0].Value["positionMs"] != float64(6035) {
		t.Fatal("resume", err, rows)
	}
	b, err := json.Marshal(rows)
	if err != nil || strings.Contains(string(b), "private") {
		t.Fatal("private fields stored")
	}
	call(t, s, "forget", map[string]any{"session": owner, "kind": "progress", "key": key})
	if err := s.Merge(owner, rows); err != nil {
		t.Fatal(err)
	}
	latest, err := s.Snapshot(owner)
	if err != nil || len(latest) != 3 || !latest[0].Deleted || latest[0].Value != nil {
		t.Fatal("old progress resurrected")
	}
	if visible := call(t, s, "library", map[string]any{"session": owner}).(map[string]any)["items"].([]Record); len(visible) != 2 {
		t.Fatal("tombstone visible")
	}
}
