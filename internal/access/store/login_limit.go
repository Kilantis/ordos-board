package store

import (
	"sync"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

// loginLimit permits one password check per second, a burst of five,
// and at most two concurrent checks across all accounts.
type loginLimit struct {
	mu       sync.Mutex
	started  bool
	updated  time.Time
	credit   time.Duration
	inFlight int
}

// burst is the credit a quiet server accumulates.
const burst = 5 * time.Second

// admit takes credit for one password check.
func (l *loginLimit) admit(now time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.started {
		l.started, l.updated, l.credit = true, now, burst
	} else if elapsed := now.Sub(l.updated); elapsed > 0 {
		l.credit = min(l.credit+min(elapsed, burst), burst)
		l.updated = now
	}
	if l.inFlight >= 2 || l.credit < time.Second {
		return access.ErrLoginBusy
	}
	l.credit -= time.Second
	l.inFlight++
	return nil
}

// done releases one admitted check.
func (l *loginLimit) done() {
	l.mu.Lock()
	l.inFlight--
	l.mu.Unlock()
}
