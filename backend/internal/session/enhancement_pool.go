package session

// Per-user enhancement connection pool (Phase 5, behind ZIFLO_ENHANCEMENT_POOL).
//
// One pooled Live connection per user session, reused across sequential
// enhancement passes to skip the ~700ms setup handshake. Idle timeout closes
// a quiet connection; max lifetime bounds a long session; concurrent passes
// never share a connection (the second dials fresh) so turns stay isolated.
//
// Disabled by default: when cfg.EnhancementPool is false the pool is nil and
// every pass dials fresh (current behavior, unchanged).

import (
	"context"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"ziflo/backend/internal/gemini"
)

const (
	enhancementPoolIdleTimeout = 60 * time.Second
	enhancementPoolMaxLifetime = 5 * time.Minute
)

type enhancementConnPool struct {
	mu       sync.Mutex
	conn     *websocket.Conn
	inUse    bool
	lastUsed time.Time
	bornAt   time.Time
	client   *gemini.Client
	dial     func(ctx context.Context) (*websocket.Conn, error)
}

// newEnhancementConnPool builds a per-session pool bound to one gemini client.
// dial opens a fresh enhancement connection; in tests it is a stub.
func newEnhancementConnPool(client *gemini.Client, dial func(ctx context.Context) (*websocket.Conn, error)) *enhancementConnPool {
	return &enhancementConnPool{client: client, dial: dial}
}

// acquire returns a healthy pooled connection or dials fresh. Concurrent
// callers never share: when the pooled conn is in use, a fresh conn is dialed
// and returned with reuse=false semantics (released by closing).
func (p *enhancementConnPool) acquire(ctx context.Context) (*websocket.Conn, error) {
	p.mu.Lock()
	if p.conn != nil && !p.inUse {
		now := time.Now()
		if now.Sub(p.lastUsed) < enhancementPoolIdleTimeout && now.Sub(p.bornAt) < enhancementPoolMaxLifetime {
			p.inUse = true
			conn := p.conn
			p.mu.Unlock()
			return conn, nil
		}
		// Stale: drop it and dial fresh below.
		stale := p.conn
		p.conn = nil
		p.mu.Unlock()
		_ = stale.Close()
	} else {
		p.mu.Unlock()
	}
	// Pooled conn busy or absent: dial fresh. If the pool slot is free, the
	// fresh conn becomes the pooled one; otherwise it is single-use.
	if p.dial != nil {
		conn, err := p.dial(ctx)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		if p.conn == nil && !p.inUse {
			p.conn = conn
			p.inUse = true
			p.lastUsed = time.Now()
			if p.bornAt.IsZero() {
				p.bornAt = p.lastUsed
			}
		}
		// If another goroutine filled the slot, this conn stays single-use.
		singleUse := p.conn != conn
		p.mu.Unlock()
		if singleUse {
			return conn, nil
		}
		return conn, nil
	}
	return nil, context.Canceled
}

// release returns a connection to the pool (reuse=true) or closes it.
// Single-use overflow connections are always closed.
func (p *enhancementConnPool) release(conn *websocket.Conn, reuse bool) {
	if conn == nil || p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn == conn {
		if !reuse {
			_ = conn.Close()
			p.conn = nil
			p.inUse = false
			p.bornAt = time.Time{}
			return
		}
		p.inUse = false
		p.lastUsed = time.Now()
		if p.bornAt.IsZero() {
			p.bornAt = p.lastUsed
		}
		return
	}
	// Overflow single-use conn: never pooled.
	_ = conn.Close()
}

// close shuts the pooled connection down (session close path).
func (p *enhancementConnPool) close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	conn := p.conn
	p.conn = nil
	p.inUse = false
	p.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}
