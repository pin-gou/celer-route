package handlers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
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

type memberVKResponse struct {
	Message    string `json:"message"`
	VirtualKey struct {
		ID              string  `json:"id"`
		Name            string  `json:"name"`
		Value           string  `json:"value"`
		UserID          *string `json:"user_id"`
		TeamID          *string `json:"team_id"`
		ScopeTeamID     *string `json:"scope_team_id"`
		ExpiresAt       *string `json:"expires_at"`
		ProviderConfigs []struct {
			Provider          string   `json:"provider"`
			AllowedModels     []string `json:"allowed_models"`
			BlacklistedModels []string `json:"blacklisted_models"`
			AllowAllKeys      bool     `json:"allow_all_keys"`
			Keys              []struct {
				ID    uint   `json:"id"`
				KeyID string `json:"key_id"`
			} `json:"keys"`
		} `json:"provider_configs"`
	} `json:"virtual_key"`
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
	vk := resp.VirtualKey
	assert.NotEmpty(t, vk.ID)
	assert.NotEmpty(t, vk.Name)
	assert.NotEmpty(t, vk.Value, "member endpoint must return the plaintext value")
	assert.True(t, len(vk.Value) > 6 && vk.Value[:6] == "sk-bf-", "value must be a generated virtual key: %q", vk.Value)
	require.NotNil(t, vk.UserID)
	assert.Equal(t, "user-1", *vk.UserID)
	require.NotNil(t, vk.ScopeTeamID)
	assert.Equal(t, "team-1", *vk.ScopeTeamID)
	assert.Nil(t, vk.TeamID, "a member key must not be team-owned")

	require.Len(t, vk.ProviderConfigs, 1)
	pc := vk.ProviderConfigs[0]
	assert.Equal(t, "openai", pc.Provider)
	assert.Equal(t, []string{"*"}, pc.AllowedModels)
	assert.False(t, pc.AllowAllKeys, "derived configs must never allow all keys")
	require.Len(t, pc.Keys, 1)
	assert.Equal(t, key.KeyID, pc.Keys[0].KeyID)

	// The derived key must be persisted as a real row too, not just echoed.
	stored, err := store.GetVirtualKey(context.Background(), vk.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.UserID)
	assert.Equal(t, "user-1", *stored.UserID)
	require.NotNil(t, stored.ScopeTeamID)
	assert.Equal(t, "team-1", *stored.ScopeTeamID)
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
	require.Len(t, resp.VirtualKey.ProviderConfigs, 1)
	assert.Equal(t, []string{"gpt-4o"}, resp.VirtualKey.ProviderConfigs[0].AllowedModels)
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
