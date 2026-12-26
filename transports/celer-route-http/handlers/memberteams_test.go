package handlers

import (
	"context"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/fasthttp/router"
	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// fakeMemberTeamsStore reuses the invitation fake's membership / VK /
// transaction plumbing and adds the two read methods the member team
// endpoints need.
type fakeMemberTeamsStore struct {
	*fakeInvitationStore
}

func newFakeMemberTeamsStore() *fakeMemberTeamsStore {
	base := newFakeInvitationStore()
	base.teams = map[string]*tables.TableTeam{}
	return &fakeMemberTeamsStore{fakeInvitationStore: base}
}

func (f *fakeMemberTeamsStore) seedTeam(t *tables.TableTeam) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now().UTC()
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = t.CreatedAt
	}
	cp := *t
	f.teams[t.ID] = &cp
}

func (f *fakeMemberTeamsStore) GetTeams(_ context.Context, customerID string) ([]tables.TableTeam, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetTeams")
	out := make([]tables.TableTeam, 0, len(f.teams))
	for _, team := range f.teams {
		if customerID != "" && (team.CustomerID == nil || *team.CustomerID != customerID) {
			continue
		}
		out = append(out, *team)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (f *fakeMemberTeamsStore) GetUserTeamMemberships(_ context.Context, userID string) ([]tables.TableTeamMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetUserTeamMemberships")
	out := make([]tables.TableTeamMember, 0)
	for _, m := range f.memberships {
		if m.UserID == userID {
			out = append(out, *m)
		}
	}
	return out, nil
}

func memberTeamsCtx(userID, teamID string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	if teamID != "" {
		ctx.SetUserValue("team_id", teamID)
	}
	return ctx
}

// TestMemberTeamsListFiltersOutActiveMemberships pins the joinable-team
// filter: active and invited memberships are excluded (an invited member must
// accept the invitation instead of filing a join_team request that 409s);
// removed memberships stay eligible to apply again, as do teams with no
// membership row at all. Only {id, name} is exposed for each team.
func TestMemberTeamsListFiltersOutActiveMemberships(t *testing.T) {
	store := newFakeMemberTeamsStore()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, tc := range []struct{ id, name string }{
		{"team-active", "Active Team"},
		{"team-invited", "Invited Team"},
		{"team-removed", "Removed Team"},
		{"team-none", "Open Team"},
	} {
		store.seedTeam(&tables.TableTeam{ID: tc.id, Name: tc.name, CreatedAt: base.Add(time.Duration(i) * time.Minute)})
	}
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-active", TeamID: "team-active", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive,
	})
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-invited", TeamID: "team-invited", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusInvited,
	})
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-removed", TeamID: "team-removed", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusRemoved,
	})
	// Another user's active membership must not hide team-none from u-1.
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-other", TeamID: "team-none", UserID: "u-2",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusActive,
	})

	h := NewMemberTeamsHandler(store, nil)
	ctx := memberTeamsCtx("u-1", "")
	h.listJoinableTeams(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Teams []map[string]any `json:"teams"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	got := make(map[string]string, len(resp.Teams))
	for _, team := range resp.Teams {
		if len(team) != 2 {
			t.Fatalf("team entry must expose only id/name, got %v", team)
		}
		id, _ := team["id"].(string)
		name, _ := team["name"].(string)
		got[id] = name
	}
	want := map[string]string{
		"team-removed": "Removed Team",
		"team-none":    "Open Team",
	}
	if len(got) != len(want) {
		t.Fatalf("teams = %v, want %v", got, want)
	}
	for id, name := range want {
		if got[id] != name {
			t.Fatalf("team %s name = %q, want %q", id, got[id], name)
		}
	}
	for _, excluded := range []string{"team-active", "team-invited"} {
		if _, exists := got[excluded]; exists {
			t.Fatalf("%s must be excluded from joinable teams, got %v", excluded, got)
		}
	}
}

// TestMemberTeamsListExcludesInvitedMembership pins the T2 fix directly: a
// pending invitation is not selectable in the join-team picker.
func TestMemberTeamsListExcludesInvitedMembership(t *testing.T) {
	store := newFakeMemberTeamsStore()
	store.seedTeam(&tables.TableTeam{ID: "team-invited", Name: "Invited Team", CreatedAt: time.Now().UTC()})
	store.seedTeam(&tables.TableTeam{ID: "team-open", Name: "Open Team", CreatedAt: time.Now().UTC().Add(time.Minute)})
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-invited", TeamID: "team-invited", UserID: "u-1",
		RoleInTeam: tables.TeamMemberRoleMember, Status: tables.TeamMemberStatusInvited,
	})

	h := NewMemberTeamsHandler(store, nil)
	ctx := memberTeamsCtx("u-1", "")
	h.listJoinableTeams(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Teams []map[string]any `json:"teams"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Teams) != 1 {
		t.Fatalf("teams = %v, want only the open team", resp.Teams)
	}
	if resp.Teams[0]["id"] != "team-open" || resp.Teams[0]["name"] != "Open Team" {
		t.Fatalf("unexpected joinable team: %v", resp.Teams[0])
	}
}

func TestMemberTeamsListRequiresMemberSession(t *testing.T) {
	store := newFakeMemberTeamsStore()
	h := NewMemberTeamsHandler(store, nil)
	ctx := memberTeamsCtx("", "")
	h.listJoinableTeams(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
		t.Fatalf("want 401, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestMemberTeamsListEmptyReturnsArray pins the empty shape: no teams yields
// an empty JSON array, never null.
func TestMemberTeamsListEmptyReturnsArray(t *testing.T) {
	store := newFakeMemberTeamsStore()
	h := NewMemberTeamsHandler(store, nil)
	ctx := memberTeamsCtx("u-1", "")
	h.listJoinableTeams(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := string(ctx.Response.Body()); got == "" || !json.Valid([]byte(got)) {
		t.Fatalf("invalid body: %s", got)
	}
	var resp struct {
		Teams []map[string]any `json:"teams"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Teams == nil || len(resp.Teams) != 0 {
		t.Fatalf("teams = %#v, want non-nil empty slice", resp.Teams)
	}
}

// TestMemberLeaveTeamSoftDeletesAndDisablesScopedKeys pins the self-leave
// flow: transaction covers status + VK deactivation, only team-scoped keys
// owned by the caller are disabled, and each disabled key is reloaded into
// the governance snapshot.
func TestMemberLeaveTeamSoftDeletesAndDisablesScopedKeys(t *testing.T) {
	store := newFakeMemberTeamsStore()
	store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleMember))
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-a", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-b", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	// Out of scope: another team's key and a team-owned key.
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-other-team", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-2"), IsActive: boolPtr(true),
	})
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-team-owned", TeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})

	mgr := &recordingGovernanceManager{}
	h := NewMemberTeamsHandler(store, mgr)
	ctx := memberTeamsCtx("user-1", "team-1")
	h.leaveTeam(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	member := store.membership("team-1", "user-1")
	if member == nil {
		t.Fatal("membership row must survive self-leave (soft delete)")
	}
	if member.Status != tables.TeamMemberStatusRemoved {
		t.Fatalf("status got %q, want removed", member.Status)
	}
	foundQuotaReload := false
	for _, got := range mgr.quotaReloaded {
		if got == "team-1/user-1" {
			foundQuotaReload = true
			break
		}
	}
	if !foundQuotaReload {
		t.Fatalf("leaving a team must reload the member's team quota; got %v", mgr.quotaReloaded)
	}
	for _, id := range []string{"vk-a", "vk-b"} {
		if vk := store.virtualKey(id); vk == nil || vk.IsActiveValue() {
			t.Fatalf("%s must be deactivated, got %+v", id, vk)
		}
	}
	for _, id := range []string{"vk-other-team", "vk-team-owned"} {
		if vk := store.virtualKey(id); vk == nil || !vk.IsActiveValue() {
			t.Fatalf("%s must stay active (out of scope), got %+v", id, vk)
		}
	}

	var resp struct {
		Message             string   `json:"message"`
		DisabledVirtualKeys []string `json:"disabled_virtual_keys"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if len(resp.DisabledVirtualKeys) != 2 || resp.DisabledVirtualKeys[0] != "vk-a" || resp.DisabledVirtualKeys[1] != "vk-b" {
		t.Fatalf("disabled_virtual_keys got %v, want [vk-a vk-b]", resp.DisabledVirtualKeys)
	}
	if len(mgr.reloaded) != 2 || mgr.reloaded[0] != "vk-a" || mgr.reloaded[1] != "vk-b" {
		t.Fatalf("governance reloads got %v, want [vk-a vk-b]", mgr.reloaded)
	}
	for _, method := range []string{"ExecuteTransaction", "UpdateTeamMemberStatus", "DeactivateTeamMemberScopedVirtualKeys"} {
		if !store.called(method) {
			t.Fatalf("expected %s to run", method)
		}
	}
}

// TestMemberLeaveTeamLastOwnerGuard pins R5: the last active owner cannot
// self-leave through the member portal/API (409, same semantics as the admin
// removal guard) and no membership/VK mutation runs. Invited/removed owners
// do not keep a team from tripping the guard.
func TestMemberLeaveTeamLastOwnerGuard(t *testing.T) {
	store := newFakeMemberTeamsStore()
	store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(&tables.TableTeamMember{
		ID: "m-removed-owner", TeamID: "team-1", UserID: "owner-removed",
		RoleInTeam: tables.TeamMemberRoleOwner, Status: tables.TeamMemberStatusRemoved,
	})
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-owner", UserID: schemas.Ptr("owner-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	mgr := &recordingGovernanceManager{}
	h := NewMemberTeamsHandler(store, mgr)
	ctx := memberTeamsCtx("owner-1", "team-1")
	h.leaveTeam(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if member := store.membership("team-1", "owner-1"); member == nil || member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("last owner membership must stay active, got %+v", member)
	}
	if vk := store.virtualKey("vk-owner"); vk == nil || !vk.IsActiveValue() {
		t.Fatalf("last owner's team VK must stay active, got %+v", vk)
	}
	if len(mgr.reloaded) != 0 {
		t.Fatalf("rejected leave must not reload any VK, got %v", mgr.reloaded)
	}
	if !store.called("CountActiveTeamOwners") {
		t.Fatal("leaveTeam must consult CountActiveTeamOwners")
	}
	if store.called("UpdateTeamMemberStatus") || store.called("DeactivateTeamMemberScopedVirtualKeys") {
		t.Fatal("rejected leave must not run any membership/VK mutation")
	}
}

// TestMemberLeaveTeamOwnerAllowedWhenAnotherOwnerRemains pins the other side
// of the guard: an active owner may leave once a second active owner exists,
// and their team-scoped keys are still deactivated + reloaded.
func TestMemberLeaveTeamOwnerAllowedWhenAnotherOwnerRemains(t *testing.T) {
	store := newFakeMemberTeamsStore()
	store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(activeMember("team-1", "owner-2", tables.TeamMemberRoleOwner))
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-owner", UserID: schemas.Ptr("owner-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	mgr := &recordingGovernanceManager{}
	h := NewMemberTeamsHandler(store, mgr)
	ctx := memberTeamsCtx("owner-1", "team-1")
	h.leaveTeam(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if m := store.membership("team-1", "owner-1"); m == nil || m.Status != tables.TeamMemberStatusRemoved {
		t.Fatalf("leaving owner must become removed, got %+v", m)
	}
	if m := store.membership("team-1", "owner-2"); m == nil || m.Status != tables.TeamMemberStatusActive {
		t.Fatalf("remaining owner must stay active, got %+v", m)
	}
	if vk := store.virtualKey("vk-owner"); vk == nil || vk.IsActiveValue() {
		t.Fatalf("leaving owner's team VK must be deactivated, got %+v", vk)
	}
	if len(mgr.reloaded) != 1 || mgr.reloaded[0] != "vk-owner" {
		t.Fatalf("governance reloads got %v, want [vk-owner]", mgr.reloaded)
	}
}

// TestMemberLeaveTeamErrorMapping pins 401 / 404 / 409 without side effects.
func TestMemberLeaveTeamErrorMapping(t *testing.T) {
	t.Run("missing session", func(t *testing.T) {
		store := newFakeMemberTeamsStore()
		store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
		h := NewMemberTeamsHandler(store, nil)
		ctx := memberTeamsCtx("", "team-1")
		h.leaveTeam(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusUnauthorized {
			t.Fatalf("want 401, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
		}
	})

	t.Run("unknown team", func(t *testing.T) {
		store := newFakeMemberTeamsStore()
		h := NewMemberTeamsHandler(store, nil)
		ctx := memberTeamsCtx("user-1", "team-absent")
		h.leaveTeam(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
		}
	})

	t.Run("never a member", func(t *testing.T) {
		store := newFakeMemberTeamsStore()
		store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
		h := NewMemberTeamsHandler(store, nil)
		ctx := memberTeamsCtx("user-1", "team-1")
		h.leaveTeam(ctx)
		if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
			t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
		}
		if store.called("UpdateTeamMemberStatus") || store.called("DeactivateTeamMemberScopedVirtualKeys") {
			t.Fatal("missing membership must not run any mutation")
		}
	})

	for _, status := range []string{tables.TeamMemberStatusInvited, tables.TeamMemberStatusRemoved} {
		t.Run("non-active "+status, func(t *testing.T) {
			store := newFakeMemberTeamsStore()
			store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
			m := activeMember("team-1", "user-1", tables.TeamMemberRoleMember)
			m.Status = status
			store.seedMembership(m)
			h := NewMemberTeamsHandler(store, nil)
			ctx := memberTeamsCtx("user-1", "team-1")
			h.leaveTeam(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusConflict {
				t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
			if store.called("UpdateTeamMemberStatus") || store.called("DeactivateTeamMemberScopedVirtualKeys") {
				t.Fatal("non-active membership must not run any mutation")
			}
		})
	}
}

func markerMiddleware(header, value string, setMemberUserID bool) schemas.BifrostHTTPMiddleware {
	return func(next fasthttp.RequestHandler) fasthttp.RequestHandler {
		return func(ctx *fasthttp.RequestCtx) {
			ctx.Response.Header.Set(header, value)
			if setMemberUserID {
				ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-1")
			}
			next(ctx)
		}
	}
}

// TestMemberRoutesUseMemberMiddlewareOnly pins the registration boundary:
// new member endpoints run memberMW (never adminMW), while governance admin
// routes keep adminMW. Also confirms the new routes are actually registered.
func TestMemberRoutesUseMemberMiddlewareOnly(t *testing.T) {
	teamsStore := newFakeMemberTeamsStore()
	teamsStore.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	krStore := newFakeKeyRequestStore()

	memberMW := markerMiddleware("X-Test-Member-MW", "1", true)
	adminMW := markerMiddleware("X-Test-Admin-MW", "1", false)

	r := router.New()
	NewMemberTeamsHandler(teamsStore, nil).RegisterRoutes(r, memberMW)
	NewKeyRequestHandler(krStore).RegisterRoutes(r, []schemas.BifrostHTTPMiddleware{adminMW}, memberMW)

	memberCases := []struct {
		method string
		path   string
	}{
		{fasthttp.MethodGet, "/api/member/teams"},
		{fasthttp.MethodDelete, "/api/member/teams/team-absent"},
		{fasthttp.MethodPost, "/api/member/key-requests/kr-absent/cancel"},
	}
	for _, tc := range memberCases {
		ctx := &fasthttp.RequestCtx{}
		handler, _ := r.Lookup(tc.method, tc.path, ctx)
		if handler == nil {
			t.Fatalf("%s %s is not registered", tc.method, tc.path)
		}
		handler(ctx)
		if string(ctx.Response.Header.Peek("X-Test-Member-MW")) != "1" {
			t.Fatalf("%s %s did not run member middleware", tc.method, tc.path)
		}
		if len(ctx.Response.Header.Peek("X-Test-Admin-MW")) != 0 {
			t.Fatalf("%s %s unexpectedly ran admin middleware", tc.method, tc.path)
		}
	}

	adminCtx := &fasthttp.RequestCtx{}
	handler, _ := r.Lookup(fasthttp.MethodGet, "/api/governance/key-requests", adminCtx)
	if handler == nil {
		t.Fatal("GET /api/governance/key-requests is not registered")
	}
	handler(adminCtx)
	if string(adminCtx.Response.Header.Peek("X-Test-Admin-MW")) != "1" {
		t.Fatal("admin key-request route did not run admin middleware")
	}
	if len(adminCtx.Response.Header.Peek("X-Test-Member-MW")) != 0 {
		t.Fatal("admin key-request route unexpectedly ran member middleware")
	}
}
