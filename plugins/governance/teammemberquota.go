package governance

import (
	"context"
	"fmt"
	"sort"
	"time"

	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"gorm.io/gorm"
)

// teamMemberQuotaKey is the composite sync.Map key for a team member quota.
// NUL is not a valid byte in team or user IDs, so the join is unambiguous.
func teamMemberQuotaKey(teamID, userID string) string {
	return teamID + "\x00" + userID
}

// GetTeamMemberQuota returns the live in-memory team member quota for a
// (team, user) pair, or nil when no quota is configured (the default
// "original behavior" case).
func (gs *LocalGovernanceStore) GetTeamMemberQuota(teamID, userID string) *configstoreTables.TableTeamMemberQuota {
	if teamID == "" || userID == "" {
		return nil
	}
	raw, ok := gs.teamMemberQuotas.Load(teamMemberQuotaKey(teamID, userID))
	if !ok || raw == nil {
		return nil
	}
	if q, ok := raw.(*configstoreTables.TableTeamMemberQuota); ok {
		return q
	}
	return nil
}

// TeamMemberQuotasSnapshot returns a copy of every in-memory team member
// quota. Used by tests/diagnostics; the live map is never exposed.
func (gs *LocalGovernanceStore) TeamMemberQuotasSnapshot() []*configstoreTables.TableTeamMemberQuota {
	out := make([]*configstoreTables.TableTeamMemberQuota, 0)
	gs.teamMemberQuotas.Range(func(_, value any) bool {
		if q, ok := value.(*configstoreTables.TableTeamMemberQuota); ok && q != nil {
			clone := *q
			out = append(out, &clone)
		}
		return true
	})
	return out
}

// loadTeamMemberQuotasFromDatabase hydrates the in-memory quota index after a
// full rebuild. Rows whose team no longer exists or whose membership is not
// active are intentionally skipped: historical rows are retained in the DB for
// audit/cleanup, but governance must never apply a quota to a removed member or
// deleted team.
func (gs *LocalGovernanceStore) loadTeamMemberQuotasFromDatabase(ctx context.Context, quotas []configstoreTables.TableTeamMemberQuota) error {
	if gs.configStore == nil {
		return nil
	}
	for i := range quotas {
		q := quotas[i]
		if q.TeamID == "" || q.UserID == "" {
			continue
		}
		if _, exists := gs.teams.Load(q.TeamID); !exists {
			continue
		}
		membership, err := gs.configStore.GetTeamMembership(ctx, q.TeamID, q.UserID)
		if err != nil {
			return fmt.Errorf("failed to verify membership for team member quota %s (%s/%s): %w", q.ID, q.TeamID, q.UserID, err)
		}
		if membership == nil || membership.Status != configstoreTables.TeamMemberStatusActive {
			continue
		}
		clone := q
		gs.teamMemberQuotas.Store(teamMemberQuotaKey(q.TeamID, q.UserID), &clone)
	}
	return nil
}

// UpsertTeamMemberQuotaInMemory installs or replaces a quota config while
// preserving in-memory usage and reset window state for an existing row (the
// same anti-clobber contract as UpsertBudgetConfig). A reload after a removed
// member rejoins has no prior entry, so it installs the persisted usage.
func (gs *LocalGovernanceStore) UpsertTeamMemberQuotaInMemory(ctx context.Context, quota *configstoreTables.TableTeamMemberQuota) {
	if quota == nil || quota.TeamID == "" || quota.UserID == "" {
		return
	}
	key := teamMemberQuotaKey(quota.TeamID, quota.UserID)
	for {
		raw, exists := gs.teamMemberQuotas.Load(key)
		if !exists {
			fresh := *quota
			if _, loaded := gs.teamMemberQuotas.LoadOrStore(key, &fresh); !loaded {
				return
			}
			continue
		}
		old, ok := raw.(*configstoreTables.TableTeamMemberQuota)
		if !ok || old == nil {
			replacement := *quota
			gs.teamMemberQuotas.Store(key, &replacement)
			return
		}
		merged := *quota
		merged.CurrentUsage = old.CurrentUsage
		merged.LastReset = old.LastReset
		if gs.teamMemberQuotas.CompareAndSwap(key, raw, &merged) {
			return
		}
	}
}

// DeleteTeamMemberQuotaInMemory evicts a quota from the hot-path index while
// leaving the database row untouched unless the caller also deleted it. A
// dump snapshot taken before this delete cannot resurrect usage because the
// row's reset generation is bumped.
func (gs *LocalGovernanceStore) DeleteTeamMemberQuotaInMemory(ctx context.Context, teamID, userID string) {
	if teamID == "" || userID == "" {
		return
	}
	key := teamMemberQuotaKey(teamID, userID)
	if raw, ok := gs.teamMemberQuotas.Load(key); ok {
		if q, ok := raw.(*configstoreTables.TableTeamMemberQuota); ok && q != nil {
			gs.markTeamMemberQuotaReset(q.ID)
		}
	}
	gs.teamMemberQuotas.Delete(key)
}

// DeleteTeamMemberQuotasForTeamInMemory evicts every quota belonging to a
// deleted team. DB rows are retained as historical audit records; governance
// stops applying them immediately and they are skipped on the next load
// because the team no longer exists.
func (gs *LocalGovernanceStore) DeleteTeamMemberQuotasForTeamInMemory(teamID string) {
	if teamID == "" {
		return
	}
	prefix := teamID + "\x00"
	gs.teamMemberQuotas.Range(func(key, value any) bool {
		k, ok := key.(string)
		if !ok {
			return true
		}
		if len(k) > len(prefix) && k[:len(prefix)] == prefix {
			if q, ok := value.(*configstoreTables.TableTeamMemberQuota); ok && q != nil {
				gs.markTeamMemberQuotaReset(q.ID)
			}
			gs.teamMemberQuotas.Delete(k)
		}
		return true
	})
}

func (gs *LocalGovernanceStore) teamMemberQuotaResetTarget(quota *configstoreTables.TableTeamMemberQuota, now time.Time) *time.Time {
	if quota == nil || quota.ResetDuration == "" {
		return nil
	}
	if _, err := configstoreTables.ParseDuration(quota.ResetDuration); err != nil {
		gs.logger.Error("invalid team member quota reset duration %s: %v", quota.ResetDuration, err)
		return nil
	}
	target := quota.WindowStart(now)
	if target.After(quota.LastReset) {
		return &target
	}
	return nil
}

func (gs *LocalGovernanceStore) markTeamMemberQuotaReset(quotaID string) {
	if quotaID == "" {
		return
	}
	gs.teamMemberQuotaResetMu.Lock()
	if gs.teamMemberQuotaResetGens == nil {
		gs.teamMemberQuotaResetGens = make(map[string]uint64)
	}
	gs.teamMemberQuotaResetGens[quotaID]++
	gs.teamMemberQuotaResetMu.Unlock()
}

func (gs *LocalGovernanceStore) teamMemberQuotaResetGensSnapshot() map[string]uint64 {
	gs.teamMemberQuotaResetMu.RLock()
	defer gs.teamMemberQuotaResetMu.RUnlock()
	gens := make(map[string]uint64, len(gs.teamMemberQuotaResetGens))
	for id, gen := range gs.teamMemberQuotaResetGens {
		gens[id] = gen
	}
	return gens
}

// CheckTeamMemberQuota enforces the team-scoped member quota for one
// (team, user) pair. No row (or expired-but-unswept window) allows the
// request so deployments without quotas keep their original behavior.
func (gs *LocalGovernanceStore) CheckTeamMemberQuota(ctx context.Context, teamID, userID string, request *EvaluationRequest, baselines map[string]float64) (Decision, error) {
	if teamID == "" || userID == "" {
		return DecisionAllow, nil
	}
	quota := gs.GetTeamMemberQuota(teamID, userID)
	if quota == nil {
		return DecisionAllow, nil
	}
	// A deleted team must never enforce a quota, even if a stale reference
	// somehow survived in memory.
	if _, exists := gs.teams.Load(teamID); !exists {
		return DecisionAllow, nil
	}
	now := time.Now()
	if gs.teamMemberQuotaResetTarget(quota, now) != nil {
		gs.logger.Debug("LocalStore CheckTeamMemberQuota: quota %s expired, skipping check", quota.ID)
		return DecisionAllow, nil
	}
	var baseline float64
	if baselines != nil {
		baseline = baselines[quota.ID]
	}
	if quota.CurrentUsage+baseline >= quota.MaxLimit {
		return DecisionBudgetExceeded, fmt.Errorf("team member quota budget exceeded: %.4f >= %.4f dollars",
			quota.CurrentUsage+baseline, quota.MaxLimit)
	}
	return DecisionAllow, nil
}

// UpdateTeamMemberQuotaUsageInMemory adds cost to the quota for one
// (team, user) pair. No-op when no quota row exists or the request has no
// team/user attribution.
func (gs *LocalGovernanceStore) UpdateTeamMemberQuotaUsageInMemory(ctx context.Context, teamID, userID string, cost float64) error {
	if teamID == "" || userID == "" || cost == 0 {
		return nil
	}
	return gs.BumpTeamMemberQuotaUsage(ctx, teamID, userID, cost)
}

// BumpTeamMemberQuotaUsage atomically increments CurrentUsage for a quota and
// rolls the window over inline when it has elapsed. Uses sync.Map.CompareAndSwap
// so concurrent increments are never dropped, mirroring BumpBudgetUsage.
func (gs *LocalGovernanceStore) BumpTeamMemberQuotaUsage(ctx context.Context, teamID, userID string, cost float64) error {
	key := teamMemberQuotaKey(teamID, userID)
	resetAttempts := 0
	for {
		raw, exists := gs.teamMemberQuotas.Load(key)
		if !exists || raw == nil {
			return nil
		}
		old, ok := raw.(*configstoreTables.TableTeamMemberQuota)
		if !ok || old == nil {
			return nil
		}
		target := gs.teamMemberQuotaResetTarget(old, time.Now())
		if target != nil && resetAttempts < maxRequestTimeResetAttempts {
			resetAttempts++
			gs.ResetExpiredTeamMemberQuotasInMemory(ctx, key)
			continue
		}
		clone := *old
		if target != nil {
			gs.logger.Error("team member quota %s reset target not converging after %d resets; applying inline reset to avoid request-path spin", old.ID, resetAttempts)
			clone.CurrentUsage = 0
			clone.LastReset = *target
			gs.markTeamMemberQuotaReset(old.ID)
		}
		clone.CurrentUsage += cost
		if gs.teamMemberQuotas.CompareAndSwap(key, raw, &clone) {
			return nil
		}
	}
}

// ResetTeamMemberQuotaAt atomically zeroes one quota's usage and advances its
// LastReset when the stored boundary is older than newLastReset. Concurrent
// resetters collapse into a single successful transition.
func (gs *LocalGovernanceStore) ResetTeamMemberQuotaAt(ctx context.Context, key string, newLastReset time.Time) (*configstoreTables.TableTeamMemberQuota, bool) {
	for {
		raw, exists := gs.teamMemberQuotas.Load(key)
		if !exists || raw == nil {
			return nil, false
		}
		old, ok := raw.(*configstoreTables.TableTeamMemberQuota)
		if !ok || old == nil {
			return nil, false
		}
		if !old.LastReset.Before(newLastReset) {
			return nil, false
		}
		clone := *old
		clone.CurrentUsage = 0
		clone.LastReset = newLastReset
		if gs.teamMemberQuotas.CompareAndSwap(key, raw, &clone) {
			return &clone, true
		}
	}
}

func (gs *LocalGovernanceStore) resetExpiredTeamMemberQuotaFromSnapshot(ctx context.Context, key string, quota *configstoreTables.TableTeamMemberQuota, now time.Time) *configstoreTables.TableTeamMemberQuota {
	target := gs.teamMemberQuotaResetTarget(quota, now)
	if target == nil {
		return nil
	}
	reset, ok := gs.ResetTeamMemberQuotaAt(ctx, key, *target)
	if !ok {
		return nil
	}
	gs.markTeamMemberQuotaReset(reset.ID)
	return reset
}

// ResetExpiredTeamMemberQuotasInMemory resets quotas whose window has elapsed.
// With no keys it scans every quota; with keys it only checks those entries.
func (gs *LocalGovernanceStore) ResetExpiredTeamMemberQuotasInMemory(ctx context.Context, keys ...string) []*configstoreTables.TableTeamMemberQuota {
	now := time.Now()
	var resetQuotas []*configstoreTables.TableTeamMemberQuota
	resetOne := func(key string, value any) {
		quota, ok := value.(*configstoreTables.TableTeamMemberQuota)
		if !ok || quota == nil {
			return
		}
		if reset := gs.resetExpiredTeamMemberQuotaFromSnapshot(ctx, key, quota, now); reset != nil {
			resetQuotas = append(resetQuotas, reset)
		}
	}
	if len(keys) == 0 {
		gs.teamMemberQuotas.Range(func(key, value any) bool {
			if k, ok := key.(string); ok {
				resetOne(k, value)
			}
			return true
		})
	} else {
		for _, key := range keys {
			if value, ok := gs.teamMemberQuotas.Load(key); ok {
				resetOne(key, value)
			}
		}
	}
	return resetQuotas
}

// ResetExpiredTeamMemberQuotas persists reset boundaries to the database. The
// strict "<" guard ensures a stale snapshot that lost a race cannot advance
// last_reset on its own.
func (gs *LocalGovernanceStore) ResetExpiredTeamMemberQuotas(ctx context.Context, resetQuotas []*configstoreTables.TableTeamMemberQuota) error {
	if gs.configStore == nil || len(resetQuotas) == 0 {
		return nil
	}
	rows := make([]*configstoreTables.TableTeamMemberQuota, 0, len(resetQuotas))
	for _, q := range resetQuotas {
		if q != nil {
			rows = append(rows, q)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	for start := 0; start < len(rows); start += dumpBatchSize {
		end := min(start+dumpBatchSize, len(rows))
		batch := rows[start:end]
		if err := gs.configStore.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			return gs.persistTeamMemberQuotaResetBatch(ctx, tx, batch)
		}); err != nil {
			return fmt.Errorf("failed to persist team member quota resets to database: %w", err)
		}
	}
	return nil
}

// persistTeamMemberQuotaResetBatch zeroes current_usage and advances
// last_reset for one batch of reset quotas, guarded on the stored boundary
// being strictly older so stale snapshots cannot rewind a reset.
func (gs *LocalGovernanceStore) persistTeamMemberQuotaResetBatch(ctx context.Context, tx *gorm.DB, batch []*configstoreTables.TableTeamMemberQuota) error {
	for _, row := range batch {
		if row == nil {
			continue
		}
		if err := tx.WithContext(ctx).
			Session(&gorm.Session{SkipHooks: true}).
			Model(&configstoreTables.TableTeamMemberQuota{}).
			Where("id = ? AND last_reset < ?", row.ID, row.LastReset).
			Updates(map[string]any{
				"current_usage": 0.0,
				"last_reset":    row.LastReset,
			}).Error; err != nil {
			return fmt.Errorf("failed to reset team member quota %s: %w", row.ID, err)
		}
	}
	return nil
}

// writeTeamMemberQuotaDumpBatch persists one dump batch of usage/window state.
// Rows whose reset generation changed after the snapshot are skipped so their
// pre-reset usage is never written back; the post-reset state is held in
// memory and lands on the next dump cycle.
func (gs *LocalGovernanceStore) writeTeamMemberQuotaDumpBatch(ctx context.Context, tx *gorm.DB, batch []*configstoreTables.TableTeamMemberQuota, gens map[string]uint64) error {
	gs.teamMemberQuotaResetMu.RLock()
	stale := make(map[string]bool)
	for _, row := range batch {
		if row == nil {
			continue
		}
		if gs.teamMemberQuotaResetGens[row.ID] != gens[row.ID] {
			stale[row.ID] = true
		}
	}
	gs.teamMemberQuotaResetMu.RUnlock()
	for _, row := range batch {
		if row == nil || stale[row.ID] {
			continue
		}
		if err := tx.WithContext(ctx).
			Session(&gorm.Session{SkipHooks: true}).
			Model(&configstoreTables.TableTeamMemberQuota{}).
			Where("id = ? AND last_reset <= ?", row.ID, row.LastReset).
			Updates(map[string]any{
				"current_usage": row.CurrentUsage,
				"last_reset":    row.LastReset,
			}).Error; err != nil {
			return fmt.Errorf("failed to dump team member quota %s: %w", row.ID, err)
		}
	}
	return nil
}

// DumpTeamMemberQuotas writes in-memory usage/window state for every quota to
// the database in bounded batches. The reset-generation snapshot prevents a
// dump that overlaps a reset from writing the pre-reset usage back.
func (gs *LocalGovernanceStore) DumpTeamMemberQuotas(ctx context.Context) error {
	if gs.configStore == nil {
		return nil
	}
	gens := gs.teamMemberQuotaResetGensSnapshot()
	rows := make([]*configstoreTables.TableTeamMemberQuota, 0)
	gs.teamMemberQuotas.Range(func(_, value any) bool {
		if q, ok := value.(*configstoreTables.TableTeamMemberQuota); ok && q != nil {
			clone := *q
			rows = append(rows, &clone)
		}
		return true
	})
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	for start := 0; start < len(rows); start += dumpBatchSize {
		end := min(start+dumpBatchSize, len(rows))
		batch := rows[start:end]
		if err := gs.configStore.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			return gs.writeTeamMemberQuotaDumpBatch(ctx, tx, batch, gens)
		}); err != nil {
			if isDumpDeadlock(err) {
				gs.logger.Debug("Team member quota dump chunk encountered deadlock (another node is updating) - will retry next cycle")
				continue
			}
			return fmt.Errorf("failed to dump team member quotas to database: %w", err)
		}
	}
	return nil
}
