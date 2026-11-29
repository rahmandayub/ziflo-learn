package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ziflo/backend/internal/config"
	"ziflo/backend/internal/gemini"
)

type fakeEventKind string

const (
	eventActivityStart fakeEventKind = "activityStart"
	eventAudio         fakeEventKind = "audio"
	eventActivityEnd   fakeEventKind = "activityEnd"
	eventText          fakeEventKind = "text"
)

type fakeClientEvent struct {
	kind  fakeEventKind
	audio []byte
	text  string
}

type fakeProviderClient struct {
	mu             sync.Mutex
	events         []fakeClientEvent
	callbacks      gemini.ClientCallbacks
	closed         bool
	closedSilently bool
	sendHook       func(fakeEventKind)
}

func (f *fakeProviderClient) SendAudioChunkBytes(pcm []byte) error {
	if f.sendHook != nil {
		f.sendHook(eventAudio)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeClientEvent{
		kind:  eventAudio,
		audio: append([]byte(nil), pcm...),
	})
	return nil
}

func (f *fakeProviderClient) SendRealtimeText(text string) error {
	if f.sendHook != nil {
		f.sendHook(eventText)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeClientEvent{
		kind: eventText,
		text: text,
	})
	return nil
}

func (f *fakeProviderClient) SendActivityStart() error {
	if f.sendHook != nil {
		f.sendHook(eventActivityStart)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeClientEvent{kind: eventActivityStart})
	return nil
}

func (f *fakeProviderClient) SendActivityEnd() error {
	if f.sendHook != nil {
		f.sendHook(eventActivityEnd)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, fakeClientEvent{kind: eventActivityEnd})
	return nil
}

func (f *fakeProviderClient) Close() {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *fakeProviderClient) CloseSilently() {
	f.mu.Lock()
	f.closed = true
	f.closedSilently = true
	f.mu.Unlock()
}

func (f *fakeProviderClient) snapshotEvents() []fakeClientEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeClientEvent, len(f.events))
	copy(out, f.events)
	return out
}

func (f *fakeProviderClient) isClosedSilently() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closedSilently
}

func (f *fakeProviderClient) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

type msgRecorder struct {
	mu   sync.Mutex
	msgs []gemini.ServerMessage
}

func (r *msgRecorder) record(msg gemini.ServerMessage) error {
	r.mu.Lock()
	r.msgs = append(r.msgs, msg)
	r.mu.Unlock()
	return nil
}

func (r *msgRecorder) snapshot() []gemini.ServerMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]gemini.ServerMessage, len(r.msgs))
	copy(out, r.msgs)
	return out
}

func (r *msgRecorder) hasStatus(status string) bool {
	for _, m := range r.snapshot() {
		if m.Type == "status" && m.Status == status {
			return true
		}
	}
	return false
}

func newResumptionSession(t *testing.T) (*Session, *msgRecorder) {
	t.Helper()
	sess, _ := newSessionWithClient(t)
	sess.cfg = &config.Config{
		GeminiModel:   "models/gemini-3.8-live",
		VoiceName:     "Aoede",
		MaxAudioBytes: 32 * 1024,
		MaxTextLen:    4096,
	}
	sess.SetCredentials("user-1", "test-api-key")
	sess.reconnectPolicy = &ReconnectPolicy{
		Delays: []time.Duration{
			2 * time.Millisecond,
			2 * time.Millisecond,
			2 * time.Millisecond,
		},
	}
	rec := &msgRecorder{}
	sess.clientWrite = rec.record
	return sess, rec
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func startSessionWithFake(t *testing.T, sess *Session, dial func(gemini.ClientCallbacks, string) (providerClient, error)) chan error {
	t.Helper()
	sess.dialProvider = dial
	done := make(chan error, 1)
	go func() {
		done <- sess.Start()
	}()
	t.Cleanup(func() {
		sess.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
	return done
}

func TestInactivityCloseEntersStandbySilently(t *testing.T) {
	sess, rec := newResumptionSession(t)
	var dialCount atomic.Int32
	fakeCh := make(chan *fakeProviderClient, 1)

	startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		dialCount.Add(1)
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	})

	fake1 := <-fakeCh
	fake1.callbacks.OnSetupComplete()
	fake1.callbacks.OnResumptionUpdate("tok-1")

	fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
	fake1.callbacks.OnClose()

	waitUntil(t, time.Second, "providerStandby", func() bool {
		return sess.getProviderState() == providerStandby
	})

	time.Sleep(20 * time.Millisecond)
	if got := dialCount.Load(); got != 1 {
		t.Fatalf("expected no reconnect dial while idle in standby, got %d dials", got)
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("expected no reconnecting status frame, got %+v", rec.snapshot())
	}
	for _, m := range rec.snapshot() {
		if m.Type == "error" {
			t.Fatalf("expected no error frame on 1008 inactivity close, got %+v", m)
		}
	}
}

func TestStandbyBuffersTurnAndFlushesInOrder(t *testing.T) {
	sess, rec := newResumptionSession(t)
	var dialHandlesMu sync.Mutex
	var dialHandles []string
	fakeCh := make(chan *fakeProviderClient, 4)

	startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		dialHandlesMu.Lock()
		dialHandles = append(dialHandles, handle)
		dialHandlesMu.Unlock()
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	})

	fake1 := <-fakeCh
	fake1.callbacks.OnSetupComplete()
	fake1.callbacks.OnResumptionUpdate("tok-1")

	fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
	fake1.callbacks.OnClose()

	waitUntil(t, time.Second, "providerStandby", func() bool {
		return sess.getProviderState() == providerStandby
	})

	var turnStart gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":2}`), &turnStart); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(turnStart, time.Now())
	sess.handleClientAudio([]byte{1, 1}, time.Now())
	sess.handleClientAudio([]byte{2, 2}, time.Now())
	sess.handleClientAudio([]byte{3, 3}, time.Now())
	sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())

	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for lazy resume dial")
	}

	dialHandlesMu.Lock()
	handlesCopy := append([]string(nil), dialHandles...)
	dialHandlesMu.Unlock()
	if len(handlesCopy) != 2 || handlesCopy[1] != "tok-1" {
		t.Fatalf("expected second dial with tok-1, got %v", handlesCopy)
	}
	if len(fake2.snapshotEvents()) != 0 {
		t.Fatalf("expected no frames flushed before OnSetupComplete, got %+v", fake2.snapshotEvents())
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("expected zero reconnecting frames, got %+v", rec.snapshot())
	}

	fake2.callbacks.OnSetupComplete()

	waitUntil(t, time.Second, "buffered turn flushed", func() bool {
		return len(fake2.snapshotEvents()) == 5 && sess.getProviderState() == providerActive
	})

	events := fake2.snapshotEvents()
	if events[0].kind != eventActivityStart ||
		events[1].kind != eventAudio || !bytes.Equal(events[1].audio, []byte{1, 1}) ||
		events[2].kind != eventAudio || !bytes.Equal(events[2].audio, []byte{2, 2}) ||
		events[3].kind != eventAudio || !bytes.Equal(events[3].audio, []byte{3, 3}) ||
		events[4].kind != eventActivityEnd {
		t.Fatalf("unexpected flush order/content: %+v", events)
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("expected zero reconnecting frames after flush, got %+v", rec.snapshot())
	}
}

func TestStandbyBufferCapsAudioAndPreservesControl(t *testing.T) {
	sess, _ := newResumptionSession(t)
	dialStarted := make(chan struct{}, 1)
	releaseDial := make(chan struct{})
	fakeCh := make(chan *fakeProviderClient, 1)

	sess.dialProvider = func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		dialStarted <- struct{}{}
		<-releaseDial
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	}
	sess.setResumeHandle("tok-1")
	sess.geminiMu.Lock()
	sess.firstSetupDone = true
	sess.providerState = providerStandby
	sess.geminiMu.Unlock()

	var turnStart gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":5}`), &turnStart); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(turnStart, time.Now())

	<-dialStarted

	for i := 0; i < 140; i++ {
		sess.handleClientAudio([]byte{byte(i)}, time.Now())
	}
	sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())

	close(releaseDial)
	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for fake2")
	}

	fake2.callbacks.OnSetupComplete()

	waitUntil(t, time.Second, "130 events flushed", func() bool {
		return len(fake2.snapshotEvents()) == 130 && sess.getProviderState() == providerActive
	})

	events := fake2.snapshotEvents()
	if events[0].kind != eventActivityStart {
		t.Fatalf("expected activityStart first, got %+v", events[0])
	}
	if events[len(events)-1].kind != eventActivityEnd {
		t.Fatalf("expected activityEnd last, got %+v", events[len(events)-1])
	}
	for i := 0; i < 128; i++ {
		ev := events[1+i]
		if ev.kind != eventAudio || !bytes.Equal(ev.audio, []byte{byte(12 + i)}) {
			t.Fatalf("audio[%d] = %+v, want byte(%d)", i, ev, 12+i)
		}
	}
}

func TestLiveFramesSerializeBehindFlush(t *testing.T) {
	sess, _ := newResumptionSession(t)
	dialStarted := make(chan struct{}, 1)
	releaseDial := make(chan struct{})
	firstAudioSending := make(chan struct{}, 1)
	var firstAudioOnce sync.Once
	fakeCh := make(chan *fakeProviderClient, 1)

	sess.dialProvider = func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		dialStarted <- struct{}{}
		<-releaseDial
		f := &fakeProviderClient{
			callbacks: cb,
			sendHook: func(k fakeEventKind) {
				if k == eventAudio {
					firstAudioOnce.Do(func() {
						firstAudioSending <- struct{}{}
						time.Sleep(15 * time.Millisecond)
					})
				}
			},
		}
		fakeCh <- f
		return f, nil
	}
	sess.setResumeHandle("tok-1")
	sess.geminiMu.Lock()
	sess.firstSetupDone = true
	sess.providerState = providerStandby
	sess.geminiMu.Unlock()

	var turnStart gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":1}`), &turnStart); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(turnStart, time.Now())
	<-dialStarted

	for i := 0; i < 5; i++ {
		sess.handleClientAudio([]byte{byte(i)}, time.Now())
	}

	close(releaseDial)
	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for fake2")
	}

	setupDone := make(chan struct{})
	go func() {
		fake2.callbacks.OnSetupComplete()
		close(setupDone)
	}()

	<-firstAudioSending
	for i := 100; i < 105; i++ {
		sess.handleClientAudio([]byte{byte(i)}, time.Now())
	}
	sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())

	<-setupDone

	waitUntil(t, time.Second, "all 12 events delivered", func() bool {
		return len(fake2.snapshotEvents()) == 12
	})

	events := fake2.snapshotEvents()
	if events[0].kind != eventActivityStart {
		t.Fatalf("expected activityStart first, got %+v", events[0])
	}
	for i := 0; i < 5; i++ {
		if events[1+i].kind != eventAudio || !bytes.Equal(events[1+i].audio, []byte{byte(i)}) {
			t.Fatalf("buffered audio[%d] = %+v, want %d", i, events[1+i], i)
		}
	}
	for i := 0; i < 5; i++ {
		if events[6+i].kind != eventAudio || !bytes.Equal(events[6+i].audio, []byte{byte(100 + i)}) {
			t.Fatalf("live audio[%d] = %+v, want %d", i, events[6+i], 100+i)
		}
	}
	if events[11].kind != eventActivityEnd {
		t.Fatalf("expected activityEnd last, got %+v", events[11])
	}
}

func TestInactivityCloseWhileTurnOpenDoesNotParkStandby(t *testing.T) {
	sess, _ := newResumptionSession(t)
	fakeCh := make(chan *fakeProviderClient, 4)

	startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	})

	fake1 := <-fakeCh
	fake1.callbacks.OnSetupComplete()
	fake1.callbacks.OnResumptionUpdate("tok-1")

	var turnStart gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":1}`), &turnStart); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(turnStart, time.Now())
	if !sess.isActivityOpen() {
		t.Fatal("expected activityOpen to be true")
	}

	fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
	fake1.callbacks.OnClose()

	if sess.isActivityOpen() {
		t.Fatal("expected stale activityOpen to be cleared on close")
	}

	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("expected reconnectLoop to dial replacement without parking in standby")
	}

	if sess.getProviderState() == providerStandby {
		t.Fatal("must never park in standby when activityOpen was true")
	}

	fake2.callbacks.OnSetupComplete()
	waitUntil(t, time.Second, "providerActive with fake2", func() bool {
		return sess.getProviderState() == providerActive && sess.getGeminiClient() == fake2
	})
}

func TestGoAwaySwapsAtomicallyWithoutReconnectingBanner(t *testing.T) {
	sess, rec := newResumptionSession(t)
	fakeCh := make(chan *fakeProviderClient, 4)
	var dialHandles []string
	var dialMu sync.Mutex

	startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		dialMu.Lock()
		dialHandles = append(dialHandles, handle)
		dialMu.Unlock()
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	})

	fake1 := <-fakeCh
	fake1.callbacks.OnSetupComplete()
	fake1.callbacks.OnResumptionUpdate("tok-1")

	fake1.callbacks.OnGoAway("60s")

	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for proactive GoAway dial")
	}

	dialMu.Lock()
	handlesCopy := append([]string(nil), dialHandles...)
	dialMu.Unlock()
	if len(handlesCopy) != 2 || handlesCopy[1] != "tok-1" {
		t.Fatalf("expected GoAway dial with tok-1, got %v", handlesCopy)
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("GoAway swap must not emit reconnecting status, got %+v", rec.snapshot())
	}
	if sess.getGeminiClient() != fake1 {
		t.Fatal("expected old client to remain active until replacement OnSetupComplete")
	}
	if fake1.isClosed() {
		t.Fatal("old client must not be closed before replacement OnSetupComplete")
	}

	sess.handleClientAudio([]byte{9, 9}, time.Now())
	if evs := fake1.snapshotEvents(); len(evs) == 0 || evs[len(evs)-1].kind != eventAudio {
		t.Fatalf("expected audio sent to old client before swap, got %+v", evs)
	}

	fake2.callbacks.OnSetupComplete()

	waitUntil(t, time.Second, "atomic swap to fake2", func() bool {
		return sess.getGeminiClient() == fake2 && fake1.isClosedSilently()
	})

	for _, ev := range fake2.snapshotEvents() {
		if ev.kind == eventText {
			t.Fatalf("GoAway replacement must skip kickoff greeting, got %+v", ev)
		}
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("GoAway swap must not emit reconnecting status, got %+v", rec.snapshot())
	}
}

func TestStaleResumeHandleFallsBackOnceToFreshSession(t *testing.T) {
	t.Run("lazy_resume", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		var mu sync.Mutex
		var attempts []string
		fakeCh := make(chan *fakeProviderClient, 4)

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			mu.Lock()
			attempts = append(attempts, handle)
			mu.Unlock()
			if handle == "bad-handle" {
				return nil, errors.New("stale resumption token")
			}
			f := &fakeProviderClient{callbacks: cb}
			fakeCh <- f
			return f, nil
		})

		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("bad-handle")

		fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
		fake1.callbacks.OnClose()
		waitUntil(t, time.Second, "providerStandby", func() bool {
			return sess.getProviderState() == providerStandby
		})

		var turnStart gemini.ClientMessage
		if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":3}`), &turnStart); err != nil {
			t.Fatal(err)
		}
		sess.handleClientMessage(turnStart, time.Now())

		var fake2 *fakeProviderClient
		select {
		case fake2 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for fresh fallback dial")
		}

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		mu.Unlock()
		if len(gotAttempts) != 3 || gotAttempts[1] != "bad-handle" || gotAttempts[2] != "" {
			t.Fatalf("expected attempts [\"\" \"bad-handle\" \"\"], got %v", gotAttempts)
		}
		if sess.getResumeHandle() != "" {
			t.Fatalf("expected stale resume handle cleared, got %q", sess.getResumeHandle())
		}

		fake2.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake2 active", func() bool {
			return sess.getProviderState() == providerActive
		})
		for _, ev := range fake2.snapshotEvents() {
			if ev.kind == eventText {
				t.Fatalf("fallback after firstSetupDone must skip greeting, got %+v", ev)
			}
		}
	})

	t.Run("initial_resume_start", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		sess.SetInitialResumeHandle("bad-handle")
		sess.geminiMu.Lock()
		sess.firstSetupDone = true
		sess.geminiMu.Unlock()

		var mu sync.Mutex
		var attempts []string
		fakeCh := make(chan *fakeProviderClient, 2)

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			mu.Lock()
			attempts = append(attempts, handle)
			mu.Unlock()
			if handle == "bad-handle" {
				return nil, errors.New("stale resumption token")
			}
			f := &fakeProviderClient{callbacks: cb}
			fakeCh <- f
			return f, nil
		})

		var fake1 *fakeProviderClient
		select {
		case fake1 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for initial fallback dial")
		}

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		mu.Unlock()
		if len(gotAttempts) != 2 || gotAttempts[0] != "bad-handle" || gotAttempts[1] != "" {
			t.Fatalf("expected attempts [\"bad-handle\" \"\"], got %v", gotAttempts)
		}
		if sess.getResumeHandle() != "" {
			t.Fatalf("expected stale resume handle cleared, got %q", sess.getResumeHandle())
		}

		fake1.callbacks.OnSetupComplete()
		for _, ev := range fake1.snapshotEvents() {
			if ev.kind == eventText {
				t.Fatalf("resumed reconnect with firstSetupDone=true must skip greeting, got %+v", ev)
			}
		}
	})
}

func TestExplicitSessionEndInvokesCallbackAndCloses(t *testing.T) {
	sess, _ := newResumptionSession(t)
	var calls atomic.Int32
	sess.SetOnExplicitEnd(func() {
		calls.Add(1)
	})

	sess.handleClientMessage(clientMsg(t, "session_end"), time.Now())
	sess.handleClientMessage(clientMsg(t, "session_end"), time.Now())

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected onExplicitEnd called once, got %d", got)
	}
	if !sess.isSessionClosed() {
		t.Fatal("expected session to be closed on session_end")
	}
}

func TestResumeUpdateAndTerminalCloseCallbacks(t *testing.T) {
	t.Run("on_resume_update", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		var mu sync.Mutex
		var updates []string
		sess.SetOnResumeUpdate(func(h string) {
			mu.Lock()
			updates = append(updates, h)
			mu.Unlock()
		})
		fakeCh := make(chan *fakeProviderClient, 1)
		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			f := &fakeProviderClient{callbacks: cb}
			fakeCh <- f
			return f, nil
		})
		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("tok-1")
		fake1.callbacks.OnResumptionUpdate("tok-2")

		mu.Lock()
		got := append([]string(nil), updates...)
		mu.Unlock()
		if len(got) != 2 || got[0] != "tok-1" || got[1] != "tok-2" {
			t.Fatalf("unexpected resume updates: %v", got)
		}
	})

	t.Run("terminal_close_on_lifetime_limit", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		var termCalls atomic.Int32
		sess.SetOnTerminalClose(func() { termCalls.Add(1) })
		sess.armLifetimeLimit(15 * time.Millisecond)

		waitUntil(t, time.Second, "terminal close fired on lifetime", func() bool {
			return sess.isSessionClosed() && termCalls.Load() == 1
		})
	})

	t.Run("terminal_close_on_rejected_credentials", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		var termCalls atomic.Int32
		sess.SetOnTerminalClose(func() { termCalls.Add(1) })
		fakeCh := make(chan *fakeProviderClient, 1)
		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			f := &fakeProviderClient{callbacks: cb}
			fakeCh <- f
			return f, nil
		})
		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnError(errors.New("websocket: close 1007 (invalid payload data): API key not valid. Please pass a valid API key."))
		fake1.callbacks.OnClose()

		waitUntil(t, time.Second, "terminal close fired on rejected key", func() bool {
			return sess.isSessionClosed() && termCalls.Load() == 1
		})
	})

	t.Run("terminal_close_on_reconnect_exhausted", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		var termCalls atomic.Int32
		sess.SetOnTerminalClose(func() { termCalls.Add(1) })
		fakeCh := make(chan *fakeProviderClient, 1)
		var attempt atomic.Int32
		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			if attempt.Add(1) == 1 {
				f := &fakeProviderClient{callbacks: cb}
				fakeCh <- f
				return f, nil
			}
			return nil, errors.New("network unreachable")
		})
		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnError(errors.New("connection reset by peer"))
		fake1.callbacks.OnClose()

		waitUntil(t, time.Second, "terminal close fired on reconnect exhausted", func() bool {
			return sess.isSessionClosed() && termCalls.Load() == 1
		})
	})
}

func TestGoAwayOldClosesBeforeReplacementSetupAndBuffersText(t *testing.T) {
	sess, rec := newResumptionSession(t)
	fakeCh := make(chan *fakeProviderClient, 4)
	releaseDial := make(chan struct{})
	var dialCount atomic.Int32

	startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		n := dialCount.Add(1)
		if n == 2 {
			<-releaseDial
		}
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	})

	fake1 := <-fakeCh
	fake1.callbacks.OnSetupComplete()
	fake1.callbacks.OnResumptionUpdate("tok-1")

	// Start GoAway swap while dial blocks, then close old connection before replacement completes.
	fake1.callbacks.OnGoAway("10s")
	fake1.callbacks.OnClose()

	waitUntil(t, time.Second, "providerDialing after old close", func() bool {
		return sess.getProviderState() == providerDialing
	})

	var textMsg gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"text_chunk","turn_id":4,"data":{"text":"hello kai"}}`), &textMsg); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(textMsg, time.Now())

	close(releaseDial)
	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for fake2")
	}

	fake2.callbacks.OnSetupComplete()
	waitUntil(t, time.Second, "fake2 active and buffered text flushed", func() bool {
		evs := fake2.snapshotEvents()
		return sess.getProviderState() == providerActive && len(evs) == 1
	})

	evs := fake2.snapshotEvents()
	if evs[0].kind != eventText || evs[0].text != "hello kai" {
		t.Fatalf("expected buffered text_chunk flushed to fake2, got %+v", evs)
	}
	if got := dialCount.Load(); got != 2 {
		t.Fatalf("expected exactly 2 dials (no duplicate reconnectLoop from old OnClose), got %d", got)
	}
	if rec.hasStatus("reconnecting") {
		t.Fatalf("expected zero reconnecting frames, got %+v", rec.snapshot())
	}
}

func TestStandbyResumeFailureEmitsReconnectingThenListening(t *testing.T) {
	sess, rec := newResumptionSession(t)
	fakeCh := make(chan *fakeProviderClient, 2)
	var dialCount atomic.Int32

	sess.dialProvider = func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
		n := dialCount.Add(1)
		// Attempt 1 (tok-1) and fallback Attempt 2 ("") in resumeFromStandby both fail,
		// triggering reconnectLoopFrom(gen, 1, false). Attempt 3 succeeds.
		if n <= 2 {
			return nil, errors.New("transient network failure")
		}
		f := &fakeProviderClient{callbacks: cb}
		fakeCh <- f
		return f, nil
	}
	sess.setResumeHandle("tok-1")
	sess.geminiMu.Lock()
	sess.firstSetupDone = true
	sess.providerState = providerStandby
	sess.geminiMu.Unlock()

	var turnStart gemini.ClientMessage
	if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":6}`), &turnStart); err != nil {
		t.Fatal(err)
	}
	sess.handleClientMessage(turnStart, time.Now())

	var fake2 *fakeProviderClient
	select {
	case fake2 = <-fakeCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for reconnectLoopFrom retry dial")
	}

	if !rec.hasStatus("reconnecting") {
		t.Fatalf("expected status:reconnecting before retry dial, got %+v", rec.snapshot())
	}

	fake2.callbacks.OnSetupComplete()
	waitUntil(t, time.Second, "providerActive and listening status sent", func() bool {
		return sess.getProviderState() == providerActive && rec.hasStatus("listening")
	})

	msgs := rec.snapshot()
	var statuses []string
	for _, m := range msgs {
		if m.Type == "status" {
			statuses = append(statuses, m.Status)
		}
	}
	if len(statuses) != 2 || statuses[0] != "reconnecting" || statuses[1] != "listening" {
		t.Fatalf("expected [reconnecting listening], got %v", statuses)
	}
}

func TestAsyncPreSetupCloseClearsStaleHandleAndFallsBackOnce(t *testing.T) {
	t.Run("lazy_resume", func(t *testing.T) {
		sess, rec := newResumptionSession(t)
		var mu sync.Mutex
		var attempts []string
		fakeCh := make(chan *fakeProviderClient, 4)
		var badClient *fakeProviderClient

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			mu.Lock()
			attempts = append(attempts, handle)
			mu.Unlock()
			f := &fakeProviderClient{callbacks: cb}
			if handle == "bad-handle" {
				mu.Lock()
				badClient = f
				mu.Unlock()
				go func() {
					time.Sleep(2 * time.Millisecond)
					f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): invalid session handle"))
					f.callbacks.OnClose()
				}()
				return f, nil
			}
			fakeCh <- f
			return f, nil
		})

		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("bad-handle")

		fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
		fake1.callbacks.OnClose()
		waitUntil(t, time.Second, "providerStandby", func() bool {
			return sess.getProviderState() == providerStandby
		})

		var turnStart gemini.ClientMessage
		if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":3}`), &turnStart); err != nil {
			t.Fatal(err)
		}
		sess.handleClientMessage(turnStart, time.Now())
		sess.handleClientAudio([]byte{7, 8}, time.Now())
		sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())

		var fake2 *fakeProviderClient
		select {
		case fake2 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for fresh fallback dial after pre-setup close")
		}

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		gotBad := badClient
		mu.Unlock()
		if len(gotAttempts) != 3 || gotAttempts[0] != "" || gotAttempts[1] != "bad-handle" || gotAttempts[2] != "" {
			t.Fatalf("expected attempts [\"\" \"bad-handle\" \"\"], got %v", gotAttempts)
		}
		if gotBad == nil || !gotBad.isClosedSilently() {
			t.Fatalf("expected failed pre-setup client to be closed silently")
		}
		if sess.getResumeHandle() != "" {
			t.Fatalf("expected stale resume handle cleared, got %q", sess.getResumeHandle())
		}

		fake2.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake2 active and buffered turn flushed", func() bool {
			return sess.getProviderState() == providerActive && len(fake2.snapshotEvents()) == 3
		})
		for _, ev := range fake2.snapshotEvents() {
			if ev.kind == eventText {
				t.Fatalf("fallback after firstSetupDone must skip greeting, got %+v", ev)
			}
		}
		if rec.hasStatus("reconnecting") {
			t.Fatalf("expected no reconnecting status frame on single fallback, got %+v", rec.snapshot())
		}
	})

	t.Run("initial_resume_start", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		sess.SetInitialResumeHandle("bad-handle")

		var mu sync.Mutex
		var attempts []string
		fakeCh := make(chan *fakeProviderClient, 2)
		var badClient *fakeProviderClient

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			mu.Lock()
			attempts = append(attempts, handle)
			mu.Unlock()
			f := &fakeProviderClient{callbacks: cb}
			if handle == "bad-handle" {
				mu.Lock()
				badClient = f
				mu.Unlock()
				go func() {
					time.Sleep(2 * time.Millisecond)
					f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): invalid session handle"))
					f.callbacks.OnClose()
				}()
				return f, nil
			}
			fakeCh <- f
			return f, nil
		})

		var fake1 *fakeProviderClient
		select {
		case fake1 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for initial fallback dial after pre-setup close")
		}

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		gotBad := badClient
		mu.Unlock()
		if len(gotAttempts) != 2 || gotAttempts[0] != "bad-handle" || gotAttempts[1] != "" {
			t.Fatalf("expected attempts [\"bad-handle\" \"\"], got %v", gotAttempts)
		}
		if gotBad == nil || !gotBad.isClosedSilently() {
			t.Fatalf("expected failed pre-setup client to be closed silently")
		}
		if sess.getResumeHandle() != "" {
			t.Fatalf("expected stale resume handle cleared, got %q", sess.getResumeHandle())
		}

		fake1.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake1 active", func() bool {
			return sess.getProviderState() == providerActive && sess.getGeminiClient() == fake1
		})
		for _, ev := range fake1.snapshotEvents() {
			if ev.kind == eventText {
				t.Fatalf("resumed reconnect with firstSetupDone=true must skip greeting, got %+v", ev)
			}
		}
	})

	t.Run("initial_resume_both_fail_returns_error_without_looping", func(t *testing.T) {
		sess, _ := newResumptionSession(t)
		sess.SetInitialResumeHandle("bad-handle")
		var termCalls atomic.Int32
		sess.SetOnTerminalClose(func() { termCalls.Add(1) })

		var mu sync.Mutex
		var attempts []string
		var clients []*fakeProviderClient

		done := startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			f := &fakeProviderClient{callbacks: cb}
			mu.Lock()
			attempts = append(attempts, handle)
			clients = append(clients, f)
			mu.Unlock()
			go func() {
				time.Sleep(2 * time.Millisecond)
				f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): rejected"))
				f.callbacks.OnClose()
			}()
			return f, nil
		})

		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected Start() to return error when both resume and fallback fail pre-setup")
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for Start() to return error")
		}

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		gotClients := append([]*fakeProviderClient(nil), clients...)
		mu.Unlock()
		if len(gotAttempts) != 2 || gotAttempts[0] != "bad-handle" || gotAttempts[1] != "" {
			t.Fatalf("expected exactly [\"bad-handle\" \"\"], got %v", gotAttempts)
		}
		for i, c := range gotClients {
			if !c.isClosedSilently() {
				t.Fatalf("client[%d] was not closed silently", i)
			}
		}
		if sess.getResumeHandle() != "" {
			t.Fatalf("expected stale resume handle cleared, got %q", sess.getResumeHandle())
		}
		if termCalls.Load() != 1 {
			t.Fatalf("expected terminal close callback once, got %d", termCalls.Load())
		}
	})

	t.Run("standby_both_fail_advances_reconnectLoopFrom_attempt", func(t *testing.T) {
		sess, rec := newResumptionSession(t)
		sess.SetInitialResumeHandle("bad-handle")
		sess.geminiMu.Lock()
		sess.providerState = providerStandby
		sess.geminiMu.Unlock()

		var dialCount atomic.Int32
		var mu sync.Mutex
		var attempts []string
		fakeCh := make(chan *fakeProviderClient, 1)

		sess.dialProvider = func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			n := dialCount.Add(1)
			mu.Lock()
			attempts = append(attempts, handle)
			mu.Unlock()
			f := &fakeProviderClient{callbacks: cb}
			if n <= 2 {
				go func() {
					time.Sleep(2 * time.Millisecond)
					f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): temporary failure"))
					f.callbacks.OnClose()
				}()
				return f, nil
			}
			fakeCh <- f
			return f, nil
		}

		var turnStart gemini.ClientMessage
		if err := json.Unmarshal([]byte(`{"type":"turn_start","turn_id":9}`), &turnStart); err != nil {
			t.Fatal(err)
		}
		sess.handleClientMessage(turnStart, time.Now())

		var fake3 *fakeProviderClient
		select {
		case fake3 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for reconnectLoopFrom attempt")
		}

		if !rec.hasStatus("reconnecting") {
			t.Fatalf("expected status:reconnecting when advancing to attempt 1, got %+v", rec.snapshot())
		}
		fake3.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake3 active", func() bool {
			return sess.getProviderState() == providerActive && rec.hasStatus("listening")
		})

		mu.Lock()
		gotAttempts := append([]string(nil), attempts...)
		mu.Unlock()
		if len(gotAttempts) != 3 || gotAttempts[0] != "bad-handle" || gotAttempts[1] != "" || gotAttempts[2] != "" {
			t.Fatalf("expected attempts [\"bad-handle\" \"\" \"\"], got %v", gotAttempts)
		}
	})
}

func TestConcurrentOnCloseAndUserActivity(t *testing.T) {
	for iter := 0; iter < 30; iter++ {
		sess, _ := newResumptionSession(t)
		fakeCh := make(chan *fakeProviderClient, 4)

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			f := &fakeProviderClient{callbacks: cb}
			fakeCh <- f
			return f, nil
		})

		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("tok-1")

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			fake1.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): Connection closed due to inactivity"))
			fake1.callbacks.OnClose()
		}()
		go func() {
			defer wg.Done()
			var turnStart gemini.ClientMessage
			_ = json.Unmarshal([]byte(`{"type":"turn_start","turn_id":1}`), &turnStart)
			sess.handleClientMessage(turnStart, time.Now())
			sess.handleClientAudio([]byte{1, 2}, time.Now())
			if iter%2 == 0 {
				sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())
			}
		}()
		wg.Wait()

		if sess.getProviderState() == providerStandby {
			if sess.isActivityOpen() {
				t.Fatalf("iter %d: parked in standby while activityOpen is true", iter)
			}
			// If standby was entered cleanly after turn_complete, wake via a new turn to verify recovery.
			var wakeStart gemini.ClientMessage
			_ = json.Unmarshal([]byte(`{"type":"turn_start","turn_id":2}`), &wakeStart)
			sess.handleClientMessage(wakeStart, time.Now())
			sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())
		}

		var fake2 *fakeProviderClient
		select {
		case fake2 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatalf("iter %d: timed out waiting for replacement dial (state=%d activityOpen=%v)", iter, sess.getProviderState(), sess.isActivityOpen())
		}

		if sess.getProviderState() == providerStandby {
			t.Fatalf("iter %d: must not stay in standby with pending/open activity", iter)
		}

		fake2.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake2 active", func() bool {
			return sess.getProviderState() == providerActive && sess.getGeminiClient() == fake2
		})

		if sess.isActivityOpen() {
			sess.handleClientMessage(clientMsg(t, "turn_complete"), time.Now())
		}

		var starts, ends int
		for _, ev := range fake2.snapshotEvents() {
			switch ev.kind {
			case eventActivityStart:
				starts++
			case eventActivityEnd:
				ends++
			}
		}
		if starts != ends {
			t.Fatalf("iter %d: mismatched activityStart=%d activityEnd=%d on replacement client", iter, starts, ends)
		}
		if sess.isActivityOpen() {
			t.Fatalf("iter %d: expected activityOpen=false after turn_complete", iter)
		}
		sess.Close()
	}
}

func TestGoAwayPreSetupCloseAndStaleCallbackGuard(t *testing.T) {
	t.Run("pre_setup_close_falls_back_while_old_active", func(t *testing.T) {
		sess, rec := newResumptionSession(t)
		fakeCh := make(chan *fakeProviderClient, 4)
		var dialCount atomic.Int32

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			n := dialCount.Add(1)
			f := &fakeProviderClient{callbacks: cb}
			if n == 2 && handle == "bad-handle" {
				go func() {
					time.Sleep(2 * time.Millisecond)
					f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): stale"))
					f.callbacks.OnClose()
				}()
				return f, nil
			}
			fakeCh <- f
			return f, nil
		})

		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("bad-handle")

		fake1.callbacks.OnGoAway("30s")

		var fake2 *fakeProviderClient
		select {
		case fake2 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for fallback GoAway replacement")
		}

		if sess.getGeminiClient() != fake1 || fake1.isClosed() {
			t.Fatal("expected old client to stay active until fallback replacement completes setup")
		}

		fake2.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake2 active and fake1 closed silently", func() bool {
			return sess.getGeminiClient() == fake2 && fake1.isClosedSilently()
		})

		// Stale callbacks from replaced fake1 must be ignored.
		before := len(rec.snapshot())
		fake1.callbacks.OnAudioChunk("c3RhbGU=")
		fake1.callbacks.OnTranscription("kai", "stale text")
		fake1.callbacks.OnInterrupted()
		fake1.callbacks.OnTurnComplete()
		if after := len(rec.snapshot()); after != before {
			t.Fatalf("expected stale callbacks from old client to be ignored, got %d new messages", after-before)
		}
	})

	t.Run("both_fail_retires_old_before_reconnectLoopFrom", func(t *testing.T) {
		sess, rec := newResumptionSession(t)
		fakeCh := make(chan *fakeProviderClient, 4)
		var dialCount atomic.Int32

		startSessionWithFake(t, sess, func(cb gemini.ClientCallbacks, handle string) (providerClient, error) {
			n := dialCount.Add(1)
			f := &fakeProviderClient{callbacks: cb}
			if n == 2 || n == 3 {
				go func() {
					time.Sleep(2 * time.Millisecond)
					f.callbacks.OnError(errors.New("websocket: close 1008 (policy violation): rejected"))
					f.callbacks.OnClose()
				}()
				return f, nil
			}
			fakeCh <- f
			return f, nil
		})

		fake1 := <-fakeCh
		fake1.callbacks.OnSetupComplete()
		fake1.callbacks.OnResumptionUpdate("bad-handle")

		fake1.callbacks.OnGoAway("30s")

		var fake3 *fakeProviderClient
		select {
		case fake3 = <-fakeCh:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for reconnectLoopFrom dial after GoAway fallback failure")
		}

		if !fake1.isClosedSilently() {
			t.Fatal("expected old client to be closed silently before entering reconnectLoopFrom")
		}
		if sess.getGeminiClient() != nil {
			t.Fatal("expected s.geminiClient to be cleared before entering reconnectLoopFrom")
		}
		if !rec.hasStatus("reconnecting") {
			t.Fatalf("expected reconnecting status in reconnectLoopFrom, got %+v", rec.snapshot())
		}

		// Stale callbacks from retired old client must not emit frames.
		before := len(rec.snapshot())
		fake1.callbacks.OnAudioChunk("c3RhbGU=")
		fake1.callbacks.OnTranscription("kai", "stale text")
		fake1.callbacks.OnInterrupted()
		fake1.callbacks.OnTurnComplete()
		if after := len(rec.snapshot()); after != before {
			t.Fatalf("expected stale callbacks from retired old client to be ignored, got %d new messages", after-before)
		}

		fake3.callbacks.OnSetupComplete()
		waitUntil(t, time.Second, "fake3 active", func() bool {
			return sess.getGeminiClient() == fake3 && sess.getProviderState() == providerActive
		})
	})
}
