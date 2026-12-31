package store

import (
	"path/filepath"
	"testing"
)

func TestAdultAccessPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	session, user := signIn(t, s, "register", "管理员")
	if !user.Admin || user.Adult {
		t.Fatalf("initial admin state: %+v", user)
	}
	if active, err := s.SetAdultAccess(session, true); err != nil || !active {
		t.Fatalf("unlock: active=%v err=%v", active, err)
	}
	if stored, err := s.User(session); err != nil || !stored.Adult {
		t.Fatalf("stored unlock not visible: %+v err=%v", stored, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	restored := call(t, s, "login", map[string]any{"name": "管理员", "password": "password123", "remember": true}).(map[string]any)
	restoredSession := restored["session"].(string)
	if stored := call(t, s, "me", map[string]any{"session": restoredSession}).(User); !stored.Adult {
		t.Fatal("login did not restore persisted adult access")
	}
	if active, err := s.SetAdultAccess(restoredSession, false); err != nil || active {
		t.Fatalf("lock: active=%v err=%v", active, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	signedIn := call(t, s, "login", map[string]any{"name": "管理员", "password": "password123"}).(map[string]any)
	if signedIn["user"].(User).Adult {
		t.Fatal("manual lock was not persisted")
	}
	lockedSession := signedIn["session"].(string)
	if active, err := s.SetAdultAccess(lockedSession, true); err != nil || !active {
		t.Fatalf("re-unlock: active=%v err=%v", active, err)
	}
	call(t, s, "logout", map[string]any{"session": lockedSession})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	again := call(t, s, "login", map[string]any{"name": "管理员", "password": "password123"}).(map[string]any)
	if again["user"].(User).Adult {
		t.Fatal("logout did not clear persisted adult access")
	}
}

func TestUpdateUserClearsAdultAccess(t *testing.T) {
	s := newStore(t)
	adminSession, _ := signIn(t, s, "register", "管理员")
	memberSession, member := signIn(t, s, "register", "成员")
	if active, err := s.SetAdultAccess(memberSession, true); err != nil || !active {
		t.Fatalf("initial member unlock: active=%v err=%v", active, err)
	}
	update := map[string]any{
		"session": adminSession, "id": member.ID,
		"disabled": false, "admin": true, "download": true, "sources": []string{"*"},
	}
	call(t, s, "updateUser", update)
	// updateUser's permission change clears the persisted record for non-admins.
	if active, err := s.SetAdultAccess(memberSession, true); err != nil || !active {
		t.Fatalf("member unlock after promotion: active=%v err=%v", active, err)
	}
	update["admin"] = false
	call(t, s, "updateUser", update)
	if count := adultRows(t, s, member.ID); count != 0 {
		t.Fatalf("demotion left persisted access rows: %d", count)
	}
	update["admin"] = true
	call(t, s, "updateUser", update)
	if active, err := s.SetAdultAccess(memberSession, true); err != nil || !active {
		t.Fatalf("member unlock before disable: active=%v err=%v", active, err)
	}
	update["disabled"] = true
	call(t, s, "updateUser", update)
	if count := adultRows(t, s, member.ID); count != 0 {
		t.Fatalf("disable left persisted access rows: %d", count)
	}
}

func TestAdultAccessMigrationFromV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DROP TABLE adult_access; PRAGMA user_version=2`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 3 {
		t.Fatalf("migration version: %d err=%v", version, err)
	}
	session, _ := signIn(t, s, "register", "管理员")
	if active, err := s.SetAdultAccess(session, true); err != nil || !active {
		t.Fatalf("migrated adult_access is unusable: active=%v err=%v", active, err)
	}
}

func adultRows(t *testing.T, s *Store, userID int64) int {
	t.Helper()
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM adult_access WHERE user_id=?`, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
