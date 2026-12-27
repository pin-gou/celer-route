package handlers

import (
	"testing"
	"time"

	"github.com/valyala/fasthttp"
)

func TestPublicRateLimiterSlidingWindow(t *testing.T) {
	now := time.Now().UTC()
	lim := NewPublicRateLimiter(PublicRateLimiterOptions{
		Window:      time.Minute,
		MaxRequests: 2,
		Now:         func() time.Time { return now },
	})
	if ok, _ := lim.Allow("k"); !ok {
		t.Fatalf("first request must be allowed")
	}
	if ok, _ := lim.Allow("k"); !ok {
		t.Fatalf("second request must be allowed")
	}
	ok, retry := lim.Allow("k")
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("third request must be blocked with retry, ok=%v retry=%v", ok, retry)
	}
	if ok, _ := lim.Allow("other"); !ok {
		t.Fatalf("different key must be independent")
	}
	now = now.Add(time.Minute + time.Second)
	if ok, _ := lim.Allow("k"); !ok {
		t.Fatalf("request after window must be allowed again")
	}
}

func TestPublicInvitationEndpointsReturn429WithRetryAfterAndRecover(t *testing.T) {
	now := time.Now().UTC()
	lim := NewPublicRateLimiter(PublicRateLimiterOptions{
		Window:      time.Minute,
		MaxRequests: 1,
		Now:         func() time.Time { return now },
	})
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-limit", "team-7", "limit@example.com"))
	h := NewInvitationHandler(store, nil)
	h.SetPublicRateLimiter(lim)

	// GET: second call (even with an unknown token) is 429 before lookup.
	first := invitationLookupCtx("tok-limit")
	h.getInvitationByToken(first)
	if first.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("first GET: want 200, got %d", first.Response.StatusCode())
	}
	second := invitationLookupCtx("does-not-exist")
	h.getInvitationByToken(second)
	if second.Response.StatusCode() != fasthttp.StatusTooManyRequests {
		t.Fatalf("second GET: want 429, got %d", second.Response.StatusCode())
	}
	if got := string(second.Response.Header.Peek("Retry-After")); got == "" || got == "0" {
		t.Fatalf("429 must include positive Retry-After, got %q", got)
	}
	now = now.Add(time.Minute + time.Second)
	third := invitationLookupCtx("tok-limit")
	h.getInvitationByToken(third)
	if third.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("GET after window: want 200, got %d", third.Response.StatusCode())
	}

	// accept and decline have their own action buckets and also 429.
	accept1 := acceptCtx("tok-limit", map[string]any{"password": "StrongPassword1!"})
	h.acceptInvitation(accept1)
	if accept1.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("accept1: want 201, got %d (body=%s)", accept1.Response.StatusCode(), accept1.Response.Body())
	}
	accept2 := acceptCtx("tok-limit", map[string]any{"password": "StrongPassword1!"})
	h.acceptInvitation(accept2)
	if accept2.Response.StatusCode() != fasthttp.StatusTooManyRequests {
		t.Fatalf("accept2: want 429, got %d", accept2.Response.StatusCode())
	}
	if got := string(accept2.Response.Header.Peek("Retry-After")); got == "" {
		t.Fatalf("accept 429 missing Retry-After")
	}

	store.seedInvitation(usableInvitation("tok-decline-limit", "team-7", "decline@example.com"))
	decl1 := invitationLookupCtx("tok-decline-limit")
	h.declineInvitation(decl1)
	if decl1.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("decline1: want 200, got %d (body=%s)", decl1.Response.StatusCode(), decl1.Response.Body())
	}
	decl2 := invitationLookupCtx("tok-decline-limit")
	h.declineInvitation(decl2)
	if decl2.Response.StatusCode() != fasthttp.StatusTooManyRequests {
		t.Fatalf("decline2: want 429, got %d", decl2.Response.StatusCode())
	}
}

func TestPublicPasswordResetEndpointsRateLimited(t *testing.T) {
	now := time.Now().UTC()
	lim := NewPublicRateLimiter(PublicRateLimiterOptions{
		Window:      time.Minute,
		MaxRequests: 1,
		Now:         func() time.Time { return now },
	})
	store := newFakeInvitationStore()
	store.seedInvitation(usablePasswordReset("tok-pr-limit", "pr@example.com"))
	h := NewPasswordResetHandler(store)
	h.SetPublicRateLimiter(lim)

	first := invitationLookupCtx("tok-pr-limit")
	h.getPasswordReset(first)
	if first.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("first reset GET: want 200, got %d", first.Response.StatusCode())
	}
	second := invitationLookupCtx("tok-pr-limit")
	h.getPasswordReset(second)
	if second.Response.StatusCode() != fasthttp.StatusTooManyRequests {
		t.Fatalf("second reset GET: want 429, got %d", second.Response.StatusCode())
	}
	if got := string(second.Response.Header.Peek("Retry-After")); got == "" {
		t.Fatalf("reset 429 missing Retry-After")
	}
	now = now.Add(time.Minute + time.Second)
	third := invitationLookupCtx("tok-pr-limit")
	h.getPasswordReset(third)
	if third.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("reset GET after window: want 200, got %d", third.Response.StatusCode())
	}

	accept1 := acceptCtx("tok-pr-limit", map[string]any{"password": "StrongPassword1!"})
	// No matching user row exists -> 410, still consumes the bucket.
	h.acceptPasswordReset(accept1)
	accept2 := acceptCtx("tok-pr-limit", map[string]any{"password": "StrongPassword1!"})
	h.acceptPasswordReset(accept2)
	if accept2.Response.StatusCode() != fasthttp.StatusTooManyRequests {
		t.Fatalf("reset accept second call: want 429, got %d", accept2.Response.StatusCode())
	}
}
