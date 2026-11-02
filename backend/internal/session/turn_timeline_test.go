// backend/internal/session/turn_timeline_test.go
package session

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

// captureLogs swaps the session sink for a buffer-backed logger at Info level
// so tests can assert the exact emitted timeline fields.
func captureLogs(sess *Session) *bytes.Buffer {
	var buf bytes.Buffer
	sess.log = obs.NewLoggerWithWriter(&buf, false).WithSession("test-session")
	return &buf
}

// fullVoiceTurn drives a real voice turn boundary through the public message
// path, so the timeline is armed exactly as in production.
func fullVoiceTurn(t *testing.T, sess *Session, turn int) {
	t.Helper()
	now := time.Now()
	sess.handleClientMessage(turnMsg(t, "turn_start", turn), now)
	sess.handleClientMessage(turnMsg(t, "turn_complete", turn), now)
}

// A healthy turn emits one ordered timeline: tool call after the user turn
// ends, response after the call, audio after the response, turnComplete last.
func TestTimelineEmitsOrderedEvents(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 7)
	sess.noteTurnToolCall()
	sess.noteTurnToolResponse("SILENT")
	sess.noteTurnAudio()
	sess.handleTurnComplete()

	out := buf.String()
	for _, want := range []string{
		`"event":"turn.timeline"`, `"turn_id":7`, `"scheduling":"SILENT"`,
		`"had_audio":true`, `"had_tool_call":true`,
		`"audio_before_tool":false`, `"audio_after_tool":true`,
		`"silent":false`, `"turn_complete":true`,
		"end_to_tool_ms", "tool_to_response_ms",
		"end_to_first_audio_ms", "response_to_first_audio_ms",
		"end_to_turn_complete_ms",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("timeline must contain %s, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "turn.completed_without_audio") {
		t.Errorf("speaking turn must not emit the silent line:\n%s", out)
	}
}

// Audio before the function call means Kai was already speaking when the
// correction arrived — the opposite of a tool-only silent turn.
func TestTimelineDistinguishesAudioBeforeTool(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 3)
	sess.noteTurnAudio()
	sess.noteTurnToolCall()
	sess.noteTurnToolResponse("SILENT")
	sess.noteTurnAudio()
	sess.handleTurnComplete()

	out := buf.String()
	for _, want := range []string{`"audio_before_tool":true`, `"audio_after_tool":true`} {
		if !strings.Contains(out, want) {
			t.Errorf("timeline must contain %s, got:\n%s", want, out)
		}
	}
}

// A turn that ends mute emits the safety-net Warn line and counts the silent
// metric, but only once nothing more can arrive: turnComplete parks the
// timeline, and the next turn's activityEnd flushes it.
func TestSilentTurnEmitsMetricAndWarnLine(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 9)
	sess.noteTurnToolCall()
	sess.noteTurnToolResponse("SILENT")
	sess.handleTurnComplete()

	if strings.Contains(buf.String(), "turn.completed_without_audio") {
		t.Fatalf("mute turn must park at turnComplete, not emit yet:\n%s", buf.String())
	}
	// The next turn ends: the parked turn is mute, so it emits now.
	sess.handleClientMessage(turnMsg(t, "turn_start", 10), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_complete", 10), time.Now())

	out := buf.String()
	if !strings.Contains(out, `"event":"turn.completed_without_audio"`) {
		t.Fatalf("silent turn must emit the safety-net line, got:\n%s", out)
	}
	for _, want := range []string{`"turn_id":9`, `"had_tool_call":true`, `"scheduling":"SILENT"`, "ms_since_end"} {
		if !strings.Contains(out, want) {
			t.Errorf("silent line must contain %s, got:\n%s", want, out)
		}
	}
	var rendered strings.Builder
	sess.metrics.Registry().Render(&rendered)
	if !strings.Contains(rendered.String(), "ziflo_turn_silent_total 1") {
		t.Errorf("silent turn must be counted:\n%s", rendered.String())
	}
}

// Audio that arrives after turnComplete still counts as speech: the provider
// may close the turn before the first audio byte lands, and that turn spoke.
func TestAudioAfterTurnCompleteIsNotSilent(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 12)
	sess.noteTurnToolCall()
	sess.noteTurnToolResponse("SILENT")
	sess.handleTurnComplete()
	// Late audio lands on the parked timeline and flushes it as spoken.
	sess.noteTurnAudio()

	out := buf.String()
	for _, want := range []string{`"audio_after_complete":true`, `"silent":false`} {
		if !strings.Contains(out, want) {
			t.Errorf("late-audio turn must contain %s, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "turn.completed_without_audio") {
		t.Errorf("late-audio turn must not count silent:\n%s", out)
	}
	var rendered strings.Builder
	sess.metrics.Registry().Render(&rendered)
	if strings.Contains(rendered.String(), "ziflo_turn_silent_total 1") {
		t.Errorf("late-audio turn must not count silent:\n%s", rendered.String())
	}
}

// A silent turn with no tool call at all is still silent: the defect is about
// missing audio, and the had_tool_call flag tells the two cases apart.
func TestSilentTurnWithoutToolCall(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 4)
	sess.handleTurnComplete()
	sess.emitPendingTimeline()

	out := buf.String()
	if !strings.Contains(out, `"had_tool_call":false`) {
		t.Errorf("silent line must report had_tool_call=false, got:\n%s", out)
	}
}

// A speaking turn never counts the silent metric.
func TestSpeakingTurnDoesNotCountSilent(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())

	fullVoiceTurn(t, sess, 5)
	sess.noteTurnAudio()
	sess.handleTurnComplete()

	var rendered strings.Builder
	sess.metrics.Registry().Render(&rendered)
	if strings.Contains(rendered.String(), "ziflo_turn_silent_total 1") {
		t.Errorf("speaking turn must not count silent:\n%s", rendered.String())
	}
}

// An aborted turn leaves no timeline: suppressed output must never be
// attributed to a real turn, and must never count as silent.
func TestAbortedTurnLeavesNoTimeline(t *testing.T) {
	sess, _ := newTestSession(t)
	sess.metrics = obs.NewZifloMetrics(obs.NewRegistry())
	buf := captureLogs(sess)

	sess.handleClientMessage(turnMsg(t, "turn_start", 11), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_cancel", 11), time.Now())
	sess.noteTurnAudio()
	sess.noteTurnToolCall()
	sess.handleTurnComplete()

	out := buf.String()
	if strings.Contains(out, "turn.timeline") || strings.Contains(out, "turn.completed_without_audio") {
		t.Errorf("aborted turn must emit no timeline, got:\n%s", out)
	}
	var rendered strings.Builder
	sess.metrics.Registry().Render(&rendered)
	if strings.Contains(rendered.String(), "ziflo_turn_silent_total 1") {
		t.Errorf("aborted turn must not count silent:\n%s", rendered.String())
	}
}

// Aborting the next turn must still flush a parked previous turn: the abort
// clears suppression state, not finished business.
func TestAbortFlushesParkedPreviousTurn(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 21)
	sess.noteTurnToolCall()
	sess.handleTurnComplete() // parks: mute, no audio

	sess.handleClientMessage(turnMsg(t, "turn_start", 22), time.Now())
	sess.handleClientMessage(turnMsg(t, "turn_cancel", 22), time.Now())
	sess.handleTurnComplete() // suppressed turn_complete for the aborted turn

	out := buf.String()
	if !strings.Contains(out, `"turn_id":21`) || !strings.Contains(out, "turn.completed_without_audio") {
		t.Errorf("abort must flush the parked previous turn, got:\n%s", out)
	}
}

// The timeline carries no transcript content by construction: it accepts no
// text, so even a hostile sentence can never reach the log. This test pins
// the emitted key set so a future field cannot smuggle content in.
func TestTimelineEmitsNoTranscriptContent(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 2)
	sess.noteTurnToolCall()
	sess.noteTurnToolResponse("SILENT")
	sess.handleTurnComplete()
	// Late audio flushes the parked timeline, so there is a real emitted line
	// for the denied-key assertion below to bite on.
	sess.noteTurnAudio()

	out := buf.String()
	if !strings.Contains(out, `"event":"turn.timeline"`) {
		t.Fatalf("expected an emitted timeline, got:\n%s", out)
	}
	for _, denied := range []string{
		`"text"`, `"transcript"`, `"original"`, `"corrected"`,
		`"message"`, `"audio"`, `"data"`, `"payload"`, `"base64"`,
	} {
		if strings.Contains(out, denied) {
			t.Errorf("timeline must not contain key %s, got:\n%s", denied, out)
		}
	}
}

// Missing events read as -1, not zero: a turn without a tool call has no
// toolCallAt, and zero would fake an instant tool round-trip.
func TestMissingEventsReportMinusOne(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 6)
	sess.noteTurnAudio()
	sess.handleTurnComplete()

	out := buf.String()
	for _, want := range []string{`"end_to_tool_ms":-1`, `"tool_to_response_ms":-1`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing events must read -1 (%s), got:\n%s", want, out)
		}
	}
}

// Token counts accumulate across the turn's responses and ride on the
// timeline line: counts only, so the TPM budget can be checked per turn.
func TestTimelineAccumulatesUsageCounts(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	fullVoiceTurn(t, sess, 30)
	sess.noteTurnUsage(gemini.UsageTokens{Prompt: 1200, Candidates: 150, Thoughts: 400, Total: 1750})
	sess.noteTurnUsage(gemini.UsageTokens{Prompt: 800, Candidates: 90, Thoughts: 100, Total: 990})
	sess.noteTurnAudio()
	sess.handleTurnComplete()

	out := buf.String()
	for _, want := range []string{
		`"usage_prompt_tokens":2000`, `"usage_candidates_tokens":240`,
		`"usage_thoughts_tokens":500`, `"usage_total_tokens":2740`,
		`"usage_frames":2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("timeline must contain %s, got:\n%s", want, out)
		}
	}
}

// Usage with no open turn (e.g. setup accounting) is dropped, never attributed.
func TestUsageWithoutOpenTurnIsDropped(t *testing.T) {
	sess, _ := newTestSession(t)
	buf := captureLogs(sess)

	sess.noteTurnUsage(gemini.UsageTokens{Prompt: 100, Total: 100})

	if strings.Contains(buf.String(), "turn.timeline") {
		t.Errorf("usage alone must not emit a timeline:\n%s", buf.String())
	}
}
