package gemini

// Pooled variant of the enhancement pass (Phase 5, behind flag).
//
// AnalyzeEnhancement dials a fresh Live session per call (~700ms handshake).
// AnalyzeEnhancementWithConn runs the same pass on a caller-provided
// connection: setup -> text -> tool -> validate -> repair-once. The caller
// (session pool) owns dial/close/reuse, idle timeout and max lifetime, so
// sequential turns in one user session can skip the handshake.
//
// Behavior is otherwise identical: validator-only repair, never retry on
// transport errors, degrade to no enhancement on failure.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// AnalyzeEnhancementWithConn runs layer 2 on an existing connection.
func (c *Client) AnalyzeEnhancementWithConn(ctx context.Context, conn *websocket.Conn, req EnhancementRequest) EnhancementResult {
	start := time.Now()
	if c.profileFor() != FeedbackProfileV2 {
		return EnhancementResult{Err: ErrEnhancementDisabled}
	}
	if strings.TrimSpace(req.Text) == "" {
		return EnhancementResult{Err: errors.New("empty text")}
	}
	if req.CorrectionStatus == "not_applicable" && !IsFullUtterance(req.Text) {
		return EnhancementResult{Err: errors.New("not applicable turn")}
	}
	if conn == nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: errors.New("nil pooled connection")}
	}
	setup := BidiSetupMessage{Setup: SetupConfig{
		Model:             c.model,
		Tools:             buildEnhancementTools(),
		SystemInstruction: &SystemInstruction{Parts: []Part{{Text: BuildEnhancementPrompt(req.Scenario, req.Level, req.Formality)}}},
		GenerationConfig:  &GenerationConfig{ResponseModalities: []string{"AUDIO"}},
	}}
	if err := conn.WriteJSON(setup); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: fmtErr("setup", err)}
	}
	if err := awaitSetup(ctx, conn); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	if err := conn.WriteJSON(map[string]any{"realtimeInput": map[string]any{"text": req.Text}}); err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: fmtErr("text", err)}
	}
	args, tok, err := awaitToolArgsWithTokens(ctx, conn, "report_enhancement")
	lat := time.Since(start).Milliseconds()
	if err != nil {
		return EnhancementResult{LatencyMS: lat, TotalTokens: tok, Err: err}
	}
	enh := ParseEnhancementArgs(args, req.Scenario, req.Formality)

	if v := ValidateEnhancementWithLevel(enh, req.Text, req.CorrectionStatus, req.Level, req.Scenario, req.Formality); v != nil {
		res := EnhancementResult{Retried: true, ValidatorRule: v.Rule, TotalTokens: tok}
		repaired, repairTok, repairErr := c.repairEnhancementWithTokens(ctx, conn, v, req.Scenario, req.Formality)
		res.TotalTokens += repairTok
		res.LatencyMS = time.Since(start).Milliseconds()
		if repairErr != nil || repaired == nil {
			res.ValidatorFailure = true
			return res
		}
		if v2 := ValidateEnhancementWithLevel(repaired, req.Text, req.CorrectionStatus, req.Level, req.Scenario, req.Formality); v2 != nil {
			res.ValidatorFailure = true
			res.ValidatorRule = v2.Rule
			return res
		}
		res.Enhancement = repaired
		return res
	}

	if enh == nil {
		return EnhancementResult{LatencyMS: lat, TotalTokens: tok, Err: errors.New("empty enhancement payload")}
	}
	return EnhancementResult{Enhancement: enh, LatencyMS: lat, TotalTokens: tok}
}

// AnalyzeEnhancementPooled runs layer 2 with caller-managed connection reuse.
// acquire returns a connection (reused or fresh) plus a release func; the
// release reports whether the connection is still healthy for reuse.
func (c *Client) AnalyzeEnhancementPooled(ctx context.Context, req EnhancementRequest, acquire func(context.Context) (*websocket.Conn, error), release func(*websocket.Conn, bool)) EnhancementResult {
	start := time.Now()
	if acquire == nil {
		return c.AnalyzeEnhancement(ctx, req)
	}
	conn, err := acquire(ctx)
	if err != nil {
		return EnhancementResult{LatencyMS: time.Since(start).Milliseconds(), Err: err}
	}
	healthy := true
	defer func() {
		if release != nil {
			release(conn, healthy)
		} else {
			_ = conn.Close()
		}
	}()
	res := c.AnalyzeEnhancementWithConn(ctx, conn, req)
	if res.Err != nil {
		healthy = false
	}
	return res
}
