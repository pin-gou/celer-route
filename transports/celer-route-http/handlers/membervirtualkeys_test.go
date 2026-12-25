package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

func newMemberVirtualKeyTestStore(t *testing.T) configstore.ConfigStore {
	t.Helper()
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "member-vk.db")},
	}, &mockLogger{})
	require.NoError(t, err)
	require.NotNil(t, store)
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

func seedMemberVKUser(t *testing.T, store configstore.ConfigStore, id, email string) {
	t.Helper()
	require.NoError(t, store.CreateUser(context.Background(), &tables.TableUser{
		ID:     id,
		Email:  email,
		Status: tables.UserStatusActive,
		Role:   tables.UserRoleMember,
	}))
}

func seedMemberVKTeam(t *testing.T, store configstore.ConfigStore, id, name string) {
	t.Helper()
	require.NoError(t, store.CreateTeam(context.Background(), &tables.TableTeam{ID: id, Name: name}))
}

func seedMemberVKMembership(t *testing.T, store configstore.ConfigStore, teamID, userID, status string) {
	t.Helper()
	require.NoError(t, store.CreateTeamMember(context.Background(), &tables.TableTeamMember{
		ID:         teamID + "-" + userID,
		TeamID:     teamID,
		UserID:     userID,
		RoleInTeam: tables.TeamMemberRoleMember,
		Status:     status,
		JoinedAt:   time.Now().UTC(),
	}))
}

// seedMemberVKTeamPackage creates a provider + key + team-owned VK carrying that
// key, i.e. the "team package" the member endpoint derives from.
func seedMemberVKTeamPackage(t *testing.T, store configstore.ConfigStore, teamID string, allowedModels []string) *tables.TableKey {
	t.Helper()
	rdb, ok := store.(*configstore.RDBConfigStore)
	require.True(t, ok, "test store must be an RDBConfigStore")
	ctx := context.Background()
	db := rdb.DB()

	provider := &tables.TableProvider{Name: "openai"}
	require.NoError(t, db.WithContext(ctx).Create(provider).Error)
	key := &tables.TableKey{
		Name:       "team-openai-key",
		ProviderID: provider.ID,
		Provider:   "openai",
		KeyID:      "team-key-1",
		Value:      *schemas.NewSecretVar("sk-team-secret"),
	}
	require.NoError(t, db.WithContext(ctx).Create(key).Error)

	team := teamID
	shared := &tables.TableVirtualKey{
		ID:       "vk-team-shared",
		Name:     "Team Shared Key",
		Value:    *schemas.NewSecretVar("bfvk-team-shared"),
		IsActive: schemas.Ptr(true),
		TeamID:   &team,
	}
	require.NoError(t, store.CreateVirtualKey(ctx, shared))
	require.NoError(t, store.CreateVirtualKeyProviderConfig(ctx, &tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:      shared.ID,
		Provider:          "openai",
		AllowedModels:     schemas.WhiteList(allowedModels),
		BlacklistedModels: schemas.BlackList{},
		Keys:              []tables.TableKey{{ID: key.ID}},
	}))
	return key
}

// seedLegacyKeylessMemberVKTeamPackage creates a legacy team-owned template
// whose only provider config carries allow_all_keys=true with no explicit keys.
// The table hook rejects new team-owned allow_all_keys rows, so the fixture is
// written with hooks skipped, matching rows that predate the enforcement.
func seedLegacyKeylessMemberVKTeamPackage(t *testing.T, store configstore.ConfigStore, teamID string) {
	t.Helper()
	rdb, ok := store.(*configstore.RDBConfigStore)
	require.True(t, ok, "test store must be an RDBConfigStore")
	ctx := context.Background()
	team := teamID
	shared := &tables.TableVirtualKey{
		ID:       "vk-team-legacy",
		Name:     "Legacy Team Shared Key",
		Value:    *schemas.NewSecretVar("bfvk-team-legacy"),
		IsActive: schemas.Ptr(true),
		TeamID:   &team,
	}
	require.NoError(t, store.CreateVirtualKey(ctx, shared))
	require.NoError(t, rdb.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).Create(&tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:      shared.ID,
		Provider:          "openai",
		AllowedModels:     schemas.WhiteList{"*"},
		BlacklistedModels: schemas.BlackList{},
		AllowAllKeys:      true,
	}).Error)
}

type memberVKResponse struct {
	Message    string `json:"message"`
	VirtualKey struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		Value       string  `json:"value"`
		TeamID      *string `json:"team_id"`
		ScopeTeamID *string `json:"scope_team_id"`
		TeamName    string  `json:"team_name"`
		IsActive    *bool   `json:"is_active"`
		ExpiresAt   *string `json:"expires_at"`
		UpdatedAt   string  `json:"updated_at"`
	} `json:"virtual_key"`
}

// memberVKSecretViewKeys is the full trimmed 201 response shape for
// POST /api/member/virtual-keys: identifying/ownership fields plus the
// one-time plaintext value. Provider key metadata and internal fields must
// never appear.
var memberVKSecretViewKeys = []string{
	"id", "name", "value", "team_id", "scope_team_id", "team_name",
	"is_active", "expires_at", "updated_at",
}

// forbiddenMemberVKKeys covers provider key metadata, internal bookkeeping and
// adjacent admin-only fields that must not leak through the member 201 view.
var forbiddenMemberVKKeys = map[string]bool{
	"provider_configs":   true,
	"keys":               true,
	"key_id":             true,
	"models":             true,
	"models_json":        true,
	"allowed_models":     true,
	"blacklisted_models": true,
	"allow_all_keys":     true,
	"weight":             true,
	"provider":           true,
	"mcp_configs":        true,
	"config_hash":        true,
	"budgets":            true,
	"rate_limit":         true,
	"rate_limit_id":      true,
	"user_id":            true,
	"created_by_user_id": true,
	"description":        true,
}

// assertMemberVKSecretViewShape enforces the R9 boundary at the wire level:
// the virtual_key object must contain exactly memberVKSecretViewKeys and be
// flat (no nested provider key metadata anywhere).
func assertMemberVKSecretViewShape(t *testing.T, ctx *fasthttp.RequestCtx) map[string]any {
	t.Helper()
	var raw map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &raw), "body: %s", string(ctx.Response.Body()))
	vkView, ok := raw["virtual_key"].(map[string]any)
	require.True(t, ok, "virtual_key must be an object, body: %s", string(ctx.Response.Body()))
	assert.Len(t, vkView, len(memberVKSecretViewKeys), "unexpected keys in 201 virtual_key: %v", vkView)
	for _, key := range memberVKSecretViewKeys {
		assert.Contains(t, vkView, key)
	}
	var walk func(path string, value any)
	walk = func(path string, value any) {
		switch v := value.(type) {
		case map[string]any:
			for key, child := range v {
				if forbiddenMemberVKKeys[key] {
					t.Errorf("201 response leaked forbidden field %q at %s", key, path)
				}
				walk(path+"."+key, child)
			}
		case []any:
			for _, child := range v {
				walk(path+"[]", child)
			}
		case string, bool, float64, nil:
			// primitives are fine
		default:
			t.Errorf("201 response contained unexpected nested value at %s: %T", path, value)
		}
	}
	walk("virtual_key", vkView)
	return vkView
}

func callMemberCreateVirtualKey(t *testing.T, h *MemberVirtualKeyHandler, userID, body string) *fasthttp.RequestCtx {
	t.Helper()
	ctx := newTestRequestCtx(body)
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	h.createVirtualKey(ctx)
	return ctx
}

func decodeMemberVKResponse(t *testing.T, ctx *fasthttp.RequestCtx) memberVKResponse {
	t.Helper()
	var resp memberVKResponse
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp), "body: %s", string(ctx.Response.Body()))
	return resp
}

func TestMemberCreateVirtualKeyRejectsMissingSession(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	h := NewMemberVirtualKeyHandler(store, nil)

	ctx := callMemberCreateVirtualKey(t, h, "", `{}`)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
}

func TestMemberCreateVirtualKeyRejectsNoActiveTeam(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusRemoved)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())
	assert.Contains(t, string(ctx.Response.Body()), "not an active member of any team")
}

func TestMemberCreateVirtualKeyRequiresTeamIDWhenAmbiguous(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKTeam(t, store, "team-2", "Team Two")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedMemberVKMembership(t, store, "team-2", "user-1", tables.TeamMemberStatusActive)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	assert.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode())
	assert.Contains(t, string(ctx.Response.Body()), "multiple teams")
}

func TestMemberCreateVirtualKeyRejectsForeignTeam(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKTeam(t, store, "team-2", "Team Two")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{"team_id":"team-2"}`)
	assert.Equal(t, fasthttp.StatusForbidden, ctx.Response.StatusCode())
}

func TestMemberCreateVirtualKeyConflictsWithoutTeamPackage(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())
	assert.Contains(t, string(ctx.Response.Body()), "team has no shared provider configuration yet")
}

// TestMemberCreateVirtualKeyRejectsLegacyAllowAllKeysTemplate pins K3: a team
// backed only by a legacy allow_all_keys template derives a deny-all provider
// config (AllowAllKeys=false, empty Keys), so creation must fail with 409 and
// leave no member VK behind instead of issuing an unusable key.
func TestMemberCreateVirtualKeyRejectsLegacyAllowAllKeysTemplate(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedLegacyKeylessMemberVKTeamPackage(t, store, "team-1")

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	body := string(ctx.Response.Body())
	assert.Contains(t, body, "shared provider configuration")
	assert.Contains(t, body, "explicit provider keys")

	vks, total, err := store.ListVirtualKeysByUserID(context.Background(), "user-1", 100, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(0), total, "rejected creation must not persist a member VK")
	assert.Empty(t, vks)
}

// TestMemberCreateVirtualKeyKeepsOnlyUsableProviderConfigs pins K3's mixed
// case: provider configs without explicit keys are dropped, while usable ones
// still issue a working key.
func TestMemberCreateVirtualKeyKeepsOnlyUsableProviderConfigs(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedMemberVKTeamPackage(t, store, "team-1", []string{"*"})

	rdb, ok := store.(*configstore.RDBConfigStore)
	require.True(t, ok)
	require.NoError(t, rdb.DB().WithContext(context.Background()).Session(&gorm.Session{SkipHooks: true}).Create(&tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:      "vk-team-shared",
		Provider:          "anthropic",
		AllowedModels:     schemas.WhiteList{"*"},
		BlacklistedModels: schemas.BlackList{},
		AllowAllKeys:      true,
	}).Error)

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	resp := decodeMemberVKResponse(t, ctx)
	assertMemberVKSecretViewShape(t, ctx)

	stored, err := store.GetVirtualKey(context.Background(), resp.VirtualKey.ID)
	require.NoError(t, err)
	require.Len(t, stored.ProviderConfigs, 1, "keyless legacy provider must be filtered out")
	assert.Equal(t, "openai", stored.ProviderConfigs[0].Provider)
	require.Len(t, stored.ProviderConfigs[0].Keys, 1)
	assert.False(t, stored.ProviderConfigs[0].AllowAllKeys)
}

func TestMemberCreateVirtualKeyDerivesTeamPackage(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	key := seedMemberVKTeamPackage(t, store, "team-1", []string{"*"})

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	resp := decodeMemberVKResponse(t, ctx)
	assertMemberVKSecretViewShape(t, ctx)
	vk := resp.VirtualKey
	assert.NotEmpty(t, vk.ID)
	assert.NotEmpty(t, vk.Name)
	assert.NotEmpty(t, vk.Value, "member endpoint must return the plaintext value")
	assert.True(t, len(vk.Value) > 6 && vk.Value[:6] == "sk-bf-", "value must be a generated virtual key: %q", vk.Value)
	require.NotNil(t, vk.ScopeTeamID)
	assert.Equal(t, "team-1", *vk.ScopeTeamID)
	assert.Nil(t, vk.TeamID, "a member key must not be team-owned")
	assert.Equal(t, "Team One", vk.TeamName)
	require.NotNil(t, vk.IsActive)
	assert.True(t, *vk.IsActive)
	assert.NotEmpty(t, vk.UpdatedAt)

	// The derived key must be persisted as a real row too, not just echoed.
	stored, err := store.GetVirtualKey(context.Background(), vk.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.UserID)
	assert.Equal(t, "user-1", *stored.UserID)
	require.NotNil(t, stored.ScopeTeamID)
	assert.Equal(t, "team-1", *stored.ScopeTeamID)
	assert.Equal(t, vk.Value, stored.Value.GetValue(), "returned one-time value must match the persisted secret")
	require.Len(t, stored.ProviderConfigs, 1)
	pc := stored.ProviderConfigs[0]
	assert.Equal(t, "openai", pc.Provider)
	assert.Equal(t, schemas.WhiteList{"*"}, pc.AllowedModels)
	assert.False(t, pc.AllowAllKeys, "derived configs must never allow all keys")
	require.Len(t, pc.Keys, 1)
	assert.Equal(t, key.KeyID, pc.Keys[0].KeyID)
}

func TestMemberCreateVirtualKeyNarrowsByTeamModelPolicy(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedMemberVKTeamPackage(t, store, "team-1", []string{"*"})

	require.NoError(t, store.UpsertTeamModelPolicy(context.Background(), &tables.TableTeamModelPolicy{
		TeamID:        "team-1",
		Provider:      "openai",
		AllowedModels: []string{"gpt-4o"},
	}))

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	resp := decodeMemberVKResponse(t, ctx)
	assertMemberVKSecretViewShape(t, ctx)
	stored, err := store.GetVirtualKey(context.Background(), resp.VirtualKey.ID)
	require.NoError(t, err)
	require.Len(t, stored.ProviderConfigs, 1)
	assert.Equal(t, schemas.WhiteList{"gpt-4o"}, stored.ProviderConfigs[0].AllowedModels)
}

func TestMemberCreateVirtualKeyRetriesGeneratedNameCollisions(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedMemberVKTeamPackage(t, store, "team-1", []string{"*"})

	// Occupy the first two generated names so the third attempt is the winner.
	userID, teamID := "user-1", "team-1"
	for _, name := range []string{"user1-dup1", "user1-dup2"} {
		require.NoError(t, store.CreateVirtualKey(context.Background(), &tables.TableVirtualKey{
			ID:          "vk-collision-" + name,
			Name:        name,
			Value:       *schemas.NewSecretVar("bfvk-" + name),
			IsActive:    schemas.Ptr(true),
			UserID:      &userID,
			ScopeTeamID: &teamID,
		}))
	}

	suffixes := []string{"dup1", "dup2", "dup3"}
	calls := 0
	h := NewMemberVirtualKeyHandler(store, nil)
	h.nameSuffix = func() string {
		s := suffixes[calls]
		calls++
		return s
	}

	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{}`)
	require.Equal(t, fasthttp.StatusCreated, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	resp := decodeMemberVKResponse(t, ctx)
	assert.Equal(t, "user1-dup3", resp.VirtualKey.Name)
	assert.Equal(t, 3, calls)
}

func TestMemberCreateVirtualKeyRejectsDuplicateExplicitName(t *testing.T) {
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedMemberVKMembership(t, store, "team-1", "user-1", tables.TeamMemberStatusActive)
	seedMemberVKTeamPackage(t, store, "team-1", []string{"*"})

	userID, teamID := "user-1", "team-1"
	require.NoError(t, store.CreateVirtualKey(context.Background(), &tables.TableVirtualKey{
		ID:          "vk-taken",
		Name:        "my-laptop-key",
		Value:       *schemas.NewSecretVar("bfvk-taken"),
		IsActive:    schemas.Ptr(true),
		UserID:      &userID,
		ScopeTeamID: &teamID,
	}))

	h := NewMemberVirtualKeyHandler(store, nil)
	ctx := callMemberCreateVirtualKey(t, h, "user-1", `{"name":"my-laptop-key"}`)
	assert.Equal(t, fasthttp.StatusConflict, ctx.Response.StatusCode())
}

// memberVKReloadRecorder captures ReloadVirtualKey calls so tests can prove
// rotate/disable push the change into the in-memory governance snapshot.
type memberVKReloadRecorder struct {
	GovernanceManager
	reloaded  []string
	reloadErr error
}

func (m *memberVKReloadRecorder) ReloadVirtualKey(_ context.Context, id string) (*tables.TableVirtualKey, error) {
	m.reloaded = append(m.reloaded, id)
	if m.reloadErr != nil {
		return nil, m.reloadErr
	}
	return nil, nil
}

func seedOwnedMemberVK(t *testing.T, store configstore.ConfigStore, id, userID string, active bool) {
	t.Helper()
	teamID := "team-1"
	require.NoError(t, store.CreateVirtualKey(context.Background(), &tables.TableVirtualKey{
		ID:          id,
		Name:        "member-key-" + id,
		Value:       *schemas.NewSecretVar("sk-bf-old-" + id),
		UserID:      schemas.Ptr(userID),
		ScopeTeamID: &teamID,
		IsActive:    schemas.Ptr(active),
	}))
}

func callMemberVKAction(h *MemberVirtualKeyHandler, action func(*fasthttp.RequestCtx), userID, vkID string) *fasthttp.RequestCtx {
	ctx := newTestRequestCtx("")
	if userID != "" {
		ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, userID)
	}
	if vkID != "" {
		ctx.SetUserValue("vk_id", vkID)
	}
	action(ctx)
	return ctx
}

func TestMemberRotateVirtualKeySuccess(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)
	ctx := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-1")

	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	assert.Equal(t, []string{"vk-1"}, manager.reloaded)

	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	require.NotNil(t, stored)
	newValue := stored.Value.GetValue()
	assert.NotEqual(t, "sk-bf-old-vk-1", newValue)
	assert.True(t, strings.HasPrefix(newValue, "sk-bf-"), "rotated value must use generated prefix: %q", newValue)

	var resp struct {
		Message    string `json:"message"`
		VirtualKey struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Value    string `json:"value"`
			TeamName string `json:"team_name"`
		} `json:"virtual_key"`
	}
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp), "body: %s", string(ctx.Response.Body()))
	assert.Equal(t, "vk-1", resp.VirtualKey.ID)
	assert.Equal(t, "member-key-vk-1", resp.VirtualKey.Name)
	assert.Equal(t, newValue, resp.VirtualKey.Value, "response must return the new plaintext value once")
	assert.Equal(t, "Team One", resp.VirtualKey.TeamName)
}

func TestMemberRotateVirtualKeyFoldsMissingAndForeignTo404(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKUser(t, store, "user-2", "user2@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)

	foreign := callMemberVKAction(h, h.rotateVirtualKey, "user-2", "vk-1")
	assert.Equal(t, fasthttp.StatusNotFound, foreign.Response.StatusCode())

	missing := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-missing")
	assert.Equal(t, fasthttp.StatusNotFound, missing.Response.StatusCode())

	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	assert.Equal(t, "sk-bf-old-vk-1", stored.Value.GetValue(), "foreign attempt must not rotate the value")
	assert.Empty(t, manager.reloaded)
}

func TestMemberRotateVirtualKeyRejectsAdminOrAnonymousSession(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)

	// Routes sit behind MemberAuthMiddleware. An admin session carries
	// IsLocalAdminContextKey but never BifrostContextKeyMemberUserID, so the
	// handler rejects it exactly like an anonymous caller.
	ctx := newTestRequestCtx("")
	ctx.SetUserValue("vk_id", "vk-1")
	ctx.SetUserValue(schemas.IsLocalAdminContextKey, true)
	h.rotateVirtualKey(ctx)
	assert.Equal(t, fasthttp.StatusUnauthorized, ctx.Response.StatusCode())
	assert.Empty(t, manager.reloaded)
}

func TestMemberRotateVirtualKeyRejectsInactiveOrExpired(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-inactive", "user-1", false)
	seedOwnedMemberVK(t, store, "vk-expired", "user-1", true)
	expired, err := store.GetVirtualKey(context.Background(), "vk-expired")
	require.NoError(t, err)
	past := time.Now().UTC().Add(-time.Hour)
	expired.ExpiresAt = &past
	require.NoError(t, store.UpdateVirtualKey(context.Background(), expired))

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)

	inactive := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-inactive")
	assert.Equal(t, fasthttp.StatusConflict, inactive.Response.StatusCode())

	expiredCtx := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-expired")
	assert.Equal(t, fasthttp.StatusConflict, expiredCtx.Response.StatusCode())
	assert.Empty(t, manager.reloaded)
}

func TestMemberRotateVirtualKeyReloadFailureIsNonFatalAndStillReturnsValue(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{reloadErr: errors.New("reload failed")}
	h := NewMemberVirtualKeyHandler(store, manager)
	ctx := callMemberVKAction(h, h.rotateVirtualKey, "user-1", "vk-1")

	// The secret is returned once; failing after the DB commit would strand it.
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	assert.Equal(t, []string{"vk-1"}, manager.reloaded)

	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	var resp memberVKResponse
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &resp))
	assert.Equal(t, stored.Value.GetValue(), resp.VirtualKey.Value)
}

func TestMemberDisableVirtualKeySuccessAndIdempotent(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)
	ctx := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-1")
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	assert.Equal(t, []string{"vk-1"}, manager.reloaded)

	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	assert.False(t, stored.IsActiveValue())

	var raw map[string]any
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &raw))
	vkView, ok := raw["virtual_key"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, vkView["is_active"])
	_, hasValue := vkView["value"]
	assert.False(t, hasValue, "disable response must not expose the secret value")

	// Second call is idempotent: still 200 with current state, no extra reload.
	again := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-1")
	assert.Equal(t, fasthttp.StatusOK, again.Response.StatusCode())
	assert.Equal(t, []string{"vk-1"}, manager.reloaded)
	assert.Contains(t, string(again.Response.Body()), "already disabled")
}

func TestMemberDisableVirtualKeyFoldsMissingAndForeignTo404(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKUser(t, store, "user-2", "user2@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{}
	h := NewMemberVirtualKeyHandler(store, manager)

	foreign := callMemberVKAction(h, h.disableVirtualKey, "user-2", "vk-1")
	assert.Equal(t, fasthttp.StatusNotFound, foreign.Response.StatusCode())
	missing := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-missing")
	assert.Equal(t, fasthttp.StatusNotFound, missing.Response.StatusCode())

	// Admin/anonymous session: no member user id.
	admin := newTestRequestCtx("")
	admin.SetUserValue("vk_id", "vk-1")
	admin.SetUserValue(schemas.IsLocalAdminContextKey, true)
	h.disableVirtualKey(admin)
	assert.Equal(t, fasthttp.StatusUnauthorized, admin.Response.StatusCode())

	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	assert.True(t, stored.IsActiveValue(), "foreign/unauthorized attempts must not disable the key")
	assert.Empty(t, manager.reloaded)
}

func TestMemberDisableVirtualKeyReloadFailureIsNonFatal(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedMemberVKUser(t, store, "user-1", "user1@example.com")
	seedMemberVKTeam(t, store, "team-1", "Team One")
	seedOwnedMemberVK(t, store, "vk-1", "user-1", true)

	manager := &memberVKReloadRecorder{reloadErr: errors.New("reload failed")}
	h := NewMemberVirtualKeyHandler(store, manager)
	ctx := callMemberVKAction(h, h.disableVirtualKey, "user-1", "vk-1")
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	assert.Equal(t, []string{"vk-1"}, manager.reloaded)
	stored, err := store.GetVirtualKey(context.Background(), "vk-1")
	require.NoError(t, err)
	assert.False(t, stored.IsActiveValue())
}

// TestDeriveMemberProviderConfigsMergesTeamTemplates locks the merge rule for
// multiple team-owned VKs: keys and allowlists union per provider, blacklists
// union, and the team policy narrows the result.
func TestDeriveMemberProviderConfigsMergesTeamTemplates(t *testing.T) {
	mkVK := func(id string, configs ...tables.TableVirtualKeyProviderConfig) tables.TableVirtualKey {
		return tables.TableVirtualKey{ID: id, ProviderConfigs: configs}
	}
	vks := []tables.TableVirtualKey{
		mkVK("vk-a", tables.TableVirtualKeyProviderConfig{
			Provider:          "openai",
			AllowedModels:     schemas.WhiteList{"gpt-4o", "gpt-4o-mini"},
			BlacklistedModels: schemas.BlackList{"o1"},
			Keys:              []tables.TableKey{{ID: 1, KeyID: "k1"}},
		}),
		mkVK("vk-b", tables.TableVirtualKeyProviderConfig{
			Provider:          "openai",
			AllowedModels:     schemas.WhiteList{"gpt-4o-mini", "gpt-4.1"},
			BlacklistedModels: schemas.BlackList{"o3"},
			Keys:              []tables.TableKey{{ID: 1, KeyID: "k1"}, {ID: 2, KeyID: "k2"}},
		}),
	}
	policies := []tables.TableTeamModelPolicy{{
		TeamID:        "team-1",
		Provider:      "openai",
		AllowedModels: []string{"gpt-4o-mini", "gpt-4.1", "gpt-3.5"},
	}}

	out := deriveMemberProviderConfigs(vks, policies)
	require.Len(t, out, 1)
	assert.Equal(t, "openai", out[0].Provider)
	assert.Equal(t, schemas.WhiteList{"gpt-4.1", "gpt-4o-mini"}, out[0].AllowedModels)
	assert.Equal(t, schemas.BlackList{"o1", "o3"}, out[0].BlacklistedModels)
	assert.False(t, out[0].AllowAllKeys)
	require.Len(t, out[0].Keys, 2)
}

// TestDeriveMemberProviderConfigsPolicyOnlyBlacklist covers a team policy that
// restricts via blacklist without an allowlist: the derived allowlist is kept and
// the policy blacklist is added.
func TestDeriveMemberProviderConfigsPolicyOnlyBlacklist(t *testing.T) {
	vks := []tables.TableVirtualKey{{
		ID: "vk-a",
		ProviderConfigs: []tables.TableVirtualKeyProviderConfig{{
			Provider:      "openai",
			AllowedModels: schemas.WhiteList{"*"},
		}},
	}}
	policies := []tables.TableTeamModelPolicy{{
		TeamID:            "team-1",
		Provider:          "openai",
		BlacklistedModels: []string{"o1"},
	}}

	out := deriveMemberProviderConfigs(vks, policies)
	require.Len(t, out, 1)
	assert.Equal(t, schemas.WhiteList{"*"}, out[0].AllowedModels)
	assert.Equal(t, schemas.BlackList{"o1"}, out[0].BlacklistedModels)
}
