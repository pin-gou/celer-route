package handlers

import (
	"fmt"
	"sync"
	"time"

	"github.com/valyala/fasthttp"
)

// PublicRateLimiterOptions tunes the single-node in-memory limiter used on
// unauthenticated invitation / password-reset endpoints. Zero values fall
// back to the defaults below.
type PublicRateLimiterOptions struct {
	Window      time.Duration // sliding window (default 1m)
	MaxRequests int           // requests allowed per key per window (default 60)
	Now         func() time.Time
}

// PublicRateLimiter is a small sliding-window request limiter keyed by
// action + client IP (and optionally token). It protects unauthenticated
// token endpoints from enumeration/brute-force abuse without ever consulting
// token existence before the limit check.
//
// Boundary: state lives in process memory only. Multi-node deployments share
// nothing and a restart clears all counters; put a gateway/edge limiter in
// front for cluster-wide protection.
type PublicRateLimiter struct {
	mu          sync.Mutex
	entries     map[string][]time.Time
	window      time.Duration
	maxRequests int
	now         func() time.Time
}

// NewPublicRateLimiter constructs a limiter with defaults applied.
func NewPublicRateLimiter(opts PublicRateLimiterOptions) *PublicRateLimiter {
	window := opts.Window
	if window <= 0 {
		window = time.Minute
	}
	maxRequests := opts.MaxRequests
	if maxRequests <= 0 {
		maxRequests = 60
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &PublicRateLimiter{
		entries:     make(map[string][]time.Time),
		window:      window,
		maxRequests: maxRequests,
		now:         nowFn,
	}
}

// Allow records one request for key and reports whether it is within the
// configured window. When blocked it returns the remaining wait duration.
func (l *PublicRateLimiter) Allow(key string) (bool, time.Duration) {
	if l == nil || key == "" {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-l.window)
	if len(l.entries) > 4096 {
		l.pruneLocked(cutoff)
	}
	hits := l.entries[key]
	kept := hits[:0]
	for _, ts := range hits {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= l.maxRequests {
		l.entries[key] = kept
		oldest := kept[0]
		retry := oldest.Add(l.window).Sub(now)
		if retry <= 0 {
			retry = time.Second
		}
		return false, retry
	}
	kept = append(kept, now)
	l.entries[key] = kept
	return true, 0
}

func (l *PublicRateLimiter) pruneLocked(cutoff time.Time) {
	for key, hits := range l.entries {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(l.entries, key)
		}
	}
}

// allowPublicRequest enforces the limiter and writes a 429 + Retry-After
// response when blocked. It returns false when the caller must stop.
func allowPublicRequest(ctx *fasthttp.RequestCtx, limiter *PublicRateLimiter, action string) bool {
	if limiter == nil {
		return true
	}
	key := action + "|" + loginClientIP(ctx)
	allowed, retryAfter := limiter.Allow(key)
	if allowed {
		return true
	}
	seconds := int(retryAfter.Seconds() + 0.999)
	if seconds < 1 {
		seconds = 1
	}
	ctx.Response.Header.Set("Retry-After", fmt.Sprintf("%d", seconds))
	SendError(ctx, fasthttp.StatusTooManyRequests, "Too many requests. Please try again later.")
	return false
}
