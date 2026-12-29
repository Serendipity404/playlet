package source

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxSessionCookie    = 32 << 10
	maxSessionUserAgent = 2 << 10
	maxSessionFile      = 1 << 20
)

// WebSession is a locally saved browser-verification session for a source
// (cookie header and User-Agent captured from the in-app WebView). It is kept
// beside installed modules, never written to logs or LAN sync.
type WebSession struct {
	Cookie    string `json:"cookie,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	SavedAt   int64  `json:"savedAt,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

// WebSessionStatus is the redacted view returned to clients.
type WebSessionStatus struct {
	Verified  bool  `json:"verified"`
	SavedAt   int64 `json:"savedAt,omitempty"`
	ExpiresAt int64 `json:"expiresAt,omitempty"`
}

// Valid reports whether the session still has a cookie and has not expired.
func (s WebSession) Valid(now time.Time) bool {
	if strings.TrimSpace(s.Cookie) == "" {
		return false
	}
	return s.ExpiresAt <= 0 || now.UnixMilli() < s.ExpiresAt
}

func validSessionField(value string) bool {
	return !strings.ContainsAny(value, "\r\n\x00")
}

func normalizeSession(cookie, userAgent string, expiresAt int64, now time.Time) (WebSession, error) {
	if !validSessionField(cookie) || !validSessionField(userAgent) {
		return WebSession{}, errors.New("验证会话包含无效字符")
	}
	cookie = strings.TrimSpace(cookie)
	userAgent = strings.TrimSpace(userAgent)
	if cookie == "" {
		return WebSession{}, errors.New("验证 Cookie 为空")
	}
	if len(cookie) > maxSessionCookie {
		return WebSession{}, errors.New("验证 Cookie 过长")
	}
	if len(userAgent) > maxSessionUserAgent {
		return WebSession{}, errors.New("User-Agent 过长")
	}
	if expiresAt < 0 {
		return WebSession{}, errors.New("验证会话过期时间无效")
	}
	if expiresAt > 0 && expiresAt <= now.UnixMilli() {
		return WebSession{}, errors.New("验证会话已过期，请重新验证")
	}
	return WebSession{
		Cookie: cookie, UserAgent: userAgent,
		SavedAt: now.UnixMilli(), ExpiresAt: expiresAt,
	}, nil
}

func sessionFilePath(dir string) string { return filepath.Join(dir, "sessions.json") }

func (e *Engine) loadSessions() {
	if e.family {
		return
	}
	data, err := os.ReadFile(sessionFilePath(e.dir))
	if err != nil || len(data) > maxSessionFile {
		return
	}
	var saved map[string]WebSession
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	now := time.Now()
	loaded := map[string]WebSession{}
	for id, session := range saved {
		if !ValidID(id) || len(session.Cookie) > maxSessionCookie ||
			len(session.UserAgent) > maxSessionUserAgent ||
			!validSessionField(session.Cookie) || !validSessionField(session.UserAgent) ||
			strings.TrimSpace(session.Cookie) == "" {
			continue
		}
		if session.ExpiresAt > 0 && session.ExpiresAt <= now.UnixMilli() {
			continue
		}
		if session.SavedAt <= 0 {
			session.SavedAt = now.UnixMilli()
		}
		loaded[id] = session
	}
	e.sessionMu.Lock()
	e.sessions = loaded
	e.sessionMu.Unlock()
}

// saveSessionsLocked persists the session map; caller holds sessionMu.
func (e *Engine) saveSessionsLocked() error {
	if e.family {
		return errors.New("家庭版不支持站源验证会话")
	}
	data, err := json.Marshal(e.sessions)
	if err != nil {
		return err
	}
	if len(data) > maxSessionFile {
		return errors.New("站源验证会话文件过大")
	}
	return writeFileAtomic(sessionFilePath(e.dir), data, 0o600)
}

// SaveWebSession stores a verification session for an installed, allowed source.
func (e *Engine) SaveWebSession(id string, cookie, userAgent string, expiresAt int64) (WebSessionStatus, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.family {
		return WebSessionStatus{}, errors.New("家庭版不支持站源验证会话")
	}
	inst, ok := e.installed[id]
	if !ok || (!e.adultAllowed() && inst.Manifest.Adult) {
		return WebSessionStatus{}, errors.New("站源不存在")
	}
	session, err := normalizeSession(cookie, userAgent, expiresAt, time.Now())
	if err != nil {
		return WebSessionStatus{}, err
	}
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if e.sessions == nil {
		e.sessions = map[string]WebSession{}
	}
	e.sessions[id] = session
	if err := e.saveSessionsLocked(); err != nil {
		delete(e.sessions, id)
		return WebSessionStatus{}, errors.New("无法保存站源验证会话")
	}
	return WebSessionStatus{Verified: true, SavedAt: session.SavedAt, ExpiresAt: session.ExpiresAt}, nil
}

// SessionStatus returns a redacted status for a source's verification session.
func (e *Engine) SessionStatus(id string) WebSessionStatus {
	e.sessionMu.RLock()
	session, ok := e.sessions[id]
	e.sessionMu.RUnlock()
	if !ok {
		return WebSessionStatus{}
	}
	now := time.Now()
	return WebSessionStatus{
		Verified: session.Valid(now), SavedAt: session.SavedAt, ExpiresAt: session.ExpiresAt,
	}
}

// ClearWebSession removes one source's verification session.
func (e *Engine) ClearWebSession(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.clearWebSessionLocked(id)
}

// clearWebSessionLocked removes one session while the caller already holds e.mu.
func (e *Engine) clearWebSessionLocked(id string) error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if _, ok := e.sessions[id]; !ok {
		return nil
	}
	delete(e.sessions, id)
	if len(e.sessions) == 0 && e.family {
		return nil
	}
	if err := e.saveSessionsLocked(); err != nil {
		return errors.New("无法清除站源验证会话")
	}
	return nil
}

// ClearWebSessions removes all saved verification sessions (logout/disable).
func (e *Engine) ClearWebSessions() error {
	e.sessionMu.Lock()
	defer e.sessionMu.Unlock()
	if len(e.sessions) == 0 {
		return nil
	}
	e.sessions = map[string]WebSession{}
	if err := e.saveSessionsLocked(); err != nil {
		return errors.New("无法清除站源验证会话")
	}
	return nil
}

// sessionFor is used by a module runtime for manifest-host requests only.
func (e *Engine) sessionFor(id string) WebSession {
	e.sessionMu.RLock()
	session := e.sessions[id]
	e.sessionMu.RUnlock()
	if !session.Valid(time.Now()) {
		return WebSession{}
	}
	return session
}

func (e *Engine) setRuntimeSession(rt *Runtime, id string) {
	rt.SetWebSessionProvider(func() WebSession { return e.sessionFor(id) })
}
