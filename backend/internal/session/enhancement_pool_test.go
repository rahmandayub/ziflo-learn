package session

// Phase 5 pool isolation: concurrent passes never share a connection,
// idle/stale connections are dropped, and close releases everything.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testWSServer(t *testing.T) (string, func()) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	return wsURL, func() {}
}

func TestPoolIsolatesConcurrentPasses(t *testing.T) {
	wsURL, _ := testWSServer(t)
	dial := func(ctx context.Context) (*websocket.Conn, error) {
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
		return conn, err
	}
	p := newEnhancementConnPool(nil, dial)
	ctx := context.Background()

	c1, err := p.acquire(ctx)
	if err != nil || c1 == nil {
		t.Fatalf("first acquire failed: %v", err)
	}
	// While c1 is checked out, the next acquire must NOT return c1.
	c2, err := p.acquire(ctx)
	if err != nil || c2 == nil {
		t.Fatalf("second acquire failed: %v", err)
	}
	if c1 == c2 {
		t.Error("concurrent passes must not share a connection")
	}
	// Release both; the pooled slot keeps one, overflow is closed.
	p.release(c1, true)
	p.release(c2, true)
	c3, err := p.acquire(ctx)
	if err != nil || c3 == nil {
		t.Fatalf("re-acquire failed: %v", err)
	}
	p.release(c3, true)
	p.close()
}

func TestPoolDropsStaleConnections(t *testing.T) {
	wsURL, _ := testWSServer(t)
	dial := func(ctx context.Context) (*websocket.Conn, error) {
		conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
		return conn, err
	}
	p := newEnhancementConnPool(nil, dial)
	ctx := context.Background()
	c1, err := p.acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	p.release(c1, true)
	// Force staleness past idle timeout and max lifetime.
	p.mu.Lock()
	p.lastUsed = time.Now().Add(-2 * enhancementPoolIdleTimeout)
	p.mu.Unlock()
	c2, err := p.acquire(ctx)
	if err != nil || c2 == nil {
		t.Fatalf("stale acquire failed: %v", err)
	}
	if c1 == c2 {
		t.Error("stale connection must be dropped, not reused")
	}
	p.release(c2, true)
	p.close()
}
