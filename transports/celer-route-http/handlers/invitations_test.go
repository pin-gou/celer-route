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
	"github.com/pin-gou/celer-route/framework/encrypt"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// fakeInvitationStore is a hermetic in-memory ConfigStore for the
// invitation-accept tests.
//
// It models transactional semantics for AcceptInvitationTx: the three
// mutations (user upsert, membership upsert, invitation burn) are staged
// and only become visible when the whole batch succeeds. That mirrors what
// the real RDB transaction guarantees, so the handler test asserts the
// handler actually delegates to one atomic call instead of issuing three
// independent writes.
type fakeInvitationStore struct {
	configstore.ConfigStore

	mu           sync.Mutex
	users        map[string]*tables.TableUser // by ID
	usersByMail  map[string]*tables.TableUser
	memberships  map[string]*tables.TableTeamMember
	invitations  map[string]*tables.TableInvitation // by token
	teams        map[string]*tables.TableTeam
	virtualKeys  map[string]*tables.TableVirtualKey
	modelConfigs map[string]*tables.TableModelConfig
	failOnMember bool
	failOnInv    bool
	// Calls records the store methods the handler invoked, in order. The
	// atomicity assertions read this to prove the handler stopped doing
	// three separate writes.
	Calls []string
}

func newFakeInvitationStore() *fakeInvitationStore {
	return &fakeInvitationStore{
		users:       map[string]*tables.TableUser{},
		usersByMail: map[string]*tables.TableUser{},
		memberships: map[string]*tables.TableTeamMember{},
		invitations: map[string]*tables.TableInvitation{},
	}
}

func (f *fakeInvitationStore) record(name string) {
	f.Calls = append(f.Calls, name)
}

func (f *fakeInvitationStore) called(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.Calls {
		if c == name {
			return true
		}
	}
	return false
}

func (f *fakeInvitationStore) seedInvitation(inv *tables.TableInvitation) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *inv
	f.invitations[inv.Token] = &cp
}

func (f *fakeInvitationStore) seedUser(u *tables.TableUser) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *u
	f.users[u.ID] = &cp
	f.usersByMail[strings.ToLower(u.Email)] = &cp
}

func (f *fakeInvitationStore) seedMembership(m *tables.TableTeamMember) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *m
	f.memberships[m.TeamID+"|"+m.UserID] = &cp
}

func (f *fakeInvitationStore) userByID(id string) *tables.TableUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.users[id]
}

func (f *fakeInvitationStore) membershipCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.memberships)
}

func (f *fakeInvitationStore) invitationByToken(token string) *tables.TableInvitation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.invitations[token]
}

func (f *fakeInvitationStore) UpdateInvitation(_ context.Context, inv *tables.TableInvitation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("UpdateInvitation")
	cp := *inv
	f.invitations[inv.Token] = &cp
	return nil
}

func (f *fakeInvitationStore) CreateInvitation(_ context.Context, inv *tables.TableInvitation) error {
	// Mirror the real store: BeforeSave enforces the invitation role/status
	// enum, so the handler test also covers the persistence guard.
	if err := inv.BeforeSave(nil); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("CreateInvitation")
	cp := *inv
	f.invitations[inv.Token] = &cp
	return nil
}

func (f *fakeInvitationStore) GetInvitationByToken(_ context.Context, token string) (*tables.TableInvitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetInvitationByToken")
	inv, ok := f.invitations[token]
	if !ok {
		return nil, nil
	}
	cp := *inv
	return &cp, nil
}

func (f *fakeInvitationStore) RotateInvitationToken(_ context.Context, teamID, invID string, now time.Time) (*tables.TableInvitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("RotateInvitationToken")
	for token, inv := range f.invitations {
		if inv.ID != invID || inv.TeamID != teamID {
			continue
		}
		if inv.Status != tables.InvitationStatusPending {
			return nil, configstore.ErrInvitationNotUsable
		}
		delete(f.invitations, token)
		inv.Token = "tok-rotated-" + invID
		inv.Status = tables.InvitationStatusPending
		inv.ExpiresAt = now.Add(tables.DefaultInvitationTTL)
		inv.UpdatedAt = now
		cp := *inv
		f.invitations[cp.Token] = &cp
		ret := cp
		return &ret, nil
	}
	return nil, configstore.ErrInvitationNotFound
}

func (f *fakeInvitationStore) DeclineInvitation(_ context.Context, token string, now time.Time) (*tables.TableInvitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("DeclineInvitation")
	inv, ok := f.invitations[token]
	if !ok {
		return nil, configstore.ErrInvitationNotFound
	}
	if !inv.IsUsable(now) {
		return nil, configstore.ErrInvitationNotUsable
	}
	inv.MarkDeclined()
	inv.UpdatedAt = now
	cp := *inv
	return &cp, nil
}

func (f *fakeInvitationStore) GetUserByEmail(_ context.Context, email string) (*tables.TableUser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetUserByEmail")
	u, ok := f.usersByMail[strings.ToLower(email)]
	if !ok {
		return nil, nil
	}
	cp := *u
	return &cp, nil
}

func (f *fakeInvitationStore) GetTeamMembership(_ context.Context, teamID, userID string) (*tables.TableTeamMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetTeamMembership")
	m, ok := f.memberships[teamID+"|"+userID]
	if !ok {
		return nil, nil
	}
	cp := *m
	return &cp, nil
}

// AcceptInvitationTx applies all three mutations atomically. Any injected
// failure discards the whole batch, which is exactly the guarantee the
// handler previously lacked.
func (f *fakeInvitationStore) AcceptInvitationTx(ctx context.Context, in configstore.AcceptInvitationInput) (*configstore.AcceptInvitationOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("AcceptInvitationTx")

	inv, ok := f.invitations[in.Token]
	if !ok {
		return nil, configstore.ErrInvitationNotFound
	}
	if !inv.IsUsable(in.Now) {
		return nil, configstore.ErrInvitationNotUsable
	}

	user, exists := f.usersByMail[strings.ToLower(inv.Email)]
	if exists && user.Status == tables.UserStatusDisabled {
		return nil, configstore.ErrUserDisabled
	}
	if !exists {
		user = &tables.TableUser{
			ID:          "u-new-" + in.Token[:4],
			Email:       strings.ToLower(inv.Email),
			DisplayName: in.DisplayName,
			CreatedAt:   in.Now,
		}
		if user.DisplayName == "" {
			user.DisplayName = user.Email
		}
	}
	hash := in.PasswordHash
	user.PasswordHash = &hash
	user.Status = tables.UserStatusActive
	user.UpdatedAt = in.Now

	member := f.memberships[inv.TeamID+"|"+user.ID]
	if member == nil {
		member = &tables.TableTeamMember{
			ID:         "m-" + user.ID,
			TeamID:     inv.TeamID,
			UserID:     user.ID,
			RoleInTeam: inv.RoleInTeam,
			JoinedAt:   in.Now,
			CreatedAt:  in.Now,
		}
	}
	member.Status = tables.TeamMemberStatusActive
	member.RoleInTeam = inv.RoleInTeam
	member.UpdatedAt = in.Now

	// Injected failures abort before anything is staged-visible.
	if f.failOnMember {
		return nil, errors.New("injected team_members failure")
	}
	if f.failOnInv {
		return nil, errors.New("injected invitation failure")
	}

	inv.MarkAccepted(in.Now)
	inv.UpdatedAt = in.Now
	f.users[user.ID] = user
	f.usersByMail[strings.ToLower(user.Email)] = user
	f.memberships[inv.TeamID+"|"+user.ID] = member

	userOut := *user
	memberOut := *member
	invOut := *inv
	return &configstore.AcceptInvitationOutput{
		User:       &userOut,
		TeamMember: &memberOut,
		Invitation: &invOut,
	}, nil
}

// acceptCtx builds a public (unauthenticated) request context for
// POST /api/invitations/:token/accept with the JSON body attached.
func acceptCtx(token string, body any) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	data, _ := json.Marshal(body)
	ctx.Request.SetBody(data)
	ctx.Request.Header.SetContentType("application/json")
	ctx.SetUserValue("token", token)
	_ = schemas.BifrostContextKeyMemberUserID // keep import used if refactored
	return ctx
}

func usableInvitation(token, teamID, email string) *tables.TableInvitation {
	now := time.Now().UTC()
	return &tables.TableInvitation{
		ID:         "inv-" + token,
		TeamID:     teamID,
		Email:      email,
		Token:      token,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     tables.InvitationStatusPending,
		ExpiresAt:  now.Add(tables.DefaultInvitationTTL),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

// TestAcceptInvitationRollsBackWhenMembershipWriteFails is the C-3
// regression pin. The pre-fix handler issued CreateUser →
// CreateTeamMember → UpdateInvitation as three independent writes, so a
// failure on the middle step left a live, password-set user row that
// belonged to no team and an invitation still marked pending (re-accept
// would then create a second membership).
//
// The assertion that goes red before the fix: after the injected
// membership failure the user row must NOT exist and the invitation must
// still be pending.
func TestAcceptInvitationRollsBackWhenMembershipWriteFails(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-rollback", "team-7", "alice@example.com"))
	store.failOnMember = true

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-rollback", map[string]any{
		"password": "Correct-Horse-Battery1!",
	})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusInternalServerError {
		t.Fatalf("want 500, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.membershipCount() != 0 {
		t.Fatalf("membership must not persist after rollback, got %d rows", store.membershipCount())
	}
	// The load-bearing assertion: no orphan user row.
	if u, err := store.GetUserByEmail(context.Background(), "alice@example.com"); err != nil || u != nil {
		t.Fatalf("user row must be rolled back, got %+v err=%v", u, err)
	}
	inv := store.invitationByToken("tok-rollback")
	if inv.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation must stay pending after rollback, got %q", inv.Status)
	}
}

// TestAcceptInvitationRollsBackWhenInvitationBurnFails covers the third
// step failing: the membership write must not survive either, otherwise a
// retry creates a duplicate membership row.
func TestAcceptInvitationRollsBackWhenInvitationBurnFails(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-burnfail", "team-7", "bob@example.com"))
	store.failOnInv = true

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-burnfail", map[string]any{"password": "Correct-Horse-Battery1!"})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusInternalServerError {
		t.Fatalf("want 500, got %d", ctx.Response.StatusCode())
	}
	if store.membershipCount() != 0 {
		t.Fatalf("membership must be rolled back, got %d rows", store.membershipCount())
	}
	if u, _ := store.GetUserByEmail(context.Background(), "bob@example.com"); u != nil {
		t.Fatalf("user row must be rolled back, got %+v", u)
	}
}

// TestAcceptInvitationHappyPath is the positive control: with no injected
// failure all three mutations land and the token is burned.
func TestAcceptInvitationHappyPath(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-ok", "team-7", "carol@example.com"))

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-ok", map[string]any{
		"password":     "Correct-Horse-Battery1!",
		"display_name": "Carol",
	})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.membershipCount() != 1 {
		t.Fatalf("want 1 membership row, got %d", store.membershipCount())
	}
	u, err := store.GetUserByEmail(context.Background(), "carol@example.com")
	if err != nil || u == nil {
		t.Fatalf("user must exist, got %+v err=%v", u, err)
	}
	if u.Status != tables.UserStatusActive {
		t.Fatalf("user must be active, got %q", u.Status)
	}
	if u.DisplayName != "Carol" {
		t.Fatalf("display_name not applied, got %q", u.DisplayName)
	}
	inv := store.invitationByToken("tok-ok")
	if inv.Status != tables.InvitationStatusAccepted {
		t.Fatalf("invitation must be accepted, got %q", inv.Status)
	}
}

// TestAcceptInvitationRejectsExpiredToken pins the 410 path.
func TestAcceptInvitationRejectsExpiredToken(t *testing.T) {
	store := newFakeInvitationStore()
	inv := usableInvitation("tok-expired", "team-7", "dave@example.com")
	inv.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-expired", map[string]any{"password": "Correct-Horse-Battery1!"})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("want 410, got %d", ctx.Response.StatusCode())
	}
	if store.membershipCount() != 0 {
		t.Fatalf("no membership must be created for an expired token")
	}
}

// TestAcceptInvitationRequiresPassword pins the 400 path and, more
// importantly, that no write happens when validation fails.
func TestAcceptInvitationRequiresPassword(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-nopw", "team-7", "erin@example.com"))

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-nopw", map[string]any{"password": ""})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d", ctx.Response.StatusCode())
	}
	if store.called("AcceptInvitationTx") {
		t.Fatalf("validation failure must not reach the store")
	}
}

// TestAcceptInvitationUnknownToken pins the 410 path for a token that was
// never issued — the same response as an expired one, so token validity is
// not an oracle.
func TestAcceptInvitationUnknownToken(t *testing.T) {
	store := newFakeInvitationStore()
	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-never-existed", map[string]any{"password": "Correct-Horse-Battery1!"})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("want 410, got %d", ctx.Response.StatusCode())
	}
}

func invitationLookupCtx(token string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("token", token)
	return ctx
}

// TestGetInvitationByTokenReturnsTeamNameAndHidesPrivateFields pins the public
// response shape used by /invite/$token: the accept page needs the team name,
// role, status and expiry, while token / created_by_user_id must never leak.
func TestGetInvitationByTokenReturnsTeamNameAndHidesPrivateFields(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Platform Engineering"})
	inv := usableInvitation("tok-public", "team-7", "alice@example.com")
	inv.CreatedByUserID = "admin-42"
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := invitationLookupCtx("tok-public")
	h.getInvitationByToken(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Invitation map[string]any `json:"invitation"`
		Usable     bool           `json:"usable"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if !resp.Usable {
		t.Fatalf("pending unexpired invitation must be usable")
	}
	if resp.Invitation["team_name"] != "Platform Engineering" {
		t.Fatalf("team_name got %v, want Platform Engineering", resp.Invitation["team_name"])
	}
	if resp.Invitation["team_id"] != "team-7" {
		t.Fatalf("team_id got %v, want team-7", resp.Invitation["team_id"])
	}
	if resp.Invitation["role_in_team"] != tables.TeamMemberRoleMember {
		t.Fatalf("role_in_team got %v", resp.Invitation["role_in_team"])
	}
	if resp.Invitation["status"] != tables.InvitationStatusPending {
		t.Fatalf("status got %v, want pending", resp.Invitation["status"])
	}
	if _, ok := resp.Invitation["expires_at"]; !ok {
		t.Fatalf("expires_at missing from public view")
	}
	for _, private := range []string{"token", "created_by_user_id", "email"} {
		if _, ok := resp.Invitation[private]; ok {
			t.Fatalf("public view must not expose %q, got %v", private, resp.Invitation[private])
		}
	}
}

// TestGetInvitationByTokenFailureStates covers expired / accepted / revoked
// tokens. The accept page relies on status + usable to render a readable
// failure state instead of a bare 404/500.
func TestGetInvitationByTokenFailureStates(t *testing.T) {
	cases := []struct {
		name       string
		status     string
		expiresAt  time.Time
		wantStatus string
		persisted  bool
	}{
		{
			name:       "expired pending is auto-marked expired",
			status:     tables.InvitationStatusPending,
			expiresAt:  time.Now().UTC().Add(-time.Hour),
			wantStatus: tables.InvitationStatusExpired,
			persisted:  true,
		},
		{
			name:       "accepted (used)",
			status:     tables.InvitationStatusAccepted,
			expiresAt:  time.Now().UTC().Add(time.Hour),
			wantStatus: tables.InvitationStatusAccepted,
		},
		{
			name:       "revoked",
			status:     tables.InvitationStatusRevoked,
			expiresAt:  time.Now().UTC().Add(time.Hour),
			wantStatus: tables.InvitationStatusRevoked,
		},
		{
			name:       "declined",
			status:     tables.InvitationStatusDeclined,
			expiresAt:  time.Now().UTC().Add(time.Hour),
			wantStatus: tables.InvitationStatusDeclined,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeInvitationStore()
			store.seedTeam(&tables.TableTeam{ID: "team-7", Name: "Platform Engineering"})
			inv := usableInvitation("tok-state", "team-7", "bob@example.com")
			inv.Status = tc.status
			inv.ExpiresAt = tc.expiresAt
			store.seedInvitation(inv)

			h := &InvitationHandler{store: store}
			ctx := invitationLookupCtx("tok-state")
			h.getInvitationByToken(ctx)

			if ctx.Response.StatusCode() != fasthttp.StatusOK {
				t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
			var resp struct {
				Invitation map[string]any `json:"invitation"`
				Usable     bool           `json:"usable"`
			}
			if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
				t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
			}
			if resp.Usable {
				t.Fatalf("non-usable invitation reported usable=true")
			}
			if resp.Invitation["status"] != tc.wantStatus {
				t.Fatalf("status got %v, want %q", resp.Invitation["status"], tc.wantStatus)
			}
			if resp.Invitation["team_name"] != "Platform Engineering" {
				t.Fatalf("team_name got %v, want Platform Engineering", resp.Invitation["team_name"])
			}
			if tc.persisted {
				if got := store.invitationByToken("tok-state").Status; got != tc.wantStatus {
					t.Fatalf("persisted status got %q, want %q", got, tc.wantStatus)
				}
				if !store.called("UpdateInvitation") {
					t.Fatalf("expired-on-read must persist the expired status")
				}
			}
		})
	}
}

func TestGetInvitationByTokenUnknownReturns404(t *testing.T) {
	store := newFakeInvitationStore()
	h := &InvitationHandler{store: store}
	ctx := invitationLookupCtx("tok-missing")
	h.getInvitationByToken(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestAcceptInvitationExistingActiveUserResetsPassword pins the password-reset
// path: an invitation issued for an already-active user must update that same
// user's password hash (not create a duplicate row) and update the membership
// role while preserving the existing display name.
func TestAcceptInvitationExistingActiveUserResetsPassword(t *testing.T) {
	store := newFakeInvitationStore()
	oldHash, err := encrypt.Hash("old-password")
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	store.seedUser(&tables.TableUser{
		ID:           "user-existing",
		Email:        "existing@example.com",
		DisplayName:  "Existing Name",
		Role:         tables.UserRoleMember,
		Status:       tables.UserStatusActive,
		PasswordHash: &oldHash,
	})
	store.seedMembership(activeMember("team-7", "user-existing", tables.TeamMemberRoleMember))

	inv := usableInvitation("tok-reset", "team-7", "existing@example.com")
	inv.RoleInTeam = tables.TeamMemberRoleAdmin
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-reset", map[string]any{
		"password":     "StrongPassword1!",
		"display_name": "Ignored Name",
	})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.membershipCount() != 1 {
		t.Fatalf("existing user must keep a single membership row, got %d", store.membershipCount())
	}
	u := store.userByID("user-existing")
	if u == nil {
		t.Fatalf("existing user must not be replaced")
	}
	if u.PasswordHash == nil {
		t.Fatalf("password hash was not updated")
	}
	if ok, err := encrypt.CompareHash(*u.PasswordHash, "StrongPassword1!"); err != nil || !ok {
		t.Fatalf("new password hash does not match new password (ok=%v err=%v)", ok, err)
	}
	if ok, _ := encrypt.CompareHash(*u.PasswordHash, "old-password"); ok {
		t.Fatalf("old password still matches after reset")
	}
	if u.DisplayName != "Existing Name" {
		t.Fatalf("existing display name must be preserved, got %q", u.DisplayName)
	}
	if u.Status != tables.UserStatusActive {
		t.Fatalf("user must stay active, got %q", u.Status)
	}
	member := store.membership("team-7", "user-existing")
	if member == nil || member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("membership must be active, got %+v", member)
	}
	if member.RoleInTeam != tables.TeamMemberRoleAdmin {
		t.Fatalf("membership role got %q, want admin", member.RoleInTeam)
	}
	if got := store.invitationByToken("tok-reset").Status; got != tables.InvitationStatusAccepted {
		t.Fatalf("invitation must be burned, got %q", got)
	}
}

// --- P4a-1: team member role / offboarding --------------------------------

// seedTeam, seedVirtualKey and seedModelConfig extend the invitation fake so
// the member-lifecycle handlers can be exercised end to end: the membership row
// lives in the same map the accept flow uses, and the VK / model-config maps
// record exactly what the handlers mutate.
func (f *fakeInvitationStore) seedTeam(team *tables.TableTeam) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.teams == nil {
		f.teams = map[string]*tables.TableTeam{}
	}
	cp := *team
	f.teams[team.ID] = &cp
}

func (f *fakeInvitationStore) seedVirtualKey(vk *tables.TableVirtualKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.virtualKeys == nil {
		f.virtualKeys = map[string]*tables.TableVirtualKey{}
	}
	cp := *vk
	f.virtualKeys[vk.ID] = &cp
}

func (f *fakeInvitationStore) seedModelConfig(mc *tables.TableModelConfig) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.modelConfigs == nil {
		f.modelConfigs = map[string]*tables.TableModelConfig{}
	}
	cp := *mc
	f.modelConfigs[mc.ID] = &cp
}

func (f *fakeInvitationStore) membership(teamID, userID string) *tables.TableTeamMember {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.memberships[teamID+"|"+userID]
	if !ok {
		return nil
	}
	cp := *m
	return &cp
}

func (f *fakeInvitationStore) virtualKey(id string) *tables.TableVirtualKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	vk, ok := f.virtualKeys[id]
	if !ok {
		return nil
	}
	cp := *vk
	return &cp
}

func (f *fakeInvitationStore) modelConfigCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.modelConfigs)
}

func (f *fakeInvitationStore) GetTeam(_ context.Context, id string) (*tables.TableTeam, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("GetTeam")
	team, ok := f.teams[id]
	if !ok {
		return nil, configstore.ErrNotFound
	}
	cp := *team
	return &cp, nil
}

func (f *fakeInvitationStore) CountActiveTeamOwners(_ context.Context, teamID string, _ ...*gorm.DB) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("CountActiveTeamOwners")
	var n int64
	for _, m := range f.memberships {
		if m.TeamID == teamID && m.RoleInTeam == tables.TeamMemberRoleOwner && m.Status == tables.TeamMemberStatusActive {
			n++
		}
	}
	return n, nil
}

func (f *fakeInvitationStore) UpdateTeamMemberRole(_ context.Context, teamID, userID, role string, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("UpdateTeamMemberRole")
	m, ok := f.memberships[teamID+"|"+userID]
	if !ok {
		return configstore.ErrNotFound
	}
	m.RoleInTeam = role
	m.UpdatedAt = time.Now().UTC()
	return nil
}

func (f *fakeInvitationStore) UpdateTeamMemberStatus(_ context.Context, teamID, userID, status string, _ ...*gorm.DB) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("UpdateTeamMemberStatus")
	m, ok := f.memberships[teamID+"|"+userID]
	if !ok {
		return configstore.ErrNotFound
	}
	m.Status = status
	m.UpdatedAt = time.Now().UTC()
	return nil
}

func (f *fakeInvitationStore) DeactivateTeamMemberScopedVirtualKeys(_ context.Context, teamID, userID string, _ ...*gorm.DB) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("DeactivateTeamMemberScopedVirtualKeys")
	ids := make([]string, 0)
	for _, vk := range f.virtualKeys {
		if vk.UserID == nil || *vk.UserID != userID {
			continue
		}
		if vk.ScopeTeamID == nil || *vk.ScopeTeamID != teamID {
			continue
		}
		inactive := false
		vk.IsActive = &inactive
		ids = append(ids, vk.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

func (f *fakeInvitationStore) ExecuteTransaction(_ context.Context, fn func(tx *gorm.DB) error) error {
	f.mu.Lock()
	f.record("ExecuteTransaction")
	f.mu.Unlock()
	return fn(nil)
}

// DeleteModelConfigsForScope is implemented so the "removal must not touch the
// member's personal quota" assertion has something to observe: if the handler
// ever starts deleting user-scope configs the fake removes the row and the test
// goes red.
func (f *fakeInvitationStore) DeleteModelConfigsForScope(_ context.Context, _ *gorm.DB, scope, scopeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("DeleteModelConfigsForScope")
	for id, mc := range f.modelConfigs {
		if mc.Scope != scope || mc.ScopeID == nil || *mc.ScopeID != scopeID {
			continue
		}
		delete(f.modelConfigs, id)
	}
	return nil
}

// recordingGovernanceManager records reload requests so offboarding tests can
// prove the deactivated keys are also evicted from the in-memory governance
// snapshot, not just written to the database.
type recordingGovernanceManager struct {
	GovernanceManager
	reloaded      []string
	quotaReloaded []string
}

func (m *recordingGovernanceManager) ReloadVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	m.reloaded = append(m.reloaded, id)
	return &tables.TableVirtualKey{ID: id}, nil
}

func (m *recordingGovernanceManager) ReloadTeamMemberQuota(_ context.Context, teamID, userID string) error {
	m.quotaReloaded = append(m.quotaReloaded, teamID+"/"+userID)
	return nil
}

func memberCtx(teamID, userID, body string) *fasthttp.RequestCtx {
	ctx := newTestRequestCtx(body)
	ctx.SetUserValue("team_id", teamID)
	ctx.SetUserValue("user_id", userID)
	return ctx
}

func activeMember(teamID, userID, role string) *tables.TableTeamMember {
	now := time.Now().UTC()
	return &tables.TableTeamMember{
		ID:         "m-" + teamID + "-" + userID,
		TeamID:     teamID,
		UserID:     userID,
		RoleInTeam: role,
		Status:     tables.TeamMemberStatusActive,
		JoinedAt:   now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func memberLifecycleStore(t *testing.T) *fakeInvitationStore {
	t.Helper()
	SetLogger(&mockLogger{})
	store := newFakeInvitationStore()
	store.seedTeam(&tables.TableTeam{ID: "team-1", Name: "Team One"})
	return store
}

func TestUpdateTeamMemberRole_AdminToMemberAndBack(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleAdmin))

	h := &InvitationHandler{store: store}

	ctx := memberCtx("team-1", "user-1", `{"role_in_team":"member"}`)
	h.updateTeamMemberRole(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("admin->member: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := store.membership("team-1", "user-1").RoleInTeam; got != tables.TeamMemberRoleMember {
		t.Fatalf("admin->member: role got %q, want member", got)
	}

	ctx = memberCtx("team-1", "user-1", `{"role_in_team":"admin"}`)
	h.updateTeamMemberRole(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("member->admin: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := store.membership("team-1", "user-1").RoleInTeam; got != tables.TeamMemberRoleAdmin {
		t.Fatalf("member->admin: role got %q, want admin", got)
	}
}

func TestCreateInvitationAcceptsOwnerAdminAndMember(t *testing.T) {
	for _, role := range []string{
		tables.TeamMemberRoleOwner,
		tables.TeamMemberRoleAdmin,
		tables.TeamMemberRoleMember,
	} {
		t.Run(role, func(t *testing.T) {
			store := memberLifecycleStore(t)
			h := &InvitationHandler{store: store}
			ctx := newTestRequestCtx(`{"email":"New.Member@Example.com","role":"` + role + `"}`)
			ctx.SetUserValue("team_id", "team-1")
			h.createInvitation(ctx)

			if ctx.Response.StatusCode() != fasthttp.StatusCreated {
				t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
			var resp struct {
				Invitation map[string]any `json:"invitation"`
				Token      string         `json:"token"`
			}
			if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
				t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
			}
			if resp.Invitation["role_in_team"] != role {
				t.Fatalf("role_in_team got %v, want %s", resp.Invitation["role_in_team"], role)
			}
			if resp.Invitation["email"] != "new.member@example.com" {
				t.Fatalf("email got %v, want lowercased address", resp.Invitation["email"])
			}
			stored := store.invitationByToken(resp.Token)
			if stored == nil || stored.RoleInTeam != role {
				t.Fatalf("stored invitation = %+v, want role %s", stored, role)
			}
		})
	}
}

func TestCreateInvitationRejectsUnknownRole(t *testing.T) {
	store := memberLifecycleStore(t)
	h := &InvitationHandler{store: store}
	ctx := newTestRequestCtx(`{"email":"new@example.com","role":"superuser"}`)
	ctx.SetUserValue("team_id", "team-1")
	h.createInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(body, "owner, admin or member") {
		t.Fatalf("error should list the allowed roles, got %s", body)
	}
	if store.called("CreateInvitation") {
		t.Fatalf("validation failure must not reach the store")
	}
}

func TestAcceptInvitationPersistsOwnerRole(t *testing.T) {
	store := newFakeInvitationStore()
	inv := usableInvitation("tok-owner-accept", "team-7", "owner@example.com")
	inv.RoleInTeam = tables.TeamMemberRoleOwner
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-owner-accept", map[string]any{"password": "Correct-Horse-Battery1!"})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	user, _ := store.GetUserByEmail(context.Background(), "owner@example.com")
	if user == nil {
		t.Fatal("user row must be created")
	}
	member := store.membership("team-7", user.ID)
	if member == nil || member.RoleInTeam != tables.TeamMemberRoleOwner || member.Status != tables.TeamMemberStatusActive {
		t.Fatalf("membership = %+v, want active owner", member)
	}
}

func TestUpdateTeamMemberRole_PromoteMemberToOwner(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleMember))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "user-1", `{"role_in_team":"owner"}`)
	h.updateTeamMemberRole(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := store.membership("team-1", "user-1").RoleInTeam; got != tables.TeamMemberRoleOwner {
		t.Fatalf("role got %q, want owner", got)
	}
}

func TestUpdateTeamMemberRole_RejectsUnknownRole(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleAdmin))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "user-1", `{"role_in_team":"superuser"}`)
	h.updateTeamMemberRole(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
		t.Fatalf("want 400, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.called("UpdateTeamMemberRole") {
		t.Fatalf("validation failure must not reach the store")
	}
}

func TestUpdateTeamMemberRole_DemoteLastOwnerRejected409(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(activeMember("team-1", "admin-1", tables.TeamMemberRoleAdmin))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "owner-1", `{"role_in_team":"admin"}`)
	h.updateTeamMemberRole(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(strings.ToLower(body), "last active team owner") {
		t.Fatalf("error must explain the last-owner guard, got %s", body)
	}
	if got := store.membership("team-1", "owner-1").RoleInTeam; got != tables.TeamMemberRoleOwner {
		t.Fatalf("rejected demotion must not write the row, role is %q", got)
	}
	if store.called("UpdateTeamMemberRole") {
		t.Fatalf("last-owner rejection must not reach UpdateTeamMemberRole")
	}
}

func TestUpdateTeamMemberRole_DemoteOwnerWithAnotherOwner(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(activeMember("team-1", "owner-2", tables.TeamMemberRoleOwner))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "owner-1", `{"role_in_team":"member"}`)
	h.updateTeamMemberRole(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := store.membership("team-1", "owner-1").RoleInTeam; got != tables.TeamMemberRoleMember {
		t.Fatalf("demoted role got %q, want member", got)
	}
	if got := store.membership("team-1", "owner-2").RoleInTeam; got != tables.TeamMemberRoleOwner {
		t.Fatalf("other owner must stay owner, got %q", got)
	}
}

func TestUpdateTeamMemberRole_LastOwnerGuardIgnoresNonActiveOwners(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	invitedOwner := activeMember("team-1", "owner-invited", tables.TeamMemberRoleOwner)
	invitedOwner.Status = tables.TeamMemberStatusInvited
	store.seedMembership(invitedOwner)
	removedOwner := activeMember("team-1", "owner-removed", tables.TeamMemberRoleOwner)
	removedOwner.Status = tables.TeamMemberStatusRemoved
	store.seedMembership(removedOwner)

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "owner-1", `{"role_in_team":"member"}`)
	h.updateTeamMemberRole(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("only active owners count: want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestUpdateTeamMemberRole_MissingTargetsReturn404(t *testing.T) {
	store := memberLifecycleStore(t)
	removed := activeMember("team-1", "gone-1", tables.TeamMemberRoleMember)
	removed.Status = tables.TeamMemberStatusRemoved
	store.seedMembership(removed)

	h := &InvitationHandler{store: store}

	cases := []struct {
		name   string
		teamID string
		userID string
	}{
		{"unknown member", "team-1", "user-absent"},
		{"removed member", "team-1", "gone-1"},
		{"unknown team", "team-absent", "user-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := memberCtx(tc.teamID, tc.userID, `{"role_in_team":"admin"}`)
			h.updateTeamMemberRole(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
				t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
			}
		})
	}
}

func boolPtr(b bool) *bool { return &b }

func TestRemoveTeamMember_SoftDeletesAndDisablesTeamScopedKeys(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleMember))
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-a", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-b", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})
	// Unrelated keys: another team's scope for the same user, and a team-owned
	// key (team_id, no scope_team_id). Neither may be disabled.
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-other-team", UserID: schemas.Ptr("user-1"), ScopeTeamID: schemas.Ptr("team-2"), IsActive: boolPtr(true),
	})
	store.seedVirtualKey(&tables.TableVirtualKey{
		ID: "vk-team-owned", TeamID: schemas.Ptr("team-1"), IsActive: boolPtr(true),
	})

	mgr := &recordingGovernanceManager{}
	h := &InvitationHandler{store: store, governanceManager: mgr}
	ctx := memberCtx("team-1", "user-1", "")
	h.removeTeamMember(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}

	member := store.membership("team-1", "user-1")
	if member == nil {
		t.Fatalf("membership row must survive offboarding (soft delete)")
	}
	if member.Status != tables.TeamMemberStatusRemoved {
		t.Fatalf("status got %q, want removed", member.Status)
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
		DisabledVirtualKeys []string `json:"disabled_virtual_keys"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if len(resp.DisabledVirtualKeys) != 2 || resp.DisabledVirtualKeys[0] != "vk-a" || resp.DisabledVirtualKeys[1] != "vk-b" {
		t.Fatalf("disabled_virtual_keys got %v, want [vk-a vk-b]", resp.DisabledVirtualKeys)
	}

	// The deactivated keys must be pushed out of the in-memory governance
	// snapshot so the removed member cannot keep spending the team quota.
	if len(mgr.reloaded) != 2 || mgr.reloaded[0] != "vk-a" || mgr.reloaded[1] != "vk-b" {
		t.Fatalf("governance reloads got %v, want [vk-a vk-b]", mgr.reloaded)
	}

	// Offboarding must never hard-delete membership rows.
	if !store.called("UpdateTeamMemberStatus") {
		t.Fatalf("expected the soft-delete status update to run")
	}
}

func TestRemoveTeamMember_KeepsUserScopedModelConfig(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "user-1", tables.TeamMemberRoleMember))
	store.seedModelConfig(&tables.TableModelConfig{
		ID:        "mc-user-1",
		ModelName: "*",
		Scope:     tables.ModelConfigScopeUser,
		ScopeID:   schemas.Ptr("user-1"),
	})

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "user-1", "")
	h.removeTeamMember(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.modelConfigCount() != 1 {
		t.Fatalf("member quota (user-scope model config) must survive team removal, count=%d", store.modelConfigCount())
	}
	if store.called("DeleteModelConfigsForScope") {
		t.Fatalf("removing a team member must not delete the member's user-scope model configs")
	}
}

func TestRemoveTeamMember_IdempotentAndUnknownMember(t *testing.T) {
	store := memberLifecycleStore(t)
	removed := activeMember("team-1", "user-1", tables.TeamMemberRoleMember)
	removed.Status = tables.TeamMemberStatusRemoved
	store.seedMembership(removed)

	h := &InvitationHandler{store: store}

	// Already removed: 200, no work, empty disabled list.
	ctx := memberCtx("team-1", "user-1", "")
	h.removeTeamMember(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("already removed: want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if store.called("UpdateTeamMemberStatus") || store.called("DeactivateTeamMemberScopedVirtualKeys") {
		t.Fatalf("already-removed member must be a no-op")
	}

	// Never a member: 404, nothing to converge to.
	ctx = memberCtx("team-1", "user-never", "")
	h.removeTeamMember(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("unknown member: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}

	// Unknown team: 404 before touching memberships.
	ctx = memberCtx("team-absent", "user-1", "")
	h.removeTeamMember(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("unknown team: want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestRemoveTeamMember_LastOwnerRejected409(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(activeMember("team-1", "admin-1", tables.TeamMemberRoleAdmin))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "owner-1", "")
	h.removeTeamMember(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if body := string(ctx.Response.Body()); !strings.Contains(strings.ToLower(body), "last active team owner") {
		t.Fatalf("error must explain the last-owner guard, got %s", body)
	}
	if got := store.membership("team-1", "owner-1").Status; got != tables.TeamMemberStatusActive {
		t.Fatalf("rejected removal must keep member active, status is %q", got)
	}
	if store.called("UpdateTeamMemberStatus") || store.called("DeactivateTeamMemberScopedVirtualKeys") {
		t.Fatalf("last-owner rejection must not mutate membership or keys")
	}
}

func TestRemoveTeamMember_AllowsRemovingOwnerWithAnotherOwner(t *testing.T) {
	store := memberLifecycleStore(t)
	store.seedMembership(activeMember("team-1", "owner-1", tables.TeamMemberRoleOwner))
	store.seedMembership(activeMember("team-1", "owner-2", tables.TeamMemberRoleOwner))

	h := &InvitationHandler{store: store}
	ctx := memberCtx("team-1", "owner-1", "")
	h.removeTeamMember(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if got := store.membership("team-1", "owner-1").Status; got != tables.TeamMemberStatusRemoved {
		t.Fatalf("removed owner status got %q, want removed", got)
	}
	if got := store.membership("team-1", "owner-2"); got == nil || got.Status != tables.TeamMemberStatusActive {
		t.Fatalf("remaining owner must stay active, got %+v", got)
	}
}

// --- Phase 2.1/2.2: resend + decline handlers ------------------------------

func resendCtx(teamID, invID string) *fasthttp.RequestCtx {
	ctx := &fasthttp.RequestCtx{}
	ctx.SetUserValue("team_id", teamID)
	ctx.SetUserValue("inv_id", invID)
	return ctx
}

func TestResendInvitationRotatesTokenAndExtendsExpiry(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newFakeInvitationStore()
	inv := usableInvitation("tok-resend-old", "team-7", "alice@example.com")
	store.seedInvitation(inv)

	h := &InvitationHandler{store: store}
	ctx := resendCtx("team-7", inv.ID)
	h.resendInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	var resp struct {
		Token     string `json:"token"`
		Link      string `json:"link"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(ctx.Response.Body(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, ctx.Response.Body())
	}
	if resp.Token == "" || resp.Token == "tok-resend-old" {
		t.Fatalf("token must rotate, got %q", resp.Token)
	}
	if resp.Link != "/invite/"+resp.Token {
		t.Fatalf("link got %q, want /invite/%s", resp.Link, resp.Token)
	}
	if resp.ExpiresAt == "" {
		t.Fatalf("expires_at missing")
	}
	if got := store.invitationByToken("tok-resend-old"); got != nil {
		t.Fatalf("old token must stop resolving after resend")
	}
	updated := store.invitationByToken(resp.Token)
	if updated == nil {
		t.Fatalf("new token must resolve")
	}
	if updated.Status != tables.InvitationStatusPending {
		t.Fatalf("status got %q, want pending", updated.Status)
	}
	if !updated.IsUsable(time.Now().UTC()) {
		t.Fatalf("resent invitation must be usable")
	}
	if !store.called("RotateInvitationToken") {
		t.Fatalf("handler must delegate rotation to the store transaction")
	}
}

func TestResendInvitationConflictForNonPending(t *testing.T) {
	SetLogger(&mockLogger{})
	statuses := []string{
		tables.InvitationStatusAccepted,
		tables.InvitationStatusRevoked,
		tables.InvitationStatusDeclined,
		tables.InvitationStatusExpired,
	}
	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			store := newFakeInvitationStore()
			inv := usableInvitation("tok-resend-"+status, "team-7", status+"@example.com")
			inv.Status = status
			store.seedInvitation(inv)

			h := &InvitationHandler{store: store}
			ctx := resendCtx("team-7", inv.ID)
			h.resendInvitation(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusConflict {
				t.Fatalf("want 409 for %s, got %d (body=%s)", status, ctx.Response.StatusCode(), ctx.Response.Body())
			}
			if got := store.invitationByToken("tok-resend-" + status); got == nil || got.Token != "tok-resend-"+status {
				t.Fatalf("rejected resend must not rotate the token")
			}
		})
	}
}

func TestResendInvitationNotFound(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newFakeInvitationStore()
	h := &InvitationHandler{store: store}

	ctx := resendCtx("team-7", "missing-inv")
	h.resendInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusNotFound {
		t.Fatalf("want 404, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

func TestDeclineInvitationHappyPath(t *testing.T) {
	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-decline-ok", "team-7", "bob@example.com"))

	h := &InvitationHandler{store: store}
	ctx := invitationLookupCtx("tok-decline-ok")
	h.declineInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusOK {
		t.Fatalf("want 200, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	inv := store.invitationByToken("tok-decline-ok")
	if inv == nil || inv.Status != tables.InvitationStatusDeclined {
		t.Fatalf("invitation must be declined, got %+v", inv)
	}

	// A second decline is a terminal-state 410.
	ctx = invitationLookupCtx("tok-decline-ok")
	h.declineInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("repeat decline: want 410, got %d", ctx.Response.StatusCode())
	}
}

func TestDeclineInvitationGoneForTerminalAndExpired(t *testing.T) {
	cases := []struct {
		name      string
		status    string
		expiresAt time.Time
	}{
		{"accepted", tables.InvitationStatusAccepted, time.Now().UTC().Add(time.Hour)},
		{"revoked", tables.InvitationStatusRevoked, time.Now().UTC().Add(time.Hour)},
		{"declined", tables.InvitationStatusDeclined, time.Now().UTC().Add(time.Hour)},
		{"expired", tables.InvitationStatusExpired, time.Now().UTC().Add(time.Hour)},
		{"pending but past expiry", tables.InvitationStatusPending, time.Now().UTC().Add(-time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeInvitationStore()
			inv := usableInvitation("tok-decline-state", "team-7", "carl@example.com")
			inv.Status = tc.status
			inv.ExpiresAt = tc.expiresAt
			store.seedInvitation(inv)

			h := &InvitationHandler{store: store}
			ctx := invitationLookupCtx("tok-decline-state")
			h.declineInvitation(ctx)
			if ctx.Response.StatusCode() != fasthttp.StatusGone {
				t.Fatalf("want 410 for %s, got %d (body=%s)", tc.name, ctx.Response.StatusCode(), ctx.Response.Body())
			}
			if got := store.invitationByToken("tok-decline-state"); got.Status != tc.status {
				t.Fatalf("rejected decline must not overwrite status: got %q want %q", got.Status, tc.status)
			}
		})
	}
}

func TestDeclineInvitationUnknownTokenGone(t *testing.T) {
	store := newFakeInvitationStore()
	h := &InvitationHandler{store: store}
	ctx := invitationLookupCtx("tok-decline-missing")
	h.declineInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusGone {
		t.Fatalf("want 410, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
}

// TestAcceptInvitationEnforcesAdminPasswordPolicy pins that the public accept
// endpoint (used for both first-time invitation acceptance and admin-issued
// password reset tokens) rejects weak passwords with 400 and never writes.
func TestAcceptInvitationEnforcesAdminPasswordPolicy(t *testing.T) {
	weak := []string{
		"a",
		"abcd1234",
		"lowercase12!",
		"NoSpecialChars1",
		"UPPERCASE123!",
		"NoDigitsHere!",
	}
	for _, password := range weak {
		store := newFakeInvitationStore()
		store.seedInvitation(usableInvitation("tok-weak", "team-7", "weak@example.com"))

		h := &InvitationHandler{store: store}
		ctx := acceptCtx("tok-weak", map[string]any{"password": password})
		h.acceptInvitation(ctx)

		if ctx.Response.StatusCode() != fasthttp.StatusBadRequest {
			t.Fatalf("password %q: want 400, got %d (body=%s)", password, ctx.Response.StatusCode(), ctx.Response.Body())
		}
		if store.called("AcceptInvitationTx") {
			t.Fatalf("password %q: weak password must not reach the store", password)
		}
		if inv := store.invitationByToken("tok-weak"); inv == nil || inv.Status != tables.InvitationStatusPending {
			t.Fatalf("password %q: invitation must stay pending, got %+v", password, inv)
		}
	}

	store := newFakeInvitationStore()
	store.seedInvitation(usableInvitation("tok-strong", "team-7", "strong@example.com"))
	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-strong", map[string]any{"password": "StrongPassword1!"})
	h.acceptInvitation(ctx)
	if ctx.Response.StatusCode() != fasthttp.StatusCreated {
		t.Fatalf("strong password: want 201, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	if inv := store.invitationByToken("tok-strong"); inv == nil || inv.Status != tables.InvitationStatusAccepted {
		t.Fatalf("strong password: invitation should be accepted, got %+v", inv)
	}
}

// TestAcceptInvitationRejectsDisabledUserWith409 pins that a reset token or
// invitation cannot silently reactivate a disabled account: the handler maps
// ErrUserDisabled to 409 Conflict and leaves the account disabled and the
// invitation unburned.
func TestAcceptInvitationRejectsDisabledUserWith409(t *testing.T) {
	store := newFakeInvitationStore()
	oldHash := "$2a$10$disabledoldhashvalue"
	user := &tables.TableUser{
		ID:           "user-disabled",
		Email:        "disabled@example.com",
		DisplayName:  "Disabled User",
		PasswordHash: &oldHash,
		Status:       tables.UserStatusDisabled,
		Role:         tables.UserRoleMember,
	}
	store.seedUser(user)
	store.seedInvitation(usableInvitation("tok-disabled", "team-7", "disabled@example.com"))

	h := &InvitationHandler{store: store}
	ctx := acceptCtx("tok-disabled", map[string]any{"password": "StrongPassword1!"})
	h.acceptInvitation(ctx)

	if ctx.Response.StatusCode() != fasthttp.StatusConflict {
		t.Fatalf("want 409, got %d (body=%s)", ctx.Response.StatusCode(), ctx.Response.Body())
	}
	got := store.userByID("user-disabled")
	if got.Status != tables.UserStatusDisabled {
		t.Fatalf("disabled user must stay disabled, got %q", got.Status)
	}
	if got.PasswordHash == nil || *got.PasswordHash != oldHash {
		t.Fatalf("disabled user password hash must stay unchanged")
	}
	if inv := store.invitationByToken("tok-disabled"); inv == nil || inv.Status != tables.InvitationStatusPending {
		t.Fatalf("invitation must stay pending, got %+v", inv)
	}
}
