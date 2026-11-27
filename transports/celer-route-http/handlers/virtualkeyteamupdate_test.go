package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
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

// warningRecorder captures the warnings emitted by the update path so the
// legacy allow_all_keys notice can be asserted without a real log sink.
type warningRecorder struct {
	mockLogger
	mu       sync.Mutex
	warnings []string
}

func (r *warningRecorder) Warn(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, fmt.Sprintf(format, args...))
}

func (r *warningRecorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.warnings...)
}

// seedLegacyTeamVK creates a team-owned VK whose provider config still has
// allow_all_keys=true, i.e. exactly the shape written before the P3b rule. The
// provider config row is inserted with SkipHooks because the live hook now
// rejects that shape — this simulates pre-existing data.
func seedLegacyTeamVK(t *testing.T, store configstore.ConfigStore, vkID, teamID string) (*tables.TableVirtualKey, *tables.TableVirtualKeyProviderConfig) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, store.CreateTeam(ctx, &tables.TableTeam{ID: teamID, Name: "Team " + teamID}))

	vk := &tables.TableVirtualKey{
		ID:       vkID,
		Name:     vkID,
		Value:    *schemas.NewSecretVar("bfvk-" + vkID),
		IsActive: schemas.Ptr(true),
		TeamID:   &teamID,
	}
	require.NoError(t, store.CreateVirtualKey(ctx, vk))

	rdb, ok := store.(*configstore.RDBConfigStore)
	require.True(t, ok)
	pc := &tables.TableVirtualKeyProviderConfig{
		VirtualKeyID:  vkID,
		Provider:      "openai",
		AllowedModels: schemas.WhiteList{"*"},
		AllowAllKeys:  true,
	}
	require.NoError(t, rdb.DB().WithContext(ctx).Session(&gorm.Session{SkipHooks: true}).Create(pc).Error)
	return vk, pc
}

// seedUpdateProvider creates the provider row (and optionally one key) that
// updateVirtualKey expects to find when provider_configs are submitted.
func seedUpdateProvider(t *testing.T, store configstore.ConfigStore, withKey bool) *tables.TableKey {
	t.Helper()
	rdb, ok := store.(*configstore.RDBConfigStore)
	require.True(t, ok)
	db := rdb.DB()
	ctx := context.Background()

	provider := &tables.TableProvider{Name: "openai"}
	require.NoError(t, db.WithContext(ctx).Create(provider).Error)
	if !withKey {
		return nil
	}
	key := &tables.TableKey{
		Name:       "update-openai-key",
		ProviderID: provider.ID,
		Provider:   "openai",
		KeyID:      "update-key-1",
		Value:      *schemas.NewSecretVar("sk-update-secret"),
	}
	require.NoError(t, db.WithContext(ctx).Create(key).Error)
	return key
}

func callUpdateVirtualKey(t *testing.T, store configstore.ConfigStore, vkID, body string) *fasthttp.RequestCtx {
	t.Helper()
	h := &GovernanceHandler{configStore: store, governanceManager: pricingOverrideTestGovernanceManager{}}
	ctx := newTestRequestCtx(body)
	ctx.SetUserValue("vk_id", vkID)
	h.updateVirtualKey(ctx)
	return ctx
}

// TestUpdateTeamVKAllowsRoutineUpdateWithLegacyAllowAllKeys is scenario A:
// renaming a legacy team VK (allow_all_keys=true provider config) must succeed
// and must leave the provider config untouched.
//
// This is also the cascade proof requested by the review: UpdateVirtualKey
// receives a vk with ProviderConfigs preloaded. If GORM cascaded a Save into
// those associations, TableVirtualKeyProviderConfig.BeforeSave would reject the
// legacy true and the handler would return 500.
func TestUpdateTeamVKAllowsRoutineUpdateWithLegacyAllowAllKeys(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	_, pc := seedLegacyTeamVK(t, store, "vk-team-legacy", "team-1")

	recorder := &warningRecorder{}
	SetLogger(recorder)
	t.Cleanup(func() { SetLogger(&mockLogger{}) })

	ctx := callUpdateVirtualKey(t, store, "vk-team-legacy", `{"name":"renamed-team-key"}`)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	reloaded, err := store.GetVirtualKey(context.Background(), "vk-team-legacy")
	require.NoError(t, err)
	assert.Equal(t, "renamed-team-key", reloaded.Name, "name must be updated")
	require.Len(t, reloaded.ProviderConfigs, 1, "provider configs must not be cascaded or duplicated")
	got := reloaded.ProviderConfigs[0]
	assert.Equal(t, pc.ID, got.ID, "the existing provider config row must be untouched")
	assert.True(t, got.AllowAllKeys, "legacy value must not be rejected or rewritten by an unrelated update")

	warnings := recorder.all()
	require.NotEmpty(t, warnings, "a legacy allow_all_keys row must be surfaced as a warning")
	joined := strings.Join(warnings, "\n")
	assert.Contains(t, joined, "vk-team-legacy")
	assert.Contains(t, joined, "openai")
	assert.Contains(t, joined, "allow_all_keys")
}

// TestUpdateTeamVKAllowsExpiryUpdateWithLegacyAllowAllKeys is scenario B:
// changing expires_at must not be blocked by legacy allow_all_keys data.
func TestUpdateTeamVKAllowsExpiryUpdateWithLegacyAllowAllKeys(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedLegacyTeamVK(t, store, "vk-team-legacy", "team-1")

	expiresAt := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
	body := fmt.Sprintf(`{"expires_at":%q}`, expiresAt.Format(time.RFC3339))
	ctx := callUpdateVirtualKey(t, store, "vk-team-legacy", body)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	reloaded, err := store.GetVirtualKey(context.Background(), "vk-team-legacy")
	require.NoError(t, err)
	require.NotNil(t, reloaded.ExpiresAt, "expiry must be persisted")
	assert.True(t, reloaded.ExpiresAt.UTC().Equal(expiresAt), "expiry = %v, want %v", reloaded.ExpiresAt, expiresAt)
}

// TestUpdateTeamVKRejectsSubmittedAllowAllKeys is scenario C: the request that
// would (re)introduce allow_all_keys on a team VK is still rejected.
func TestUpdateTeamVKRejectsSubmittedAllowAllKeys(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	_, pc := seedLegacyTeamVK(t, store, "vk-team-legacy", "team-1")
	seedUpdateProvider(t, store, false)

	body := fmt.Sprintf(`{"provider_configs":[{"id":%d,"provider":"openai","allowed_models":["*"],"key_ids":["*"]}]}`, pc.ID)
	ctx := callUpdateVirtualKey(t, store, "vk-team-legacy", body)
	require.Equal(t, fasthttp.StatusBadRequest, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))
	assert.Contains(t, string(ctx.Response.Body()), "cannot allow all keys")

	// The rejected write must roll back cleanly.
	reloaded, err := store.GetVirtualKey(context.Background(), "vk-team-legacy")
	require.NoError(t, err)
	require.Len(t, reloaded.ProviderConfigs, 1)
	assert.True(t, reloaded.ProviderConfigs[0].AllowAllKeys)
}

// TestUpdateTeamVKExplicitKeysRepairsLegacyRow is scenario D: submitting the
// complete desired set with explicit keys is allowed and simultaneously closes
// the legacy hole.
func TestUpdateTeamVKExplicitKeysRepairsLegacyRow(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	_, pc := seedLegacyTeamVK(t, store, "vk-team-legacy", "team-1")
	key := seedUpdateProvider(t, store, true)

	body := fmt.Sprintf(`{"provider_configs":[{"id":%d,"provider":"openai","allowed_models":["*"],"key_ids":[%q]}]}`, pc.ID, key.KeyID)
	ctx := callUpdateVirtualKey(t, store, "vk-team-legacy", body)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), "body: %s", string(ctx.Response.Body()))

	reloaded, err := store.GetVirtualKey(context.Background(), "vk-team-legacy")
	require.NoError(t, err)
	require.Len(t, reloaded.ProviderConfigs, 1)
	got := reloaded.ProviderConfigs[0]
	assert.False(t, got.AllowAllKeys, "the explicit list must replace the legacy allow_all_keys flag")
	require.Len(t, got.Keys, 1)
	assert.Equal(t, key.KeyID, got.Keys[0].KeyID)
}

// TestUpdateNonTeamVKAllowsAllKeys is scenario E: outside a team, key_ids=["*"]
// keeps its existing meaning and remains allowed.
func TestUpdateNonTeamVKAllowsAllKeys(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	ctx := context.Background()
	require.NoError(t, store.CreateVirtualKey(ctx, &tables.TableVirtualKey{
		ID:       "vk-global",
		Name:     "Global VK",
		Value:    *schemas.NewSecretVar("bfvk-global"),
		IsActive: schemas.Ptr(true),
	}))
	seedUpdateProvider(t, store, false)

	body := `{"provider_configs":[{"provider":"openai","allowed_models":["*"],"key_ids":["*"]}]}`
	httpCtx := callUpdateVirtualKey(t, store, "vk-global", body)
	require.Equal(t, fasthttp.StatusOK, httpCtx.Response.StatusCode(), "body: %s", string(httpCtx.Response.Body()))

	reloaded, err := store.GetVirtualKey(ctx, "vk-global")
	require.NoError(t, err)
	require.Len(t, reloaded.ProviderConfigs, 1)
	assert.True(t, reloaded.ProviderConfigs[0].AllowAllKeys, "non-team keys keep the allow-all behaviour")
}

// TestUpdateTeamVKResponseOnlyCheck guard: the update response body is valid JSON
// for a routine rename, so a member/admin UI can render it.
func TestUpdateTeamVKResponseOnlyCheck(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newMemberVirtualKeyTestStore(t)
	seedLegacyTeamVK(t, store, "vk-team-legacy", "team-1")

	ctx := callUpdateVirtualKey(t, store, "vk-team-legacy", `{"name":"renamed-2"}`)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode())
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(ctx.Response.Body(), &payload), "body: %s", string(ctx.Response.Body()))
	_, ok := payload["virtual_key"]
	assert.True(t, ok)
}
