package gemini

// Transport helpers for the layer-2 enhancement call.
//
// The enhancement pass opens its own short-lived Live session, so it needs the
// dial / handshake / tool-call primitives without the session machinery in
// client.go (read loop, callbacks, reconnects). They live here so the audio
// client stays untouched by the v2 path.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
)

// liveEndpoint is the BidiGenerateContent WebSocket endpoint for this model.
func (c *Client) liveEndpoint() string {
	ep := fmt.Sprintf(LiveWSEndpoint, url.QueryEscape(c.apiKey))
	if err := ValidateEndpoint(ep); err != nil {
		panic(err)
	}
	return ep
}

// DialEnhancementConn opens a standalone enhancement connection for the
// session pool. Exported so the session owns reuse/idle/max-lifetime while
// the dial math stays here.
func (c *Client) DialEnhancementConn(ctx context.Context) (*websocket.Conn, error) {
	return c.dialLive(ctx)
}

// dialLive opens a standalone connection. It honours the caller's context so a
// cancelled turn cannot leave a socket open.
func (c *Client) dialLive(ctx context.Context) (*websocket.Conn, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, c.liveEndpoint(), nil)
	if err != nil {
		return nil, fmtErr("dial", err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
	}
	return conn, nil
}

// awaitSetup reads until setupComplete. Any server error is returned verbatim
// so the caller can log a precise reason.
func awaitSetup(ctx context.Context, conn *websocket.Conn) error {
	for {
		if err := ctx.Err(); err != nil {
			return fmtErr("setup", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return fmtErr("setup", err)
		}
		var f map[string]any
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		if _, ok := f["setupComplete"]; ok {
			return nil
		}
		if e, ok := f["error"]; ok {
			b, _ := json.Marshal(e)
			return fmtErr("setup", errors.New(string(b)))
		}
	}
}

// awaitToolArgs waits for a tool call named fn and returns its args.
//
// It acknowledges every call it sees, because the Live API expects a response
// for each one; leaving a call unanswered keeps the turn open until timeout.
// Audio and transcripts are ignored: this pass exists only for the tool call.
func awaitToolArgs(ctx context.Context, conn *websocket.Conn, fn string) (map[string]any, error) {
	args, _, err := awaitToolArgsWithTokens(ctx, conn, fn)
	return args, err
}

// awaitToolArgsWithTokens is awaitToolArgs plus measured usageMetadata
// totalTokenCount (never prompt+candidates). Returns running total of
// totalTokenCount seen before the tool call resolved.
func awaitToolArgsWithTokens(ctx context.Context, conn *websocket.Conn, fn string) (map[string]any, int, error) {
	totalTokens := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, totalTokens, fmtErr("tool", err)
		}
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return nil, totalTokens, fmtErr("tool", err)
		}
		var f map[string]any
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		if um, ok := f["usageMetadata"].(map[string]any); ok {
			if t, ok := um["totalTokenCount"].(float64); ok {
				totalTokens = int(t)
			}
		}
		if e, ok := f["error"]; ok {
			b, _ := json.Marshal(e)
			return nil, totalTokens, fmtErr("tool", errors.New(string(b)))
		}
		tc, ok := f["toolCall"].(map[string]any)
		if !ok {
			continue
		}
		calls, _ := tc["functionCalls"].([]any)
		var (
			args  map[string]any
			resp  []any
			found bool
		)
		for _, rc := range calls {
			m, ok := rc.(map[string]any)
			if !ok {
				continue
			}
			if name, _ := m["name"].(string); name == fn && !found {
				if a, ok := m["args"].(map[string]any); ok {
					args = a
					found = true
				}
			}
			resp = append(resp, map[string]any{
				"id": m["id"], "name": m["name"], "response": map[string]any{"status": "ok"},
			})
		}
		_ = conn.WriteJSON(map[string]any{"toolResponse": map[string]any{"functionResponses": resp}})
		if found {
			return args, totalTokens, nil
		}
	}
}
