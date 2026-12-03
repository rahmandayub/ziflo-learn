package session

import (
	"errors"
	"log"
	"sync"
	"time"

	"ziflo/backend/internal/gemini"
	"ziflo/backend/internal/obs"
)

// providerClient abstracts the live Gemini transport so Session lifecycle logic
// (standby, buffered resume, atomic GoAway swap) can be tested offline.
type providerClient interface {
	SendAudioChunkBytes([]byte) error
	SendRealtimeText(string) error
	SendActivityStart() error
	SendActivityEnd() error
	Close()
	CloseSilently()
}

type providerState uint8

const (
	providerActive providerState = iota
	providerStandby
	providerDialing
)

const maxPendingAudioChunks = 128

type pendingKind uint8

const (
	pendingTurnStart pendingKind = iota
	pendingAudio
	pendingTurnEnd
	pendingTurnCancel
	pendingText
)

type pendingItem struct {
	kind   pendingKind
	turnID int
	audio  []byte
	text   string
}

type pendingInput struct {
	items      []pendingItem
	audioCount int
}

// enqueue appends item to the pending buffer. When audioCount reaches
// maxPendingAudioChunks, the oldest audio chunk is evicted while preserving
// all turn-boundary control and text items in their exact relative order.
func (q *pendingInput) enqueue(item pendingItem) {
	if item.kind == pendingAudio {
		item.audio = append([]byte(nil), item.audio...)
		if q.audioCount >= maxPendingAudioChunks {
			for i, existing := range q.items {
				if existing.kind == pendingAudio {
					q.items = append(q.items[:i], q.items[i+1:]...)
					q.audioCount--
					break
				}
			}
		}
		q.audioCount++
	}
	q.items = append(q.items, item)
}

func (q *pendingInput) drain() []pendingItem {
	if len(q.items) == 0 {
		return nil
	}
	items := q.items
	q.items = nil
	q.audioCount = 0
	return items
}

func (q *pendingInput) clear() {
	q.items = nil
	q.audioCount = 0
}

func (q *pendingInput) hasOpenTurn() bool {
	open := false
	for _, item := range q.items {
		switch item.kind {
		case pendingTurnStart:
			open = true
		case pendingTurnEnd, pendingTurnCancel:
			open = false
		}
	}
	return open
}

type connOpts struct {
	silentSwap   bool
	skipGreeting bool
}

// clientSlot coordinates attaching a dialed providerClient with
// OnSetupComplete or pre-setup OnClose, which may fire either synchronously
// during dial or asynchronously from the client's read loop.
type clientSlot struct {
	mu           sync.Mutex
	client       providerClient
	setupPending bool
	closePending bool
	resolved     bool
	failed       bool
	setupErr     error
	doneCh       chan struct{}
	doneOnce     sync.Once
	onReady      func(providerClient)
}

func newClientSlot(onReady func(providerClient)) *clientSlot {
	return &clientSlot{
		doneCh:  make(chan struct{}),
		onReady: onReady,
	}
}

func (cs *clientSlot) signalDone() {
	cs.doneOnce.Do(func() {
		close(cs.doneCh)
	})
}

func (cs *clientSlot) attach(c providerClient) {
	cs.mu.Lock()
	cs.client = c
	fireSetup := cs.setupPending
	cs.setupPending = false
	fireClose := cs.closePending
	cs.closePending = false
	fn := cs.onReady
	cs.mu.Unlock()
	if fireSetup {
		if fn != nil {
			fn(c)
		}
		cs.signalDone()
		return
	}
	if fireClose {
		cs.signalDone()
	}
}

func (cs *clientSlot) get() providerClient {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.client
}

func (cs *clientSlot) markSetupComplete() {
	cs.mu.Lock()
	if cs.resolved {
		cs.mu.Unlock()
		return
	}
	cs.resolved = true
	cs.setupErr = nil
	c := cs.client
	if c == nil {
		cs.setupPending = true
		cs.mu.Unlock()
		return
	}
	fn := cs.onReady
	cs.mu.Unlock()
	if fn != nil {
		fn(c)
	}
	cs.signalDone()
}

func (cs *clientSlot) recordPreSetupError(err error) bool {
	if err == nil {
		return false
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.resolved {
		return false
	}
	if cs.setupErr == nil || gemini.ClassifyProviderError(err) != gemini.ProviderErrorOther {
		cs.setupErr = err
	}
	return true
}

func (cs *clientSlot) markPreSetupClosed() (error, bool) {
	cs.mu.Lock()
	if cs.resolved {
		cs.mu.Unlock()
		return nil, false
	}
	cs.resolved = true
	cs.failed = true
	if cs.setupErr == nil {
		cs.setupErr = errors.New("session: provider closed before setup complete")
	}
	err := cs.setupErr
	if cs.client == nil {
		cs.closePending = true
		cs.mu.Unlock()
		return err, true
	}
	cs.mu.Unlock()
	cs.signalDone()
	return err, true
}

func (cs *clientSlot) err() error {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if !cs.failed {
		return nil
	}
	return cs.setupErr
}

// SetInitialResumeHandle seeds a persisted resume handle before Start() dials.
// A non-empty handle marks the session as already established so initial dial
// fallbacks skip the kickoff greeting.
func (s *Session) SetInitialResumeHandle(handle string) {
	s.resumeMu.Lock()
	s.resumeHandle = handle
	s.resumeMu.Unlock()
	if handle != "" {
		s.geminiMu.Lock()
		s.firstSetupDone = true
		s.geminiMu.Unlock()
	}
}

// ResumeHandle returns the current resumable Gemini session handle.
func (s *Session) ResumeHandle() string {
	return s.getResumeHandle()
}

// FirstSetupDone reports whether initial session setup has completed or was
// seeded from a persisted resume handle.
func (s *Session) FirstSetupDone() bool {
	return s.isFirstSetupDone()
}

// SetOnResumeUpdate registers a callback invoked whenever Gemini issues a new
// resumable handle.
func (s *Session) SetOnResumeUpdate(fn func(string)) {
	s.resumeMu.Lock()
	s.onResumeUpdate = fn
	s.resumeMu.Unlock()
}

// SetOnExplicitEnd registers a callback invoked once when the browser sends
// an explicit "session_end" control frame.
func (s *Session) SetOnExplicitEnd(fn func()) {
	s.callbackMu.Lock()
	s.onExplicitEnd = fn
	s.callbackMu.Unlock()
}

// SetOnTerminalClose registers a callback invoked once when the session ends
// terminally (max lifetime, rejected credentials, or exhausted reconnects).
func (s *Session) SetOnTerminalClose(fn func()) {
	s.callbackMu.Lock()
	s.onTerminalClose = fn
	s.callbackMu.Unlock()
}

func (s *Session) triggerExplicitEnd() {
	s.explicitEndOnce.Do(func() {
		s.callbackMu.Lock()
		fn := s.onExplicitEnd
		s.callbackMu.Unlock()
		if fn != nil {
			fn()
		}
	})
}

func (s *Session) triggerTerminalClose() {
	s.terminalCloseOnce.Do(func() {
		s.callbackMu.Lock()
		fn := s.onTerminalClose
		s.callbackMu.Unlock()
		if fn != nil {
			fn()
		}
	})
}

func (s *Session) clearResumeHandle() {
	s.resumeMu.Lock()
	s.resumeHandle = ""
	s.resumeMu.Unlock()
}

func (s *Session) getProviderState() providerState {
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	return s.providerState
}

func (s *Session) isActivityOpen() bool {
	s.activityOpenMu.Lock()
	defer s.activityOpenMu.Unlock()
	return s.activityOpen
}

func (s *Session) isFirstSetupDone() bool {
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	return s.firstSetupDone
}

func (s *Session) isCurrentGen(gen int) bool {
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	return gen == s.reconnectGen
}

// isActiveCallback reports whether callbacks from (gen, slot) still belong to
// the live provider leg: either gen is the current generation, or this client
// is still the attached s.geminiClient (e.g. an active old client serving turns
// while a GoAway replacement is dialing before handoff).
func (s *Session) isActiveCallback(gen int, slot *clientSlot) bool {
	thisClient := slot.get()
	s.geminiMu.Lock()
	defer s.geminiMu.Unlock()
	if gen == s.reconnectGen {
		return true
	}
	return thisClient != nil && s.geminiClient == thisClient
}

func (s *Session) clearPendingInput() {
	s.inputMu.Lock()
	s.pendingInput.clear()
	s.inputMu.Unlock()
}

func (s *Session) reconnectPolicyFor() ReconnectPolicy {
	if s.reconnectPolicy != nil {
		return *s.reconnectPolicy
	}
	return DefaultReconnectPolicy()
}

func (s *Session) dial(callbacks gemini.ClientCallbacks, handle string) (providerClient, error) {
	if s.dialProvider != nil {
		return s.dialProvider(callbacks, handle)
	}
	return s.connectGemini(callbacks, handle)
}

// forwardOrBuffer sends an input item immediately when the provider is active,
// or queues it in FIFO order while in standby/dialing (triggering lazy resume
// if transitioning out of standby).
func (s *Session) forwardOrBuffer(item pendingItem, send func(providerClient) error, errLabel string) {
	if s.isSessionClosed() {
		return
	}
	s.inputMu.Lock()
	startDial, gen := s.forwardOrBufferLocked(item, send, errLabel)
	s.inputMu.Unlock()

	if startDial {
		s.safeGo("session.standby_resume", func() { s.resumeFromStandby(gen) }, nil)
	}
}

// forwardOrBufferLocked requires s.inputMu to be held by the caller.
func (s *Session) forwardOrBufferLocked(item pendingItem, send func(providerClient) error, errLabel string) (bool, int) {
	if s.closedAtomic.Load() {
		return false, 0
	}
	s.geminiMu.Lock()
	state := s.providerState
	gc := s.geminiClient
	if state == providerActive {
		s.geminiMu.Unlock()
		if gc != nil {
			if err := send(gc); err != nil {
				log.Printf("[SESSION] %s: %v", errLabel, obs.RedactSecrets(err.Error()))
			}
		}
		return false, 0
	}
	s.pendingInput.enqueue(item)
	var startDial bool
	var gen int
	if state == providerStandby {
		s.providerState = providerDialing
		s.reconnectGen++
		gen = s.reconnectGen
		startDial = true
	}
	s.geminiMu.Unlock()
	return startDial, gen
}

func (s *Session) forwardOrBufferAudio(pcm []byte) {
	s.forwardOrBuffer(
		pendingItem{kind: pendingAudio, audio: pcm},
		func(gc providerClient) error { return gc.SendAudioChunkBytes(pcm) },
		"Error forwarding audio bytes",
	)
}

func (s *Session) forwardOrBufferText(text string) {
	s.forwardOrBuffer(
		pendingItem{kind: pendingText, text: text},
		func(gc providerClient) error { return gc.SendRealtimeText(text) },
		"Error sending text input",
	)
}

func (s *Session) newConnCallbacks(gen int, opts connOpts) (gemini.ClientCallbacks, *clientSlot) {
	var slot *clientSlot
	slot = newClientSlot(func(client providerClient) {
		s.completeSetup(client, gen, opts)
	})

	cb := gemini.ClientCallbacks{
		OnSetupComplete: func() {
			slot.markSetupComplete()
		},
		OnAudioChunk: func(data string) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			if s.shouldDiscardResponse() {
				s.logSuppressedReply("audio")
				return
			}
			s.markFirstAudio()
			s.noteTurnAudio()
			s.metrics.TurnCompleted()
			s.outChunkCount++
			if s.outChunkCount%20 == 1 {
				log.Printf("[SESSION] Outgoing audio chunk #%d to client (%d bytes base64)", s.outChunkCount, len(data))
			}
			s.sendClientMessage(gemini.ServerMessage{
				Type: "audio",
				Data: data,
			})
		},
		OnTranscription: func(speaker, text string) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			if s.shouldDiscardResponse() {
				s.logSuppressedReply("transcript/" + speaker)
				return
			}
			s.handleTranscription(speaker, text)
		},
		OnInterrupted: func() {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			// Never suppressed: this is the client's signal to stop local
			// playback. Dropping it during an aborted turn would leave Kai's
			// audio playing with no owner.
			log.Println("[SESSION] Received interruption from Gemini")
			s.noteGeminiInterrupted()
			s.sendClientMessage(gemini.ServerMessage{
				Type: "interrupted",
			})
		},
		OnTurnComplete: func() {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.handleTurnComplete()
		},
		OnToolCallReceived: func() {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.noteTurnToolCall()
		},
		OnToolResponseSent: func(scheduling string) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.noteTurnToolResponse(scheduling)
		},
		OnUsage: func(t gemini.UsageTokens) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.noteTurnUsage(t)
		},
		OnLearningFeedback: func(data gemini.LearningFeedbackData) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.dispatchLearningFeedback(data)
		},
		OnError: func(err error) {
			if err == nil {
				return
			}
			if slot.recordPreSetupError(err) {
				return
			}
			if !s.isActiveCallback(gen, slot) && gemini.ClassifyProviderError(err) == gemini.ProviderErrorOther {
				return
			}
			s.handleTransportError(err)
		},
		OnApiError: func(err error) {
			if err == nil {
				return
			}
			if slot.recordPreSetupError(err) {
				return
			}
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.handleApiError(err)
		},
		OnClose: func() {
			if s.isSessionClosed() {
				return
			}
			if _, handled := slot.markPreSetupClosed(); handled {
				return
			}
			if s.credentialsRejectedNow() {
				s.resetUserActivity()
				s.setDiscardResponse(false)
				log.Println("[SESSION] Key refused by provider — not reconnecting")
				s.triggerTerminalClose()
				s.Close()
				return
			}

			thisClient := slot.get()

			s.inputMu.Lock()
			s.geminiMu.Lock()
			if gen != s.reconnectGen {
				resetActivity := thisClient != nil && s.geminiClient == thisClient
				var wasReset bool
				if resetActivity {
					s.geminiClient = nil
					s.providerState = providerDialing
					if !s.pendingInput.hasOpenTurn() {
						wasReset = s.clearActivityOpen()
					}
				}
				s.geminiMu.Unlock()
				s.inputMu.Unlock()
				if resetActivity {
					if wasReset {
						s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
					}
					s.setDiscardResponse(false)
				}
				return
			}

			hasPending := len(s.pendingInput.items) > 0
			wasActivityOpen := s.isActivityOpen()
			inactivity := s.lastCloseInactivity
			s.lastCloseInactivity = false
			handle := s.getResumeHandle()
			s.geminiClient = nil

			if !hasPending && inactivity && handle != "" && !wasActivityOpen {
				s.providerState = providerStandby
				wasReset := s.clearActivityOpen()
				s.geminiMu.Unlock()
				s.inputMu.Unlock()
				if wasReset {
					s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
				}
				s.setDiscardResponse(false)
				return
			}

			s.providerState = providerDialing
			s.reconnectGen++
			nextGen := s.reconnectGen
			var wasReset bool
			if !s.pendingInput.hasOpenTurn() {
				wasReset = s.clearActivityOpen()
			}
			s.geminiMu.Unlock()
			s.inputMu.Unlock()

			if wasReset {
				s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
			}
			s.setDiscardResponse(false)
			log.Printf("[SESSION] Gemini connection closed, starting transparent resume (gen=%d)", nextGen)
			s.safeGo("session.reconnect", func() { s.reconnectLoop(nextGen) }, nil)
		},
		OnResumptionUpdate: func(newHandle string) {
			if !s.isActiveCallback(gen, slot) {
				return
			}
			s.setResumeHandle(newHandle)
		},
		OnGoAway: func(timeLeft string) {
			log.Printf("[SESSION] GoAway warning (timeLeft=%s) — server will reset, preparing silent swap", timeLeft)
			if s.isSessionClosed() || s.getResumeHandle() == "" {
				return
			}
			s.geminiMu.Lock()
			if gen != s.reconnectGen {
				s.geminiMu.Unlock()
				return
			}
			s.reconnectGen++
			nextGen := s.reconnectGen
			s.geminiMu.Unlock()

			s.safeGo("session.goaway_resume", func() {
				s.proactiveGoAwaySwap(nextGen)
			}, nil)
		},
	}

	return cb, slot
}

func (s *Session) completeSetup(client providerClient, gen int, opts connOpts) {
	if s.isSessionClosed() {
		client.CloseSilently()
		return
	}

	s.inputMu.Lock()
	s.geminiMu.Lock()
	if gen != s.reconnectGen {
		s.geminiMu.Unlock()
		s.inputMu.Unlock()
		client.CloseSilently()
		return
	}
	old := s.geminiClient
	s.geminiClient = client
	s.lastCloseInactivity = false
	isResume := s.firstSetupDone
	s.firstSetupDone = true
	if !isResume && !opts.skipGreeting {
		s.connectedAt = time.Now()
	}
	s.geminiMu.Unlock()

	items := s.pendingInput.drain()
	openAfterFlush := false
	for _, item := range items {
		switch item.kind {
		case pendingTurnStart:
			openAfterFlush = true
			if err := client.SendActivityStart(); err != nil {
				log.Printf("[SESSION] Error flushing activityStart: %v", obs.RedactSecrets(err.Error()))
			}
		case pendingAudio:
			if err := client.SendAudioChunkBytes(item.audio); err != nil {
				log.Printf("[SESSION] Error flushing audio chunk: %v", obs.RedactSecrets(err.Error()))
			}
		case pendingTurnEnd:
			openAfterFlush = false
			if err := client.SendActivityEnd(); err != nil {
				log.Printf("[SESSION] Error flushing activityEnd: %v", obs.RedactSecrets(err.Error()))
			}
		case pendingTurnCancel:
			openAfterFlush = false
			if err := client.SendActivityEnd(); err != nil {
				log.Printf("[SESSION] Error flushing activityEnd (cancel): %v", obs.RedactSecrets(err.Error()))
			}
		case pendingText:
			if err := client.SendRealtimeText(item.text); err != nil {
				log.Printf("[SESSION] Error flushing text input: %v", obs.RedactSecrets(err.Error()))
			}
		}
	}

	s.geminiMu.Lock()
	if gen == s.reconnectGen && s.geminiClient == client {
		s.providerState = providerActive
	}
	s.geminiMu.Unlock()
	var wasReset bool
	if old != nil && old != client && !openAfterFlush {
		wasReset = s.clearActivityOpen()
	}
	s.inputMu.Unlock()

	if old != nil && old != client {
		old.CloseSilently()
		if wasReset {
			s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
		}
	}

	if isResume || opts.skipGreeting {
		log.Println("[SESSION] Gemini re-setup complete (context resumed, greeting skipped)")
		if !opts.silentSwap {
			s.sendStatus("listening", "Tutor reconnected — let's continue...")
		}
		return
	}

	// Topic is free-form user text; log whether one was set, not its content.
	log.Printf("[SESSION] Gemini ready. Target: %s (%s), topic_set=%v (chars=%d). Kicking off conversation...", s.targetLang, s.userLevel, s.topic != "", len(s.topic))
	if !opts.silentSwap {
		s.sendStatus("listening", "Ready! Your tutor is listening...")
		if s.tierDowngradeReason != "" {
			s.sendStatus("listening", "Style suggestions are off for this key tier ("+s.tierDowngradeReason+"), using correction-only mode.")
		}
	}

	var greetPrompt string
	if s.topic != "" {
		greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice about " + gemini.PromptLiteral(s.topic) + ". Introduce the topic naturally and invite me to speak about it. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
	} else {
		greetPrompt = "Greet me warmly in " + s.targetLang + " in one or two concise sentences to start our conversation practice. Choose yourself one engaging topic suited to a " + s.userLevel + " learner, introduce it enthusiastically, and invite me to speak about it. Do not ask me to pick a topic. Also invoke report_learning_feedback (status='not_applicable', original='kickoff') to provide suggestions for how I can answer your greeting question."
	}
	if err := client.SendRealtimeText(greetPrompt); err != nil {
		log.Printf("[SESSION] Error sending kickoff greeting: %v", obs.RedactSecrets(err.Error()))
	}
}

var errStaleGeneration = errors.New("session: stale reconnect generation")

func (s *Session) dialAndWaitSetup(gen int, opts connOpts, handle string) (providerClient, *clientSlot, error) {
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		return nil, nil, errStaleGeneration
	}
	cb, slot := s.newConnCallbacks(gen, opts)
	client, err := s.dial(cb, handle)
	if err != nil {
		return nil, nil, err
	}
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		client.CloseSilently()
		return nil, nil, errStaleGeneration
	}
	slot.attach(client)
	select {
	case <-slot.doneCh:
		if setupErr := slot.err(); setupErr != nil {
			client.CloseSilently()
			return nil, nil, setupErr
		}
		if s.isSessionClosed() {
			client.CloseSilently()
			return nil, nil, errStaleGeneration
		}
		return client, slot, nil
	case <-s.closeCh:
		client.CloseSilently()
		return nil, nil, errStaleGeneration
	}
}

func (s *Session) dialWithResumeFallback(gen int, opts connOpts) (providerClient, *clientSlot, string, error) {
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		return nil, nil, "", errStaleGeneration
	}
	handle := s.getResumeHandle()
	attemptOpts := opts
	if handle != "" {
		attemptOpts.skipGreeting = true
	}
	client, slot, err := s.dialAndWaitSetup(gen, attemptOpts, handle)
	if err != nil && handle != "" {
		if errors.Is(err, errStaleGeneration) || s.isSessionClosed() || !s.isCurrentGen(gen) {
			return nil, nil, "", errStaleGeneration
		}
		switch gemini.ClassifyProviderError(err) {
		case gemini.ProviderErrorInvalidKey, gemini.ProviderErrorQuotaBilling:
			return nil, nil, handle, err
		}
		log.Printf("[SESSION] Resume dial failed (handle_len=%d), clearing handle and falling back to fresh session: %v", len(handle), obs.RedactSecrets(err.Error()))
		s.clearResumeHandle()
		handle = ""
		client, slot, err = s.dialAndWaitSetup(gen, opts, "")
	}
	if err != nil {
		return nil, nil, handle, err
	}
	return client, slot, handle, nil
}

func (s *Session) dialInitial() (providerClient, error) {
	s.geminiMu.Lock()
	gen := s.reconnectGen
	wasSetupDone := s.firstSetupDone
	s.geminiMu.Unlock()

	client, _, _, err := s.dialWithResumeFallback(gen, connOpts{
		silentSwap:   false,
		skipGreeting: wasSetupDone,
	})
	return client, err
}

func (s *Session) resumeFromStandby(gen int) {
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		return
	}
	s.metrics.GeminiReconnect()
	_, _, _, err := s.dialWithResumeFallback(gen, connOpts{
		silentSwap:   true,
		skipGreeting: true,
	})
	if err == nil || errors.Is(err, errStaleGeneration) || s.isSessionClosed() {
		return
	}
	switch gemini.ClassifyProviderError(err) {
	case gemini.ProviderErrorInvalidKey, gemini.ProviderErrorQuotaBilling:
		s.markCredentialsRejected()
		s.sendDialError(err)
		s.triggerTerminalClose()
		s.Close()
		return
	}
	log.Printf("[SESSION] Standby lazy resume failed: %v (falling back to reconnectLoop)", obs.RedactSecrets(err.Error()))
	s.reconnectLoopFrom(gen, 1, false)
}

func (s *Session) proactiveGoAwaySwap(gen int) {
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		return
	}
	log.Println("[SESSION] Proactive GoAway resume: dialing replacement connection")
	_, _, _, err := s.dialWithResumeFallback(gen, connOpts{
		silentSwap:   true,
		skipGreeting: true,
	})
	if err == nil || errors.Is(err, errStaleGeneration) || s.isSessionClosed() {
		return
	}
	switch gemini.ClassifyProviderError(err) {
	case gemini.ProviderErrorInvalidKey, gemini.ProviderErrorQuotaBilling:
		s.markCredentialsRejected()
		s.sendDialError(err)
		s.triggerTerminalClose()
		s.Close()
		return
	}

	s.inputMu.Lock()
	s.geminiMu.Lock()
	old := s.geminiClient
	if gen == s.reconnectGen {
		s.geminiClient = nil
		s.providerState = providerDialing
	}
	var wasReset bool
	if !s.pendingInput.hasOpenTurn() {
		wasReset = s.clearActivityOpen()
	}
	s.geminiMu.Unlock()
	s.inputMu.Unlock()

	if old != nil {
		old.CloseSilently()
	}
	if wasReset {
		s.debugf("activity state reset without activityEnd (turn=%d, open=%dms)", s.currentTurnID(), s.msSinceActivityStart())
	}

	log.Printf("[SESSION] Proactive GoAway resume failed: %v (falling back to reconnectLoop)", obs.RedactSecrets(err.Error()))
	s.reconnectLoopFrom(gen, 1, false)
}

func (s *Session) reconnectLoop(gen int) {
	s.reconnectLoopFrom(gen, 0, false)
}

func (s *Session) reconnectLoopFrom(gen int, startAttempt int, emittedReconnecting bool) {
	policy := s.reconnectPolicyFor()
	if startAttempt >= policy.MaxAttempts() {
		startAttempt = policy.MaxAttempts() - 1
	}
	if startAttempt < 0 {
		startAttempt = 0
	}
	for attempt := startAttempt; attempt < policy.MaxAttempts(); attempt++ {
		if s.isSessionClosed() || !s.isCurrentGen(gen) {
			return
		}
		if s.credentialsRejectedNow() {
			s.triggerTerminalClose()
			s.Close()
			return
		}
		s.metrics.GeminiReconnect()
		time.Sleep(policy.DelayFor(attempt))
		if s.isSessionClosed() || !s.isCurrentGen(gen) {
			return
		}
		if attempt >= 1 && !emittedReconnecting {
			emittedReconnecting = true
			s.sendStatus("reconnecting", "Reconnecting to your tutor without starting over...")
		}
		_, _, _, err := s.dialWithResumeFallback(gen, connOpts{
			silentSwap:   !emittedReconnecting,
			skipGreeting: true,
		})
		if err == nil {
			log.Printf("[SESSION] Gemini reconnected (attempt %d)", attempt+1)
			return
		}
		if errors.Is(err, errStaleGeneration) || s.isSessionClosed() {
			return
		}
		switch gemini.ClassifyProviderError(err) {
		case gemini.ProviderErrorInvalidKey, gemini.ProviderErrorQuotaBilling:
			s.markCredentialsRejected()
			s.sendDialError(err)
			s.triggerTerminalClose()
			s.Close()
			return
		}
		log.Printf("[SESSION] Reconnect attempt %d failed: %v", attempt+1, obs.RedactSecrets(err.Error()))
	}
	if s.isSessionClosed() || !s.isCurrentGen(gen) {
		return
	}
	log.Println("[SESSION] Gemini reconnect exhausted, ending call")
	s.sendClientError("reconnect_exhausted", "Could not reconnect to the tutor. Please restart the call.", nil)
	s.triggerTerminalClose()
	s.Close()
}
