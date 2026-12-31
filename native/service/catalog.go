package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	catalogTTL      = 30 * time.Second
	catalogCapacity = 64
	catalogMaxReply = 256 << 10
)

type catalogKey struct {
	owner, source, query, category string
	page                           int
}

type catalogReply struct {
	body    string
	expires time.Time
}

type catalogRead struct {
	done chan struct{}
	body string
	err  error
}

type catalogCache struct {
	mu      sync.Mutex
	replies map[catalogKey]catalogReply
	pending map[catalogKey]*catalogRead
}

func (c *catalogCache) clear() {
	c.mu.Lock()
	c.replies, c.pending = nil, nil
	c.mu.Unlock()
}

func (c *catalogCache) get(ctx context.Context, key catalogKey, force bool, fetch func(context.Context) (string, error)) (string, error) {
	for {
		c.mu.Lock()
		if cached, ok := c.replies[key]; ok && !force && time.Now().Before(cached.expires) {
			c.mu.Unlock()
			return cached.body, nil
		}
		if active := c.pending[key]; active != nil {
			c.mu.Unlock()
			select {
			case <-active.done:
				if !errors.Is(active.err, context.Canceled) {
					return active.body, active.err
				}
			case <-ctx.Done():
				return "", ctx.Err()
			}
			continue
		}
		if c.pending == nil {
			c.pending = make(map[catalogKey]*catalogRead)
		}
		delete(c.replies, key)
		active := &catalogRead{done: make(chan struct{})}
		c.pending[key] = active
		c.mu.Unlock()
		return c.fetch(ctx, key, active, fetch)
	}
}

func (c *catalogCache) fetch(ctx context.Context, key catalogKey, active *catalogRead, fetch func(context.Context) (string, error)) (string, error) {
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		defer close(active.done)
		if c.pending[key] != active {
			return
		}
		delete(c.pending, key)
		if active.err != nil || active.body == "" || len(active.body) > catalogMaxReply {
			return
		}
		c.remember(key, active.body)
	}()
	active.body, active.err = fetch(ctx)
	if ctx.Err() != nil {
		active.body, active.err = "", ctx.Err()
	}
	return active.body, active.err
}

func (c *catalogCache) remember(key catalogKey, body string) {
	if c.replies == nil {
		c.replies = make(map[catalogKey]catalogReply)
	}
	if len(c.replies) >= catalogCapacity {
		var oldest catalogKey
		var expires time.Time
		for k, entry := range c.replies {
			if expires.IsZero() || entry.expires.Before(expires) {
				oldest, expires = k, entry.expires
			}
		}
		delete(c.replies, oldest)
	}
	c.replies[key] = catalogReply{body: body, expires: time.Now().Add(catalogTTL)}
}

func (a *application) catalogRequest(ctx context.Context, p Params, source string) string {
	key := catalogKey{
		owner: text(p, "session"), source: source, query: strings.TrimSpace(text(p, "query")),
		category: text(p, "category"), page: max(1, int(numberValue(p["page"]))),
	}
	body, err := a.catalog.get(ctx, key, p["force"] == true, func(ctx context.Context) (string, error) {
		data, err := a.eng.Catalog(ctx, key.source, key.query, key.category, key.page)
		if err != nil {
			return "", err
		}
		data["source"] = source
		return result(data, nil), nil
	})
	if err != nil {
		return result(nil, err)
	}
	return body
}
