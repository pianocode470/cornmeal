package auth

import (
	"sync"
	"time"
)

// Limiter slows down password guessing. Each key (an IP address) gets a
// number of failed attempts per window; all keys together get a larger
// budget, which still protects the server when it sits behind a reverse
// proxy and every request seems to come from the same address.
type Limiter struct {
	mu        sync.Mutex
	perKey    int
	global    int
	window    time.Duration
	now       func() time.Time
	failures  map[string][]time.Time
	allFailed []time.Time
}

// NewLimiter allows perKey failures per key and global failures in total
// within each window.
func NewLimiter(perKey, global int, window time.Duration) *Limiter {
	return &Limiter{perKey: perKey, global: global, window: window, now: time.Now, failures: map[string][]time.Time{}}
}

// Allow reports whether key may try again now.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.allFailed = l.recent(l.allFailed, now)
	f := l.recent(l.failures[key], now)
	if len(f) == 0 {
		delete(l.failures, key)
	} else {
		l.failures[key] = f
	}
	return len(f) < l.perKey && len(l.allFailed) < l.global
}

// Fail records a failed attempt.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.failures[key] = append(l.recent(l.failures[key], now), now)
	l.allFailed = append(l.recent(l.allFailed, now), now)
}

// Succeed clears a key's failures after a correct password.
func (l *Limiter) Succeed(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, key)
}

func (l *Limiter) recent(ts []time.Time, now time.Time) []time.Time {
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= l.window {
		i++
	}
	return ts[i:]
}
