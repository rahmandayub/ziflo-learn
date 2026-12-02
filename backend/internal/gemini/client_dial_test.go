package gemini

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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
