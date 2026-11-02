// Token pacing for TPM-limited benchmark runs. The provider limits tokens
// per minute, not calls: see EstimateLiveTurnTokens for the budgeting basis.
package benchkit

import (
	"sync"
	"time"
)

// Token estimates for TPM budgeting. A Live turn is dominated by context
// re-billing: every turn re-processes the session's retained audio, so a
// late-session turn costs far more than its own seconds of audio. The numbers
// below are conservative ceilings, not measurements: staying under them keeps
// a paced bench well inside a per-minute token limit.
const (
	// EstimateLiveTurnTokens bounds one paced audio turn (its own audio plus
	// the retained context it re-processes).
	EstimateLiveTurnTokens = 4000
)

// TokenPacer enforces a tokens-per-minute budget across bench turns. The
// provider limits tokens per minute, not calls, so spacing work by wall clock
// alone cannot prevent 429s: the pacer accounts estimated tokens against a
// rolling minute window and sleeps when the budget is spent.
type TokenPacer struct {
	mu           sync.Mutex
	budgetPerMin int
	windowStart  time.Time
	spent        int
	now          func() time.Time
	sleep        func(time.Duration)
}

// NewTokenPacer builds a pacer for budget tokens per minute. A budget <= 0
// disables pacing (every Wait returns immediately).
func NewTokenPacer(budgetPerMin int) *TokenPacer {
	return &TokenPacer{
		budgetPerMin: budgetPerMin,
		now:          time.Now,
		sleep:        time.Sleep,
	}
}

// Wait blocks until n tokens fit in the current minute window, then spends
// them. Calls are serialized: concurrent turns share one budget.
func (p *TokenPacer) Wait(n int) {
	if p.budgetPerMin <= 0 {
		return
	}
	for {
		p.mu.Lock()
		now := p.now()
		if now.Sub(p.windowStart) >= time.Minute {
			p.windowStart = now
			p.spent = 0
		}
		if p.spent+n <= p.budgetPerMin {
			p.spent += n
			p.mu.Unlock()
			return
		}
		wait := p.windowStart.Add(time.Minute).Sub(now) + time.Second
		p.mu.Unlock()
		p.sleep(wait)
	}
}
