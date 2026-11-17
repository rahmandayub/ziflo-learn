package session

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"ziflo/backend/internal/gemini"
)

// SendControlFrame is the only write path gate goroutines may use while a
// session owns the socket. This hammers it concurrently with the session's
// own writes: under -race any unsynchronised path fails, and every frame
// must arrive intact (no interleaved JSON).
func TestSendControlFrameSerializesConcurrentWriters(t *testing.T) {
	sess, received := newSessionWithClient(t)

	const writers = 8
	const perWriter = 50
	const directPerWriter = 50
	const total = writers * (perWriter + directPerWriter)

	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				// Gate-side write (heartbeat / warning path).
				sess.SendControlFrame(gemini.ServerMessage{
					Type:   "status",
					Status: fmt.Sprintf("gate-%d-%d", w, i),
				})
				// Session-side write (media loops).
				sess.sendClientMessage(gemini.ServerMessage{
					Type:   "status",
					Status: "direct",
				})
			}
		}(w)
	}
	wg.Wait()

	want := make(map[string]int, total)
	for w := 0; w < writers; w++ {
		for i := 0; i < perWriter; i++ {
			want[fmt.Sprintf("gate-%d-%d", w, i)] = 1
		}
	}
	want["direct"] = writers * directPerWriter

	deadline := time.Now().Add(10 * time.Second)
	got := 0
	for got < total {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("received %d/%d frames before deadline (writes lost or interleaved)", got, total)
		}
		select {
		case sm := <-received:
			if sm.Type != "status" {
				t.Fatalf("frame %d type = %q, want status (corrupt interleave?)", got, sm.Type)
			}
			want[sm.Status]--
			got++
		case <-time.After(remaining):
			t.Fatalf("received %d/%d frames before deadline (writes lost or interleaved)", got, total)
		}
	}
	for status, n := range want {
		if n != 0 {
			t.Fatalf("status %q count off by %d (frames lost or duplicated)", status, n)
		}
	}
}
