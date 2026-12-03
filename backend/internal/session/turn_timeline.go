package session

import (
	"time"

	"ziflo/backend/internal/gemini"
)

// turnTimeline records one voice turn as an ordered event timeline so the
// silent-turn defect can be investigated without any transcript content.
// Only ids, timings, counts and booleans are stored: never audio, never text
// (the observability policy rejects transcript fields at the sink).
//
// A turn is silent only when it ENDS mute. The provider may send turnComplete
// before the first audio byte arrives, so the timeline parks at turnComplete
// and is emitted when audio lands (audio_after_complete), when the next turn
// begins, or not at all for aborted turns.
type turnTimeline struct {
	turnID int
	// endAt marks the end of the user turn (activityEnd).
	endAt time.Time
	// toolCallAt marks when the grammar function call arrived.
	toolCallAt time.Time
	// responseSentAt marks when the FunctionResponse was sent, with the
	// scheduling value that was put on the wire.
	responseSentAt time.Time
	scheduling     string
	// firstAudioAt marks Kai's first output audio byte for this turn.
	firstAudioAt time.Time
	// turnCompleteAt marks the provider's turnComplete for this turn.
	turnCompleteAt   time.Time
	hadAudio         bool
	hadToolCall      bool
	audioBeforeTool  bool
	audioAfterTool   bool
	audioChunks      int
	chunksBeforeTool int
	// hadInterrupted marks that the provider flagged an interruption during
	// this turn; suspectInterrupted marks that the client's own gate never
	// fired for it (suspected echo/noise, not a real barge-in).
	hadInterrupted     bool
	suspectInterrupted bool
	// audioAfterComplete reports that the first audio byte arrived after
	// turnComplete. The turn still spoke: it must not count as silent.
	audioAfterComplete bool
	emitted            bool
	// Per-turn token accounting, summed over the turn's responses. Counts
	// only: usage metadata never carries content, so it is safe to log and
	// to compare against the project's TPM limit.
	usagePrompt     int
	usageCached     int
	usageCandidates int
	usageThoughts   int
	usageTotal      int
	usageFrames     int
}

// beginTurnTimeline arms the timeline at activityEnd (or text send). A parked
// (un-emitted) previous timeline is emitted first, so a mute turn can never be
// silently absorbed into the next one.
func (s *Session) beginTurnTimeline(turn int) {
	s.tlMu.Lock()
	old := s.timeline
	s.timeline = &turnTimeline{turnID: turn, endAt: time.Now()}
	s.tlMu.Unlock()

	s.userTranscriptMu.Lock()
	// Preserve user transcription chunks that streamed in while the mic was open
	// (between activityStart and activityEnd) for this exact turn.
	if s.turnTranscriptID != turn {
		s.turnTranscriptID = turn
		s.turnUserTranscript = ""
	}
	s.turnRetried = false
	s.userTranscriptMu.Unlock()

	if old != nil && !old.emitted {
		s.emitTimeline(old)
	}
}

// noteTurnToolCall records that the grammar function call arrived. Whether
// any model audio preceded it distinguishes "Kai spoke, then reported" from
// "tool call as the entire turn".
func (s *Session) noteTurnToolCall() {
	s.tlMu.Lock()
	defer s.tlMu.Unlock()
	tl := s.timeline
	if tl == nil || tl.emitted {
		return
	}
	if !tl.toolCallAt.IsZero() {
		return
	}
	tl.toolCallAt = time.Now()
	tl.hadToolCall = true
	tl.audioBeforeTool = tl.hadAudio
	tl.chunksBeforeTool = tl.audioChunks
}

// noteTurnToolResponse records that the FunctionResponse was sent, with the
// scheduling value from the wire (SILENT or empty for the blocking contract).
func (s *Session) noteTurnToolResponse(scheduling string) {
	s.tlMu.Lock()
	defer s.tlMu.Unlock()
	tl := s.timeline
	if tl == nil || tl.emitted {
		return
	}
	if !tl.responseSentAt.IsZero() {
		return
	}
	tl.responseSentAt = time.Now()
	tl.scheduling = scheduling
}

// noteTurnAudio records one output audio chunk for the open turn. The first
// chunk stamps first-audio latency; chunks after the tool call mark audio
// that the SILENT response did not suppress. Audio landing on a parked
// timeline (after turnComplete) emits it as spoken, not silent.
func (s *Session) noteTurnAudio() {
	s.tlMu.Lock()
	tl := s.timeline
	emit := false
	if tl != nil && !tl.emitted {
		tl.audioChunks++
		if !tl.hadAudio {
			tl.hadAudio = true
			tl.firstAudioAt = time.Now()
			if !tl.turnCompleteAt.IsZero() {
				tl.audioAfterComplete = true
				emit = true
			}
		}
		if tl.hadToolCall {
			tl.audioAfterTool = true
		}
	} else {
		tl = nil
	}
	s.tlMu.Unlock()
	if emit {
		s.emitTimeline(tl)
	}
}

// noteTurnInterrupted records a provider `interrupted` for the open turn.
// The suspect flag is sticky: it reports whether ANY interruption this turn
// lacked a matching client gate, so a turn with both a real barge-in and an
// echo-triggered one still shows up as suspect.
func (s *Session) noteTurnInterrupted(suspect bool) {
	s.tlMu.Lock()
	defer s.tlMu.Unlock()
	tl := s.timeline
	if tl == nil || tl.emitted {
		return
	}
	tl.hadInterrupted = true
	if suspect {
		tl.suspectInterrupted = true
	}
}

// noteTurnUsage folds one response's token counts into the open turn.
// Responses arrive throughout the turn, so the timeline sums them; a usage
// report with no open turn (e.g. setup accounting) is dropped. The total is
// also recorded against the per-key token budget so the next enhancement
// admission sees the true cost (Phase 2). Counts only: never content.
func (s *Session) noteTurnUsage(t gemini.UsageTokens) {
	s.tlMu.Lock()
	defer s.tlMu.Unlock()
	tl := s.timeline
	if tl == nil || tl.emitted {
		return
	}
	tl.usagePrompt += t.Prompt
	tl.usageCached += t.Cached
	tl.usageCandidates += t.Candidates
	tl.usageThoughts += t.Thoughts
	tl.usageTotal += t.Total
	tl.usageFrames++
	if t.Total > 0 && s.keyHash != "" {
		s.limiterFor().Record(s.keyHash, t.Total, false)
	}
}

// settleTurnTimeline records the provider's turnComplete. A turn that already
// spoke emits immediately; a mute turn parks until audio lands or the next
// turn begins, because "completed without audio" is only true once nothing
// more can arrive.
func (s *Session) settleTurnTimeline() {
	s.tlMu.Lock()
	tl := s.timeline
	emit := false
	if tl != nil && !tl.emitted {
		tl.turnCompleteAt = time.Now()
		if tl.hadAudio {
			emit = true
		}
	} else {
		tl = nil
	}
	s.tlMu.Unlock()
	if emit {
		s.emitTimeline(tl)
	}
}

// emitPendingTimeline emits a parked timeline, if any. Called when the next
// turn begins (via beginTurnTimeline) and when the session closes, so a mute
// turn is always reported exactly once.
func (s *Session) emitPendingTimeline() {
	s.tlMu.Lock()
	tl := s.timeline
	if tl == nil || tl.emitted {
		s.tlMu.Unlock()
		return
	}
	if tl.turnCompleteAt.IsZero() {
		tl.turnCompleteAt = time.Now()
	}
	s.tlMu.Unlock()
	s.emitTimeline(tl)
}

// clearTurnTimeline drops the open timeline without emitting it. Used when a
// turn is aborted: suppressed output must never be attributed to a real turn.
func (s *Session) clearTurnTimeline() {
	s.tlMu.Lock()
	s.timeline = nil
	s.tlMu.Unlock()
}

// emitTimeline writes one ordered log line for a finished turn and, when the
// turn ended mute, the safety-net metric and Warn line (Task 7). It runs
// outside the timeline lock (DEC-9: never log holding a mutex).
func (s *Session) emitTimeline(tl *turnTimeline) {
	s.tlMu.Lock()
	if tl.emitted {
		s.tlMu.Unlock()
		return
	}
	tl.emitted = true
	if tl.turnCompleteAt.IsZero() {
		tl.turnCompleteAt = time.Now()
	}
	s.tlMu.Unlock()

	silent := !tl.hadAudio

	s.log.Info("turn.timeline",
		"turn_id", tl.turnID,
		"scheduling", tl.scheduling,
		"had_audio", tl.hadAudio,
		"had_tool_call", tl.hadToolCall,
		"audio_before_tool", tl.audioBeforeTool,
		"audio_after_tool", tl.audioAfterTool,
		"audio_after_complete", tl.audioAfterComplete,
		"audio_chunks", tl.audioChunks,
		"chunks_before_tool", tl.chunksBeforeTool,
		"had_interrupted", tl.hadInterrupted,
		"suspect_interrupted", tl.suspectInterrupted,
		"silent", silent,
		"turn_complete", !tl.turnCompleteAt.IsZero(),
		"end_to_tool_ms", msBetween(tl.endAt, tl.toolCallAt),
		"tool_to_response_ms", msBetween(tl.toolCallAt, tl.responseSentAt),
		"end_to_first_audio_ms", msBetween(tl.endAt, tl.firstAudioAt),
		"response_to_first_audio_ms", msBetween(tl.responseSentAt, tl.firstAudioAt),
		"end_to_turn_complete_ms", msBetween(tl.endAt, tl.turnCompleteAt),
		"usage_prompt_tokens", tl.usagePrompt,
		"usage_cached_tokens", tl.usageCached,
		"usage_candidates_tokens", tl.usageCandidates,
		"usage_thoughts_tokens", tl.usageThoughts,
		"usage_total_tokens", tl.usageTotal,
		"usage_frames", tl.usageFrames,
	)
	if silent {
		// Production tripwire for the silent-turn defect. No transcript
		// content: only whether the model emitted anything besides the
		// function call, and how long the mute turn lasted.
		s.metrics.TurnSilent()
		s.log.Warn("turn.completed_without_audio",
			"turn_id", tl.turnID,
			"had_tool_call", tl.hadToolCall,
			"scheduling", tl.scheduling,
			"ms_since_end", msBetween(tl.endAt, tl.turnCompleteAt),
		)
	}
}

// msBetween reports whole milliseconds from a to b, or -1 when either event
// was not observed. Missing events are normal (a turn without a tool call has
// no toolCallAt), so they must read as absent, not zero.
func msBetween(a, b time.Time) int64 {
	if a.IsZero() || b.IsZero() {
		return -1
	}
	return b.Sub(a).Milliseconds()
}
