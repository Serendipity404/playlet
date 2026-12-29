package service

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSourceSessionActionsAndAdultScope(t *testing.T) {
	_, owner := openPersonal(t)
	guest := invoke(t, "", Params{"action": "register", "name": "guest", "password": "test-user-B"})["session"].(string)
	zipData := moduleZip(t, true)
	invoke(t, owner, Params{"action": "adultSetup", "pin": "1234", "confirm18": true})
	preview := invoke(t, owner, Params{"action": "prepareModule", "zip": zipData})
	invoke(t, owner, Params{"action": "installModule", "token": preview["token"]})

	expires := time.Now().Add(time.Hour).UnixMilli()
	rejectedWith(t, guest, Params{"action": "sourceSessionSave", "source": "sample", "cookie": "cf_clearance=abc", "userAgent": "WebView/1", "expiresAt": expires})
	rejectedWith(t, guest, Params{"action": "sourceSessionStatus", "source": "sample"})
	saved := invoke(t, owner, Params{"action": "sourceSessionSave", "source": "sample", "cookie": "cf_clearance=top-secret", "userAgent": "WebView/1", "expiresAt": expires})
	if saved["verified"] != true || saved["expiresAt"] != float64(expires) {
		t.Fatalf("sourceSessionSave = %+v", saved)
	}
	if text(saved, "cookie") != "" || strings.Contains(fmt.Sprint(saved), "top-secret") {
		t.Fatalf("session save response leaked cookie: %+v", saved)
	}
	status := invoke(t, owner, Params{"action": "sourceSessionStatus", "source": "sample"})
	if status["verified"] != true || strings.Contains(fmt.Sprint(status), "top-secret") || status["userAgent"] != nil {
		t.Fatalf("sourceSessionStatus = %+v", status)
	}
	rejectedWith(t, owner, Params{"action": "sourceSessionSave", "source": "sample", "cookie": "cf_clearance=bad\nvalue", "userAgent": "WebView/1"})
	cleared := invoke(t, owner, Params{"action": "sourceSessionClear", "source": "sample"})
	if cleared["verified"] != false {
		t.Fatalf("sourceSessionClear = %+v", cleared)
	}
	if invoke(t, owner, Params{"action": "sourceSessionStatus", "source": "sample"})["verified"] != false {
		t.Fatal("session still verified after clear")
	}

	if invoke(t, owner, Params{"action": "sourceSessionSave", "source": "sample", "cookie": "cf_clearance=top-secret2", "userAgent": "WebView/2", "expiresAt": expires})["verified"] != true {
		t.Fatal("resave failed")
	}
	invoke(t, owner, Params{"action": "adultLock"})
	rejectedWith(t, owner, Params{"action": "sourceSessionStatus", "source": "sample"})
	invoke(t, owner, Params{"action": "adultUnlock", "pin": "1234", "confirm18": true})
	if invoke(t, owner, Params{"action": "sourceSessionStatus", "source": "sample"})["verified"] != false {
		t.Fatal("lock did not clear verification sessions")
	}
}

func TestSourceSessionFamilyDenied(t *testing.T) {
	resetTestRoot()
	previous := Channel
	Channel = "family"
	t.Cleanup(func() { resetTestRoot(); Channel = previous })
	dir := t.TempDir()
	invoke(t, "", Params{"action": "initialize", "root": dir})
	session := signAdmin(t, "register")
	for _, action := range []string{"sourceSessionSave", "sourceSessionClear", "sourceSessionStatus"} {
		rejectedWith(t, session, Params{"action": action, "source": "hongguo", "cookie": "cf_clearance=abc", "userAgent": "WebView/1"})
	}
}
