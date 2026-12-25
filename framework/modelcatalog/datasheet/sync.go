package datasheet

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	bifrost "github.com/pin-gou/celer-route/core"
	providerUtils "github.com/pin-gou/celer-route/core/providers/utils"
	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
)

const (
	urlFetchMaxRetries = 3                // retries after first attempt (4 attempts total)
	urlFetchMaxBackoff = 10 * time.Second // cap for exponential backoff (steps start at 1s)
)

// SyncFromURL fetches the upstream pricing datasheet, persists it to the DB
// (when configStore != nil), and refreshes the in-memory cache + derived
// datasheet view. On URL failure it falls back to existing DB records when
// any exist, otherwise propagates the error.
//
// The composer owns the distributed lock, the ticker, and the after-sync
// gossip hook — none of that lives here. SyncFromURL is the pure
// "URL → DB → memory" step.
func (s *Store) SyncFromURL(ctx context.Context) error {
	pricingData, err := withRetries(ctx, urlFetchMaxRetries, urlFetchMaxBackoff, func() (map[string]Entry, error) {
		return s.loadPricingFromURL(ctx)
	})
	// Only a successful URL fetch gives us an authoritative canonical catalog.
	// The bundled-copy fallback below may be older than the remote datasheet,
	// so pruning against it could delete rows that ARE in the remote sheet.
	fromURL := err == nil
	if err != nil {
		// URL failed — fall back to existing DB records when we have them.
		dbHasRecords := false
		if s.configStore != nil {
			records, dbErr := s.configStore.GetModelPrices(ctx)
			if dbErr != nil {
				return fmt.Errorf("failed to get pricing records: %w", dbErr)
			}
			dbHasRecords = len(records) > 0
			if dbHasRecords {
				if s.logger != nil {
					s.logger.Warn("failed to fetch pricing from URL, falling back to existing database records: %v", err)
				}
				return nil
			}
		}
		// No existing data to serve — fall back to the bundled datasheet copy
		// when syncing from the default URL, so a cold start with the network
		// down still boots with a usable catalog.
		if shouldFallbackToBundled(s.URL(), DefaultURL, dbHasRecords) {
			if bundled, bErr := loadBundledPricing(); bErr == nil {
				if s.logger != nil {
					s.logger.Warn("failed to fetch pricing from URL, using bundled datasheet copy: %v", err)
				}
				pricingData = bundled
				err = nil
			}
		}
		if err != nil {
			return fmt.Errorf("failed to load pricing data from URL and no existing data available: %w", err)
		}
	}

	if s.configStore != nil {
		// Load saved reconciliation calibration ratios before writing. A row
		// calibrated by reconciliation apply carries its multiplier in
		// additional_attributes; the upstream URL always carries the
		// uncalibrated base rate, so the incoming base must be scaled by the
		// saved ratio to keep the calibration from being overwritten.
		calibrationRatios, err := s.loadCalibrationRatios(ctx)
		if err != nil {
			return fmt.Errorf("failed to read pricing calibration markers: %w", err)
		}
		// Dedup by (model, provider, mode) before the write: the batched upsert
		// below issues multi-row ON CONFLICT statements, and PostgreSQL rejects a
		// statement whose VALUES list hits the same conflict target twice.
		records := make([]configstoreTables.TableModelPricing, 0, len(pricingData))
		seen := make(map[string]struct{}, len(pricingData))
		for modelKey, entry := range pricingData {
			pricing := convertEntryToTablePricing(modelKey, entry)
			key := makeKey(pricing.Model, pricing.Provider, pricing.Mode)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if ratio, ok := calibrationRatios[key]; ok {
				applyCalibrationRatioToPricing(&pricing, ratio)
			}
			records = append(records, pricing)
		}
		if err := s.configStore.UpsertModelPricesBatch(ctx, records); err != nil {
			return fmt.Errorf("failed to sync pricing data to database: %w", err)
		}

		if err := s.LoadFromDB(ctx); err != nil {
			return fmt.Errorf("failed to reload pricing cache: %w", err)
		}

		// When the sync came from the real datasheet URL, record the canonical
		// membership and drop orphan pricing rows — non-custom DB rows absent
		// from the datasheet (e.g. a model registered long ago that the sheet
		// never contained). Without this they accumulate forever, since the
		// batched upsert above only ever writes rows that ARE in the datasheet.
		if fromURL && len(seen) > 0 {
			s.setDatasheetKeys(seen)
			if deleted, err := s.pruneOrphans(ctx, seen); err != nil {
				return fmt.Errorf("failed to prune orphan pricing rows after datasheet sync: %w", err)
			} else if deleted > 0 && s.logger != nil {
				s.logger.Info("datasheet sync pruned %d orphan pricing rows not in the upstream datasheet", deleted)
			}
		}
	} else {
		// No config store — apply the parsed data directly to in-memory state.
		s.applyPricingData(pricingData)
	}

	// Populate provider-utils model params cache from any max_output_tokens
	// fields in the pricing entries so providers can read those without a
	// separate model-parameters sync round-trip.
	s.populateModelParamsFromPricing(pricingData)

	if s.logger != nil {
		s.logger.Info("Pricing datasheet sync completed: %d entries synced from %s", len(pricingData), s.URL())
	}
	return nil
}

// loadCalibrationRatios returns the saved reconciliation multiplier keyed by
// (model, provider, mode), read from existing pricing rows'
// additional_attributes. Only valid ratios > 0 and != 1 are returned.
func (s *Store) loadCalibrationRatios(ctx context.Context) (map[string]float64, error) {
	if s.configStore == nil {
		return nil, nil
	}
	rows, err := s.configStore.GetModelPrices(ctx)
	if err != nil {
		return nil, err
	}
	ratios := make(map[string]float64)
	for i := range rows {
		raw := rows[i].AdditionalAttributes[configstoreTables.ModelPricingAttrReconciliationRatio]
		if raw == "" {
			continue
		}
		ratio, err := strconv.ParseFloat(raw, 64)
		if err != nil || ratio <= 0 || ratio == 1 {
			continue
		}
		ratios[makeKey(rows[i].Model, rows[i].Provider, rows[i].Mode)] = ratio
	}
	return ratios, nil
}

// applyCalibrationRatioToPricing scales a freshly parsed upstream pricing row
// by the saved reconciliation ratio. It mirrors apply: only the text
// input/output per-token rates move, and nil rates stay nil.
func applyCalibrationRatioToPricing(pricing *configstoreTables.TableModelPricing, ratio float64) {
	if pricing == nil || ratio <= 0 || ratio == 1 {
		return
	}
	if pricing.InputCostPerToken != nil {
		v := *pricing.InputCostPerToken * ratio
		pricing.InputCostPerToken = &v
	}
	if pricing.OutputCostPerToken != nil {
		v := *pricing.OutputCostPerToken * ratio
		pricing.OutputCostPerToken = &v
	}
}

// LoadFromDB reloads the in-memory pricing cache + datasheet view from the
// config store. Used by the composer at bootstrap and as the gossip
// ReloadFromDB handler on non-leader pods.
func (s *Store) LoadFromDB(ctx context.Context) error {
	if s.configStore == nil {
		return nil
	}
	records, err := s.configStore.GetModelPrices(ctx)
	if err != nil {
		return fmt.Errorf("failed to load pricing from database: %w", err)
	}

	s.mu.Lock()
	s.pricingData = make(map[string]configstoreTables.TableModelPricing, len(records))
	for _, pricing := range records {
		key := makeKey(pricing.Model, pricing.Provider, pricing.Mode)
		s.pricingData[key] = pricing
	}
	s.rebuildDatasheetViewUnsafe()
	s.mu.Unlock()

	if s.logger != nil {
		s.logger.Debug("loaded %d pricing records from database into memory", len(records))
	}
	return nil
}

// LoadFromURLIntoMemory loads pricing from the URL directly into memory
// (no DB). Used when the composer was built without a config store.
func (s *Store) LoadFromURLIntoMemory(ctx context.Context) error {
	pricingData, err := withRetries(ctx, urlFetchMaxRetries, urlFetchMaxBackoff, func() (map[string]Entry, error) {
		return s.loadPricingFromURL(ctx)
	})
	if err != nil {
		// No config store exists — the bundled datasheet copy is the only
		// fallback, and only when fetching from the default URL.
		if shouldFallbackToBundled(s.URL(), DefaultURL, false) {
			if bundled, bErr := loadBundledPricing(); bErr == nil {
				if s.logger != nil {
					s.logger.Warn("failed to load pricing data from URL, using bundled datasheet copy: %v", err)
				}
				pricingData = bundled
				err = nil
			}
		}
		if err != nil {
			return fmt.Errorf("failed to load pricing data from URL: %w", err)
		}
	}
	s.applyPricingData(pricingData)
	s.populateModelParamsFromPricing(pricingData)
	if s.logger != nil {
		s.logger.Info("Pricing datasheet sync completed: %d entries synced from %s", len(pricingData), s.URL())
	}
	return nil
}

// applyPricingData replaces the in-memory pricing cache + datasheet view
// from a freshly-parsed URL payload. Used by the LoadFromURLIntoMemory
// path and the no-configstore SyncFromURL fallback. Also records the
// canonical datasheet membership set used for orphan pruning.
func (s *Store) applyPricingData(pricingData map[string]Entry) {
	s.mu.Lock()
	s.pricingData = make(map[string]configstoreTables.TableModelPricing, len(pricingData))
	keys := make(map[string]struct{}, len(pricingData))
	for modelKey, entry := range pricingData {
		pricing := convertEntryToTablePricing(modelKey, entry)
		key := makeKey(pricing.Model, pricing.Provider, pricing.Mode)
		s.pricingData[key] = pricing
		keys[key] = struct{}{}
	}
	s.datasheetKeys = keys
	s.rebuildDatasheetViewUnsafe()
	s.mu.Unlock()
}

// setDatasheetKeys replaces the canonical datasheet membership set used for
// orphan pruning. Separate from applyPricingData because the config-store
// SyncFromURL path persists rows to the DB and reloads via LoadFromDB rather
// than applyPricingData.
func (s *Store) setDatasheetKeys(keys map[string]struct{}) {
	s.mu.Lock()
	s.datasheetKeys = keys
	s.mu.Unlock()
}

// filePathFromURL resolves a parsed file:// URL to a filesystem path,
// supporting both absolute and relative references. Go's url.Parse scatters a
// relative path across different fields depending on its form, so we reassemble
// it here:
//   - file:./x.json or file:x.json -> Opaque ("./x.json")
//   - file://./x.json              -> Host (".") + Path ("/x.json") = "./x.json"
//   - file:///abs/x.json           -> Path ("/abs/x.json")
//   - file://localhost/abs/x.json  -> Path ("/abs/x.json")
//
// Relative paths resolve against the process working directory, matching how the
// sqlite config store treats a relative "path" value.
func filePathFromURL(parsed *url.URL) string {
	if parsed.Opaque != "" {
		return parsed.Opaque
	}
	if parsed.Host != "" && parsed.Host != "localhost" {
		return parsed.Host + parsed.Path
	}
	return parsed.Path
}

// loadPricingFromURL fetches and parses the pricing datasheet at the
// configured URL. Honors ctx for cancellation.
func (s *Store) loadPricingFromURL(ctx context.Context) (map[string]Entry, error) {
	s.syncCfgMu.RLock()
	rawURL := s.url
	s.syncCfgMu.RUnlock()

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse pricing URL: %w", err)
	}

	var data []byte

	if parsed.Scheme == "file" {
		data, err = os.ReadFile(filePathFromURL(parsed))
		if err != nil {
			return nil, fmt.Errorf("failed to read pricing file: %w", err)
		}
	} else {
		if s.fetchURL != nil {
			data, err = s.fetchURL(ctx, rawURL)
			if err != nil {
				return nil, fmt.Errorf("failed to download pricing data: %w", err)
			}
		} else {
			if err := bifrost.ValidateExternalURL(rawURL, true); err != nil {
				return nil, fmt.Errorf("pricing URL validation failed: %w", err)
			}
			client := &http.Client{Timeout: DefaultPricingTimeout}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL(), nil)
			if err != nil {
				return nil, fmt.Errorf("failed to create HTTP request: %w", err)
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, fmt.Errorf("failed to download pricing data: %w", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return nil, fmt.Errorf("failed to download pricing data: HTTP %d", resp.StatusCode)
			}
			data, err = io.ReadAll(resp.Body)
			if err != nil {
				return nil, fmt.Errorf("failed to read pricing data response: %w", err)
			}
		}
	}
	var pricingData map[string]Entry
	if err := json.Unmarshal(data, &pricingData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal pricing data: %w", err)
	}
	if s.logger != nil {
		s.logger.Debug("successfully downloaded and parsed %d pricing records", len(pricingData))
	}

	return pricingData, nil
}

// populateModelParamsFromPricing extracts max_output_tokens from pricing
// entries and seeds the provider-utils model params cache so providers can
// look up max output tokens without a separate model-parameters sync.
func (s *Store) populateModelParamsFromPricing(pricingData map[string]Entry) {
	modelParamsEntries := make(map[string]providerUtils.ModelParams)
	for modelKey, entry := range pricingData {
		if entry.MaxOutputTokens != nil {
			modelName := extractModelName(modelKey)
			modelParamsEntries[modelName] = providerUtils.ModelParams{
				MaxOutputTokens: entry.MaxOutputTokens,
			}
		}
	}
	if len(modelParamsEntries) > 0 {
		providerUtils.BulkSetModelParams(modelParamsEntries)
		if s.logger != nil {
			s.logger.Debug("populated %d model params entries from pricing datasheet", len(modelParamsEntries))
		}
	}
}
