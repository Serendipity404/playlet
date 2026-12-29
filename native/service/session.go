package service

import (
	"errors"

	"playlet/source"
	"playlet/store"
)

// sourceSession manages locally saved WebView verification sessions for a
// source. The cookie is never echoed back; status only exposes timestamps.
func (a *application) sourceSession(action string, p Params, user store.User) string {
	src := text(p, "source")
	if src == "" || !source.ValidID(src) {
		return fail("缺少站源")
	}
	if a.channel == "family" {
		return result(nil, denied)
	}
	if !a.canUseSource(user, src) {
		return result(nil, denied)
	}
	switch action {
	case "sourceSessionSave":
		expiresAt := int64(numberValue(p["expiresAt"]))
		status, err := a.eng.Sources().SaveWebSession(src, text(p, "cookie"), text(p, "userAgent"), expiresAt)
		if err != nil {
			return result(nil, err)
		}
		return result(status, nil)
	case "sourceSessionClear":
		if err := a.eng.Sources().ClearWebSession(src); err != nil {
			return result(nil, err)
		}
		return result(Params{"verified": false}, nil)
	case "sourceSessionStatus":
		return result(a.eng.Sources().SessionStatus(src), nil)
	}
	return result(nil, errors.New("不支持此操作"))
}
