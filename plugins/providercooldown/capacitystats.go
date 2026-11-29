package providercooldown

import (
	"sync/atomic"

	"github.com/pin-gou/celer-route/core/schemas"
)

// Capacity-gate lifetime counters.
//
// Why these exist separately from markCount / suppressedCount: those two count
// what the cooldown RULES did after upstream returned 429. The capacity gate
// works BEFORE the request is sent, so every saved 429 was invisible on the
// stats surface — the north-star metric of the preventive half ("how many
// requests did we stop before they became a 429?") had no number at all.
//
// Two dimensions are tracked because the gate blocks on whichever budget
// crosses its threshold first, and an operator needs to know WHICH one keeps
// blocking: a token budget that trips every window means the TPM limit is
// wrong, a request budget that trips means the RPM limit is wrong. Blending
// them into one counter would hide exactly that.
//
// Naming note: "mark" here means "the gate refused a request", not
// "a key was cooled down" — the two are different events and are kept apart on
// purpose (mark_count on CooldownStats is the cooldown one).

// CapacityProviderCounters is one provider's slice of the gate's counters.
//
//   - MarkCount is the number of requests the gate refused.
//   - TokenMarkCount / RequestMarkCount split MarkCount by the budget that
//     tripped. A request whose both budgets are over counts in BOTH fields, so
//     the two can sum to more than MarkCount; MarkCount is the number of
//     refusals, the dimension counters answer "which budget fires".
//   - AllowedCount is the number of gate evaluations that let the request
//     through. It is the denominator that makes MarkCount readable: "3 of
//     1,203 evaluated" says something, "3 refusals" alone does not.
type CapacityProviderCounters struct {
	MarkCount        uint64 `json:"mark_count"`
	TokenMarkCount   uint64 `json:"token_mark_count"`
	RequestMarkCount uint64 `json:"request_mark_count"`
	AllowedCount     uint64 `json:"allowed_count"`
}

// CapacityCounters is the gate's lifetime rollup, surfaced under
// stats.capacity. It is always emitted (zeros for a fresh process) so a client
// can render "0 interceptions" only when the plugin really reports zero.
//
// PerProvider is keyed by ModelProvider (a string alias) and only contains
// providers that have had at least one gate evaluation; the embedded totals
// cover every provider.
type CapacityCounters struct {
	CapacityProviderCounters
	PerProvider map[schemas.ModelProvider]CapacityProviderCounters `json:"per_provider"`
}

// capacityCounterCell holds the mutable counters for one provider. Atomic
// because the gate path runs on every provider queue worker without taking
// CooldownState.mu — a mutex here would couple budget decisions to the
// cooldown map's lock, which is the exact coupling capacity.go avoids.
type capacityCounterCell struct {
	markCount        atomic.Uint64
	tokenMarkCount   atomic.Uint64
	requestMarkCount atomic.Uint64
	allowedCount     atomic.Uint64
}

// capacityMark records one refusal plus the budgets that were over their
// threshold. tokenHit / requestHit come straight from the gate's own check()
// (see capacityVerdict), so the counter never re-derives the decision.
//
// MarkCount is incremented once per refusal; the dimension counters once per
// tripped budget, which is why a refusal can increment both.
func (c *CooldownState) capacityMark(provider schemas.ModelProvider, tokenHit, requestHit bool) {
	if c == nil || provider == "" {
		return
	}
	c.capacityMarkCount.Add(1)
	cell := c.capacityCounterFor(provider)
	cell.markCount.Add(1)
	if tokenHit {
		c.capacityTokenMarkCount.Add(1)
		cell.tokenMarkCount.Add(1)
	}
	if requestHit {
		c.capacityRequestMarkCount.Add(1)
		cell.requestMarkCount.Add(1)
	}
}

// capacityAllow records one gate evaluation that let the request through.
func (c *CooldownState) capacityAllow(provider schemas.ModelProvider) {
	if c == nil || provider == "" {
		return
	}
	c.capacityAllowCount.Add(1)
	c.capacityCounterFor(provider).allowedCount.Add(1)
}

// capacityCounterFor returns the per-provider counter cell, creating it on
// first use. Only events create rows, so a provider with no gate activity
// never appears in per_provider (mirroring the other per-provider maps).
func (c *CooldownState) capacityCounterFor(provider schemas.ModelProvider) *capacityCounterCell {
	if v, ok := c.capacityCounters.Load(provider); ok {
		if cell, ok := v.(*capacityCounterCell); ok {
			return cell
		}
	}
	cell := &capacityCounterCell{}
	actual, _ := c.capacityCounters.LoadOrStore(provider, cell)
	stored, ok := actual.(*capacityCounterCell)
	if !ok {
		// Unreachable: only *capacityCounterCell is ever stored. Returning the
		// local cell keeps the counters live instead of panicking on the hot
		// path.
		return cell
	}
	return stored
}

// capacityStats builds the read-only view. PerProvider is always non-nil so
// JSON emits `{}` rather than `null`.
func (c *CooldownState) capacityStats() CapacityCounters {
	out := CapacityCounters{
		CapacityProviderCounters: CapacityProviderCounters{
			MarkCount:        c.capacityMarkCount.Load(),
			TokenMarkCount:   c.capacityTokenMarkCount.Load(),
			RequestMarkCount: c.capacityRequestMarkCount.Load(),
			AllowedCount:     c.capacityAllowCount.Load(),
		},
		PerProvider: make(map[schemas.ModelProvider]CapacityProviderCounters),
	}
	c.capacityCounters.Range(func(key, value any) bool {
		provider, ok := key.(schemas.ModelProvider)
		if !ok {
			return true
		}
		cell, ok := value.(*capacityCounterCell)
		if !ok {
			return true
		}
		out.PerProvider[provider] = CapacityProviderCounters{
			MarkCount:        cell.markCount.Load(),
			TokenMarkCount:   cell.tokenMarkCount.Load(),
			RequestMarkCount: cell.requestMarkCount.Load(),
			AllowedCount:     cell.allowedCount.Load(),
		}
		return true
	})
	return out
}
