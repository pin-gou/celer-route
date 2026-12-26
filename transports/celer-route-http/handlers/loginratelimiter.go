package handlers

import (
	"sync"
	"time"

	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
)

// LoginLimiterOptions controls the in-memory login failure limiter. Zero
// values fall back to the defaults below.
type LoginLimiterOptions struct {
	Window         time.Duration // sliding failure window (default 15m)
	MaxFailures    int           // failures before lockout (default 5)
	LockDuration   time.Duration // base lockout duration (default 15m)
	MaxLockDuration time.Duration // optional exponential lock cap (default 1h)
	Now            func() time.Time
}

// LoginRateLimiter is a single-node in-memory brute-force limiter keyed by
// normalized account identifier + client IP. A successful login clears the
// entry. After MaxFailures within Window the key is temporarily locked;
// repeated lockouts back off exponentially up to MaxLockDuration.
//
// Boundary: state lives in process memory only. Multi-node deployments share
// nothing here — put a gateway/edge rate limiter in front for cluster-wide
// protection. A restart clears all locks.
type LoginRateLimiter struct {
	mu              sync.Mutex
	entries         map[string]*loginLimiterEntry
	window          time.Duration
	maxFailures     int
	lockDuration    time.Duration
	maxLockDuration time.Duration
	now             func() time.Time
}

type loginLimiterEntry struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
	lockLevel   int
	lastTouched time.Time
}

// NewLoginRateLimiter constructs a limiter with defaults applied.
func NewLoginRateLimiter(opts LoginLimiterOptions) *LoginRateLimiter {
	window := opts.Window
	if window <= 0 {
		window = 15 * time.Minute
	}
	maxFailures := opts.MaxFailures
	if maxFailures <= 0 {
		maxFailures = 5
	}
	lock := opts.LockDuration
	if lock <= 0 {
		lock = 15 * time.Minute
	}
	maxLock := opts.MaxLockDuration
	if maxLock <= 0 {
		maxLock = time.Hour
	}
	if maxLock < lock {
		maxLock = lock
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &LoginRateLimiter{
		entries:         make(map[string]*loginLimiterEntry),
		window:          window,
		maxFailures:     maxFailures,
		lockDuration:    lock,
		maxLockDuration: maxLock,
		now:             nowFn,
	}
}

// Allowed reports whether the key may attempt authentication now. When
// blocked it also returns the remaining lock duration.
func (l *LoginRateLimiter) Allowed(key string) (bool, time.Duration) {
	if l == nil || key == "" {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	entry, ok := l.entries[key]
	if !ok {
		return true, 0
	}
	if !entry.lockedUntil.IsZero() && entry.lockedUntil.After(now) {
		return false, entry.lockedUntil.Sub(now)
	}
	if !entry.lockedUntil.IsZero() && !entry.lockedUntil.After(now) {
		// Lock elapsed: start a fresh window but keep lockLevel so repeated
		// abuse keeps backing off.
		entry.lockedUntil = time.Time{}
		entry.failures = 0
		entry.windowStart = now
		entry.lastTouched = now
	}
	if entry.failures > 0 && now.Sub(entry.windowStart) > l.window {
		entry.failures = 0
		entry.windowStart = now
	}
	return true, 0
}

// RecordFailure records one failed authentication attempt for key.
func (l *LoginRateLimiter) RecordFailure(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) > 4096 {
		l.pruneLocked(now)
	}
	entry, ok := l.entries[key]
	if !ok {
		entry = &loginLimiterEntry{windowStart: now, lastTouched: now}
		l.entries[key] = entry
	}
	entry.lastTouched = now
	if entry.failures > 0 && now.Sub(entry.windowStart) > l.window {
		entry.failures = 0
		entry.windowStart = now
	}
	if entry.windowStart.IsZero() {
		entry.windowStart = now
	}
	entry.failures++
	if entry.failures >= l.maxFailures {
		entry.lockLevel++
		lock := l.lockDuration
		for i := 1; i < entry.lockLevel; i++ {
			lock *= 2
			if lock >= l.maxLockDuration {
				lock = l.maxLockDuration
				break
			}
		}
		if lock > l.maxLockDuration {
			lock = l.maxLockDuration
		}
		entry.lockedUntil = now.Add(lock)
		entry.failures = 0
		entry.windowStart = now
	}
}

// Reset clears the failure history for key (called after successful login).
func (l *LoginRateLimiter) Reset(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *LoginRateLimiter) pruneLocked(now time.Time) {
	horizon := l.window + l.maxLockDuration
	for key, entry := range l.entries {
		if !entry.lockedUntil.IsZero() && entry.lockedUntil.After(now) {
			continue
		}
		if now.Sub(entry.lastTouched) > horizon {
			delete(l.entries, key)
		}
	}
}

// loginClientIP derives a best-effort client identifier for limiter keys.
// It uses the TCP peer address (auditClientIP) rather than forgeable
// forwarded headers.
func loginClientIP(ctx *fasthttp.RequestCtx) string {
	if ip := auditClientIP(ctx); ip != "" {
		return ip
	}
	return "unknown"
}

func loginLimiterKey(prefix, identifier string, ctx *fasthttp.RequestCtx) string {
	return prefix + "|" + identifier + "|" + loginClientIP(ctx)
}

var (
	dummyPasswordOnce sync.Once
	dummyPasswordHash string
)

// dummyPasswordCompare performs a bcrypt comparison against a fixed dummy hash
// to keep timing roughly constant when an account does not exist. The result
// is always ignored.
func dummyPasswordCompare(password string) {
	if password == "" {
		return
	}
	dummyPasswordOnce.Do(func() {
		if h, err := encrypt.Hash("celer-route-dummy-password-for-timing"); err == nil {
			dummyPasswordHash = h
		}
	})
	if dummyPasswordHash != "" {
		_, _ = encrypt.CompareHash(dummyPasswordHash, password)
	}
}
