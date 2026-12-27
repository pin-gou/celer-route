package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// fakeKeyRequestStore is a hermetic in-memory store for the key-request
// handler tests. It implements just enough of configstore.ConfigStore for
// the four endpoints (submit, listMine, listAll, approve, reject) and the
// team-membership lookup the C-2 fix needs.
type fakeKeyRequestStore struct {
	configstore.ConfigStore

	mu           sync.Mutex
	memberships  map[string]*tables.TableTeamMember // keyed by team_id+":"+user_id
	keyReqs      map[string]*tables.TableKeyRequest
	usersByID    map[string]*tables.TableUser
	usersByMail  map[string]*tables.TableUser
	modelConfigs map[string]*tables.TableModelConfig
	budgets      map[string]*tables.TableBudget
	teams        map[string]*tables.TableTeam
	virtualKeys  map[string]*tables.TableVirtualKey
}

func newFakeKeyRequestStore() *fakeKeyRequestStore {
	return &fakeKeyRequestStore{
		memberships:  map[string]*tables.TableTeamMember{},
		keyReqs:      map[string]*tables.TableKeyRequest{},
		usersByID:    map[string]*tables.TableUser{},
		usersByMail:  map[string]*tables.TableUser{},
		modelConfigs: map[string]*tables.TableModelConfig{},
		budgets:      map[string]*tables.TableBudget{},
		teams: map[string]*tables.TableTeam{
			"team-7": {ID: "team-7", Name: "Team 7"},
		},
		virtualKeys: map[string]*tables.TableVirtualKey{},
	}
}

func (f *fakeKeyRequestStore) seedVirtualKey(vk *tables.TableVirtualKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *vk
	f.virtualKeys[vk.ID] = &cp
}

func (f *fakeKeyRequestStore) virtualKey(id string) *tables.TableVirtualKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	vk, ok := f.virtualKeys[id]
	if !ok {
		return nil
	}
	cp := *vk
	return &cp
}

func (f *fakeKeyRequestStore) seedTeam(t *tables.TableTeam) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.teams[t.ID] = t
}

func (f *fakeKeyRequestStore) GetVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vk, ok := f.virtualKeys[id]
	if !ok {
		return nil, configstore.ErrNotFound
	}
	cp := *vk
	return &cp, nil
}

func (f *fakeKeyRequestStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	team, ok := f.teams[id]
	if !ok {
		return nil, configstore.ErrNotFound
	}
	cp := *team
	return &cp, nil
}

func (f *fakeKeyRequestStore) seedUser(u *tables.TableUser) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usersByID[u.ID] = u
	f.usersByMail[u.Email] = u
}

func (f *fakeKeyRequestStore) seedMembership(m *tables.TableTeamMember) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := m.TeamID + "|" + m.UserID
	f.memberships[key] = m
}

func (f *fakeKeyRequestStore) GetUserByID(_ context.Context, id string) (*tables.TableUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usersByID[id], nil
}

func (f *fakeKeyRequestStore) GetUserByEmail(_ context.Context, email string) (*tables.TableUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usersByMail[email], nil
}

func (f *fakeKeyRequestStore) GetTeamMembership(_ context.Context, teamID, userID string) (*tables.TableTeamMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.memberships[teamID+"|"+userID], nil
}

func (f *fakeKeyRequestStore) CreateTeamMember(_ context.Context, m *tables.TableTeamMember, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := m.TeamID + "|" + m.UserID
	if _, ok := f.memberships[key]; ok {
		return errors.New("duplicate membership")
	}
	f.memberships[key] = m
	return nil
}

func (f *fakeKeyRequestStore) RestoreTeamMemberForJoin(_ context.Context, teamID, userID string, joinedAt time.Time, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.memberships[teamID+"|"+userID]
	if !ok {
		return configstore.ErrNotFound
	}
	m.Status = tables.TeamMemberStatusActive
	m.RoleInTeam = tables.TeamMemberRoleMember
	m.JoinedAt = joinedAt
	m.UpdatedAt = time.Now().UTC()
	return nil
}

func (f *fakeKeyRequestStore) CreateKeyRequest(_ context.Context, r *tables.TableKeyRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.keyReqs[r.ID]; ok {
		return errors.New("duplicate key request")
	}
	cp := *r
	f.keyReqs[r.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) GetKeyRequestByID(_ context.Context, id string) (*tables.TableKeyRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.keyReqs[id]
	if !ok {
		return nil, nil
	}
	cp := *r
	return &cp, nil
}

func (f *fakeKeyRequestStore) UpdateKeyRequest(_ context.Context, r *tables.TableKeyRequest, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *r
	f.keyReqs[r.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) ListKeyRequests(_ context.Context, status, kind, userID, teamID string, limit, offset int) ([]tables.TableKeyRequest, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var matched []tables.TableKeyRequest
	for _, r := range f.keyReqs {
		if status != "" && r.Status != status {
			continue
		}
		if kind != "" && r.Kind != kind {
			continue
		}
		if userID != "" && r.UserID != userID {
			continue
		}
		if teamID != "" && r.TeamID != teamID {
			continue
		}
		matched = append(matched, *r)
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	total := int64(len(matched))
	if offset < 0 {
		offset = 0
	}
	if offset >= len(matched) {
		return nil, total, nil
	}
	end := len(matched)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return matched[offset:end], total, nil
}

func (f *fakeKeyRequestStore) UpdateTeamMember(_ context.Context, m *tables.TableTeamMember) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *m
	f.memberships[m.TeamID+"|"+m.UserID] = &cp
	return nil
}

// ── ModelConfig / Budget surface (member-quota approval) ────────────

func (f *fakeKeyRequestStore) GetModelConfig(_ context.Context, scope string, scopeID *string, modelName string, provider *string) (*tables.TableModelConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, mc := range f.modelConfigs {
		if mc.Scope != scope || mc.ModelName != modelName {
			continue
		}
		if (mc.ScopeID == nil) != (scopeID == nil) || (scopeID != nil && *mc.ScopeID != *scopeID) {
			continue
		}
		if (mc.Provider == nil) != (provider == nil) || (provider != nil && *mc.Provider != *provider) {
			continue
		}
		return f.hydrateModelConfigLocked(mc), nil
	}
	return nil, configstore.ErrNotFound
}

func (f *fakeKeyRequestStore) CreateModelConfig(_ context.Context, mc *tables.TableModelConfig, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.modelConfigs[mc.ID]; ok {
		return errors.New("duplicate model config")
	}
	cp := *mc
	cp.Budgets = nil
	f.modelConfigs[mc.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) UpdateModelConfig(_ context.Context, mc *tables.TableModelConfig, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.modelConfigs[mc.ID]; !ok {
		return configstore.ErrNotFound
	}
	cp := *mc
	cp.Budgets = nil
	f.modelConfigs[mc.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) CreateBudget(_ context.Context, b *tables.TableBudget, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.budgets[b.ID]; ok {
		return errors.New("duplicate budget")
	}
	cp := *b
	f.budgets[b.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) UpdateBudget(_ context.Context, b *tables.TableBudget, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.budgets[b.ID]; !ok {
		return configstore.ErrNotFound
	}
	cp := *b
	f.budgets[b.ID] = &cp
	return nil
}

func (f *fakeKeyRequestStore) DeleteBudget(_ context.Context, id string, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.budgets, id)
	return nil
}

func (f *fakeKeyRequestStore) ExecuteTransaction(_ context.Context, fn func(tx *gorm.DB) error) error {
	return fn(nil)
}

// hydrateModelConfigLocked attaches the budgets owned by mc via ModelConfigID.
// Callers must hold f.mu.
func (f *fakeKeyRequestStore) hydrateModelConfigLocked(mc *tables.TableModelConfig) *tables.TableModelConfig {
	cp := *mc
	cp.Budgets = nil
	for _, b := range f.budgets {
		if b.ModelConfigID != nil && *b.ModelConfigID == mc.ID {
			cp.Budgets = append(cp.Budgets, *b)
		}
	}
	return &cp
}

// memberQuotaConfig returns the wildcard user-scoped config for userID, or nil.
func (f *fakeKeyRequestStore) memberQuotaConfig(userID string) *tables.TableModelConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, mc := range f.modelConfigs {
		if mc.Scope == tables.ModelConfigScopeUser && mc.ScopeID != nil && *mc.ScopeID == userID && mc.ModelName == tables.ModelConfigAllModels {
			return f.hydrateModelConfigLocked(mc)
		}
	}
	return nil
}

// submitCtx builds a member-authed request context with the JSON body
// already attached and the memberUserID stashed where the middleware
// would have put it.
func submitCtx(body any, userID string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	data, _ := json.Marshal(body)
	ctx.Request.SetBody(data)
	ctx.Request.Header.SetContentType("application/json")
	ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	return ctx
}

// TestKeyRequestSubmitJoinTeamRefusesIfAlreadyMember covers the C-2 IDOR
// fix path: a member must NOT be able to file a join_team request for a
// team they already belong to. The bug being pinned: the prior submit()
// accepted the row regardless of membership, which let any member
// create a phantom "join" ticket and (worse) lean on the approval auto-
// side-effect to fabricate membership in teams they were never invited to.
//
// The fix flips the rule: join_team requires that the caller is NOT
// already an active member (the legitimate way in is the invitation
// flow, not a self-service request).
func TestKeyRequestSubmitJoinTeamRefusesIfAlreadyMember(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	// Active membership for team-7: the caller should be refused.
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-1", TeamID: "team-7", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive,
		JoinedAt: time.Now(), CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindJoinTeam,
		"purpose": "want to join team-7",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d", ctx.Response.StatusCode())
	}
}

// TestKeyRequestSubmitExtendQuotaRequiresMembership covers the second
// half of the C-2 fix: extend_quota / add_vk requests are only
// legitimate if the caller is already an active member of the target
// team. A member must not be able to file quota-extension or new-VK
// requests against teams they have no relationship with.
func TestKeyRequestSubmitExtendQuotaRequiresMembership(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	// No membership for team-7 — caller should be refused.
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindExtendQuota,
		"purpose": "raise my quota",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("want 403, got %d", ctx.Response.StatusCode())
	}
}

// TestKeyRequestSubmitAddVKRequiresMembership mirrors ExtendQuota for
// the add_vk kind — same authorization rule, different kind label so the
// regression is pinned for both shapes independently.
func TestKeyRequestSubmitAddVKRequiresMembership(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindAddVK,
		"purpose": "I need a key",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusForbidden {
		t.Fatalf("want 403, got %d", ctx.Response.StatusCode())
	}
}

// TestKeyRequestSubmitJoinTeamAllowsNonMember is the happy-path side of
// the C-2 fix: a non-member may file a join_team request. This guards
// against an over-correction that rejects every request.
func TestKeyRequestSubmitJoinTeamAllowsNonMember(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindJoinTeam,
		"purpose": "want to join team-7",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestKeyRequestSubmitExtendQuotaAllowsMember is the symmetric happy
// path for an in-team member filing a quota-extension request.
func TestKeyRequestSubmitExtendQuotaAllowsMember(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-1", TeamID: "team-7", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive,
		JoinedAt: time.Now(), CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindExtendQuota,
		"purpose": "raise my quota",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestKeyRequestSubmitJoinTeamRefusesPendingMembership is a narrow
// edge-case pin: a member who was previously invited (status=invited)
// but never accepted must NOT file a fresh join_team request either —
// the legitimate path is still the invitation accept flow. Pending is
// not "active", so the same rule as non-member applies.
func TestKeyRequestSubmitJoinTeamRefusesPendingMembership(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-1", TeamID: "team-7", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusInvited,
		JoinedAt: time.Now(), CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	h := &KeyRequestHandler{store: store}
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindJoinTeam,
		"purpose": "want to join team-7",
		"team_id": "team-7",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d", ctx.Response.StatusCode())
	}
}

func TestKeyRequestSubmitValidatesTeamExistsAndDuplicatePendingJoin(t *testing.T) {
	store := newFakeKeyRequestStore()
	u := &tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive}
	store.seedUser(u)
	h := &KeyRequestHandler{store: store}

	// Unknown team -> 404.
	ctx := submitCtx(map[string]any{
		"kind":    tables.KeyRequestKindJoinTeam,
		"purpose": "want to join",
		"team_id": "team-does-not-exist",
	}, "u-1")
	h.submit(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("unknown team: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}

	// First pending join_team request succeeds; second for same user+team is 409.
	body := map[string]any{
		"kind":    tables.KeyRequestKindJoinTeam,
		"purpose": "want to join team-7",
		"team_id": "team-7",
	}
	ctx = submitCtx(body, "u-1")
	h.submit(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("first join request: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	ctx = submitCtx(body, "u-1")
	h.submit(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("duplicate pending join request: want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	// Another user can still request the same team.
	store.seedUser(&tables.TableUser{ID: "u-2", Email: "b@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	ctx = submitCtx(body, "u-2")
	h.submit(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("other user join request: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// approveCtx builds an admin-side approve request with the :req_id path
// value and optional JSON body.
func approveCtx(reqID string, body any) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("req_id", reqID)
	if body != nil {
		data, _ := json.Marshal(body)
		ctx.Request.SetBody(data)
		ctx.Request.Header.SetContentType("application/json")
	}
	return ctx
}

// newExtendQuotaRequest seeds a pending extend_quota request for u-1.
func newExtendQuotaRequest(store *fakeKeyRequestStore, id, userID string) {
	now := time.Now().UTC()
	store.keyReqs[id] = &tables.TableKeyRequest{
		ID:        id,
		UserID:    userID,
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindExtendQuota,
		Purpose:   "raise my quota",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// TestApproveExtendQuotaCreatesMemberQuota pins the automatic-grant path:
// approving an extend_quota request with a complete grant must materialize the
// user-scoped wildcard model config + budget, so the admin no longer has to
// hand-create a ModelConfig for the approval to mean anything.
func TestApproveExtendQuotaCreatesMemberQuota(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	newExtendQuotaRequest(store, "kr-1", "u-1")
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-1", map[string]any{
		"budget_limit":   10.0,
		"reset_duration": "1M",
	})
	h.approve(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	mc := store.memberQuotaConfig("u-1")
	if mc == nil {
		t.Fatal("expected a user-scoped model config to be created")
	}
	if mc.Scope != tables.ModelConfigScopeUser || mc.ModelName != tables.ModelConfigAllModels || mc.Provider != nil {
		t.Fatalf("unexpected model config identity: scope=%s model=%s provider=%v", mc.Scope, mc.ModelName, mc.Provider)
	}
	if len(mc.Budgets) != 1 {
		t.Fatalf("want exactly one budget, got %d", len(mc.Budgets))
	}
	if mc.Budgets[0].MaxLimit != 10.0 || mc.Budgets[0].ResetDuration != "1M" {
		t.Fatalf("unexpected grant: max=%v reset=%s", mc.Budgets[0].MaxLimit, mc.Budgets[0].ResetDuration)
	}
}

// TestApproveExtendQuotaRejectsHalfGrant pins the both-or-neither rule: a
// limit without a window cannot be interpreted, so it must be a 400 and must
// not create any config.
func TestApproveExtendQuotaRejectsHalfGrant(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	newExtendQuotaRequest(store, "kr-1", "u-1")
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-1", map[string]any{"budget_limit": 10.0})
	h.approve(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if mc := store.memberQuotaConfig("u-1"); mc != nil {
		t.Fatal("half grant must not create a model config")
	}
}

// TestApproveExtendQuotaRejectsMissingUser pins the orphan guard: a request
// whose user no longer exists must 400 instead of creating a scope_id that
// points at nothing (user-scoped configs carry no FK to catch it).
func TestApproveExtendQuotaRejectsMissingUser(t *testing.T) {
	store := newFakeKeyRequestStore()
	newExtendQuotaRequest(store, "kr-1", "ghost")
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-1", map[string]any{
		"budget_limit":   10.0,
		"reset_duration": "1M",
	})
	h.approve(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if mc := store.memberQuotaConfig("ghost"); mc != nil {
		t.Fatal("missing user must not get an orphan model config")
	}
}

// TestApproveExtendQuotaIsIdempotent pins that a repeated approve is rejected
// as already-decided and does not stack a second budget on the grant.
func TestApproveExtendQuotaIsIdempotent(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	newExtendQuotaRequest(store, "kr-1", "u-1")
	h := &KeyRequestHandler{store: store}

	first := approveCtx("kr-1", map[string]any{"budget_limit": 10.0, "reset_duration": "1M"})
	h.approve(first)
	if first.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("first approve: want 200, got %d (body=%s)", first.Response.StatusCode(), first.Response.Body())
	}

	second := approveCtx("kr-1", map[string]any{"budget_limit": 25.0, "reset_duration": "1M"})
	h.approve(second)
	if second.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("second approve: want 409, got %d (body=%s)", second.Response.StatusCode(), second.Response.Body())
	}

	mc := store.memberQuotaConfig("u-1")
	if mc == nil {
		t.Fatal("expected the first approve's model config to remain")
	}
	if len(mc.Budgets) != 1 {
		t.Fatalf("repeat approve must not add budgets, got %d", len(mc.Budgets))
	}
	if mc.Budgets[0].MaxLimit != 10.0 {
		t.Fatalf("repeat approve must not overwrite the grant, got %v", mc.Budgets[0].MaxLimit)
	}
}

// TestApproveExtendQuotaUpdatesExistingGrant pins the update path: a second
// approved request for the same member replaces the limit rather than creating
// a duplicate config, and still keeps exactly one budget.
func TestApproveExtendQuotaUpdatesExistingGrant(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	newExtendQuotaRequest(store, "kr-1", "u-1")
	newExtendQuotaRequest(store, "kr-2", "u-1")
	h := &KeyRequestHandler{store: store}

	if ctx := approveCtx("kr-1", map[string]any{"budget_limit": 10.0, "reset_duration": "1M"}); true {
		h.approve(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusOK {
			t.Fatalf("first approve: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
		}
	}
	ctx := approveCtx("kr-2", map[string]any{"budget_limit": 25.0, "reset_duration": "1M"})
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("second approve: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}

	mc := store.memberQuotaConfig("u-1")
	if mc == nil {
		t.Fatal("expected a model config")
	}
	if len(mc.Budgets) != 1 {
		t.Fatalf("want a single budget after top-up, got %d", len(mc.Budgets))
	}
	if mc.Budgets[0].MaxLimit != 25.0 {
		t.Fatalf("want updated limit 25, got %v", mc.Budgets[0].MaxLimit)
	}
}

// TestApproveJoinTeamCreatesMemberWithMemberRole pins that approving a
// join_team request only ever creates a plain member membership — it must not
// become an alternate path for minting admin/owner roles.
func TestApproveJoinTeamCreatesMemberWithMemberRole(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	now := time.Now().UTC()
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID:        "kr-join-1",
		UserID:    "u-9",
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindJoinTeam,
		Purpose:   "want to join",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	})
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-join-1", nil)
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	member, ok := store.memberships["team-7|u-9"]
	if !ok || member == nil {
		t.Fatal("approving join_team must create a team_members row")
	}
	if member.RoleInTeam != tables.TeamMemberRoleMember {
		t.Fatalf("join_team membership role got %q, want member", member.RoleInTeam)
	}
	if member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("join_team membership status got %q, want active", member.Status)
	}
}

// TestApproveJoinTeamRestoresRemovedMember pins R2: approving a join_team
// request filed after a member was removed must reactivate the surviving
// membership row (fixed member role, refreshed joined_at) instead of only
// flipping the request to approved. It also pins the conservative rule that
// previously deactivated team-scoped VKs are NOT silently re-enabled.
func TestApproveJoinTeamRestoresRemovedMember(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	old := time.Now().UTC().Add(-48 * time.Hour)
	store.seedMembership(&tables.TableTeamMember{
		ID:         "m-removed-row",
		TeamID:     "team-7",
		UserID:     "u-9",
		RoleInTeam: tables.TeamMemberRoleAdmin,
		Status:     tables.TeamMemberStatusRemoved,
		JoinedAt:   old,
		CreatedAt:  old,
		UpdatedAt:  old,
	})
	inactive := false
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID:          "vk-old-team",
		UserID:      schemas.Ptr("u-9"),
		ScopeTeamID: schemas.Ptr("team-7"),
		IsActive:    &inactive,
	})
	now := time.Now().UTC()
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID:        "kr-join-removed",
		UserID:    "u-9",
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindJoinTeam,
		Purpose:   "rejoin after removal",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	})
	before := time.Now().UTC()
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-join-removed", nil)
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	store.mu.Lock()
	member := *store.memberships["team-7|u-9"]
	req := *store.keyReqs["kr-join-removed"]
	store.mu.Unlock()
	if member.ID != "m-removed-row" {
		t.Fatalf("restore must update the historical row, got id=%q", member.ID)
	}
	if member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("restored status got %q, want active", member.Status)
	}
	if member.RoleInTeam != tables.TeamMemberRoleMember {
		t.Fatalf("restored role got %q, want member", member.RoleInTeam)
	}
	if !member.JoinedAt.After(before) {
		t.Fatalf("restored joined_at %v must be refreshed past %v", member.JoinedAt, before)
	}
	if !member.UpdatedAt.After(old) {
		t.Fatalf("restored updated_at %v must be refreshed past %v", member.UpdatedAt, old)
	}
	if req.Status != tables.KeyRequestStatusApproved {
		t.Fatalf("key request status got %q, want approved", req.Status)
	}
	if vk := store.virtualKey("vk-old-team"); vk == nil || vk.IsActiveValue() {
		t.Fatalf("old team-scoped VK must stay deactivated after rejoin, got %+v", vk)
	}
}

// TestApproveJoinTeamRefusesInvitedMembership pins that an invited row is
// never silently marked approved while leaving the membership invited: the
// invite acceptance flow is the only path to activate it, so approval returns
// a readable 409 and mutates nothing.
func TestApproveJoinTeamRefusesInvitedMembership(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	now := time.Now().UTC()
	store.seedMembership(&tables.TableTeamMember{
		ID:         "m-invited",
		TeamID:     "team-7",
		UserID:     "u-9",
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusInvited,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID:        "kr-join-invited",
		UserID:    "u-9",
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindJoinTeam,
		Purpose:   "want to join",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	})
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-join-invited", nil)
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if len(ctx.Response.Body()) == 0 {
		t.Fatal("409 must carry a readable message")
	}
	store.mu.Lock()
	member := *store.memberships["team-7|u-9"]
	req := *store.keyReqs["kr-join-invited"]
	store.mu.Unlock()
	if member.Status != tables.TeamMemberStatusInvited {
		t.Fatalf("invited membership must stay invited, got %q", member.Status)
	}
	if req.Status != tables.KeyRequestStatusPending {
		t.Fatalf("key request must stay pending on refused approval, got %q", req.Status)
	}
}

// TestApproveJoinTeamActiveMembershipIsNoOp pins that approving a stale
// join_team request for someone who is already active flips the request
// without creating a duplicate row or rewriting their existing role.
func TestApproveJoinTeamActiveMembershipIsNoOp(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	now := time.Now().UTC()
	store.seedMembership(&tables.TableTeamMember{
		ID:         "m-active-owner",
		TeamID:     "team-7",
		UserID:     "u-9",
		RoleInTeam: tables.TeamMemberRoleOwner,
		Status:     tables.TeamMemberStatusActive,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID:        "kr-join-active",
		UserID:    "u-9",
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindJoinTeam,
		Purpose:   "want to join",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	})
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-join-active", nil)
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	store.mu.Lock()
	member := *store.memberships["team-7|u-9"]
	req := *store.keyReqs["kr-join-active"]
	store.mu.Unlock()
	if member.ID != "m-active-owner" || member.RoleInTeam != tables.TeamMemberRoleOwner {
		t.Fatalf("active membership must be left untouched, got %+v", member)
	}
	if req.Status != tables.KeyRequestStatusApproved {
		t.Fatalf("key request status got %q, want approved", req.Status)
	}
}

// cancelCtx builds a member-authed cancel request context.
func cancelCtx(userID, reqID string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	ctx.SetUserValue("req_id", reqID)
	return ctx
}

func seedKeyRequest(store *fakeKeyRequestStore, req *tables.TableKeyRequest) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.keyReqs[req.ID] = req
}

// TestKeyRequestCancelOwnPending pins the happy path: the owner retracts a
// pending request, it flips to cancelled, and the response carries the full
// view (including team_name) the member UI renders.
func TestKeyRequestCancelOwnPending(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	now := time.Now().UTC().Add(-time.Hour)
	req := &tables.TableKeyRequest{
		ID:        "kr-1",
		UserID:    "u-1",
		TeamID:    "team-7",
		Kind:      tables.KeyRequestKindJoinTeam,
		Purpose:   "want to join",
		Status:    tables.KeyRequestStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	seedKeyRequest(store, req)
	h := &KeyRequestHandler{store: store}

	ctx := cancelCtx("u-1", "kr-1")
	h.cancel(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		KeyRequest map[string]any `json:"key_request"`
		Message    string         `json:"message"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if resp.KeyRequest["status"] != tables.KeyRequestStatusCancelled {
		t.Fatalf("response status = %v, want cancelled", resp.KeyRequest["status"])
	}
	if resp.KeyRequest["team_name"] != "Acme Team" {
		t.Fatalf("response team_name = %v, want Acme Team", resp.KeyRequest["team_name"])
	}
	got, _ := store.GetKeyRequestByID(context.Background(), "kr-1")
	if got == nil || got.Status != tables.KeyRequestStatusCancelled {
		t.Fatalf("persisted request = %+v, want status cancelled", got)
	}
}

// TestKeyRequestCancelOtherUserCollapsesTo404 pins the ownership boundary:
// someone else's request is indistinguishable from a missing one.
func TestKeyRequestCancelOtherUserCollapsesTo404(t *testing.T) {
	store := newFakeKeyRequestStore()
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID: "kr-1", UserID: "u-owner", TeamID: "team-7",
		Kind: tables.KeyRequestKindJoinTeam, Purpose: "p",
		Status: tables.KeyRequestStatusPending, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	})
	h := &KeyRequestHandler{store: store}

	// Not the owner → 404, row untouched.
	ctx := cancelCtx("u-other", "kr-1")
	h.cancel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("other user: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	got, _ := store.GetKeyRequestByID(context.Background(), "kr-1")
	if got == nil || got.Status != tables.KeyRequestStatusPending {
		t.Fatalf("other user's cancel must not mutate the row, got %+v", got)
	}

	// Missing request → same 404.
	ctx = cancelCtx("u-owner", "kr-missing")
	h.cancel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("missing: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestKeyRequestCancelRejectsNonPending pins that approved / rejected /
// already-cancelled requests are all 409 and stay unchanged.
func TestKeyRequestCancelRejectsNonPending(t *testing.T) {
	for _, status := range []string{
		tables.KeyRequestStatusApproved,
		tables.KeyRequestStatusRejected,
		tables.KeyRequestStatusCancelled,
	} {
		t.Run(status, func(t *testing.T) {
			store := newFakeKeyRequestStore()
			seedKeyRequest(store, &tables.TableKeyRequest{
				ID: "kr-1", UserID: "u-1", TeamID: "team-7",
				Kind: tables.KeyRequestKindJoinTeam, Purpose: "p",
				Status: status, CreatedAt: time.Now(), UpdatedAt: time.Now(),
			})
			h := &KeyRequestHandler{store: store}
			ctx := cancelCtx("u-1", "kr-1")
			h.cancel(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusConflict {
				t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
			got, _ := store.GetKeyRequestByID(context.Background(), "kr-1")
			if got == nil || got.Status != status {
				t.Fatalf("status changed from %s to %+v", status, got)
			}
		})
	}

	store := newFakeKeyRequestStore()
	h := &KeyRequestHandler{store: store}
	ctx := cancelCtx("", "kr-1")
	h.cancel(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("missing session: want 401, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestListMineKeyRequestsExposesRenderFieldsAndTeamName pins the member list
// view fields the "my requests" UI needs, including the resolved team_name.
func TestListMineKeyRequestsExposesRenderFieldsAndTeamName(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	models, _ := json.Marshal([]string{"gpt-4o"})
	modelsStr := string(models)
	limit := 12.5
	note := "needs quota"
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID:              "kr-1",
		UserID:          "u-1",
		TeamID:          "team-7",
		Kind:            tables.KeyRequestKindExtendQuota,
		Purpose:         "raise quota",
		RequestedModels: &modelsStr,
		BudgetLimit:     &limit,
		Status:          tables.KeyRequestStatusRejected,
		DecisionNote:    &note,
		CreatedAt:       created,
		UpdatedAt:       created,
	})
	h := &KeyRequestHandler{store: store}
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-1")
	h.listMine(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		KeyRequests []map[string]any `json:"key_requests"`
		Total       int64            `json:"total"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if len(resp.KeyRequests) != 1 {
		t.Fatalf("want 1 request, got %d", len(resp.KeyRequests))
	}
	got := resp.KeyRequests[0]
	checks := map[string]any{
		"id":            "kr-1",
		"team_id":       "team-7",
		"team_name":     "Acme Team",
		"kind":          tables.KeyRequestKindExtendQuota,
		"purpose":       "raise quota",
		"status":        tables.KeyRequestStatusRejected,
		"decision_note": "needs quota",
		"budget_limit":  12.5,
		"created_at":    "2026-01-02T03:04:05Z",
	}
	for k, want := range checks {
		if got[k] != want {
			t.Fatalf("field %s = %v, want %v", k, got[k], want)
		}
	}
}

// TestKeyRequestViewResolvesVirtualKeyName pins the R3 additive field: both
// the admin list and the member "my requests" list resolve the linked virtual
// key's display name from virtual_key_id, expose only name/id (never the key
// value or provider config metadata), degrade a missing key to an empty name,
// and member listMine only ever shows the caller's own requests.
func TestKeyRequestViewResolvesVirtualKeyName(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	store.seedVirtualKey(&tables.TableVirtualKey{ID: "vk-7", Name: "Member Dev Key", Value: *schemas.NewSecretVar("sk-secret-value")})
	store.seedVirtualKey(&tables.TableVirtualKey{ID: "vk-other", Name: "Other Member Key", Value: *schemas.NewSecretVar("sk-other-secret")})
	now := time.Now().UTC()
	vk7 := "vk-7"
	vkMissing := "vk-missing"
	vkOther := "vk-other"
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID: "kr-1", UserID: "u-1", TeamID: "team-7", Kind: tables.KeyRequestKindAddVK,
		Purpose: "need a key", Status: tables.KeyRequestStatusApproved, VirtualKeyID: &vk7,
		CreatedAt: now, UpdatedAt: now,
	})
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID: "kr-2", UserID: "u-1", TeamID: "team-7", Kind: tables.KeyRequestKindAddVK,
		Purpose: "old key deleted", Status: tables.KeyRequestStatusApproved, VirtualKeyID: &vkMissing,
		CreatedAt: now, UpdatedAt: now,
	})
	seedKeyRequest(store, &tables.TableKeyRequest{
		ID: "kr-3", UserID: "u-2", TeamID: "team-7", Kind: tables.KeyRequestKindAddVK,
		Purpose: "other member", Status: tables.KeyRequestStatusApproved, VirtualKeyID: &vkOther,
		CreatedAt: now, UpdatedAt: now,
	})
	h := &KeyRequestHandler{store: store}

	memberCtx := &fasthttp.RequestCtx{}
	memberCtx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-1")
	h.listMine(memberCtx)
	if memberCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("listMine: want 200, got %d (body=%s)", memberCtx.Response.StatusCode(), memberCtx.Response.Body())
	}
	body := string(memberCtx.Response.Body())
	if strings.Contains(body, "sk-secret-value") || strings.Contains(body, "sk-other-secret") || strings.Contains(body, "Other Member Key") {
		t.Fatalf("listMine must never expose VK secrets or another member's request: %s", body)
	}
	var mine struct {
		KeyRequests []map[string]any `json:"key_requests"`
	}
	if err := json.Unmarshal(memberCtx.Response.Body(), &mine); err != nil {
		t.Fatalf("decode listMine: %v (body=%s)", err, body)
	}
	if len(mine.KeyRequests) != 2 {
		t.Fatalf("listMine: want 2 own requests, got %d", len(mine.KeyRequests))
	}
	byID := map[string]map[string]any{}
	for _, row := range mine.KeyRequests {
		byID[row["id"].(string)] = row
	}
	if got := byID["kr-1"]["virtual_key_name"]; got != "Member Dev Key" {
		t.Fatalf("kr-1 virtual_key_name = %v, want Member Dev Key", got)
	}
	if got := byID["kr-1"]["virtual_key_id"]; got != "vk-7" {
		t.Fatalf("kr-1 virtual_key_id = %v, want vk-7", got)
	}
	if _, leaked := byID["kr-1"]["value"]; leaked {
		t.Fatalf("view must not include a VK value field: %v", byID["kr-1"])
	}
	if got, ok := byID["kr-2"]["virtual_key_name"]; !ok || got != "" {
		t.Fatalf("missing VK must degrade virtual_key_name to empty string, got %v (present=%v)", got, ok)
	}

	adminCtx := &fasthttp.RequestCtx{}
	h.listAll(adminCtx)
	if adminCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("listAll: want 200, got %d (body=%s)", adminCtx.Response.StatusCode(), adminCtx.Response.Body())
	}
	var all struct {
		KeyRequests []map[string]any `json:"key_requests"`
	}
	if err := json.Unmarshal(adminCtx.Response.Body(), &all); err != nil {
		t.Fatalf("decode listAll: %v", err)
	}
	if len(all.KeyRequests) != 3 {
		t.Fatalf("listAll: want 3 requests, got %d", len(all.KeyRequests))
	}
	allByID := map[string]map[string]any{}
	for _, row := range all.KeyRequests {
		allByID[row["id"].(string)] = row
	}
	if got := allByID["kr-3"]["virtual_key_name"]; got != "Other Member Key" {
		t.Fatalf("kr-3 virtual_key_name = %v, want Other Member Key", got)
	}
}

// seedActiveMembership seeds an active membership for userID in teamID.
func seedActiveMembership(store *fakeKeyRequestStore, teamID, userID string) {
	now := time.Now().UTC()
	store.seedMembership(&tables.TableTeamMember{
		ID:         "m-" + userID + "-" + teamID,
		TeamID:     teamID,
		UserID:     userID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.TeamMemberStatusActive,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
}

// TestKeyRequestSubmitExtendQuotaPersistsResetDuration pins the R1 round-trip
// on the backend: submit accepts reset_duration, trims and persists it, and
// both member listMine and admin listAll views return the stored value.
func TestKeyRequestSubmitExtendQuotaPersistsResetDuration(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Acme Team"})
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	seedActiveMembership(store, "team-7", "u-1")
	h := &KeyRequestHandler{store: store}

	ctx := submitCtx(map[string]any{
		"kind":           tables.KeyRequestKindExtendQuota,
		"purpose":        "raise my quota",
		"team_id":        "team-7",
		"budget_limit":   10.0,
		"reset_duration": " 1M ",
	}, "u-1")
	h.submit(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var submitResp struct {
		KeyRequest map[string]any `json:"key_request"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &submitResp); err != nil {
		t.Fatalf("decode submit response: %v (body=%s)", err, ctx.Response.Body())
	}
	if got := submitResp.KeyRequest["reset_duration"]; got != "1M" {
		t.Fatalf("submit response reset_duration = %v, want 1M", got)
	}

	store.mu.Lock()
	var stored *tables.TableKeyRequest
	for _, r := range store.keyReqs {
		stored = r
	}
	store.mu.Unlock()
	if stored == nil {
		t.Fatal("expected the submitted key request to be persisted")
	}
	if stored.ResetDuration == nil || *stored.ResetDuration != "1M" {
		t.Fatalf("stored reset_duration = %v, want 1M", stored.ResetDuration)
	}

	listMine := func() map[string]any {
		reqCtx := &fasthttp.RequestCtx{}
		reqCtx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-1")
		h.listMine(reqCtx)
		if reqCtx.Response.StatusCode() != fasthttp.StatusOK {
			t.Fatalf("listMine: want 200, got %d (body=%s)", reqCtx.Response.StatusCode(), reqCtx.Response.Body())
		}
		var resp struct {
			KeyRequests []map[string]any `json:"key_requests"`
		}
		if err := json.Unmarshal(reqCtx.Response.Body(), &resp); err != nil {
			t.Fatalf("decode listMine response: %v (body=%s)", err, reqCtx.Response.Body())
		}
		if len(resp.KeyRequests) != 1 {
			t.Fatalf("listMine: want 1 request, got %d", len(resp.KeyRequests))
		}
		return resp.KeyRequests[0]
	}
	if got := listMine()["reset_duration"]; got != "1M" {
		t.Fatalf("listMine reset_duration = %v, want 1M", got)
	}

	listAllCtx := &fasthttp.RequestCtx{}
	h.listAll(listAllCtx)
	if listAllCtx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("listAll: want 200, got %d (body=%s)", listAllCtx.Response.StatusCode(), listAllCtx.Response.Body())
	}
	var listAllResp struct {
		KeyRequests []map[string]any `json:"key_requests"`
	}
	if err := json.Unmarshal(listAllCtx.Response.Body(), &listAllResp); err != nil {
		t.Fatalf("decode listAll response: %v (body=%s)", err, listAllCtx.Response.Body())
	}
	if len(listAllResp.KeyRequests) != 1 {
		t.Fatalf("listAll: want 1 request, got %d", len(listAllResp.KeyRequests))
	}
	if got := listAllResp.KeyRequests[0]["reset_duration"]; got != "1M" {
		t.Fatalf("listAll reset_duration = %v, want 1M", got)
	}
}

// TestKeyRequestSubmitExtendQuotaAcceptsKnownResetDurations pins the duration
// grammar accepted on submit (same enum as budget reset windows).
func TestKeyRequestSubmitExtendQuotaAcceptsKnownResetDurations(t *testing.T) {
	for _, duration := range []string{"30s", "5m", "1h", "1d", "1w", "1M", "1Q"} {
		t.Run(duration, func(t *testing.T) {
			store := newFakeKeyRequestStore()
			store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
			seedActiveMembership(store, "team-7", "u-1")
			h := &KeyRequestHandler{store: store}
			ctx := submitCtx(map[string]any{
				"kind":           tables.KeyRequestKindExtendQuota,
				"purpose":        "raise my quota",
				"team_id":        "team-7",
				"reset_duration": duration,
			}, "u-1")
			h.submit(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusCreated {
				t.Fatalf("want 201 for %q, got %d (body=%s)", duration, ctx.Response.StatusCode(), ctx.Response.Body())
			}
		})
	}
}

// TestKeyRequestSubmitExtendQuotaRejectsInvalidResetDuration pins that an
// invalid window is rejected with 400 before any row is persisted.
func TestKeyRequestSubmitExtendQuotaRejectsInvalidResetDuration(t *testing.T) {
	for _, duration := range []string{"banana", "0s", "-1h", "1q", "1Mx"} {
		t.Run(duration, func(t *testing.T) {
			store := newFakeKeyRequestStore()
			store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
			seedActiveMembership(store, "team-7", "u-1")
			h := &KeyRequestHandler{store: store}
			ctx := submitCtx(map[string]any{
				"kind":           tables.KeyRequestKindExtendQuota,
				"purpose":        "raise my quota",
				"team_id":        "team-7",
				"reset_duration": duration,
			}, "u-1")
			h.submit(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
				t.Fatalf("want 400 for %q, got %d (body=%s)", duration, ctx.Response.StatusCode(), ctx.Response.Body())
			}
			store.mu.Lock()
			count := len(store.keyReqs)
			store.mu.Unlock()
			if count != 0 {
				t.Fatalf("invalid reset_duration must not persist a request, got %d", count)
			}
		})
	}
}

// TestKeyRequestSubmitExtendQuotaWithoutResetDurationKeepsNull pins the
// additive compatibility path: omitting reset_duration (or sending an empty
// one) persists NULL and the view still carries the reset_duration key as null.
func TestKeyRequestSubmitExtendQuotaWithoutResetDurationKeepsNull(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"omitted":      {},
		"empty string": {"reset_duration": "   "},
	} {
		t.Run(name, func(t *testing.T) {
			store := newFakeKeyRequestStore()
			store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
			seedActiveMembership(store, "team-7", "u-1")
			h := &KeyRequestHandler{store: store}
			body := map[string]any{
				"kind":    tables.KeyRequestKindExtendQuota,
				"purpose": "raise my quota",
				"team_id": "team-7",
			}
			for k, v := range extra {
				body[k] = v
			}
			ctx := submitCtx(body, "u-1")
			h.submit(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusCreated {
				t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
			var resp struct {
				KeyRequest map[string]any `json:"key_request"`
			}
			if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
				t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
			}
			got, ok := resp.KeyRequest["reset_duration"]
			if !ok {
				t.Fatalf("view must include reset_duration key, body=%s", ctx.Response.Body())
			}
			if got != nil {
				t.Fatalf("reset_duration = %v, want null", got)
			}
			store.mu.Lock()
			var stored *tables.TableKeyRequest
			for _, r := range store.keyReqs {
				stored = r
			}
			store.mu.Unlock()
			if stored == nil || stored.ResetDuration != nil {
				t.Fatalf("stored reset_duration = %v, want nil", stored)
			}
		})
	}
}

// TestApproveExtendQuotaWithoutGrantReportsNotApplied pins that approving an
// extend_quota request without a grant still returns member_quota_applied=false
// and leaves the member's quota untouched.
func TestApproveExtendQuotaWithoutGrantReportsNotApplied(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedUser(&tables.TableUser{ID: "u-1", Email: "a@x.com", Role: tables.UserRoleMember, Status: tables.UserStatusActive})
	newExtendQuotaRequest(store, "kr-1", "u-1")
	h := &KeyRequestHandler{store: store}

	ctx := approveCtx("kr-1", map[string]any{"decision_note": "approved without quota change"})
	h.approve(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		MemberQuotaApplied bool `json:"member_quota_applied"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if resp.MemberQuotaApplied {
		t.Fatal("approving without a grant must report member_quota_applied=false")
	}
	if mc := store.memberQuotaConfig("u-1"); mc != nil {
		t.Fatal("approving without a grant must not create a model config")
	}
}

// TestListAllKeyRequestsFiltersByKindCombinedWithOtherFilters pins R8: the
// admin queue's kind filter is applied server-side together with status /
// team / user and the returned total matches the filtered set. An unknown
// kind is rejected with 400 instead of silently ignoring the filter.
func TestListAllKeyRequestsFiltersByKindCombinedWithOtherFilters(t *testing.T) {
	store := newFakeKeyRequestStore()
	store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	store.seedTeam(&tables.TableTeam{ID: "team-2", Name: "Team Two"})
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seed := func(id, userID, teamID, kind, status string, createdAt time.Time) {
		seedKeyRequest(store, &tables.TableKeyRequest{
			ID:        id,
			UserID:    userID,
			TeamID:    teamID,
			Kind:      kind,
			Purpose:   "purpose-" + id,
			Status:    status,
			CreatedAt: createdAt,
			UpdatedAt: createdAt,
		})
	}
	seed("kr-1", "u-1", "team-1", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusPending, base)
	seed("kr-2", "u-1", "team-1", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusPending, base.Add(time.Minute))
	seed("kr-3", "u-1", "team-1", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusPending, base.Add(2*time.Minute))
	seed("kr-4", "u-1", "team-1", tables.KeyRequestKindAddVK, tables.KeyRequestStatusPending, base.Add(3*time.Minute))
	seed("kr-5", "u-1", "team-1", tables.KeyRequestKindAddVK, tables.KeyRequestStatusPending, base.Add(4*time.Minute))
	seed("kr-6", "u-1", "team-1", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusApproved, base.Add(5*time.Minute))
	seed("kr-7", "u-1", "team-2", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusPending, base.Add(6*time.Minute))
	seed("kr-8", "u-2", "team-1", tables.KeyRequestKindExtendQuota, tables.KeyRequestStatusPending, base.Add(7*time.Minute))

	h := &KeyRequestHandler{store: store}
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.SetRequestURI("/api/governance/key-requests?kind=extend_quota&status=pending&team_id=team-1&user_id=u-1")
	h.listAll(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("listAll: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		KeyRequests []map[string]any `json:"key_requests"`
		Total       int64            `json:"total"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode listAll response: %v (body=%s)", err, ctx.Response.Body())
	}
	if resp.Total != 3 {
		t.Fatalf("filtered total = %d, want 3", resp.Total)
	}
	if len(resp.KeyRequests) != 3 {
		t.Fatalf("filtered rows = %d, want 3", len(resp.KeyRequests))
	}
	for _, row := range resp.KeyRequests {
		if row["kind"] != tables.KeyRequestKindExtendQuota {
			t.Fatalf("row kind = %v, want extend_quota", row["kind"])
		}
		if row["status"] != tables.KeyRequestStatusPending {
			t.Fatalf("row status = %v, want pending", row["status"])
		}
		if row["team_id"] != "team-1" || row["user_id"] != "u-1" {
			t.Fatalf("row leaked past team/user filters: %v", row)
		}
	}

	badCtx := &fasthttp.RequestCtx{}
	badCtx.Request.SetRequestURI("/api/governance/key-requests?kind=banana")
	h.listAll(badCtx)
	if badCtx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("invalid kind: want 400, got %d (body=%s)", badCtx.Response.StatusCode(), badCtx.Response.Body())
	}
}

// TestListAllKeyRequestsPaginationReflectsKindFilter pins that offset/limit
// and total are computed after the kind filter, not over the unfiltered set.
func TestListAllKeyRequestsPaginationReflectsKindFilter(t *testing.T) {
	store := newFakeKeyRequestStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		kind := tables.KeyRequestKindAddVK
		if i < 3 {
			kind = tables.KeyRequestKindExtendQuota
		}
		seedKeyRequest(store, &tables.TableKeyRequest{
			ID:        "kr-" + string(rune('a'+i)),
			UserID:    "u-1",
			TeamID:    "team-1",
			Kind:      kind,
			Purpose:   "p",
			Status:    tables.KeyRequestStatusPending,
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
			UpdatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	h := &KeyRequestHandler{store: store}

	page1 := &fasthttp.RequestCtx{}
	page1.Request.SetRequestURI("/api/governance/key-requests?kind=extend_quota&limit=2&offset=0")
	h.listAll(page1)
	if page1.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("page1: want 200, got %d (body=%s)", page1.Response.StatusCode(), page1.Response.Body())
	}
	var p1 struct {
		KeyRequests []map[string]any `json:"key_requests"`
		Total       int64            `json:"total"`
		Offset      int              `json:"offset"`
		Limit       int              `json:"limit"`
	}
	if err := json.Unmarshal(page1.Response.Body(), &p1); err != nil {
		t.Fatalf("decode page1: %v (body=%s)", err, page1.Response.Body())
	}
	if p1.Total != 3 || len(p1.KeyRequests) != 2 || p1.Offset != 0 || p1.Limit != 2 {
		t.Fatalf("page1 = total %d rows %d offset %d limit %d, want total 3 rows 2 offset 0 limit 2", p1.Total, len(p1.KeyRequests), p1.Offset, p1.Limit)
	}
	if p1.KeyRequests[0]["id"] != "kr-c" || p1.KeyRequests[1]["id"] != "kr-b" {
		t.Fatalf("page1 order = %v, %v; want kr-c, kr-b", p1.KeyRequests[0]["id"], p1.KeyRequests[1]["id"])
	}

	page2 := &fasthttp.RequestCtx{}
	page2.Request.SetRequestURI("/api/governance/key-requests?kind=extend_quota&limit=2&offset=2")
	h.listAll(page2)
	if page2.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("page2: want 200, got %d (body=%s)", page2.Response.StatusCode(), page2.Response.Body())
	}
	var p2 struct {
		KeyRequests []map[string]any `json:"key_requests"`
		Total       int64            `json:"total"`
		Offset      int              `json:"offset"`
	}
	if err := json.Unmarshal(page2.Response.Body(), &p2); err != nil {
		t.Fatalf("decode page2: %v (body=%s)", err, page2.Response.Body())
	}
	if p2.Total != 3 || len(p2.KeyRequests) != 1 || p2.Offset != 2 || p2.KeyRequests[0]["id"] != "kr-a" {
		t.Fatalf("page2 = total %d rows %d offset %d first %v, want total 3 rows 1 offset 2 kr-a", p2.Total, len(p2.KeyRequests), p2.Offset, p2.KeyRequests[0]["id"])
	}
}
