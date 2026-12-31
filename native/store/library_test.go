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
