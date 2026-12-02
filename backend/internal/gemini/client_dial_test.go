package gemini

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestConnectBoundsStalledHandshake(t *testing.T) {
	orig := dialTimeout
	dialTimeout = 100 * time.Millisecond
	t.Cleanup(func() { dialTimeout = orig })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	// Accept TCP connections but never send an HTTP/WebSocket handshake response.
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	t.Cleanup(func() {
		select {
		case c := <-accepted:
			_ = c.Close()
		default:
		}
	})

	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	client.endpointOverride = "ws://" + ln.Addr().String() + "/ws"

	start := time.Now()
	err = client.Connect(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		client.CloseSilently()
		t.Fatal("expected Connect to fail on stalled handshake, got nil")
	}
	if elapsed > time.Second {
		t.Fatalf("Connect took %v; expected bounded timeout near 100ms", elapsed)
	}
}

func TestConnectPreservesHandshakeStatusApiError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	client.endpointOverride = "ws" + strings.TrimPrefix(srv.URL, "http")

	err := client.Connect(context.Background())
	if err == nil {
		client.CloseSilently()
		t.Fatal("expected error on 403 handshake rejection")
	}
	if ClassifyProviderError(err) != ProviderErrorInvalidKey {
		t.Fatalf("ClassifyProviderError(%v) = %q, want %q", err, ClassifyProviderError(err), ProviderErrorInvalidKey)
	}
}

func TestSendSetupWithResumeBoundsStalledWrite(t *testing.T) {
	origSetup := setupWriteTimeout
	setupWriteTimeout = 100 * time.Millisecond
	t.Cleanup(func() { setupWriteTimeout = origSetup })

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	done := make(chan struct{})
	defer close(done)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		// Never read from c so the client's TCP send buffer fills and WriteJSON stalls.
		<-done
	}))
	defer srv.Close()

	client := NewClient("dummy-key", "models/gemini-3.8-live", "Aoede", ClientCallbacks{})
	client.endpointOverride = "ws" + strings.TrimPrefix(srv.URL, "http")

	if err := client.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.CloseSilently()

	// Shrink TCP send buffer if possible so it fills rapidly.
	if tc, ok := client.conn.UnderlyingConn().(*net.TCPConn); ok {
		_ = tc.SetWriteBuffer(1024)
	}

	start := time.Now()
	var writeErr error
	for i := 0; i < 2000; i++ {
		if writeErr = client.SendSetupWithResume("English", "Intermediate", "", "Kai", "", ""); writeErr != nil {
			break
		}
	}
	elapsed := time.Since(start)
	if writeErr == nil {
		t.Fatal("expected SendSetupWithResume to fail when peer stops reading")
	}
	var netErr net.Error
	if !errors.As(writeErr, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected timeout net.Error, got: %v", writeErr)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("SendSetupWithResume took %v; expected bounded timeout", elapsed)
	}
}
