package configstore

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedIdleVirtualKeys(t *testing.T, store *RDBConfigStore) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-60 * 24 * time.Hour)
	recent := now.Add(-2 * 24 * time.Hour)
	rows := []*tables.TableVirtualKey{
		{
			ID: "vk-legacy", Name: "Legacy Production Key",
			Value: *schemas.NewSecretVar("vk-legacy-val"), IsActive: schemas.Ptr(true),
			LastUsedAt: &old,
		},
		{
			ID: "vk-never", Name: "Brand New Key",
			Value: *schemas.NewSecretVar("vk-never-val"), IsActive: nil,
			LastUsedAt: nil,
		},
		{
			ID: "vk-retired", Name: "Retired Key",
			Value: *schemas.NewSecretVar("vk-retired-val"), IsActive: schemas.Ptr(false),
			LastUsedAt: &old,
		},
		{
			ID: "vk-recent", Name: "Recent Key",
			Value: *schemas.NewSecretVar("vk-recent-val"), IsActive: schemas.Ptr(true),
			LastUsedAt: &recent,
		},
	}
	for _, row := range rows {
		require.NoError(t, store.CreateVirtualKey(ctx, row))
	}
}

func TestListIdleVirtualKeysFilterAndPagination(t *testing.T) {
	store := setupRDBTestStore(t)
	seedIdleVirtualKeys(t, store)
	ctx := context.Background()
	threshold := time.Now().UTC().Add(-30 * 24 * time.Hour)

	rows, total, err := store.ListIdleVirtualKeys(ctx, threshold, 100, 0, IdleVirtualKeyFilter{})
	require.NoError(t, err)
	assert.EqualValues(t, 3, total, "never-used + legacy + retired are idle; recent is not")
	assert.Len(t, rows, 3)

	rows, total, err = store.ListIdleVirtualKeys(ctx, threshold, 100, 0, IdleVirtualKeyFilter{OnlyActive: true})
	require.NoError(t, err)
	assert.EqualValues(t, 2, total, "only_active drops the disabled key")
	for _, row := range rows {
		assert.NotEqual(t, "vk-retired", row.ID)
	}

	rows, total, err = store.ListIdleVirtualKeys(ctx, threshold, 100, 0, IdleVirtualKeyFilter{Search: "LEGACY"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	if assert.Len(t, rows, 1) {
		assert.Equal(t, "vk-legacy", rows[0].ID)
	}

	rows, total, err = store.ListIdleVirtualKeys(ctx, threshold, 100, 0, IdleVirtualKeyFilter{Search: "vk-never"})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total, "search matches the id too")
	if assert.Len(t, rows, 1) {
		assert.Equal(t, "vk-never", rows[0].ID)
	}

	combined, combinedTotal, err := store.ListIdleVirtualKeys(ctx, threshold, 100, 0, IdleVirtualKeyFilter{Search: "key", OnlyActive: true})
	require.NoError(t, err)
	assert.EqualValues(t, 2, combinedTotal, "search+only_active composes")
	assert.Len(t, combined, 2)

	page, pageTotal, err := store.ListIdleVirtualKeys(ctx, threshold, 1, 1, IdleVirtualKeyFilter{OnlyActive: true})
	require.NoError(t, err)
	assert.EqualValues(t, 2, pageTotal, "total reflects the filtered set, not the page size")
	assert.Len(t, page, 1)
}
