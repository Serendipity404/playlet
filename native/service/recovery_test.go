package service

import (
	"encoding/json"
	"testing"
)

func TestRestoreLocalSession(t *testing.T) {
	resetTestRoot()
	t.Cleanup(resetTestRoot)
	dir := t.TempDir()
	initialize := Params{"action": "initialize", "root": dir}
	info := invokeRaw(t, "", initialize)
	login := invokeRaw(t, "", Params{"action": "register", "name": "admin", "password": "test-user-A", "remember": true})
	session := login["session"].(string)
	if info["channel"] == "personal" {
		invoke(t, session, Params{"action": "adultSetup", "pin": "1234"})
		invoke(t, session, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	}
	resetTestRoot()
	invokeRaw(t, "", initialize)
	restore := Params{"action": "restoreSession", "credential": login["credential"]}
	resumed := invoke(t, "", restore)
	active := resumed["session"].(string)
	if active == session || resumed["credential"] != nil || objectMap(resumed["user"])["name"] != "admin" {
		t.Fatal("unexpected restored session")
	}
	if status := invoke(t, active, Params{"action": "adultStatus"}); status["unlocked"] != (info["channel"] == "personal") {
		t.Fatal("restored adult status mismatch")
	}
	invoke(t, active, Params{"action": "library"})
	logout := invoke(t, active, Params{"action": "logout", "remember": true})
	if logout["credentialRevoked"] != true {
		t.Fatal("logout did not revoke the saved login")
	}
	payload, _ := json.Marshal(restore)
	var reply Params
	if err := json.Unmarshal([]byte(Request(string(payload))), &reply); err != nil || reply["ok"] != false || reply["code"] != "session_invalid" {
		t.Fatal("revoked credential did not report an invalid session")
	}
}
