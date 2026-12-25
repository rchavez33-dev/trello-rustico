package auth

import (
	"sync"
	"time"
)

const (
	defaultRateLimitWindow = time.Minute
	maxTrackedIPsBeforePrune = 1024
)

// LoginRateLimiter enforces a thread-safe per-IP sliding-window limit on login attempts.
type LoginRateLimiter struct {
	mu           sync.Mutex
	maxPerMinute int
	window       time.Duration
	clock        func() time.Time
	attempts     map[string][]time.Time
	lastPrune    time.Time
}

// NewLoginRateLimiter constructs a LoginRateLimiter.
// If maxPerMinute <= 0, rate limiting is disabled and Allow always permits requests.
func NewLoginRateLimiter(maxPerMinute int, clock func() time.Time) *LoginRateLimiter {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &LoginRateLimiter{
		maxPerMinute: maxPerMinute,
		window:       defaultRateLimitWindow,
		clock:        clock,
		attempts:     make(map[string][]time.Time),
		lastPrune:    clock(),
	}
}

// Allow checks and records a login attempt from ip.
// Returns (true, 0) when allowed, or (false, retryAfter) when rate-limited.
func (rl *LoginRateLimiter) Allow(ip string) (allowed bool, retryAfter time.Duration) {
	if rl == nil || rl.maxPerMinute <= 0 {
		return true, 0
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.clock()
	cutoff := now.Add(-rl.window)

	if now.Sub(rl.lastPrune) >= rl.window || len(rl.attempts) > maxTrackedIPsBeforePrune {
		rl.pruneAllLocked(cutoff)
		rl.lastPrune = now
	}

	valid := filterAfter(rl.attempts[ip], cutoff)
	if len(valid) >= rl.maxPerMinute {
		rl.attempts[ip] = valid
		wait := valid[0].Add(rl.window).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		return false, wait
	}

	valid = append(valid, now)
	rl.attempts[ip] = valid
	return true, 0
}

func (rl *LoginRateLimiter) pruneAllLocked(cutoff time.Time) {
	for ip, times := range rl.attempts {
		kept := filterAfter(times, cutoff)
		if len(kept) == 0 {
			delete(rl.attempts, ip)
		} else {
			rl.attempts[ip] = kept
		}
	}
}

func filterAfter(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	idx := 0
	for idx < len(times) && !times[idx].After(cutoff) {
		idx++
	}
	if idx == len(times) {
		return nil
	}
	if idx == 0 {
		return times
	}
	out := make([]time.Time, len(times)-idx)
	copy(out, times[idx:])
	return out
}
