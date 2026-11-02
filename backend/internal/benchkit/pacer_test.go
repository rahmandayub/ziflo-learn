// backend/internal/benchkit/pacer_test.go
package benchkit

import (
	"sync"
	"testing"
	"time"
)

// A pacer with budget disabled never sleeps.
func TestDisabledPacerNeverSleeps(t *testing.T) {
	for _, budget := range []int{0, -100} {
		p := NewTokenPacer(budget)
		slept := false
		p.sleep = func(d time.Duration) { slept = true }
		p.Wait(100000)
		if slept {
			t.Errorf("budget %d must not sleep", budget)
		}
	}
}

// Spending past the budget waits for the window to roll; the wait then
// succeeds without a second sleep.
func TestPacerWaitsForWindowRoll(t *testing.T) {
	p := NewTokenPacer(100)
	now := time.Now()
	p.now = func() time.Time { return now }
	var sleeps []time.Duration
	p.sleep = func(d time.Duration) {
		sleeps = append(sleeps, d)
		now = now.Add(d) // the sleep advances the clock past the window
	}

	p.Wait(60)
	p.Wait(60) // 120 > 100: must sleep once, then fit the fresh window
	if len(sleeps) != 1 {
		t.Fatalf("expected exactly one backoff sleep, got %v", sleeps)
	}
	if sleeps[0] <= 0 {
		t.Errorf("backoff sleep must be positive, got %v", sleeps[0])
	}
	p.Wait(40)
	if len(sleeps) != 1 {
		t.Errorf("fresh window must absorb the next spend, sleeps=%v", sleeps)
	}
}

// Concurrent turns share one budget: 10 x 60 tokens against a 100 budget
// must force backoffs, never exceed silently. The fake clock advances with
// every sleep so the window rolls without a real-minute wait.
func TestPacerSerializesConcurrentSpend(t *testing.T) {
	p := NewTokenPacer(100)
	var mu sync.Mutex
	now := time.Now()
	p.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	slept := 0
	p.sleep = func(d time.Duration) {
		mu.Lock()
		slept++
		now = now.Add(d)
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.Wait(60)
		}()
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if slept == 0 {
		t.Error("over-budget concurrent spend must back off")
	}
}
