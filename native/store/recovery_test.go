package store

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"
)

func TestRecoveryMigratesAndSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	session, admin := signIn(t, s, "register", "管理员")
	call(t, s, "save", map[string]any{
		"session": session, "kind": "preference", "key": "speed", "value": map[string]any{"value": 1.5},
	})
	// Recreate the schema as it existed before persisted sessions.
	if _, err := s.db.Exec(`DROP TABLE login_recovery; DROP TABLE adult_access; PRAGMA user_version=1;`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	signedIn := call(t, s, "login", map[string]any{
		"name": admin.Name, "password": "password123", "remember": true,
	}).(map[string]any)
	credential := signedIn["credential"].(string)
	var stored []byte
	if err := s.db.QueryRow(`SELECT digest FROM login_recovery WHERE user_id=?`, admin.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, recoveryDigest(credential)) || bytes.Equal(stored, []byte(credential)) {
		t.Fatal("invalid persisted digest")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = openStore(t, path)
	requireRevoked(t, s, signedIn["session"].(string))
	restored := call(t, s, "restoreSession", map[string]any{"credential": credential}).(map[string]any)
	if restored["user"].(User).ID != admin.ID || restored["credential"] != nil {
		t.Fatal("restoration selected the wrong account or returned its credential")
	}
	session = restored["session"].(string)
	if records := call(t, s, "library", map[string]any{"session": session}).(map[string]any)["items"].([]Record); len(records) != 1 {
		t.Fatalf("migration changed library size: %d", len(records))
	}
	call(t, s, "logout", map[string]any{"session": session})
	requireInvalidRecovery(t, s, credential)
}

func TestRecoveryReplaceAndDisable(t *testing.T) {
	s := newStore(t)
	remember := func(action, name string) map[string]any {
		return call(t, s, action, map[string]any{"name": name, "password": "password123", "remember": true}).(map[string]any)
	}
	admin := remember("register", "管理员")
	member := remember("register", "读者")
	adminToken, memberToken := admin["credential"].(string), member["credential"].(string)
	requireInvalidRecovery(t, s, adminToken)
	older := remember("login", "读者")
	requireInvalidRecovery(t, s, memberToken)
	call(t, s, "logout", map[string]any{"session": member["session"]})
	credential := older["credential"].(string)
	change := map[string]any{
		"session": admin["session"], "id": older["user"].(User).ID,
		"disabled": false, "admin": false, "download": true, "sources": []string{"playlet"},
	}
	call(t, s, "updateUser", change)
	restored := call(t, s, "restoreSession", map[string]any{"credential": credential}).(map[string]any)
	user := restored["user"].(User)
	if !user.Download || user.Can("hongguo") || user.Adult {
		t.Fatalf("restored stale permissions: %+v", user)
	}
	change["disabled"] = true
	call(t, s, "updateUser", change)
	change["disabled"] = false
	call(t, s, "updateUser", change)
	requireRevoked(t, s, restored["session"].(string))
	requireInvalidRecovery(t, s, credential)
}

func requireInvalidRecovery(t *testing.T, s *Store, credential string) {
	t.Helper()
	if _, err := s.Handle("restoreSession", map[string]any{"credential": credential}); !errors.Is(err, ErrSession) {
		t.Fatalf("expected rejected credential: %v", err)
	}
}
