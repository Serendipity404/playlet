package service

import "testing"

func TestAdultUnlockSurvivesRestartAndClearsOnLock(t *testing.T) {
	dir, owner := openPersonal(t)
	invoke(t, owner, Params{"action": "adultSetup", "pin": "1234", "confirm18": true})
	login := invoke(t, "", Params{"action": "login", "name": "admin", "password": "test-user-A", "remember": true})
	credential := text(login, "credential")
	if credential == "" {
		t.Fatal("missing recovery credential")
	}

	resetTestRoot()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	restored := invoke(t, "", Params{"action": "restoreSession", "credential": credential})
	session := text(restored, "session")
	if session == "" {
		t.Fatal("restoreSession did not return a session")
	}
	if root.Load().eng.AdultUnlocked() != true || invoke(t, session, Params{"action": "adultStatus"})["unlocked"] != true {
		t.Fatal("restart did not restore adult unlock")
	}

	invoke(t, session, Params{"action": "adultLock"})
	resetTestRoot()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	restored = invoke(t, "", Params{"action": "restoreSession", "credential": credential})
	session = text(restored, "session")
	if root.Load().eng.AdultUnlocked() || invoke(t, session, Params{"action": "adultStatus"})["unlocked"] != false {
		t.Fatal("manual lock was not persisted across restart")
	}

	invoke(t, session, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	if invoke(t, session, Params{"action": "adultStatus"})["unlocked"] != true {
		t.Fatal("unlock failed after restart")
	}
	invoke(t, session, Params{"action": "logout", "remember": true})
	resetTestRoot()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	login = invoke(t, "", Params{"action": "login", "name": "admin", "password": "test-user-A"})
	session = text(login, "session")
	if root.Load().eng.AdultUnlocked() || invoke(t, session, Params{"action": "adultStatus"})["unlocked"] != false {
		t.Fatal("logout did not clear persisted adult unlock")
	}
}
