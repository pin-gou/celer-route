package tables

import (
	"errors"
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTableVirtualKeyBeforeSaveRejectsAllOwnershipDimensionsSet documents
// the legacy "untyped VK" behavior: a row with no ownership dimension set
// is still permitted at the DB layer so that pre-Phase-1 fixtures continue
// to load. Handler-layer enforcement (the API endpoint) is where the
// "exactly one" rule will live — see plan §1.
//
// This test is the regression guard for that backward-compatibility: if a
// future refactor tightens the hook to require at least one dimension,
// this test must fail loudly.
func TestTableVirtualKeyBeforeSaveAllowsNoOwnershipForLegacyCompat(t *testing.T) {
	vk := &TableVirtualKey{
		ID:    "vk-1",
		Name:  "vk-1-name",
		Value: *schemas.NewSecretVar("bfvk-test"),
	}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveRejectsMultipleOwnershipDimensionsSet ensures
// the ternary mutual exclusion kicks in when more than one of UserID /
// TeamID / CustomerID is populated.
func TestTableVirtualKeyBeforeSaveRejectsMultipleOwnershipDimensionsSet(t *testing.T) {
	t.Run("user+team", func(t *testing.T) {
		vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: ptr("u"), TeamID: ptr("t")}
		err := vk.BeforeSave(nil)
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "user and team"))
	})
	t.Run("user+customer", func(t *testing.T) {
		vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: ptr("u"), CustomerID: ptr("c")}
		err := vk.BeforeSave(nil)
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "user and customer"))
	})
	t.Run("team+customer", func(t *testing.T) {
		vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), TeamID: ptr("t"), CustomerID: ptr("c")}
		err := vk.BeforeSave(nil)
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "team and customer"))
	})
	t.Run("all-three", func(t *testing.T) {
		vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: ptr("u"), TeamID: ptr("t"), CustomerID: ptr("c")}
		err := vk.BeforeSave(nil)
		// First failing pair in the check wins; we just need any error.
		require.Error(t, err)
	})
}

// TestTableVirtualKeyBeforeSaveAcceptsExactlyOneOwnershipDimension ensures
// each of the three valid configurations passes the new check. This is the
// happy-path: the gateway now allows a member-personal VK (UserID), a
// team-shared VK (TeamID), and a customer VK (CustomerID) on equal footing.
func TestTableVirtualKeyBeforeSaveAcceptsExactlyOneOwnershipDimension(t *testing.T) {
	cases := []struct {
		name   string
		userID *string
		teamID *string
		custID *string
	}{
		{"only user", ptr("u-1"), nil, nil},
		{"only team", nil, ptr("t-1"), nil},
		{"only customer", nil, nil, ptr("c-1")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: c.userID, TeamID: c.teamID, CustomerID: c.custID}
			require.NoError(t, vk.BeforeSave(nil))
		})
	}
}

// TestTableVirtualKeyBeforeSaveLegacyTeamOnlyStillWorks is the regression
// guard: pre-Phase-1 data only ever had TeamID set, so a previously-valid
// VK must continue to pass BeforeSave. (We disable encryption by leaving
// the value plain so we don't need an Init() call.)
func TestTableVirtualKeyBeforeSaveLegacyTeamOnlyStillWorks(t *testing.T) {
	vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), TeamID: ptr("legacy-team")}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveLegacyCustomerOnlyStillWorks is the
// counterpart for customer-scoped VKs.
func TestTableVirtualKeyBeforeSaveLegacyCustomerOnlyStillWorks(t *testing.T) {
	vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), CustomerID: ptr("legacy-customer")}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveUserOnlyIsTheNewPath covers the Phase 1
// member-personal VK path: UserID set alone, no other dimensions.
func TestTableVirtualKeyBeforeSaveUserOnlyIsTheNewPath(t *testing.T) {
	vk := &TableVirtualKey{ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: ptr("member-1")}
	require.NoError(t, vk.BeforeSave(nil))
}

// errors.New is already imported via the strings package; using a tiny
// helper here keeps the case table above compact.
func ptr(s string) *string { return &s }

// Sanity check: ensure errors.Is is the contract we rely on.
var _ = errors.Is

// TestTableVirtualKeyBeforeSaveAllowsUserWithScopeTeam covers the scope_team_id
// capability: a member-owned key (UserID) may declare the team whose governance
// it inherits. ScopeTeamID is a governance relation, not an extra owner, so the
// ternary mutual exclusion does not apply to it.
func TestTableVirtualKeyBeforeSaveAllowsUserWithScopeTeam(t *testing.T) {
	vk := &TableVirtualKey{
		ID:          "vk",
		Name:        "vk",
		Value:       *schemas.NewSecretVar("v"),
		UserID:      ptr("member-1"),
		ScopeTeamID: ptr("team-1"),
	}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveTeamWithMatchingScopeTeam allows a team-owned key
// to spell out the same team as its scope — redundant, but not contradictory.
func TestTableVirtualKeyBeforeSaveTeamWithMatchingScopeTeam(t *testing.T) {
	vk := &TableVirtualKey{
		ID:          "vk",
		Name:        "vk",
		Value:       *schemas.NewSecretVar("v"),
		TeamID:      ptr("team-1"),
		ScopeTeamID: ptr("team-1"),
	}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveRejectsConflictingScopeTeam pins the guard against
// a row that claims to be owned by one team but governed by another.
func TestTableVirtualKeyBeforeSaveRejectsConflictingScopeTeam(t *testing.T) {
	vk := &TableVirtualKey{
		ID:          "vk",
		Name:        "vk",
		Value:       *schemas.NewSecretVar("v"),
		TeamID:      ptr("team-owner"),
		ScopeTeamID: ptr("team-scope"),
	}
	err := vk.BeforeSave(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "team-owner")
	assert.Contains(t, err.Error(), "team-scope")
}

// TestTableVirtualKeyBeforeSaveUserAndTeamStillRejected guards owner uniqueness:
// adding ScopeTeamID must not weaken the existing ternary exclusion.
func TestTableVirtualKeyBeforeSaveUserAndTeamStillRejected(t *testing.T) {
	vk := &TableVirtualKey{
		ID:          "vk",
		Name:        "vk",
		Value:       *schemas.NewSecretVar("v"),
		UserID:      ptr("member-1"),
		TeamID:      ptr("team-1"),
		ScopeTeamID: ptr("team-1"),
	}
	err := vk.BeforeSave(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "user and team")
}

// TestTableVirtualKeyEffectiveTeamID pins the owner-before-scope precedence that
// keeps every pre-scope_team_id row (TeamID only) behaving exactly as before.
func TestTableVirtualKeyEffectiveTeamID(t *testing.T) {
	t.Run("owned team only", func(t *testing.T) {
		vk := &TableVirtualKey{TeamID: ptr("team-owner")}
		require.NotNil(t, vk.EffectiveTeamID())
		assert.Equal(t, "team-owner", *vk.EffectiveTeamID())
	})

	t.Run("scope team only", func(t *testing.T) {
		vk := &TableVirtualKey{UserID: ptr("member-1"), ScopeTeamID: ptr("team-scope")}
		require.NotNil(t, vk.EffectiveTeamID())
		assert.Equal(t, "team-scope", *vk.EffectiveTeamID())
	})

	t.Run("owned team wins over a matching scope team", func(t *testing.T) {
		vk := &TableVirtualKey{TeamID: ptr("team-1"), ScopeTeamID: ptr("team-1")}
		require.NotNil(t, vk.EffectiveTeamID())
		assert.Equal(t, "team-1", *vk.EffectiveTeamID())
	})

	t.Run("loaded relation stands in for a nil TeamID", func(t *testing.T) {
		vk := &TableVirtualKey{Team: &TableTeam{ID: "team-joined"}}
		require.NotNil(t, vk.EffectiveTeamID())
		assert.Equal(t, "team-joined", *vk.EffectiveTeamID())
	})

	t.Run("neither set", func(t *testing.T) {
		vk := &TableVirtualKey{}
		assert.Nil(t, vk.EffectiveTeamID())
	})

	t.Run("empty strings are treated as unset", func(t *testing.T) {
		vk := &TableVirtualKey{TeamID: ptr(""), ScopeTeamID: ptr("")}
		assert.Nil(t, vk.EffectiveTeamID())
	})

	t.Run("nil receiver", func(t *testing.T) {
		var vk *TableVirtualKey
		assert.Nil(t, vk.EffectiveTeamID())
	})
}

// TestTableVirtualKeyBeforeSaveRejectsAllowAllKeysForTeamKeys pins decision 7 at
// the table layer: a virtual key that belongs to a team (owned TeamID or
// governance ScopeTeamID) may not allow all provider keys, because that would
// fall back to the global key pool. Both the nested-association shape and the
// member-owned scope shape are covered.
func TestTableVirtualKeyBeforeSaveRejectsAllowAllKeysForTeamKeys(t *testing.T) {
	cases := []struct {
		name string
		vk   *TableVirtualKey
	}{
		{
			name: "team-owned key",
			vk: &TableVirtualKey{
				ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), TeamID: ptr("team-1"),
				ProviderConfigs: []TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: []string{"*"}, AllowAllKeys: true}},
			},
		},
		{
			name: "member key scoped to a team",
			vk: &TableVirtualKey{
				ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), UserID: ptr("member-1"), ScopeTeamID: ptr("team-1"),
				ProviderConfigs: []TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: []string{"*"}, AllowAllKeys: true}},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.vk.BeforeSave(nil)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "cannot allow all provider keys")
		})
	}
}

// TestTableVirtualKeyBeforeSaveAllowsAllowAllKeysWithoutTeam keeps the existing
// behaviour for keys with no team relation: allow_all_keys remains valid there.
func TestTableVirtualKeyBeforeSaveAllowsAllowAllKeysWithoutTeam(t *testing.T) {
	vk := &TableVirtualKey{
		ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"),
		ProviderConfigs: []TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: []string{"*"}, AllowAllKeys: true}},
	}
	require.NoError(t, vk.BeforeSave(nil))
}

// TestTableVirtualKeyBeforeSaveAllowsExplicitKeysOnTeamKeys confirms the rejection
// is specific to allow_all_keys: an explicit key list on a team key is valid.
func TestTableVirtualKeyBeforeSaveAllowsExplicitKeysOnTeamKeys(t *testing.T) {
	vk := &TableVirtualKey{
		ID: "vk", Name: "vk", Value: *schemas.NewSecretVar("v"), TeamID: ptr("team-1"),
		ProviderConfigs: []TableVirtualKeyProviderConfig{{Provider: "openai", AllowedModels: []string{"*"}, AllowAllKeys: false}},
	}
	require.NoError(t, vk.BeforeSave(nil))
}
