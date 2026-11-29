package configstore

import (
	"context"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestGetVirtualKeyPreloadsScopeTeam pins the read path added in P3b: a
// member-owned VK (UserID + ScopeTeamID) has no Team relation (that FK is
// TeamID), so the governing team must be reachable through ScopeTeam.
func TestGetVirtualKeyPreloadsScopeTeam(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	require.NoError(t, store.CreateTeam(ctx, &tables.TableTeam{ID: "team-scope", Name: "Scope Team"}))
	userID, scopeTeamID := "member-1", "team-scope"
	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID:          "vk-member",
		Name:        "Member Key",
		Value:       *schemas.NewSecretVar("vk-member-val"),
		IsActive:    schemas.Ptr(true),
		UserID:      &userID,
		ScopeTeamID: &scopeTeamID,
	}))

	vk, err := store.GetVirtualKey(ctx, "vk-member")
	require.NoError(t, err)
	require.NotNil(t, vk)
	assert.Nil(t, vk.Team, "Team is keyed on team_id; a member VK must not hydrate it")
	require.NotNil(t, vk.ScopeTeam, "scope_team must be preloaded for member-owned VKs")
	assert.Equal(t, "team-scope", vk.ScopeTeam.ID)
	assert.Equal(t, "Scope Team", vk.ScopeTeam.Name)
}

// TestGetVirtualKeysPaginatedScopeTeamFilter covers the new scope_team_id query
// parameter. Unlike user/team/customer ownership, scope_team_id is ANDed, so it
// can be combined with an ownership filter.
func TestGetVirtualKeysPaginatedScopeTeamFilter(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	require.NoError(t, store.CreateTeam(ctx, &tables.TableTeam{ID: "team-a", Name: "Team A"}))
	require.NoError(t, store.CreateTeam(ctx, &tables.TableTeam{ID: "team-b", Name: "Team B"}))
	aID, bID := "team-a", "team-b"
	user1, user2 := "member-1", "member-2"
	seed := []*tables.TableVirtualKey{
		{ID: "vk-a1", Name: "A1", Value: *schemas.NewSecretVar("vk-a1-val"), IsActive: schemas.Ptr(true), UserID: &user1, ScopeTeamID: &aID},
		{ID: "vk-a2", Name: "A2", Value: *schemas.NewSecretVar("vk-a2-val"), IsActive: schemas.Ptr(true), UserID: &user2, ScopeTeamID: &aID},
		{ID: "vk-b1", Name: "B1", Value: *schemas.NewSecretVar("vk-b1-val"), IsActive: schemas.Ptr(true), UserID: &user1, ScopeTeamID: &bID},
		{ID: "vk-global", Name: "Global", Value: *schemas.NewSecretVar("vk-global-val"), IsActive: schemas.Ptr(true)},
	}
	for _, vk := range seed {
		require.NoError(t, store.CreateVirtualKey(ctx, vk))
	}

	vks, total, err := store.GetVirtualKeysPaginated(ctx, VirtualKeyQueryParams{ScopeTeamID: "team-a", Limit: 100})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	got := make([]string, 0, len(vks))
	for _, vk := range vks {
		got = append(got, vk.ID)
	}
	assert.ElementsMatch(t, []string{"vk-a1", "vk-a2"}, got)

	vks, _, err = store.GetVirtualKeysPaginated(ctx, VirtualKeyQueryParams{ScopeTeamID: "team-a", UserID: "member-1", Limit: 100})
	require.NoError(t, err)
	require.Len(t, vks, 1)
	assert.Equal(t, "vk-a1", vks[0].ID)
}

// TestUpdateVirtualKeyPersistsOwnershipColumns guards the widened column list:
// both user_id and scope_team_id must survive an update.
func TestUpdateVirtualKeyPersistsOwnershipColumns(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID: "vk-1", Name: "VK 1", Value: *schemas.NewSecretVar("vk-1-val"), IsActive: schemas.Ptr(true),
	}))

	vk, err := store.GetVirtualKey(ctx, "vk-1")
	require.NoError(t, err)
	userID, teamID := "member-9", "team-9"
	vk.UserID = &userID
	vk.ScopeTeamID = &teamID
	require.NoError(t, store.UpdateVirtualKey(ctx, vk))

	reloaded, err := store.GetVirtualKey(ctx, "vk-1")
	require.NoError(t, err)
	require.NotNil(t, reloaded.UserID)
	require.NotNil(t, reloaded.ScopeTeamID)
	assert.Equal(t, "member-9", *reloaded.UserID)
	assert.Equal(t, "team-9", *reloaded.ScopeTeamID)
}

// TestVirtualKeyProviderConfigBeforeSaveRejectsAllowAllKeysForTeamVK exercises
// the store-level fallback: provider configs are saved on their own by the
// handlers, so the parent VK's team relation is checked through the tx.
func TestVirtualKeyProviderConfigBeforeSaveRejectsAllowAllKeysForTeamVK(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	teamID := "team-1"
	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID: "vk-team", Name: "Team VK", Value: *schemas.NewSecretVar("vk-team-val"), IsActive: schemas.Ptr(true), TeamID: &teamID,
	}))

	err := store.CreateVirtualKeyProviderConfig(ctx, &tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:  "vk-team",
		Provider:      "openai",
		AllowedModels: schemas.WhiteList{"*"},
		AllowAllKeys:  true,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot allow all provider keys")
}

// TestVirtualKeyProviderConfigBeforeSaveAllowsAllowAllKeysWithoutTeam keeps the
// pre-existing behaviour for global/untyped keys.
func TestVirtualKeyProviderConfigBeforeSaveAllowsAllowAllKeysWithoutTeam(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID: "vk-global", Name: "Global VK", Value: *schemas.NewSecretVar("vk-global-val"), IsActive: schemas.Ptr(true),
	}))
	require.NoError(t, store.CreateVirtualKeyProviderConfig(ctx, &tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:  "vk-global",
		Provider:      "openai",
		AllowedModels: schemas.WhiteList{"*"},
		AllowAllKeys:  true,
	}))
}

// TestLegacyTeamOwnedAllowAllKeysRowStillLoads is the compatibility proof for
// decision 7: the rejection lives in the write hooks only, so a pre-existing row
// written before the rule was introduced still loads. Rows are inserted with
// SkipHooks to simulate data that predates the validation.
func TestLegacyTeamOwnedAllowAllKeysRowStillLoads(t *testing.T) {
	store := setupRDBTestStore(t)
	ctx := context.Background()

	teamID := "legacy-team"
	legacyVK := &tables.TableVirtualKey{
		ID: "vk-legacy", Name: "Legacy Team VK", Value: *schemas.NewSecretVar("vk-legacy-val"), IsActive: schemas.Ptr(true), TeamID: &teamID,
	}
	legacyPC := &tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:  "vk-legacy",
		Provider:      "openai",
		AllowedModels: schemas.WhiteList{"*"},
		AllowAllKeys:  true,
	}
	require.NoError(t, store.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).Create(legacyVK).Error)
	require.NoError(t, store.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).Create(legacyPC).Error)

	loaded, err := store.GetVirtualKey(ctx, "vk-legacy")
	require.NoError(t, err, "reading a legacy allow_all_keys team VK must not run the write hook")
	require.NotNil(t, loaded)
	require.Len(t, loaded.ProviderConfigs, 1)
	assert.True(t, loaded.ProviderConfigs[0].AllowAllKeys)
}
