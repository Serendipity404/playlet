package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func newStore(t *testing.T) *Store {
	t.Helper()
	return openStore(t, filepath.Join(t.TempDir(), "library.db"))
}

func call(t *testing.T, s *Store, action string, p map[string]any) any {
	t.Helper()
	result, err := s.Handle(action, p)
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return result
}

func signIn(t *testing.T, s *Store, action, name string) (string, User) {
	t.Helper()
	result := call(t, s, action, map[string]any{"name": name, "password": "password123"}).(map[string]any)
	token := result["session"].(string)
	if token == "" {
		t.Fatal("empty session")
	}
	return token, result["user"].(User)
}

func requireRevoked(t *testing.T, s *Store, token string) {
	t.Helper()
	if _, err := s.User(token); !errors.Is(err, ErrSession) {
		t.Fatalf("User: %v", err)
	}
	if _, err := s.Handle("library", map[string]any{"session": token}); !errors.Is(err, ErrSession) {
		t.Fatalf("library: %v", err)
	}
	if _, err := s.Snapshot(token); !errors.Is(err, ErrSession) {
		t.Fatalf("Snapshot: %v", err)
	}
	if err := s.Merge(token, nil); !errors.Is(err, ErrSession) {
		t.Fatalf("Merge: %v", err)
	}
}

func TestHandleAdminPermissionsAndRevocation(t *testing.T) {
	s := newStore(t)
	if exists, err := s.HasUsers(); err != nil || exists {
		t.Fatalf("initial users: %v %v", exists, err)
	}
	requireRevoked(t, s, "")
	a, admin := signIn(t, s, "register", "管理员")
	b, member := signIn(t, s, "register", "读者")
	if !admin.Admin || !admin.Download || member.Admin || member.Download || !member.Can("hongguo") || member.Can("") {
		t.Fatalf("defaults: %+v %+v", admin, member)
	}
	b2, _ := signIn(t, s, "login", member.Name)
	if b2 == b {
		t.Fatal("session reused")
	}
	change := map[string]any{"session": b, "id": float64(member.ID), "admin": true, "download": true, "sources": []any{"playlet"}, "disabled": false}
	for _, action := range []string{"users", "updateUser"} {
		if _, err := s.Handle(action, change); err == nil {
			t.Fatalf("member allowed %s", action)
		}
	}
	change["session"], change["admin"] = a, false
	call(t, s, "updateUser", change)
	me := call(t, s, "me", map[string]any{"session": b}).(User)
	if !me.Download || !me.Can("playlet") || me.Can("hongguo") || me.Admin {
		t.Fatalf("stale permissions: %+v", me)
	}
	change["sources"] = []any{}
	call(t, s, "updateUser", change)
	me, err := s.User(b2)
	if err != nil || me.Sources == nil || me.Can("playlet") {
		t.Fatalf("all sources disabled: %+v %v", me, err)
	}
	change["disabled"] = true
	call(t, s, "updateUser", change)
	if _, err := s.Handle("login", map[string]any{"name": member.Name, "password": "password123"}); err == nil {
		t.Fatal("disabled login")
	}
	users := call(t, s, "users", map[string]any{"session": a}).(map[string]any)["items"].([]User)
	if len(users) != 2 || !users[1].Disabled || users[1].Can("playlet") {
		t.Fatalf("users: %+v", users)
	}
	change["disabled"] = false
	call(t, s, "updateUser", change)
	requireRevoked(t, s, b)
	requireRevoked(t, s, b2)
	b3, _ := signIn(t, s, "login", member.Name)
	call(t, s, "logout", map[string]any{"session": b3})
	requireRevoked(t, s, b3)
}

func TestUpdateUserLastActiveAdmin(t *testing.T) {
	s := newStore(t)
	a, admin := signIn(t, s, "register", "a")
	b, member := signIn(t, s, "register", "b")
	change := map[string]any{"session": a, "id": admin.ID, "admin": false, "download": false, "sources": []string{}, "disabled": false}
	if _, err := s.Handle("updateUser", change); err == nil {
		t.Fatal("last admin demoted")
	}
	change["admin"], change["disabled"], change["id"] = true, true, member.ID
	call(t, s, "updateUser", change)
	change["id"] = admin.ID
	if _, err := s.Handle("updateUser", change); err == nil {
		t.Fatal("disabled admin counted toward minimum")
	}
	u, err := s.User(a)
	if err != nil || !u.Admin || !u.Download || !u.Can("playlet") {
		t.Fatalf("rollback: %+v %v", u, err)
	}
	change["id"], change["disabled"] = member.ID, false
	call(t, s, "updateUser", change)
	requireRevoked(t, s, b)
	change["id"], change["admin"] = admin.ID, false
	call(t, s, "updateUser", change)
	if _, err := s.Handle("users", change); err == nil {
		t.Fatal("demoted admin retained access")
	}
}

func TestAuthenticateValidationAndSalt(t *testing.T) {
	s := newStore(t)
	for _, p := range []map[string]any{
		{"name": "  ", "password": "12345678"}, {"name": strings.Repeat("名", 33), "password": "12345678"},
		{"name": "a", "password": "1234567"}, {"name": "a", "password": strings.Repeat("口", 129)},
	} {
		if _, err := s.Handle("register", p); err == nil {
			t.Fatal("invalid account accepted")
		}
	}
	a, _ := signIn(t, s, "register", "a")
	signIn(t, s, "register", "b")
	for _, action := range []string{"register", "login"} {
		if _, err := s.Handle(action, map[string]any{"name": " a ", "password": "incorrect"}); err == nil {
			t.Fatalf("accepted %s", action)
		}
	}
	var salts, hashes int
	if err := s.DB().QueryRow(`SELECT COUNT(DISTINCT salt), COUNT(DISTINCT password_hash) FROM users`).Scan(&salts, &hashes); err != nil || salts != 2 || hashes != 2 {
		t.Fatalf("salt/hash: %v %v %v", salts, hashes, err)
	}
	data, err := json.Marshal(call(t, s, "users", map[string]any{"session": a}))
	if err != nil || bytes.Contains(data, []byte("password")) || bytes.Contains(data, []byte("salt")) || bytes.Contains(data, []byte(a)) {
		t.Fatal("credentials in user list")
	}
}
