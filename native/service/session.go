package service

import (
	"errors"

	"playlet/source"
	"playlet/store"
)

const verificationSource = "supjav"

func (a *application) openVerificationProxy(user store.User, owner string) (Params, error) {
	if !user.Admin || a.channel == "family" || !a.canUseSource(user, verificationSource) {
		return nil, denied
	}
	a.verifyMu.Lock()
	defer a.verifyMu.Unlock()
	proxy, err := a.net.OpenWebProxy(verificationSource, func(host string) bool {
		return host == "supjav.com" || host == "www.supjav.com" || host == "challenges.cloudflare.com"
	})
	if err != nil {
		return nil, errors.New("无法启动官网验证代理")
	}
	if a.verify != nil {
		a.verify.Close()
	}
	a.verify, a.verifyOwner = proxy, owner
	return Params{"port": proxy.Port}, nil
}

func (a *application) closeVerificationProxy(owner string, port int) {
	a.verifyMu.Lock()
	defer a.verifyMu.Unlock()
	if a.verify != nil && a.verifyOwner == owner && (port == 0 || a.verify.Port == port) {
		a.verify.Close()
		a.verify, a.verifyOwner = nil, ""
	}
}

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
