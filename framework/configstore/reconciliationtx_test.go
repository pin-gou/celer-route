package configstore

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupReconTxTestStore migrates both halves the atomic apply touches: the
// reconciliation batch tables and the datasheet pricing table. They live in
// the same database, which is the precondition that makes a single
// transaction across both possible.
func setupReconTxTestStore(t *testing.T) *RDBConfigStore {
	t.Helper()
	store := setupReportsTestStore(t)
	require.NoError(t, store.DB().AutoMigrate(&tables.TableModelPricing{}))
	return store
}

func seedReconBatch(t *testing.T, store *RDBConfigStore, id, status string) *tables.TableBillingReconciliation {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	batch := &tables.TableBillingReconciliation{
		ID:           id,
		Provider:     "openai",
		Source:       tables.ReconciliationSourceManual,
		PeriodStart:  now.Add(-24 * time.Hour),
		PeriodEnd:    now,
		Status:       status,
		GatewayCost:  100,
		ProviderCost: 110,
		Delta:        10,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, store.CreateReconciliation(ctx, batch, nil))
	return batch
}

func seedDatasheetRow(t *testing.T, store *RDBConfigStore, model string, in, out float64) {
	t.Helper()
	ctx := context.Background()
	row := &tables.TableModelPricing{
		Provider:           "openai",
		Model:              model,
		Mode:               "chat",
		InputCostPerToken:  &in,
		OutputCostPerToken: &out,
	}
	require.NoError(t, store.UpsertModelPrices(ctx, row))
}

func countDatasheetRows(t *testing.T, store *RDBConfigStore) int64 {
	t.Helper()
	var n int64
	require.NoError(t, store.DB().WithContext(context.Background()).
		Model(&tables.TableModelPricing{}).Count(&n).Error)
	return n
}

func reconBatchStatus(t *testing.T, store *RDBConfigStore, id string) string {
	t.Helper()
	b, err := store.GetReconciliationByID(context.Background(), id)
	require.NoError(t, err)
	require.NotNil(t, b)
	return b.Status
}

// TestApplyReconciliationTxHappyPath is the positive control: both datasheet
// rows are re-priced and the batch flips to applied in one commit.
func TestApplyReconciliationTxHappyPath(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-ok", tables.ReconciliationStatusMatched)
	seedDatasheetRow(t, store, "gpt-4o", 0.000002, 0.000008)

	in := 0.0000022
	batch.Status = tables.ReconciliationStatusApplied
	note := "applied calibration"
	batch.Notes = &note
	corrected := []tables.TableModelPricing{{
		Provider:          "openai",
		Model:             "gpt-4o",
		Mode:              "chat",
		InputCostPerToken: &in,
	}}
	require.NoError(t, store.ApplyReconciliationTx(ctx, batch, corrected))

	assert.Equal(t, tables.ReconciliationStatusApplied, reconBatchStatus(t, store, "recon-tx-ok"))
	assert.EqualValues(t, 1, countDatasheetRows(t, store))

	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, 0.0000022, *rows[0].InputCostPerToken, 1e-12, "the corrected rate must be durable")
}

// TestApplyReconciliationTxRollsBackOnDatasheetFailure is the H-2 regression
// pin at the store layer. It injects a hard failure on the SECOND datasheet
// upsert and asserts the first one did not survive.
//
// Pre-fix behaviour: apply() wrote rows one at a time with no transaction, so
// row 1 stayed re-priced while the batch remained `matched` — a retry then
// scaled row 1 again and the price book compounded silently.
func TestApplyReconciliationTxRollsBackOnDatasheetFailure(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-dsfail", tables.ReconciliationStatusMatched)
	seedDatasheetRow(t, store, "gpt-4o", 0.000002, 0.000008)

	// Fail the second INSERT/UPSERT against the datasheet table.
	var calls int
	cleanup := injectCreateFailureOnNth(t, store, "governance_model_pricing", "fail_pricing_2nd", 2, &calls)
	defer cleanup()

	in1, in2 := 0.0000022, 0.0000011
	batch.Status = tables.ReconciliationStatusApplied
	corrected := []tables.TableModelPricing{
		{Provider: "openai", Model: "gpt-4o", Mode: "chat", InputCostPerToken: &in1},
		{Provider: "openai", Model: "gpt-4o-mini", Mode: "chat", InputCostPerToken: &in2},
	}
	err := store.ApplyReconciliationTx(ctx, batch, corrected)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "injected failure on governance_model_pricing",
		"the surfaced error must be the injected one, or the rollback assertions pass vacuously")

	// Load-bearing: the first row's correction must NOT be durable.
	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1, "the second row must not exist after rollback")
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, 0.000002, *rows[0].InputCostPerToken, 1e-12,
		"H-2 BUG: the first datasheet row stayed re-priced after the second write failed; a retry would compound it")

	assert.Equal(t, tables.ReconciliationStatusMatched, reconBatchStatus(t, store, "recon-tx-dsfail"),
		"the batch must stay matched so the operator can retry")
}

// TestApplyReconciliationTxRollsBackOnBatchUpdateFailure covers the more
// damaging pre-fix half: every datasheet write succeeds but the batch status
// flip fails. Without a transaction the whole book is re-priced while the
// batch still reads `matched`, so the `applied` guard offers no protection.
func TestApplyReconciliationTxRollsBackOnBatchUpdateFailure(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-batchfail", tables.ReconciliationStatusMatched)
	seedDatasheetRow(t, store, "gpt-4o", 0.000002, 0.000008)

	cleanup := injectRawSQLFailureOn(t, store, "UPDATE billing_reconciliations", "fail_batch_update")
	defer cleanup()

	in := 0.0000022
	batch.Status = tables.ReconciliationStatusApplied
	corrected := []tables.TableModelPricing{
		{Provider: "openai", Model: "gpt-4o", Mode: "chat", InputCostPerToken: &in},
	}
	err := store.ApplyReconciliationTx(ctx, batch, corrected)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "injected failure on UPDATE billing_reconciliations")

	// The datasheet must be untouched — this is the assertion that fails
	// without the transaction wrapper.
	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, 0.000002, *rows[0].InputCostPerToken, 1e-12,
		"H-2 BUG: datasheet re-priced while the batch flip failed; a retry compounds with no `applied` guard")

	assert.Equal(t, tables.ReconciliationStatusMatched, reconBatchStatus(t, store, "recon-tx-batchfail"))
}

// TestApplyReconciliationTxRefusesDoubleApply pins the one-way guard, now
// enforced inside the transaction against a freshly-read row rather than
// relying on the caller's possibly-stale pre-check.
func TestApplyReconciliationTxRefusesDoubleApply(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	seedReconBatch(t, store, "recon-tx-twice", tables.ReconciliationStatusApplied)
	seedDatasheetRow(t, store, "gpt-4o", 0.000002, 0.000008)

	in := 0.0000022
	corrected := []tables.TableModelPricing{
		{Provider: "openai", Model: "gpt-4o", Mode: "chat", InputCostPerToken: &in},
	}
	batch := &tables.TableBillingReconciliation{ID: "recon-tx-twice", Status: tables.ReconciliationStatusApplied}
	err := store.ApplyReconciliationTx(ctx, batch, corrected)
	require.ErrorIs(t, err, ErrReconciliationAlreadyApplied)

	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, 0.000002, *rows[0].InputCostPerToken, 1e-12,
		"a refused apply must not touch the price book")
}

// TestApplyReconciliationTxUnknownBatch confirms the not-found path so the
// handler can distinguish a deleted batch from a real failure.
func TestApplyReconciliationTxUnknownBatch(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	err := store.ApplyReconciliationTx(ctx, &tables.TableBillingReconciliation{
		ID:     "recon-never-existed",
		Status: tables.ReconciliationStatusApplied,
	}, nil)
	require.ErrorIs(t, err, ErrNotFound)
}

// TestApplyReconciliationTxValidatesInput covers the cheap guard rails.
func TestApplyReconciliationTxValidatesInput(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()

	require.Error(t, store.ApplyReconciliationTx(ctx, nil, nil))
	require.Error(t, store.ApplyReconciliationTx(ctx, &tables.TableBillingReconciliation{ID: "  "}, nil))
}

// TestApplyReconciliationTxNoRowsStillFlipsStatus confirms that a batch whose
// correction plan matched no datasheet row still records as applied — the
// operator's intent was to close the batch, and leaving it `matched` would
// invite a repeat apply.
func TestApplyReconciliationTxNoRowsStillFlipsStatus(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	seedReconBatch(t, store, "recon-tx-empty", tables.ReconciliationStatusMatched)

	batch := &tables.TableBillingReconciliation{ID: "recon-tx-empty", Status: tables.ReconciliationStatusApplied}
	require.NoError(t, store.ApplyReconciliationTx(ctx, batch, nil))
	assert.Equal(t, tables.ReconciliationStatusApplied, reconBatchStatus(t, store, "recon-tx-empty"))
	assert.EqualValues(t, 0, countDatasheetRows(t, store))
}

// TestApplyReconciliationTxPersistsCalibrationMarkers pins the sync-overwrite
// protection: apply merges calibration markers into additional_attributes
// inside the same transaction, without destroying pre-existing metadata.
func TestApplyReconciliationTxPersistsCalibrationMarkers(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-markers", tables.ReconciliationStatusMatched)
	in, out := 0.000002, 0.000008
	require.NoError(t, store.UpsertModelPrices(ctx, &tables.TableModelPricing{
		Provider:             "openai",
		Model:                "gpt-4o",
		Mode:                 "chat",
		InputCostPerToken:    &in,
		OutputCostPerToken:   &out,
		AdditionalAttributes: map[string]string{"description": "keep me"},
	}))

	correctedIn, correctedOut := in*1.1, out*1.1
	batch.Status = tables.ReconciliationStatusApplied
	note := "applied calibration"
	batch.Notes = &note
	corrected := []tables.TableModelPricing{{
		Provider:           "openai",
		Model:              "gpt-4o",
		Mode:               "chat",
		InputCostPerToken:  &correctedIn,
		OutputCostPerToken: &correctedOut,
	}}
	require.NoError(t, store.ApplyReconciliationTx(ctx, batch, corrected))

	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, correctedIn, *rows[0].InputCostPerToken, 1e-12)
	require.NotNil(t, rows[0].OutputCostPerToken)
	assert.InDelta(t, correctedOut, *rows[0].OutputCostPerToken, 1e-12)

	attrs := rows[0].AdditionalAttributes
	require.NotNil(t, attrs, "calibration markers must persist in additional_attributes")
	assert.Equal(t, "keep me", attrs["description"], "pre-existing metadata must survive apply")
	ratio, err := strconv.ParseFloat(attrs[tables.ModelPricingAttrReconciliationRatio], 64)
	require.NoError(t, err, "ratio marker must be a float string: %q", attrs[tables.ModelPricingAttrReconciliationRatio])
	assert.InDelta(t, 1.1, ratio, 1e-9)
	assert.Equal(t, "recon-tx-markers", attrs[tables.ModelPricingAttrReconciliationBatchID])
	_, err = time.Parse(time.RFC3339, attrs[tables.ModelPricingAttrReconciliationAt])
	assert.NoError(t, err, "applied_at marker must be RFC3339")
}

// TestApplyReconciliationTxAccumulatesCalibrationRatio pins that a second
// calibration on an already-calibrated row composes the multiplier rather
// than replacing it — otherwise the next datasheet sync would under-scale the
// upstream base back to only the latest correction.
func TestApplyReconciliationTxAccumulatesCalibrationRatio(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-acc", tables.ReconciliationStatusMatched)
	in, out := 0.0000025, 0.00001
	require.NoError(t, store.UpsertModelPrices(ctx, &tables.TableModelPricing{
		Provider:           "openai",
		Model:              "gpt-4o",
		Mode:               "chat",
		InputCostPerToken:  &in,
		OutputCostPerToken: &out,
		AdditionalAttributes: map[string]string{
			tables.ModelPricingAttrReconciliationRatio:   "1.25",
			tables.ModelPricingAttrReconciliationBatchID: "old-batch",
		},
	}))

	correctedIn := in * 1.1
	batch.Status = tables.ReconciliationStatusApplied
	note := "applied calibration"
	batch.Notes = &note
	corrected := []tables.TableModelPricing{{
		Provider:          "openai",
		Model:             "gpt-4o",
		Mode:              "chat",
		InputCostPerToken: &correctedIn,
	}}
	require.NoError(t, store.ApplyReconciliationTx(ctx, batch, corrected))

	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	ratio, err := strconv.ParseFloat(rows[0].AdditionalAttributes[tables.ModelPricingAttrReconciliationRatio], 64)
	require.NoError(t, err)
	assert.InDelta(t, 1.25*1.1, ratio, 1e-9, "ratio marker must accumulate across calibrations")
	assert.Equal(t, "recon-tx-acc", rows[0].AdditionalAttributes[tables.ModelPricingAttrReconciliationBatchID])
}

// TestApplyReconciliationTxRollsBackCalibrationMarkersOnBatchFailure pins
// that markers are written inside the apply transaction: if the batch flip
// fails, the datasheet's pre-existing attributes and rates stay untouched.
func TestApplyReconciliationTxRollsBackCalibrationMarkersOnBatchFailure(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	batch := seedReconBatch(t, store, "recon-tx-marker-fail", tables.ReconciliationStatusMatched)
	in, out := 0.000002, 0.000008
	require.NoError(t, store.UpsertModelPrices(ctx, &tables.TableModelPricing{
		Provider:             "openai",
		Model:                "gpt-4o",
		Mode:                 "chat",
		InputCostPerToken:    &in,
		OutputCostPerToken:   &out,
		AdditionalAttributes: map[string]string{"description": "keep me"},
	}))

	cleanup := injectRawSQLFailureOn(t, store, "UPDATE billing_reconciliations", "fail_marker_batch_update")
	defer cleanup()

	correctedIn := in * 1.1
	batch.Status = tables.ReconciliationStatusApplied
	corrected := []tables.TableModelPricing{{
		Provider:          "openai",
		Model:             "gpt-4o",
		Mode:              "chat",
		InputCostPerToken: &correctedIn,
	}}
	err := store.ApplyReconciliationTx(ctx, batch, corrected)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "injected failure on UPDATE billing_reconciliations")

	rows, err := store.GetModelPrices(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "keep me", rows[0].AdditionalAttributes["description"])
	_, hasRatio := rows[0].AdditionalAttributes[tables.ModelPricingAttrReconciliationRatio]
	assert.False(t, hasRatio, "calibration marker must roll back with the failed apply")
	require.NotNil(t, rows[0].InputCostPerToken)
	assert.InDelta(t, in, *rows[0].InputCostPerToken, 1e-12)
}

// TestApplyReconciliationTxDoesNotModifyStandardPrices pins the core ledger
// invariant: reconciliation calibrates only the actual-cost datasheet and
// never rewrites the customer-facing standard_prices ledger.
func TestApplyReconciliationTxDoesNotModifyStandardPrices(t *testing.T) {
	store := setupReconTxTestStore(t)
	ctx := context.Background()
	std := &tables.TableStandardPrice{
		Provider:             "openai",
		Model:                "gpt-4o",
		InputCostPerMillion:  2,
		OutputCostPerMillion: 8,
		EffectiveFrom:        time.Now().UTC(),
	}
	require.NoError(t, store.CreateStandardPrice(ctx, std))

	batch := seedReconBatch(t, store, "recon-tx-std", tables.ReconciliationStatusMatched)
	seedDatasheetRow(t, store, "gpt-4o", 0.000002, 0.000008)
	correctedIn := 0.0000022
	batch.Status = tables.ReconciliationStatusApplied
	note := "applied calibration"
	batch.Notes = &note
	require.NoError(t, store.ApplyReconciliationTx(ctx, batch, []tables.TableModelPricing{{
		Provider:          "openai",
		Model:             "gpt-4o",
		Mode:              "chat",
		InputCostPerToken: &correctedIn,
	}}))

	got, err := store.GetStandardPriceByID(ctx, std.ID)
	require.NoError(t, err)
	assert.Equal(t, 2.0, got.InputCostPerMillion)
	assert.Equal(t, 8.0, got.OutputCostPerMillion)
	rows, total, err := store.ListStandardPrices(ctx, StandardPriceQueryParams{})
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	assert.Len(t, rows, 1)
}

// injectRawSQLFailureOn aborts any raw `Exec` whose SQL contains the given
// fragment. ApplyReconciliationTx writes the batch status with a raw UPDATE
// (mirroring UpdateReconciliation), which bypasses GORM's update processor —
// so the failure has to be injected on the "raw" callback instead.
func injectRawSQLFailureOn(t *testing.T, store *RDBConfigStore, sqlFragment, callbackName string) func() {
	t.Helper()
	cb := store.DB().Callback().Raw()
	require.NoError(t, cb.Before("gorm:raw").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if strings.Contains(tx.Statement.SQL.String(), sqlFragment) {
			_ = tx.AddError(errors.New("injected failure on " + sqlFragment))
		}
	}))
	return func() { _ = cb.Remove(callbackName) }
}

// injectCreateFailureOnNth aborts the Nth INSERT against the named table.
// counter is incremented on every matching attempt so the injection is
// precisely positioned; a plain "fail all" would not distinguish the
// partial-write case this test exists to pin.
func injectCreateFailureOnNth(t *testing.T, store *RDBConfigStore, table, callbackName string, nth int, counter *int) func() {
	t.Helper()
	cb := store.DB().Callback().Create()
	require.NoError(t, cb.Before("gorm:create").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement == nil || tx.Statement.Table != table {
			return
		}
		*counter++
		if *counter == nth {
			_ = tx.AddError(errors.New("injected failure on " + table))
		}
	}))
	return func() { _ = cb.Remove(callbackName) }
}

// seedReusableReconBatch creates a degraded usage_api batch with gateway-side
// items and the exact period later invoice/manual uploads must find.
func seedReusableReconBatch(t *testing.T, store *RDBConfigStore, id, provider, status string, start, end time.Time, gatewayCost float64, items []tables.TableBillingReconItem) *tables.TableBillingReconciliation {
	t.Helper()
	ctx := context.Background()
	note := "usage API client not configured"
	batch := &tables.TableBillingReconciliation{
		ID:          id,
		Provider:    provider,
		PeriodStart: start,
		PeriodEnd:   end,
		Source:      tables.ReconciliationSourceUsageAPI,
		Status:      status,
		GatewayCost: gatewayCost,
		Delta:       -gatewayCost,
		Notes:       &note,
	}
	require.NoError(t, store.CreateReconciliation(ctx, batch, items))
	return batch
}

func TestFindReusableReconciliationMatchesExactPeriodAndDegradedStatuses(t *testing.T) {
	store := setupReportsTestStore(t)
	ctx := context.Background()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	pending := seedReusableReconBatch(t, store, "recon-find-pending", "openai", tables.ReconciliationStatusPending, start, end, 10, nil)
	got, err := store.FindReusableReconciliation(ctx, "OpenAI", start, end)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, pending.ID, got.ID, "provider lookup must normalize case")

	// error and unsupported batches are also completable by invoice/manual.
	errorBatch := seedReusableReconBatch(t, store, "recon-find-error", "anthropic", tables.ReconciliationStatusError, start, end, 20, nil)
	got, err = store.FindReusableReconciliation(ctx, "anthropic", start, end)
	require.NoError(t, err)
	if assert.NotNil(t, got) {
		assert.Equal(t, errorBatch.ID, got.ID)
	}
	unsupported := seedReusableReconBatch(t, store, "recon-find-unsupported", "azure", tables.ReconciliationStatusUnsupported, start, end, 30, nil)
	got, err = store.FindReusableReconciliation(ctx, "azure", start, end)
	require.NoError(t, err)
	if assert.NotNil(t, got) {
		assert.Equal(t, unsupported.ID, got.ID)
	}

	// Non-exact periods, terminal statuses, and other sources must not match.
	got, err = store.FindReusableReconciliation(ctx, "openai", start.Add(time.Hour), end)
	require.NoError(t, err)
	assert.Nil(t, got, "period_start must match exactly")

	matched := seedReusableReconBatch(t, store, "recon-find-matched", "openai", tables.ReconciliationStatusMatched, start.Add(24*time.Hour), end, 40, nil)
	got, err = store.FindReusableReconciliation(ctx, "openai", start.Add(24*time.Hour), end)
	require.NoError(t, err)
	assert.Nil(t, got, "matched batch %s must not be reused", matched.ID)

	applied := seedReusableReconBatch(t, store, "recon-find-applied", "openai", tables.ReconciliationStatusApplied, start.Add(48*time.Hour), end, 50, nil)
	got, err = store.FindReusableReconciliation(ctx, "openai", start.Add(48*time.Hour), end)
	require.NoError(t, err)
	assert.Nil(t, got, "applied batch %s must not be reused", applied.ID)

	manual := &tables.TableBillingReconciliation{
		ID:          "recon-find-manual",
		Provider:    "openai",
		PeriodStart: start.Add(72 * time.Hour),
		PeriodEnd:   end,
		Source:      tables.ReconciliationSourceManual,
		Status:      tables.ReconciliationStatusError,
		GatewayCost: 60,
	}
	require.NoError(t, store.CreateReconciliation(ctx, manual, nil))
	got, err = store.FindReusableReconciliation(ctx, "openai", start.Add(72*time.Hour), end)
	require.NoError(t, err)
	assert.Nil(t, got, "manual-source batch must not be treated as a usage_api degraded batch")
}

func TestReplaceReconciliationItemsTxUpdatesBatchAndReplacesItems(t *testing.T) {
	store := setupReportsTestStore(t)
	ctx := context.Background()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	seed := gatewayReconItems("gpt-4o", 10, 1000, 100)
	batch := seedReusableReconBatch(t, store, "recon-replace", "openai", tables.ReconciliationStatusPending, start, end, 100, seed)

	newNote := "provider side supplied via invoice_upload"
	batch.Source = tables.ReconciliationSourceInvoice
	batch.Status = tables.ReconciliationStatusMatched
	batch.ProviderCost = 110
	batch.GatewayCost = 100
	batch.Delta = 10
	batch.Notes = &newNote
	items := []tables.TableBillingReconItem{
		{
			Model:            "gpt-4o",
			GatewayRequests:  10,
			GatewayTokens:    1000,
			GatewayCost:      100,
			ProviderRequests: 12,
			ProviderTokens:   1100,
			ProviderCost:     110,
		},
	}
	require.NoError(t, store.ReplaceReconciliationItemsTx(ctx, batch, items))

	got, err := store.GetReconciliationByID(ctx, "recon-replace")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "recon-replace", got.ID, "batch id must be preserved on reuse")
	assert.Equal(t, tables.ReconciliationSourceInvoice, got.Source)
	assert.Equal(t, tables.ReconciliationStatusMatched, got.Status)
	assert.Equal(t, 100.0, got.GatewayCost)
	assert.Equal(t, 110.0, got.ProviderCost)
	assert.Equal(t, 10.0, got.Delta)
	require.NotNil(t, got.Notes)
	assert.Equal(t, newNote, *got.Notes)

	gotItems, err := store.ListReconciliationItems(ctx, "recon-replace")
	require.NoError(t, err)
	require.Len(t, gotItems, 1)
	assert.Equal(t, "recon-replace", gotItems[0].ReconciliationID)
	assert.Equal(t, "gpt-4o", gotItems[0].Model)
	assert.EqualValues(t, 12, gotItems[0].ProviderRequests)
	assert.Equal(t, 110.0, gotItems[0].ProviderCost)
}

func TestReplaceReconciliationItemsTxRefusesAppliedBatch(t *testing.T) {
	store := setupReportsTestStore(t)
	ctx := context.Background()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	batch := seedReusableReconBatch(t, store, "recon-replace-applied", "openai", tables.ReconciliationStatusApplied, start, end, 100, gatewayReconItems("gpt-4o", 10, 1000, 100))

	batch.Status = tables.ReconciliationStatusMatched
	err := store.ReplaceReconciliationItemsTx(ctx, batch, nil)
	require.ErrorIs(t, err, ErrReconciliationAlreadyApplied)
	assert.Equal(t, tables.ReconciliationStatusApplied, reconBatchStatus(t, store, batch.ID))

	gotItems, err := store.ListReconciliationItems(ctx, batch.ID)
	require.NoError(t, err)
	assert.Len(t, gotItems, 1, "a refused replace must leave the applied batch items intact")
}

func TestReplaceReconciliationItemsTxRollsBackOnCreateFailure(t *testing.T) {
	store := setupReportsTestStore(t)
	ctx := context.Background()
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	batch := seedReusableReconBatch(t, store, "recon-replace-fail", "openai", tables.ReconciliationStatusPending, start, end, 100, gatewayReconItems("gpt-4o", 10, 1000, 100))

	var calls int
	cleanup := injectCreateFailureOnNth(t, store, "billing_recon_items", "fail_recon_item_create", 1, &calls)
	defer cleanup()

	batch.Source = tables.ReconciliationSourceManual
	batch.Status = tables.ReconciliationStatusMatched
	batch.ProviderCost = 110
	err := store.ReplaceReconciliationItemsTx(ctx, batch, []tables.TableBillingReconItem{{Model: "gpt-4o", ProviderCost: 110}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "injected failure on billing_recon_items")

	got, err := store.GetReconciliationByID(ctx, batch.ID)
	require.NoError(t, err)
	assert.Equal(t, tables.ReconciliationSourceUsageAPI, got.Source, "batch header must roll back with the item failure")
	assert.Equal(t, tables.ReconciliationStatusPending, got.Status)
	gotItems, err := store.ListReconciliationItems(ctx, batch.ID)
	require.NoError(t, err)
	require.Len(t, gotItems, 1, "old items must survive a rollback")
	assert.EqualValues(t, 0, gotItems[0].ProviderRequests)
}

func TestReplaceReconciliationItemsTxUnknownBatch(t *testing.T) {
	store := setupReportsTestStore(t)
	err := store.ReplaceReconciliationItemsTx(context.Background(), &tables.TableBillingReconciliation{
		ID:     "recon-replace-missing",
		Status: tables.ReconciliationStatusMatched,
	}, nil)
	require.ErrorIs(t, err, ErrNotFound)
}

func gatewayReconItems(model string, requests, tokens int64, cost float64) []tables.TableBillingReconItem {
	return []tables.TableBillingReconItem{{
		Model:           model,
		GatewayRequests: requests,
		GatewayTokens:   tokens,
		GatewayCost:     cost,
	}}
}
