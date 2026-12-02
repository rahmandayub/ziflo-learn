package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/session"
)

func TestDrainEmptyRegistryReturnsImmediately(t *testing.T) {
	r := NewLiveRegistry()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	start := time.Now()
	r.Drain(ctx)
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("empty Drain took %v, expected immediate return", elapsed)
	}
	if !r.IsDraining() {
		t.Fatal("expected IsDraining() to be true after Drain")
	}
}

func TestDrainRefusesNewReserve(t *testing.T) {
	r := NewLiveRegistry()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r.Drain(ctx)

	if r.Reserve(uuid.New()) {
		t.Fatal("expected Reserve to fail closed while draining")
	}
}

func TestDrainIsIdempotentAndBounded(t *testing.T) {
	r := NewLiveRegistry()
	uid := uuid.New()
	if !r.Reserve(uid) {
		t.Fatal("initial Reserve failed")
	}
	var calls int
	var mu sync.Mutex
	r.trackWithDrain(uuid.New(), uid, func() {}, func() {
		mu.Lock()
		calls++
		mu.Unlock()
	})

	ctx1, cancel1 := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel1()
	r.Drain(ctx1)

	ctx2, cancel2 := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel2()
	r.Drain(ctx2)

	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("drain hook ran %d times, want 1 (idempotent)", got)
	}

	// Releasing after drain completes cleanly.
	r.Release(uid)
}

func TestDrainSendsFrameBeforeClose1001AndWaitsForRelease(t *testing.T) {
	r := NewLiveRegistry()
	uid := uuid.New()
	sid := uuid.New()
	if !r.Reserve(uid) {
		t.Fatal("Reserve failed")
	}

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	serverConnCh := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := upgrader.Upgrade(w, req, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		serverConnCh <- c
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	clientConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer clientConn.Close()

	serverConn := <-serverConnCh
	sess := session.NewSession(serverConn, &config.Config{}, "English", "Intermediate", "Aoede", "Kai", "")
	defer sess.Close()

	r.trackWithDrain(sid, uid, func() { _ = serverConn.Close() }, func() {
		sess.SendControlFrame(gemini.ServerMessage{Type: "error", Code: "server_draining"})
		sess.CloseGoingAway("server draining")
	})

	// Simulate handler releasing slightly after drain starts.
	go func() {
		time.Sleep(40 * time.Millisecond)
		r.Release(uid)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r.Drain(ctx)

	// Client must first receive the server_draining JSON frame, then close 1001.
	_ = clientConn.SetReadDeadline(time.Now().Add(time.Second))
	_, payload, err := clientConn.ReadMessage()
	if err != nil {
		t.Fatalf("expected server_draining frame before close, got err: %v", err)
	}
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		t.Fatalf("unmarshal frame: %v", err)
	}
	if msg["type"] != "error" || msg["code"] != "server_draining" {
		t.Fatalf("unexpected frame: %v", msg)
	}

	_, _, err = clientConn.ReadMessage()
	if !websocket.IsCloseError(err, websocket.CloseGoingAway) {
		t.Fatalf("expected WebSocket close 1001 (going away), got: %v", err)
	}
}

func TestReadyReturns503DuringDrain(t *testing.T) {
	cfg := testCfg()
	cfg.DatabaseURL = "postgres://unit-test"
	cfg.GeminiAPIKey = "AIza-dev-dummy"
	cfg.Env = "dev"

	h, deps := newHandlerWithDeps(cfg, nil, nil)

	req := httptest.NewRequest(http.MethodGet, "/ready", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("before drain: /ready status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	deps.live.Drain(ctx)

	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("during drain: /ready status = %d, want 503", rec2.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(rec2.Body).Decode(&body); err != nil {
		t.Fatalf("decode /ready body: %v", err)
	}
	if body["reason"] != "draining" {
		t.Fatalf("during drain: /ready reason = %q, want %q", body["reason"], "draining")
	}
}

func TestReserveRefusalBranchesDrainingVsAlreadyActive(t *testing.T) {
	h := newWSHarness(t, testCfg())
	cookie := h.register(t, "reserve-branch@example.com")
	h.storeTestKey(t, "reserve-branch@example.com")
	uid := userIDOf(t, h, "reserve-branch@example.com")

	// Branch 1: active reservation (not draining) -> call_already_active.
	if !h.deps.live.Reserve(uid) {
		t.Fatal("initial Reserve failed")
	}
	origin := h.deps.cfg.AllowedOrigins[0]
	conn1, _, err := h.dialWS(cookie, origin)
	if err != nil {
		t.Fatalf("dialWS (already active): %v", err)
	}
	defer conn1.Close()
	if got := readWSErrorCode(t, conn1); got != "call_already_active" {
		t.Fatalf("non-draining Reserve refusal = %q, want call_already_active", got)
	}
	h.deps.live.Release(uid)

	// Branch 2: draining -> server_draining.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	h.deps.live.Drain(ctx)

	conn2, _, err := h.dialWS(cookie, origin)
	if err != nil {
		t.Fatalf("dialWS (draining): %v", err)
	}
	defer conn2.Close()
	if got := readWSErrorCode(t, conn2); got != "server_draining" {
		t.Fatalf("draining Reserve refusal = %q, want server_draining", got)
	}
}
