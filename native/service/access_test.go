package service

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func openPersonal(t *testing.T) (string, string) {
	t.Helper()
	if Channel == "family" {
		t.Skip("personal build only")
	}
	resetTestRoot()
	t.Cleanup(resetTestRoot)
	dir := t.TempDir()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	return dir, signAdmin(t, "register")
}

func signAdmin(t *testing.T, action string) string {
	t.Helper()
	return invoke(t, "", Params{"action": action, "name": "admin", "password": "test-user-A"})["session"].(string)
}

func TestLinkedFamilyCannotBeDowngraded(t *testing.T) {
	resetTestRoot()
	previous := Channel
	Channel = "family"
	t.Cleanup(func() { resetTestRoot(); Channel = previous })
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		r := invoke(t, "", Params{"action": "initialize", "root": dir, "family": false, "channel": "personal"})
		if r["channel"] != "family" {
			t.Fatal(r)
		}
	}
	session := signAdmin(t, "register")
	for _, action := range []string{"adultSetup", "adultUnlock", "addSource", "removeSource", "customSources", "prepareModule", "exportModule", "addModuleRepository", "setModuleRepositoryEnabled", "removeModuleRepository"} {
		rejectedWith(t, session, Params{"action": action, "source": "hongguo", "pin": "1234", "confirm18": true, "zip": moduleZip(t, true), "family": false})
	}
}

func moduleZip(t *testing.T, adult bool) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(f).Encode(Params{"id": "sample", "adult": adult, "name": "Sample", "version": "1.0.0", "apiVersion": 1, "hosts": []string{"example.org"}}); err != nil {
		t.Fatal(err)
	}
	f, err = zw.Create("main.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(`defineSource({list:function(){return {items:[]}},detail:function(){return {}},resolve:function(){return {}}});`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestSessionAdultAccessAndLibrary(t *testing.T) {
	dir, owner := openPersonal(t)
	other := signAdmin(t, "login")
	guest := invoke(t, "", Params{"action": "register", "name": "guest", "password": "test-user-B"})["session"].(string)
	zipData := moduleZip(t, true)
	rejectedWith(t, owner, Params{"action": "prepareModule", "zip": zipData})
	setup := invoke(t, owner, Params{"action": "adultSetup", "pin": "1234", "confirm18": true})
	if setup["unlocked"] != true {
		t.Fatal(setup)
	}
	preview := invoke(t, owner, Params{"action": "prepareModule", "zip": zipData})
	if preview["adult"] != true || preview["hosts"] == nil {
		t.Fatal(preview)
	}
	install := Params{"action": "installModule", "token": preview["token"]}
	rejectedWith(t, other, install)
	invoke(t, owner, Params{"action": "adultLock"})
	rejectedWith(t, owner, install)
	invoke(t, owner, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	preview = invoke(t, owner, Params{"action": "prepareModule", "zip": zipData})
	invoke(t, owner, Params{"action": "installModule", "token": preview["token"]})
	rejectedWith(t, owner, install)
	exported := invoke(t, owner, Params{"action": "exportModule", "source": "sample"})
	if text(exported, "zip") == "" {
		t.Fatal("empty ZIP export")
	}
	drama := Params{"id": "sample:1", "source": "sample", "title": "private"}
	for _, kind := range []string{"favorite", "follow"} {
		invoke(t, owner, Params{"action": "save", "kind": kind, "key": "sample:1", "value": Params{"drama": drama}})
	}
	invoke(t, owner, Params{"action": "save", "kind": "preference", "key": "source", "value": Params{"value": "sample"}})
	invoke(t, owner, Params{"action": "save", "kind": "progress", "key": "sample:1:2", "value": Params{"drama": drama, "chapterId": "sample:1:2", "index": 2, "positionMs": 100, "durationMs": 500}})
	if len(items(invoke(t, owner, Params{"action": "library"}))) != 4 {
		t.Fatal("missing library records")
	}
	for _, session := range []string{other, guest} {
		if invoke(t, session, Params{"action": "adultStatus"})["unlocked"] != false {
			t.Fatal("shared unlock")
		}
		for _, row := range itemsMap(invoke(t, session, Params{"action": "sources"})) {
			if row["id"] == "sample" {
				t.Fatal("source leaked")
			}
		}
		for _, action := range []string{"exportModule", "disableModule", "uninstallModule", "sourceAccount", "catalog"} {
			rejectedWith(t, session, Params{"action": action, "source": "sample"})
		}
		rejectedWith(t, session, Params{"action": "save", "kind": "favorite", "key": "sample:1", "value": Params{"drama": drama}})
		if len(items(invoke(t, session, Params{"action": "library"}))) != 0 {
			t.Fatal("history leaked")
		}
		if rows, err := root.Load().db.Snapshot(session); err != nil || len(rows) != 0 {
			t.Fatal("sync leaked", err, rows)
		}
	}
	invoke(t, other, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	invoke(t, owner, Params{"action": "adultLock"})
	if len(items(invoke(t, owner, Params{"action": "library"}))) != 0 {
		t.Fatal("lock did not hide history")
	}
	if len(items(invoke(t, other, Params{"action": "library"}))) != 4 {
		t.Fatal("lock affected another session")
	}
	invoke(t, other, Params{"action": "logout"})
	if root.Load().eng.AdultUnlocked() {
		t.Fatal("logout left engine unlocked")
	}
	resetTestRoot()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	owner = signAdmin(t, "login")
	state := invoke(t, owner, Params{"action": "adultStatus"})
	if state["configured"] != true || state["unlocked"] != false {
		t.Fatal(state)
	}
	rejectedWith(t, owner, Params{"action": "adultSetup", "pin": "9999", "confirm18": true})
	invoke(t, owner, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	if len(items(invoke(t, owner, Params{"action": "library"}))) != 4 {
		t.Fatal("unlock lost saved records")
	}
}

func TestFailedPINSaveDoesNotGrantAccess(t *testing.T) {
	dir, session := openPersonal(t)
	if err := os.Mkdir(filepath.Join(dir, "preferences.json"), 0700); err != nil {
		t.Fatal(err)
	}
	rejectedWith(t, session, Params{"action": "adultSetup", "pin": "1234", "confirm18": true})
	state := invoke(t, session, Params{"action": "adultStatus"})
	if state["configured"] != false || state["unlocked"] != false {
		t.Fatal(state)
	}
}
