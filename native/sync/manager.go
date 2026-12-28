// Package lansync pairs two local sessions for a single encrypted library exchange.
package lansync

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"playlet/store"
)

const lifetime = 2 * time.Minute

// Manager keeps pairing codes, confirmations and results scoped to the login
// that started them. No session identifier goes on the wire.
type Manager struct {
	db       *store.Store
	mu       sync.Mutex
	pairs    map[string]*pairing
	loopback bool // only enabled by local tests
	ttl      time.Duration
}

type pairing struct {
	state, code, check, message string
	ctx                         context.Context
	cancel                      context.CancelFunc
	confirmed                   chan struct{}
	listener                    net.Listener
	conn                        net.Conn
}

func New(db *store.Store) *Manager {
	return &Manager{db: db, pairs: make(map[string]*pairing), ttl: lifetime}
}

// All changes to a pairing's public state and socket ownership hold m.mu.
func (p *pairing) status() map[string]any {
	if p == nil {
		return map[string]any{"state": "idle"}
	}
	s := map[string]any{"state": p.state}
	if p.code != "" {
		s["code"] = p.code
	}
	if p.check != "" {
		s["check"] = p.check
	}
	if p.message != "" {
		s["error"] = p.message
	}
	if p.ctx != nil && p.ctx.Err() == nil {
		deadline, _ := p.ctx.Deadline()
		s["expires"] = deadline.UnixMilli()
	}
	return s
}

func (p *pairing) stop() {
	if p.cancel != nil {
		p.cancel()
	}
	if p.listener != nil {
		p.listener.Close()
	}
	if p.conn != nil {
		p.conn.Close()
	}
	p.code, p.check = "", ""
}

// Cancel also works after the store has revoked the session on logout.
func (m *Manager) Cancel(session string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelLocked(session)
}

func (m *Manager) cancelLocked(session string) {
	if p := m.pairs[session]; p != nil {
		p.stop()
		delete(m.pairs, session)
	}
}

func (m *Manager) Handle(action, session, code string) (any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := m.db.User(session); err != nil {
		m.cancelLocked(session)
		return nil, err
	}
	p := m.pairs[session]
	switch action {
	case "syncStart", "syncJoin":
		m.cancelLocked(session)
		p = &pairing{confirmed: make(chan struct{})}
		m.pairs[session] = p
		var invite invitation
		var err error
		var host *hostConfig
		if action == "syncStart" {
			p.state = "waiting"
			host, invite, err = listen(m.loopback, time.Now().Add(m.ttl))
			if err != nil {
				p.state, p.message = "failed", "无法开启局域网同步，请检查网络"
				break
			}
			p.listener, p.code = host.listener, invite.encode()
		} else {
			p.state = "connecting"
			invite, err = parseCode(code, m.loopback)
			if err != nil {
				p.state, p.message = "failed", "配对码无效或已过期"
				break
			}
		}
		p.ctx, p.cancel = context.WithDeadline(context.Background(), invite.deadline())
		go m.run(session, p, host, invite)
	case "syncConfirm":
		if p != nil && p.state == "confirm" && p.ctx.Err() == nil {
			select {
			case <-p.confirmed:
			default:
				close(p.confirmed)
			}
		}
	case "syncCancel":
		m.cancelLocked(session)
		p = nil
	case "syncStatus":
	default:
		return nil, errors.New("未知同步操作")
	}
	return p.status(), nil
}

func (m *Manager) run(session string, p *pairing, host *hostConfig, invite invitation) {
	err := m.exchange(session, p, host, invite)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairs[session] != p {
		return
	}
	expired := p.ctx.Err() == context.DeadlineExceeded
	p.stop()
	// Discard sockets and all pairing material before publishing the result.
	result := &pairing{state: "done"}
	if expired {
		result.state, result.message = "failed", "配对已过期，请重新配对"
	} else if err != nil {
		result.state, result.message = "failed", "同步失败，请重新配对"
	}
	m.pairs[session] = result
}
