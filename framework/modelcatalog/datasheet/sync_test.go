package datasheet

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pricingByModel(rows []configstoreTables.TableModelPricing) map[string]configstoreTables.TableModelPricing {
	out := make(map[string]configstoreTables.TableModelPricing, len(rows))
	for _, r := range rows {
		out[r.Model] = r
	}
	return out
}

// TestSyncFromURLPreservesReconciliationCalibration is the 24h sync-overwrite
// regression pin: an applied calibration stores a ratio marker in
// additional_attributes; the next upstream sync must multiply the new base
// cost by that ratio instead of silently reverting to the uncalibrated rate,
// and must keep the marker itself.
func TestSyncFromURLPreservesReconciliationCalibration(t *testing.T) {
	s := storeWithSQLite(t)
	ctx := context.Background()

	calibratedIn, calibratedOut := 0.0000025, 0.00001
	require.NoError(t, s.configStore.UpsertModelPrices(ctx, &configstoreTables.TableModelPricing{
		Provider:           "openai",
		Model:              "gpt-4o",
		Mode:               "chat",
		InputCostPerToken:  &calibratedIn,
		OutputCostPerToken: &calibratedOut,
		AdditionalAttributes: map[string]string{
			configstoreTables.ModelPricingAttrReconciliationRatio:   "1.25",
			configstoreTables.ModelPricingAttrReconciliationBatchID: "recon-batch-1",
		},
	}))
	quietIn, quietOut := 0.0000004, 0.0000016
	require.NoError(t, s.configStore.UpsertModelPrices(ctx, &configstoreTables.TableModelPricing{
		Provider:           "openai",
		Model:              "gpt-4o-mini",
		Mode:               "chat",
		InputCostPerToken:  &quietIn,
		OutputCostPerToken: &quietOut,
	}))
	require.NoError(t, s.LoadFromDB(ctx))

	pricingPath := filepath.Join(t.TempDir(), "pricing.json")
	upstream := `{
		"gpt-4o": {"provider":"openai","mode":"chat","input_cost_per_token":0.000002,"output_cost_per_token":0.000008},
		"gpt-4o-mini": {"provider":"openai","mode":"chat","input_cost_per_token":0.0000004,"output_cost_per_token":0.0000016}
	}`
	require.NoError(t, os.WriteFile(pricingPath, []byte(upstream), 0o600))
	s.UpdateSyncConfig(Config{URL: "file://" + pricingPath})

	require.NoError(t, s.SyncFromURL(ctx))

	rows, err := s.configStore.GetModelPrices(ctx)
	require.NoError(t, err)
	byModel := pricingByModel(rows)
	require.Contains(t, byModel, "gpt-4o")
	calibrated := byModel["gpt-4o"]
	require.NotNil(t, calibrated.InputCostPerToken)
	require.NotNil(t, calibrated.OutputCostPerToken)
	assert.InDelta(t, 0.000002*1.25, *calibrated.InputCostPerToken, 1e-12,
		"sync must scale the upstream input base by the saved calibration ratio")
	assert.InDelta(t, 0.000008*1.25, *calibrated.OutputCostPerToken, 1e-12,
		"sync must scale the upstream output base by the saved calibration ratio")
	assert.Equal(t, "1.25", calibrated.AdditionalAttributes[configstoreTables.ModelPricingAttrReconciliationRatio])
	assert.Equal(t, "recon-batch-1", calibrated.AdditionalAttributes[configstoreTables.ModelPricingAttrReconciliationBatchID])

	plain := byModel["gpt-4o-mini"]
	require.NotNil(t, plain.InputCostPerToken)
	assert.InDelta(t, 0.0000004, *plain.InputCostPerToken, 1e-12, "uncalibrated rows must take the upstream base as-is")

	// The reloaded in-memory cache must immediately price at the calibrated
	// rate (the hot path reads this map, not the database).
	usage := &schemas.BifrostLLMUsage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000, TotalTokens: 2_000_000}
	cost := s.CalculateCostForUsage(usage, schemas.OpenAI, "gpt-4o", schemas.ChatCompletionRequest, nil)
	assert.InDelta(t, 1_000_000*(0.000002*1.25)+1_000_000*(0.000008*1.25), cost, 1e-9,
		"hot-path CalculateCost must use the calibrated rate after sync reload")
}

// TestSyncCalibrationRatioPureScaling pins the pure scaling helper: only the
// text input/output rates are multiplied (mirroring apply), nil fields stay
// nil, and a no-op ratio leaves the row untouched.
func TestSyncCalibrationRatioPureScaling(t *testing.T) {
	in, out, cacheRead := 0.000002, 0.000008, 0.0000002
	row := configstoreTables.TableModelPricing{
		InputCostPerToken:       &in,
		OutputCostPerToken:      &out,
		CacheReadInputTokenCost: &cacheRead,
	}
	applyCalibrationRatioToPricing(&row, 1.5)
	require.NotNil(t, row.InputCostPerToken)
	require.NotNil(t, row.OutputCostPerToken)
	assert.InDelta(t, in*1.5, *row.InputCostPerToken, 1e-15)
	assert.InDelta(t, out*1.5, *row.OutputCostPerToken, 1e-15)
	require.NotNil(t, row.CacheReadInputTokenCost)
	assert.InDelta(t, cacheRead, *row.CacheReadInputTokenCost, 1e-15, "non-text rates stay untouched, matching apply")

	nilRow := configstoreTables.TableModelPricing{}
	applyCalibrationRatioToPricing(&nilRow, 1.5)
	assert.Nil(t, nilRow.InputCostPerToken)
	assert.Nil(t, nilRow.OutputCostPerToken)

	untouchedIn, untouchedOut := 1.0, 2.0
	noop := configstoreTables.TableModelPricing{InputCostPerToken: &untouchedIn, OutputCostPerToken: &untouchedOut}
	applyCalibrationRatioToPricing(&noop, 1)
	assert.InDelta(t, 1.0, *noop.InputCostPerToken, 1e-15)
	assert.InDelta(t, 2.0, *noop.OutputCostPerToken, 1e-15)
}
